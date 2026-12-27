package courses

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// mongo — база одного запуска: документы, индексы и бюджет шагов.
type mongo struct {
	data    map[string][]*mdoc
	indexes map[string][]*mdoc
	n       int
	steps   int
}

func newMongo() *mongo {
	db := &mongo{data: map[string][]*mdoc{}, indexes: map[string][]*mdoc{}}
	type c struct {
		name, role string
		age        int64
		skills     []any
		ship, home string
		salary     int64
		active     bool
	}
	for i, x := range []c{
		{"Ada", "captain", 41, []any{"command", "navigation"}, "Orion", "Mars", 9500, true},
		{"Boris", "engineer", 35, []any{"repair", "docker"}, "Orion", "Mars", 6200, true},
		{"Chen", "pilot", 29, []any{"navigation", "python"}, "Orion", "Earth", 7100, true},
		{"Dina", "captain", 45, []any{"command"}, "Vega", "Earth", 8800, false},
		{"Egor", "pilot", 33, []any{"navigation"}, "Vega", "Titan", 6900, true},
		{"Fatima", "engineer", 38, []any{"repair", "python", "sql"}, "Lyra", "Mars", 6400, true},
		{"Gleb", "medic", 52, []any{"surgery"}, "Orion", "Titan", 5900, false},
		{"Hana", "captain", 48, []any{"command", "sql"}, "Lyra", "Earth", 8600, true},
	} {
		zone := "south"
		if (i+1)%2 == 1 {
			zone = "north"
		}
		db.data["crew"] = append(db.data["crew"], newDoc("_id", int64(i+1), "name", x.name, "role", x.role, "age", x.age,
			"skills", x.skills, "ship", x.ship, "home", newDoc("planet", x.home, "zone", zone), "salary", x.salary, "active", x.active))
	}
	db.data["ships"] = []*mdoc{
		newDoc("_id", "Orion", "class", "cruiser", "fuel", int64(80), "modules", []any{
			newDoc("name", "lab", "power", int64(40)), newDoc("name", "radar", "power", int64(15))}),
		newDoc("_id", "Vega", "class", "scout", "fuel", int64(35), "modules", []any{newDoc("name", "radar", "power", int64(25))}),
		newDoc("_id", "Lyra", "class", "cargo", "fuel", int64(60), "modules", []any{}),
	}
	for i, x := range []struct {
		s, l string
		ms   int64
	}{{"Orion", "info", 3}, {"Orion", "error", 12}, {"Vega", "error", 7}, {"Lyra", "info", 1},
		{"Orion", "warn", 5}, {"Vega", "info", 2}, {"Orion", "error", 9}, {"Lyra", "warn", 4}} {
		db.data["logs"] = append(db.data["logs"], newDoc("_id", int64(i+1), "ship", x.s, "level", x.l, "ms", x.ms))
	}
	return db
}

func (db *mongo) tick() {
	if db.steps++; db.steps > mongoMaxSteps {
		mfail("запрос слишком большой для тренажёра")
	}
}

// ─── значения и сравнение ───

func mstr(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case objectID:
		return string(x)
	case mongoDate:
		return string(x)
	case nil:
		return "None"
	case bool:
		if x {
			return "True"
		}
		return "False"
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return pyFloat(x)
	}
	return mongoShow(v, 0, func() {})
}

func mfloat(v any) float64 {
	switch x := v.(type) {
	case int64:
		return float64(x)
	case float64:
		return x
	}
	mfail("нужно число, а не %s", mongoShow(v, 0, func() {}))
	return 0
}

func mint(v any) int {
	f := mfloat(v)
	return int(math.Max(-1e9, math.Min(1e9, f)))
}

func mdocArg(v any, why string) *mdoc {
	d, ok := v.(*mdoc)
	if !ok {
		mfail("%s", why)
	}
	return d
}

func mrank(v any) int {
	switch v.(type) {
	case nil, missingT:
		return 1
	case bool:
		return 8
	case int64, float64:
		return 2
	case objectID:
		return 7
	case mongoDate:
		return 9
	case string:
		return 3
	case *mdoc:
		return 4
	case []any:
		return 5
	}
	return 10
}

func sign(less, more bool) int {
	if less {
		return -1
	}
	if more {
		return 1
	}
	return 0
}

func (db *mongo) cmp(a, b any) int {
	db.tick()
	ra, rb := mrank(a), mrank(b)
	if ra != rb {
		return sign(ra < rb, true)
	}
	switch ra {
	case 1:
		return 0
	case 8:
		x, y := a.(bool), b.(bool)
		return sign(!x && y, x && !y)
	case 2:
		if x, ok := a.(int64); ok {
			if y, ok := b.(int64); ok {
				return sign(x < y, x > y)
			}
		}
		x, y := mfloat(a), mfloat(b)
		return sign(x < y, x > y)
	case 4:
		x, y := a.(*mdoc), b.(*mdoc)
		for i := 0; i < min(len(x.keys), len(y.keys)); i++ {
			if c := strings.Compare(x.keys[i], y.keys[i]); c != 0 {
				return c
			}
			if c := db.cmp(x.m[x.keys[i]], y.m[y.keys[i]]); c != 0 {
				return c
			}
		}
		return sign(len(x.keys) < len(y.keys), len(x.keys) > len(y.keys))
	case 5:
		x, y := a.([]any), b.([]any)
		for i := 0; i < min(len(x), len(y)); i++ {
			if c := db.cmp(x[i], y[i]); c != 0 {
				return c
			}
		}
		return sign(len(x) < len(y), len(x) > len(y))
	case 10:
		return strings.Compare(a.(*mregex).src, b.(*mregex).src)
	}
	return strings.Compare(mstr(a), mstr(b))
}

func digits(s string) (int, bool) {
	n, err := strconv.Atoi(s)
	return n, err == nil && n >= 0 && s[0] != '+' && s[0] != '-'
}

// mvalues — все значения по пути «a.b.c»; массивы раскрываются.
func mvalues(doc any, path string) []any {
	head, rest, _ := strings.Cut(path, ".")
	if a, ok := doc.([]any); ok {
		if i, ok := digits(head); ok {
			if i >= len(a) {
				return nil
			}
			if rest != "" {
				return mvalues(a[i], rest)
			}
			return []any{a[i]}
		}
		var out []any
		for _, d := range a {
			if _, ok := d.(*mdoc); ok {
				out = append(out, mvalues(d, path)...)
			}
		}
		return out
	}
	d, ok := doc.(*mdoc)
	if !ok || !d.has(head) {
		return nil
	}
	if rest != "" {
		return mvalues(d.m[head], rest)
	}
	return []any{d.m[head]}
}

func mget(doc any, path string) any {
	parts, cur := strings.Split(path, "."), doc
	for i, p := range parts {
		if a, ok := cur.([]any); ok {
			out := []any{}
			for _, d := range a {
				if v := mget(d, strings.Join(parts[i:], ".")); v != any(missing) {
					out = append(out, v)
				}
			}
			return out
		}
		d, ok := cur.(*mdoc)
		if !ok || !d.has(p) {
			return missing
		}
		cur = d.m[p]
	}
	return cur
}

func misOps(v any) bool {
	d, ok := v.(*mdoc)
	if !ok || len(d.keys) == 0 {
		return false
	}
	for _, k := range d.keys {
		if !strings.HasPrefix(k, "$") {
			return false
		}
	}
	return true
}

var mtypes = map[string]int{"string": 3, "number": 2, "int": 2, "double": 2, "bool": 8, "array": 5, "object": 4, "null": 1, "date": 9}

func anyOf(vs []any, f func(any) bool) bool {
	for _, v := range vs {
		if f(v) {
			return true
		}
	}
	return false
}

func pyMod(a, b any) any {
	x, ok1 := a.(int64)
	y, ok2 := b.(int64)
	if ok1 && ok2 {
		if y == 0 {
			mfail("$mod: деление на ноль")
		}
		r := x % y
		if r != 0 && (r < 0) != (y < 0) {
			r += y
		}
		return r
	}
	f, g := mfloat(a), mfloat(b)
	if g == 0 {
		mfail("$mod: деление на ноль")
	}
	r := math.Mod(f, g)
	if r != 0 && (r < 0) != (g < 0) {
		r += g
	}
	return r
}

func (db *mongo) test(op string, arg any, vals []any, cond *mdoc) bool {
	flat := append([]any(nil), vals...)
	for _, v := range vals {
		if a, ok := v.([]any); ok {
			flat = append(flat, a...)
		}
	}
	switch op {
	case "$eq":
		if rx, ok := arg.(*mregex); ok {
			return anyOf(flat, func(v any) bool {
				s, ok := v.(string)
				return ok && rx.re.MatchString(cutRunes(s, 500))
			})
		}
		if arg == nil {
			return len(vals) == 0 || anyOf(flat, func(v any) bool { return v == nil })
		}
		return anyOf(flat, func(v any) bool { return db.cmp(v, arg) == 0 })
	case "$ne":
		return !db.test("$eq", arg, vals, cond)
	case "$gt", "$gte", "$lt", "$lte":
		return anyOf(flat, func(v any) bool {
			if mrank(v) != mrank(arg) {
				return false
			}
			return cmpOp(op, db.cmp(v, arg))
		})
	case "$in", "$nin", "$all":
		list, ok := arg.([]any)
		if !ok {
			mfail("%s ждёт массив: %s: [ ... ]", op, op)
		}
		hits := 0
		for _, a := range list {
			if db.test("$eq", a, vals, cond) {
				hits++
			}
		}
		switch op {
		case "$in":
			return hits > 0
		case "$nin":
			return hits == 0
		}
		return hits == len(list)
	case "$exists":
		return (len(vals) > 0) == mtruthy(arg)
	case "$size":
		return anyOf(vals, func(v any) bool {
			a, ok := v.([]any)
			return ok && mrank(arg) == 2 && float64(len(a)) == mfloat(arg)
		})
	case "$type":
		t, ok := mtypes[mstr(arg)]
		return ok && anyOf(vals, func(v any) bool { return mrank(v) == t })
	case "$regex":
		rx, ok := arg.(*mregex)
		if !ok {
			opts := ""
			if cond != nil && cond.has("$options") {
				opts = mstr(cond.m["$options"])
			}
			rx = newMregex(mstr(arg), opts)
		}
		return db.test("$eq", rx, vals, cond)
	case "$options":
		return true
	case "$not":
		return !db.fieldMatch(arg, vals)
	case "$mod":
		a, ok := arg.([]any)
		if !ok || len(a) < 2 {
			mfail("$mod ждёт массив: [ делитель, остаток ]")
		}
		return anyOf(flat, func(v any) bool { return mrank(v) == 2 && db.cmp(pyMod(v, a[0]), a[1]) == 0 })
	case "$elemMatch":
		var items []any
		for _, v := range vals {
			if a, ok := v.([]any); ok {
				items = append(items, a...)
			}
		}
		if misOps(arg) {
			return anyOf(items, func(x any) bool { return db.fieldMatch(arg, []any{x}) })
		}
		return anyOf(items, func(x any) bool { d, ok := x.(*mdoc); return ok && db.match(d, arg) })
	}
	mfail("неизвестный оператор %s", op)
	return false
}

func cmpOp(op string, c int) bool {
	switch op {
	case "$gt":
		return c > 0
	case "$gte":
		return c >= 0
	case "$lt":
		return c < 0
	case "$lte":
		return c <= 0
	case "$eq":
		return c == 0
	}
	return c != 0
}

func (db *mongo) fieldMatch(cond any, vals []any) bool {
	if misOps(cond) {
		d := cond.(*mdoc)
		for _, op := range d.keys {
			if !db.test(op, d.m[op], vals, d) {
				return false
			}
		}
		return true
	}
	return db.test("$eq", cond, vals, nil)
}

func (db *mongo) match(doc *mdoc, query any) bool {
	q := mdocArg(query, "фильтр — это объект: { поле: значение }")
	for _, key := range q.keys {
		cond := q.m[key]
		switch {
		case key == "$and" || key == "$or" || key == "$nor":
			list, ok := cond.([]any)
			if !ok {
				mfail("%s ждёт массив условий", key)
			}
			hits := 0
			for _, x := range list {
				if db.match(doc, x) {
					hits++
				}
			}
			if key == "$and" && hits != len(list) || key == "$or" && hits == 0 || key == "$nor" && hits > 0 {
				return false
			}
		case key == "$expr":
			if !mtruthy(db.expr(cond, doc)) {
				return false
			}
		case strings.HasPrefix(key, "$"):
			mfail("неизвестный оператор верхнего уровня %s", key)
		case !db.fieldMatch(cond, mvalues(doc, key)):
			return false
		}
	}
	return true
}

// ─── изменение документов ───

func mset(doc *mdoc, path string, value any) {
	parts := strings.Split(path, ".")
	var cur any = doc
	for _, p := range parts[:len(parts)-1] {
		switch x := cur.(type) {
		case []any:
			i, ok := digits(p)
			if !ok || i >= len(x) {
				mfail("нет элемента «%s» в массиве", p)
			}
			cur = x[i]
		case *mdoc:
			if !x.has(p) {
				x.set(p, newDoc())
			}
			cur = x.m[p]
		}
		switch cur.(type) {
		case *mdoc, []any:
		default:
			mfail("нельзя создать поле внутри скаляра: %s", path)
		}
	}
	last := parts[len(parts)-1]
	switch x := cur.(type) {
	case []any:
		i, ok := digits(last)
		if !ok || i >= len(x) {
			mfail("нет элемента «%s» в массиве", last)
		}
		x[i] = value
	case *mdoc:
		x.set(last, value)
	}
}

func munset(doc *mdoc, path string) {
	parts := strings.Split(path, ".")
	cur := doc
	for _, p := range parts[:len(parts)-1] {
		next, ok := cur.m[p].(*mdoc)
		if !ok {
			return
		}
		cur = next
	}
	cur.del(parts[len(parts)-1])
}

func madd(a, b any) any {
	x, ok1 := a.(int64)
	y, ok2 := b.(int64)
	if ok1 && ok2 {
		return x + y
	}
	return mfloat(a) + mfloat(b)
}

func mmul(a, b any) any {
	x, ok1 := a.(int64)
	y, ok2 := b.(int64)
	if ok1 && ok2 {
		return x * y
	}
	return mfloat(a) * mfloat(b)
}

func (db *mongo) update(doc *mdoc, updV any, query *mdoc, inserting bool) {
	if !misOps(updV) {
		mfail("обновление состоит из операторов: { $set: { ... } }. Целиком документ меняет replaceOne")
	}
	upd := updV.(*mdoc)
	for _, op := range upd.keys {
		fields, ok := upd.m[op].(*mdoc)
		if !ok {
			mfail("%s ждёт объект полей", op)
		}
		for _, path := range fields.keys {
			arg := fields.m[path]
			if i := strings.Index(path, ".$"); i >= 0 {
				path = strings.Replace(path, ".$", "."+strconv.Itoa(db.position(doc, query, path[:i])), 1)
			}
			old := mget(doc, path)
			none := old == any(missing)
			switch op {
			case "$setOnInsert":
				if inserting {
					mset(doc, path, mcopy(arg))
				}
			case "$set":
				mset(doc, path, mcopy(arg))
			case "$unset":
				munset(doc, path)
			case "$inc", "$mul":
				if none {
					old = int64(0)
				}
				if mrank(old) != 2 || mrank(arg) != 2 {
					mfail("%s работает только с числами: %s", op, path)
				}
				if op == "$inc" {
					mset(doc, path, madd(old, arg))
				} else {
					mset(doc, path, mmul(old, arg))
				}
			case "$min", "$max":
				if none || op == "$min" && db.cmp(arg, old) < 0 || op == "$max" && db.cmp(arg, old) > 0 {
					mset(doc, path, arg)
				}
			case "$rename":
				if !none {
					munset(doc, path)
					mset(doc, mstr(arg), old)
				}
			case "$push", "$addToSet", "$pull", "$pop":
				if none {
					old = []any{}
				}
				a, ok := old.([]any)
				if !ok {
					mfail("%s: поле %s — не массив", op, path)
				}
				a = append([]any{}, a...)
				switch op {
				case "$pull":
					kept := []any{}
					for _, x := range a {
						d, isDoc := x.(*mdoc)
						_, argDoc := arg.(*mdoc)
						hit := false
						if isDoc && argDoc {
							hit = db.match(d, arg)
						} else {
							hit = db.fieldMatch(arg, []any{x})
						}
						if !hit {
							kept = append(kept, x)
						}
					}
					a = kept
				case "$pop":
					if len(a) > 0 {
						if mrank(arg) == 2 && mfloat(arg) == 1 {
							a = a[:len(a)-1]
						} else {
							a = a[1:]
						}
					}
				default:
					many := []any{arg}
					if d, ok := arg.(*mdoc); ok && d.has("$each") {
						if many, ok = d.m["$each"].([]any); !ok {
							mfail("$each ждёт массив")
						}
					}
					for _, x := range many {
						if op == "$push" || !anyOf(a, func(y any) bool { return db.cmp(x, y) == 0 }) {
							a = append(a, mcopy(x))
						}
					}
				}
				mset(doc, path, a)
			default:
				mfail("неизвестный оператор обновления %s", op)
			}
		}
	}
}

// position — элемент массива, найденный фильтром (позиционный $).
func (db *mongo) position(doc, query *mdoc, name string) int {
	conds := newDoc()
	for _, k := range query.keys {
		if strings.HasPrefix(k, name+".") {
			conds.set(k[len(name)+1:], query.m[k])
		}
	}
	whole, hasWhole := query.m[name]
	if d, ok := whole.(*mdoc); ok && d.has("$elemMatch") {
		conds = mdocArg(d.m["$elemMatch"], "$elemMatch ждёт объект")
	}
	a, _ := mget(doc, name).([]any)
	for i, x := range a {
		if d, ok := x.(*mdoc); ok && len(conds.keys) > 0 && db.match(d, conds) {
			return i
		}
		if len(conds.keys) == 0 && hasWhole && whole != nil && db.fieldMatch(whole, []any{x}) {
			return i
		}
	}
	mfail("позиционный $ требует условия на этот массив в фильтре")
	return 0
}

// ─── выражения агрегации ───

func mtruthy(v any) bool {
	switch x := v.(type) {
	case nil, missingT:
		return false
	case bool:
		return x
	case int64:
		return x != 0
	case float64:
		return x != 0
	}
	return true
}

func msub(x any, name string, item any) any {
	switch v := x.(type) {
	case string:
		if strings.HasPrefix(v, "$$"+name) {
			rest := strings.TrimPrefix(v[len(name)+2:], ".")
			if rest != "" {
				return newDoc("$literal", mget(item, rest))
			}
			return newDoc("$literal", item)
		}
	case []any:
		out := make([]any, len(v))
		for i, y := range v {
			out[i] = msub(y, name, item)
		}
		return out
	case *mdoc:
		out := newDoc()
		for _, k := range v.keys {
			out.set(k, msub(v.m[k], name, item))
		}
		return out
	}
	return x
}

func need(vals []any, n int, op string) {
	if len(vals) < n {
		mfail("%s: не хватает аргументов", op)
	}
}

func mwhole(f float64) any {
	if f == math.Trunc(f) && math.Abs(f) < 1<<62 {
		return int64(f)
	}
	return f
}

func (db *mongo) expr(e any, doc any) any {
	db.tick()
	switch x := e.(type) {
	case string:
		if strings.HasPrefix(x, "$$ROOT") {
			return doc
		}
		if strings.HasPrefix(x, "$") {
			return mget(doc, x[1:])
		}
		return x
	case []any:
		out := make([]any, len(x))
		for i, y := range x {
			if v := db.expr(y, doc); v != any(missing) {
				out[i] = v
			}
		}
		return out
	case *mdoc:
		if !misOps(x) {
			out := newDoc()
			for _, k := range x.keys {
				if v := db.expr(x.m[k], doc); v != any(missing) {
					out.set(k, v)
				}
			}
			return out
		}
		if len(x.keys) != 1 {
			mfail("в выражении должен быть один оператор: %s", strings.Join(x.keys, ", "))
		}
		return db.operator(x.keys[0], x.m[x.keys[0]], doc)
	}
	return e
}

func (db *mongo) operator(op string, arg, doc any) any {
	switch op {
	case "$literal":
		return arg
	case "$cond":
		var parts []any
		if d, ok := arg.(*mdoc); ok {
			if !d.has("if") || !d.has("then") || !d.has("else") {
				mfail("$cond ждёт if, then и else")
			}
			parts = []any{d.m["if"], d.m["then"], d.m["else"]}
		} else {
			parts, _ = arg.([]any)
		}
		need(parts, 3, op)
		if mtruthy(db.expr(parts[0], doc)) {
			return db.expr(parts[1], doc)
		}
		return db.expr(parts[2], doc)
	case "$filter":
		d := mdocArg(arg, "$filter ждёт объект с input и cond")
		name := "this"
		if d.has("as") {
			name = mstr(d.m["as"])
		}
		src, _ := db.expr(d.m["input"], doc).([]any)
		out := []any{}
		for _, it := range src {
			if mtruthy(db.expr(msub(d.m["cond"], name, it), doc)) {
				out = append(out, it)
			}
		}
		return out
	}
	list, many := arg.([]any)
	if !many {
		list = []any{arg}
	}
	vals := make([]any, len(list))
	for i, x := range list {
		vals[i] = db.expr(x, doc)
	}
	switch op {
	case "$ifNull":
		for _, v := range vals {
			if v != nil && v != any(missing) {
				return v
			}
		}
		return nil
	case "$eq", "$ne", "$gt", "$gte", "$lt", "$lte":
		need(vals, 2, op)
		return cmpOp(op, db.cmp(vals[0], vals[1]))
	case "$and", "$or":
		hits := 0
		for _, v := range vals {
			if mtruthy(v) {
				hits++
			}
		}
		if op == "$and" {
			return hits == len(vals)
		}
		return hits > 0
	case "$not":
		need(vals, 1, op)
		return !mtruthy(vals[0])
	case "$in":
		need(vals, 2, op)
		a, ok := vals[1].([]any)
		if !ok {
			mfail("$in: второй аргумент — не массив")
		}
		return anyOf(a, func(x any) bool { return db.cmp(vals[0], x) == 0 })
	case "$size":
		need(vals, 1, op)
		a, ok := vals[0].([]any)
		if !ok {
			mfail("$size: аргумент — не массив")
		}
		return int64(len(a))
	case "$sum", "$avg", "$min", "$max":
		if len(vals) > 0 {
			if a, ok := vals[0].([]any); ok {
				return db.accumulate(op, a)
			}
		}
		if len(vals) > 1 {
			return db.accumulate(op, vals)
		}
	}
	for _, v := range vals {
		if v == nil || v == any(missing) {
			return nil
		}
	}
	switch op {
	case "$add":
		var s any = int64(0)
		for _, v := range vals {
			s = madd(s, v)
		}
		return s
	case "$subtract":
		need(vals, 2, op)
		return madd(vals[0], mmul(vals[1], int64(-1)))
	case "$multiply":
		var s any = int64(1)
		for _, v := range vals {
			s = mmul(s, v)
		}
		return s
	case "$divide":
		need(vals, 2, op)
		if mfloat(vals[1]) == 0 {
			mfail("$divide: division by zero")
		}
		return mwhole(mfloat(vals[0]) / mfloat(vals[1]))
	case "$mod":
		need(vals, 2, op)
		return pyMod(vals[0], vals[1])
	case "$round":
		need(vals, 1, op)
		f := mfloat(vals[0])
		if len(vals) > 1 && mfloat(vals[1]) != 0 {
			if n, ok := vals[0].(int64); ok && mint(vals[1]) > 0 {
				return n
			}
			n := mint(vals[1])
			if n > 0 {
				r, _ := strconv.ParseFloat(strconv.FormatFloat(f, 'f', min(n, 30), 64), 64)
				return r
			}
			p := math.Pow(10, float64(n))
			return math.RoundToEven(f*p) / p
		}
		return int64(math.RoundToEven(f))
	case "$concat":
		var b strings.Builder
		for _, v := range vals {
			s, ok := v.(string)
			if !ok {
				mfail("$concat: все части должны быть строками")
			}
			b.WriteString(s)
		}
		if len(b.String()) > 100000 {
			mfail("строка слишком длинная для тренажёра")
		}
		return b.String()
	case "$toUpper":
		need(vals, 1, op)
		return strings.ToUpper(mstr(vals[0]))
	case "$toLower":
		need(vals, 1, op)
		return strings.ToLower(mstr(vals[0]))
	case "$toString":
		need(vals, 1, op)
		return mstr(vals[0])
	case "$arrayElemAt":
		need(vals, 2, op)
		a, ok := vals[0].([]any)
		if !ok {
			mfail("$arrayElemAt: первый аргумент — не массив")
		}
		i := mint(vals[1])
		if i < 0 {
			i += len(a)
		}
		if i < 0 || i >= len(a) {
			mfail("$arrayElemAt: list index out of range")
		}
		return a[i]
	}
	mfail("неизвестный оператор выражения %s", op)
	return nil
}

func (db *mongo) accumulate(op string, vals []any) any {
	var live []any
	for _, v := range vals {
		if v != nil && v != any(missing) {
			live = append(live, v)
		}
	}
	edge := func(v any) any {
		if v == any(missing) {
			return nil
		}
		return v
	}
	switch op {
	case "$sum", "$avg":
		var s any = int64(0)
		n := 0
		for _, v := range live {
			if mrank(v) == 2 {
				s = madd(s, v)
				n++
			}
		}
		if op == "$sum" {
			return s
		}
		if n == 0 {
			return nil
		}
		return mwhole(mfloat(s) / float64(n))
	case "$min", "$max":
		if len(live) == 0 {
			return nil
		}
		best := live[0]
		for _, v := range live[1:] {
			if c := db.cmp(v, best); op == "$min" && c < 0 || op == "$max" && c > 0 {
				best = v
			}
		}
		return best
	case "$first":
		if len(vals) == 0 {
			return nil
		}
		return edge(vals[0])
	case "$last":
		if len(vals) == 0 {
			return nil
		}
		return edge(vals[len(vals)-1])
	case "$push":
		out := []any{}
		for _, v := range vals {
			if v != any(missing) {
				out = append(out, v)
			}
		}
		return out
	case "$addToSet":
		out := []any{}
		for _, v := range live {
			if !anyOf(out, func(x any) bool { return db.cmp(v, x) == 0 }) {
				out = append(out, v)
			}
		}
		sort.SliceStable(out, func(i, j int) bool { return db.cmp(out[i], out[j]) < 0 })
		return out
	}
	mfail("неизвестный аккумулятор %s", op)
	return nil
}

func (db *mongo) sort(docs []*mdoc, specV any) []*mdoc {
	spec, ok := specV.(*mdoc)
	bad := !ok
	if ok {
		for _, k := range spec.keys {
			v := spec.m[k]
			bad = bad || mrank(v) != 2 || mfloat(v) != 1 && mfloat(v) != -1
		}
	}
	if bad {
		mfail("сортировка: { поле: 1 } по возрастанию или { поле: -1 } по убыванию")
	}
	out := append([]*mdoc(nil), docs...)
	first := func(d *mdoc, path string) any {
		if v := mvalues(d, path); len(v) > 0 {
			return v[0]
		}
		return nil
	}
	sort.SliceStable(out, func(i, j int) bool {
		for _, path := range spec.keys {
			if c := db.cmp(first(out[i], path), first(out[j], path)); c != 0 {
				return float64(c)*mfloat(spec.m[path]) < 0
			}
		}
		return false
	})
	return out
}

func mflag(v any) bool { r := mrank(v); return r == 8 || isInt(v) }

func isInt(v any) bool { _, ok := v.(int64); return ok }

func (db *mongo) project(doc *mdoc, specV any, agg bool) *mdoc {
	spec := mdocArg(specV, "проекция — это объект: { поле: 1 }")
	anyOn, anyOff, anyExpr := false, false, false
	for _, k := range spec.keys {
		if k == "_id" {
			continue
		}
		v := spec.m[k]
		switch {
		case !mflag(v):
			anyExpr = true
		case mtruthy(v):
			anyOn = true
		default:
			anyOff = true
		}
	}
	include := anyOn || agg && anyExpr
	if include && anyOff {
		mfail("в проекции нельзя смешивать 1 и 0 (кроме _id)")
	}
	if !include {
		out := mcopy(doc).(*mdoc)
		for _, k := range spec.keys {
			if !mtruthy(spec.m[k]) {
				munset(out, k)
			}
		}
		return out
	}
	out := newDoc()
	if v, ok := spec.m["_id"]; (!ok || mtruthy(v)) && doc.has("_id") {
		out.set("_id", doc.m["_id"])
	}
	for _, k := range spec.keys {
		v := spec.m[k]
		if k == "_id" && mflag(v) {
			continue
		}
		if !mflag(v) {
			if val := db.expr(v, doc); val != any(missing) {
				mset(out, k, val)
			}
			continue
		}
		head, rest, _ := strings.Cut(k, ".")
		if !doc.has(head) {
			continue
		}
		if rest == "" {
			out.set(k, doc.m[head])
			continue
		}
		switch x := doc.m[head].(type) {
		case []any:
			list := []any{}
			for _, y := range x {
				if d, ok := y.(*mdoc); ok {
					list = append(list, db.project(d, newDoc(rest, int64(1)), false))
				}
			}
			out.set(head, list)
		case *mdoc:
			if !out.has(head) {
				out.set(head, newDoc())
			}
			if in, ok := out.m[head].(*mdoc); ok {
				p := db.project(x, newDoc(rest, int64(1)), false)
				for _, pk := range p.keys {
					in.set(pk, p.m[pk])
				}
			}
		}
	}
	return out
}

// ─── команды ───

func (db *mongo) execute(text string) []any {
	stmts := (&mparser{toks: mtokens(text)}).statements()
	if len(stmts) == 0 {
		mfail("пустой запрос")
	}
	out := make([]any, len(stmts))
	for i, s := range stmts {
		out[i] = db.statement(s.coll, s.calls)
	}
	return out
}

func asAny(docs []*mdoc) []any {
	out := make([]any, len(docs))
	for i, d := range docs {
		out[i] = d
	}
	return out
}

var mongoArgs = map[string][2]int{
	"findOne": {0, 2}, "countDocuments": {0, 1}, "estimatedDocumentCount": {0, 0}, "distinct": {1, 2},
	"insertOne": {1, 1}, "insertMany": {1, 2}, "updateOne": {2, 3}, "updateMany": {2, 3}, "replaceOne": {2, 3},
	"deleteOne": {0, 1}, "deleteMany": {0, 1}, "drop": {0, 0}, "createIndex": {1, 2}, "getIndexes": {0, 0}, "dropIndex": {1, 1},
}

func argAt(a []any, i int) any {
	if i < len(a) {
		return a[i]
	}
	return nil
}

func (db *mongo) statement(coll string, calls []mcall) any {
	name, args, rest := calls[0].name, calls[0].args, calls[1:]
	if coll == "" {
		switch name {
		case "getCollectionNames":
			names := make([]string, 0, len(db.data))
			for k := range db.data {
				names = append(names, k)
			}
			sort.Strings(names)
			out := make([]any, len(names))
			for i, n := range names {
				out[i] = n
			}
			return out
		case "createCollection":
			need(args, 1, name)
			if _, ok := db.data[mstr(args[0])]; !ok {
				db.data[mstr(args[0])] = nil
			}
			return newDoc("ok", int64(1))
		case "dropDatabase":
			db.data = map[string][]*mdoc{}
			return newDoc("ok", int64(1))
		}
		mfail("db.%s в тренажёре нет", name)
	}
	switch name {
	case "find", "aggregate":
		return db.cursor(coll, name, args, rest)
	case "explain":
		if len(rest) == 0 {
			mfail("explain пишут в конце: db.crew.find({...}).explain()")
		}
		return db.cursor(coll, rest[0].name, rest[0].args, append(append([]mcall{}, rest[1:]...), mcall{"explain", nil}))
	}
	lim, ok := mongoArgs[name]
	if !ok {
		mfail("метода %s в тренажёре нет", name)
	}
	if len(rest) > 0 {
		mfail("после %s() нельзя вызвать .%s()", name, rest[0].name)
	}
	if len(args) < lim[0] || len(args) > lim[1] {
		mfail("%s: неверное число аргументов", name)
	}
	a0, a1, a2 := argAt(args, 0), argAt(args, 1), argAt(args, 2)
	ack := func(kv ...any) *mdoc { return newDoc(append([]any{"acknowledged", true}, kv...)...) }
	switch name {
	case "findOne":
		for _, d := range db.find(coll, a0) {
			if a1 != nil {
				d = db.project(d, a1, false)
			}
			return mcopy(d)
		}
		return nil
	case "countDocuments":
		return int64(len(db.find(coll, a0)))
	case "estimatedDocumentCount":
		return int64(len(db.data[coll]))
	case "distinct":
		var out []any
		for _, d := range db.find(coll, a1) {
			for _, v := range mvalues(d, mstr(a0)) {
				if l, ok := v.([]any); ok {
					out = append(out, l...)
				} else {
					out = append(out, v)
				}
			}
		}
		return db.accumulate("$addToSet", out)
	case "insertOne":
		return ack("insertedId", db.insert(coll, a0))
	case "insertMany":
		list, ok := a0.([]any)
		if !ok {
			mfail("insertMany ждёт массив документов: [ {...}, {...} ]")
		}
		ids := make([]any, len(list))
		for i, d := range list {
			ids[i] = db.insert(coll, d)
		}
		return ack("insertedIds", ids)
	case "updateOne", "updateMany":
		return db.updateDocs(coll, a0, a1, a2, name == "updateMany")
	case "replaceOne":
		doc := mdocArg(a1, "replaceOne ждёт документ: { поле: значение }")
		for _, k := range doc.keys {
			if strings.HasPrefix(k, "$") {
				mfail("replaceOne принимает документ без операторов")
			}
		}
		n := int64(0)
		for _, d := range db.find(coll, a0) {
			fresh := mcopy(doc).(*mdoc)
			id := d.m["_id"]
			if fresh.has("_id") {
				id = fresh.m["_id"]
				fresh.del("_id")
			}
			nd := newDoc("_id", id)
			for _, k := range fresh.keys {
				nd.set(k, fresh.m[k])
			}
			*d = *nd
			n = 1
			break
		}
		return ack("matchedCount", n, "modifiedCount", n)
	case "deleteOne", "deleteMany":
		if len(args) == 0 || a0 == nil {
			mfail("удалению нужен фильтр; всё сразу — deleteMany({})")
		}
		hits := db.find(coll, a0)
		if name == "deleteOne" && len(hits) > 1 {
			hits = hits[:1]
		}
		gone := map[*mdoc]bool{}
		for _, d := range hits {
			gone[d] = true
		}
		if old, ok := db.data[coll]; ok {
			var kept []*mdoc
			for _, d := range old {
				if !gone[d] {
					kept = append(kept, d)
				}
			}
			db.data[coll] = kept
		}
		return ack("deletedCount", int64(len(hits)))
	case "drop":
		_, ok := db.data[coll]
		delete(db.data, coll)
		return ok
	case "createIndex":
		return db.createIndex(coll, mdocArg(a0, "индекс — это объект: { поле: 1 }"), a1)
	case "getIndexes":
		out := []any{newDoc("name", "_id_", "key", newDoc("_id", int64(1)))}
		for _, i := range db.indexes[coll] {
			out = append(out, mcopy(i))
		}
		return out
	}
	var kept []*mdoc // dropIndex
	for _, i := range db.indexes[coll] {
		if db.cmp(i.m["name"], a0) != 0 && db.cmp(i.m["key"], a0) != 0 {
			kept = append(kept, i)
		}
	}
	db.indexes[coll] = kept
	return newDoc("ok", int64(1))
}

func (db *mongo) find(coll string, query any) []*mdoc {
	if query == nil {
		query = newDoc()
	}
	var out []*mdoc
	for _, d := range db.data[coll] {
		if db.match(d, query) {
			out = append(out, d)
		}
	}
	return out
}

func (db *mongo) cursor(coll, name string, args []any, chain []mcall) any {
	opts, tail := map[string]any{}, ""
	for _, c := range chain {
		switch c.name {
		case "sort", "limit", "skip":
			opts[c.name] = argAt(c.args, 0)
		case "toArray", "pretty":
		case "count", "explain":
			tail = c.name
		default:
			mfail("у курсора нет метода .%s()", c.name)
		}
	}
	var docs []*mdoc
	if name == "aggregate" {
		docs = db.aggregate(coll, argAt(args, 0))
	} else {
		if tail == "explain" {
			return db.explain(coll, argAt(args, 0))
		}
		docs = db.find(coll, argAt(args, 0))
	}
	if s, ok := opts["sort"]; ok {
		docs = db.sort(docs, s)
	}
	if v := opts["skip"]; v != nil {
		docs = docs[max(0, min(len(docs), mint(v))):]
	}
	if v := opts["limit"]; v != nil && mint(v) != 0 {
		docs = docs[:max(0, min(len(docs), mint(v)))]
	}
	if tail == "count" {
		return int64(len(docs))
	}
	if name == "find" && len(args) > 1 {
		for i, d := range docs {
			docs[i] = db.project(d, args[1], false)
		}
	}
	return mcopy(asAny(docs))
}

func (db *mongo) explain(coll string, queryV any) any {
	if queryV == nil {
		queryV = newDoc()
	}
	query := mdocArg(queryV, "фильтр — это объект: { поле: значение }")
	hit := int64(len(db.find(coll, query)))
	first := ""
	for _, k := range query.keys {
		if !strings.HasPrefix(k, "$") {
			first = k
			break
		}
	}
	var idx *mdoc
	for _, i := range db.indexes[coll] {
		if key := i.m["key"].(*mdoc); len(key.keys) > 0 && query.has(key.keys[0]) {
			idx = i
			break
		}
	}
	if first == "_id" && idx == nil {
		idx = newDoc("name", "_id_", "key", newDoc("_id", int64(1)))
	}
	if idx == nil {
		return newDoc("stage", "COLLSCAN", "nReturned", hit, "totalKeysExamined", int64(0), "totalDocsExamined", int64(len(db.data[coll])))
	}
	lead := idx.m["key"].(*mdoc).keys[0]
	n := int64(len(db.find(coll, newDoc(lead, query.m[lead]))))
	return newDoc("stage", "IXSCAN", "indexName", idx.m["name"], "nReturned", hit, "totalKeysExamined", n, "totalDocsExamined", n)
}

func pyRepr(v any) string {
	switch x := v.(type) {
	case string:
		return "'" + x + "'"
	case objectID:
		return "'" + string(x) + "'"
	case missingT:
		return "None"
	}
	return mstr(v)
}

func (db *mongo) unique(coll string, doc, skip *mdoc) {
	keys := [][]string{{"_id"}}
	for _, i := range db.indexes[coll] {
		if mtruthy(i.m["unique"]) {
			keys = append(keys, i.m["key"].(*mdoc).keys)
		}
	}
	for _, fields := range keys {
		for _, other := range db.data[coll] {
			if other == doc || other == skip {
				continue
			}
			same := true
			for _, f := range fields {
				same = same && db.cmp(mget(other, f), mget(doc, f)) == 0
			}
			if same {
				shown := make([]string, len(fields))
				for i, f := range fields {
					shown[i] = "'" + f + "': " + pyRepr(mget(doc, f))
				}
				mfail("E11000 duplicate key error collection: ship.%s dup key: {%s}", coll, strings.Join(shown, ", "))
			}
		}
	}
}

func (db *mongo) insert(coll string, v any) any {
	doc := mcopy(mdocArg(v, "вставляют документ: { поле: значение }")).(*mdoc)
	if !doc.has("_id") {
		db.n++
		doc.keys = append([]string{"_id"}, doc.keys...)
		doc.m["_id"] = objectID(fmt.Sprintf("6740a0c0f1e2d3c4b5a6%04x", db.n))
	}
	db.unique(coll, doc, nil)
	db.data[coll] = append(db.data[coll], doc)
	return doc.m["_id"]
}

func (db *mongo) updateDocs(coll string, queryV, upd, optsV any, many bool) any {
	if queryV == nil {
		queryV = newDoc()
	}
	query := mdocArg(queryV, "фильтр — это объект: { поле: значение }")
	hits := db.find(coll, query)
	if !many && len(hits) > 1 {
		hits = hits[:1]
	}
	changed := int64(0)
	for _, d := range hits {
		nd := mcopy(d).(*mdoc)
		db.update(nd, upd, query, false)
		if db.cmp(nd.m["_id"], d.m["_id"]) != 0 {
			mfail("поле _id менять нельзя")
		}
		db.unique(coll, nd, d)
		if !db.same(nd, d) {
			changed++
			*d = *nd
		}
	}
	res := newDoc("acknowledged", true, "matchedCount", int64(len(hits)), "modifiedCount", changed, "upsertedCount", int64(0))
	if len(hits) > 0 {
		return res
	}
	if opts, ok := optsV.(*mdoc); ok && mtruthy(opts.m["upsert"]) {
		doc := newDoc()
		for _, k := range query.keys {
			if !strings.HasPrefix(k, "$") && !misOps(query.m[k]) {
				mset(doc, k, mcopy(query.m[k]))
			}
		}
		db.update(doc, upd, query, true)
		id := db.insert(coll, doc)
		res.set("upsertedCount", int64(1))
		res.set("upsertedId", id)
	} else if !misOps(upd) {
		db.update(newDoc(), upd, query, false)
	}
	return res
}

func (db *mongo) createIndex(coll string, key *mdoc, optsV any) any {
	parts := make([]string, len(key.keys))
	for i, k := range key.keys {
		parts[i] = k + "_" + mstr(key.m[k])
	}
	name := strings.Join(parts, "_")
	idx := newDoc("name", name, "key", key)
	if opts, ok := optsV.(*mdoc); ok && mtruthy(opts.m["unique"]) {
		idx.set("unique", true)
		docs := db.data[coll]
		for i, a := range docs {
			for _, b := range docs[:i] {
				same := true
				for _, f := range key.keys {
					same = same && db.cmp(mget(a, f), mget(b, f)) == 0
				}
				if same {
					mfail("E11000 duplicate key error: уже есть повторы по ['%s']", strings.Join(key.keys, "', '"))
				}
			}
		}
	}
	for _, i := range db.indexes[coll] {
		if i.m["name"] == any(name) {
			return name
		}
	}
	db.indexes[coll] = append(db.indexes[coll], idx)
	return name
}

func (db *mongo) aggregate(coll string, v any) []*mdoc {
	pipe, ok := v.([]any)
	if !ok {
		mfail("aggregate ждёт массив стадий: [ { $match: ... }, ... ]")
	}
	var docs []*mdoc
	for _, d := range db.data[coll] {
		docs = append(docs, mcopy(d).(*mdoc))
	}
	for _, s := range pipe {
		stage, ok := s.(*mdoc)
		if !ok || len(stage.keys) != 1 {
			mfail("стадия — объект с одним оператором: { $match: { ... } }")
		}
		docs = db.stage(stage.keys[0], stage.m[stage.keys[0]], docs)
		if len(docs) > mongoMaxDocs {
			mfail("слишком много документов в конвейере")
		}
	}
	return docs
}

func (db *mongo) stage(op string, arg any, docs []*mdoc) []*mdoc {
	var out []*mdoc
	switch op {
	case "$match":
		for _, d := range docs {
			if db.match(d, arg) {
				out = append(out, d)
			}
		}
		return out
	case "$project":
		for _, d := range docs {
			out = append(out, db.project(d, arg, true))
		}
		return out
	case "$addFields", "$set":
		spec := mdocArg(arg, op+" ждёт объект полей")
		for _, d := range docs {
			vals := make([]any, len(spec.keys))
			for i, k := range spec.keys {
				vals[i] = db.expr(spec.m[k], d)
			}
			for i, k := range spec.keys {
				if vals[i] != any(missing) {
					mset(d, k, vals[i])
				}
			}
		}
		return docs
	case "$unset":
		list, ok := arg.([]any)
		if !ok {
			list = []any{arg}
		}
		for _, d := range docs {
			for _, k := range list {
				munset(d, mstr(k))
			}
		}
		return docs
	case "$sort":
		return db.sort(docs, arg)
	case "$limit":
		return docs[:max(0, min(len(docs), mint(arg)))]
	case "$skip":
		return docs[max(0, min(len(docs), mint(arg))):]
	case "$count":
		if len(docs) == 0 {
			return nil
		}
		return []*mdoc{newDoc(mstr(arg), int64(len(docs)))}
	case "$sortByCount":
		return db.stage("$sort", newDoc("count", int64(-1)),
			db.stage("$group", newDoc("_id", arg, "count", newDoc("$sum", int64(1))), docs))
	case "$unwind":
		keep := false
		if d, ok := arg.(*mdoc); ok {
			keep = mtruthy(d.m["preserveNullAndEmptyArrays"])
			arg = d.m["path"]
		}
		path := strings.TrimLeft(mstr(arg), "$")
		for _, d := range docs {
			val := mget(d, path)
			a, isArr := val.([]any)
			if len(a) > 0 {
				for _, x := range a {
					nd := mcopy(d).(*mdoc)
					mset(nd, path, x)
					out = append(out, nd)
				}
			} else if keep || val != any(missing) && val != nil && !isArr {
				if isArr {
					munset(d, path)
				}
				out = append(out, d)
			}
			if len(out) > mongoMaxDocs {
				mfail("слишком много документов в конвейере")
			}
		}
		return out
	case "$lookup":
		spec := mdocArg(arg, "$lookup ждёт объект: from, localField, foreignField, as")
		for _, k := range []string{"from", "localField", "foreignField", "as"} {
			if !spec.has(k) {
				mfail("$lookup: нет поля %s", k)
			}
		}
		for _, d := range docs {
			val := mget(d, mstr(spec.m["localField"]))
			if val == any(missing) {
				val = nil
			}
			conds, ok := val.([]any)
			if !ok {
				conds = []any{val}
			}
			found := []any{}
			for _, o := range db.data[mstr(spec.m["from"])] {
				vals := mvalues(o, mstr(spec.m["foreignField"]))
				if anyOf(conds, func(c any) bool { return db.fieldMatch(newDoc("$eq", c), vals) }) {
					found = append(found, mcopy(o))
				}
			}
			d.set(mstr(spec.m["as"]), found)
		}
		return docs
	case "$group":
		spec := mdocArg(arg, "$group ждёт объект с полем _id")
		if !spec.has("_id") {
			mfail("$group требует поле _id — по чему группируем")
		}
		type group struct {
			key   any
			items []*mdoc
		}
		var groups []*group
	next:
		for _, d := range docs {
			key := db.expr(spec.m["_id"], d)
			if key == any(missing) {
				key = nil
			}
			for _, g := range groups {
				if db.cmp(g.key, key) == 0 {
					g.items = append(g.items, d)
					continue next
				}
			}
			groups = append(groups, &group{key, []*mdoc{d}})
		}
		for _, g := range groups {
			row := newDoc("_id", g.key)
			for _, f := range spec.keys {
				if f == "_id" {
					continue
				}
				acc, _ := spec.m[f].(*mdoc)
				if !misOps(spec.m[f]) || len(acc.keys) != 1 {
					mfail("поле %s: нужен аккумулятор, например { $sum: 1 }", f)
				}
				aop := acc.keys[0]
				if aop == "$count" {
					row.set(f, int64(len(g.items)))
					continue
				}
				vals := make([]any, len(g.items))
				for i, d := range g.items {
					vals[i] = db.expr(acc.m[aop], d)
				}
				row.set(f, db.accumulate(aop, vals))
			}
			out = append(out, row)
		}
		return out
	}
	mfail("неизвестная стадия %s", op)
	return nil
}

// ─── вывод и проверка ───

var mongoIdent = regexp.MustCompile(`^[A-Za-z_$][\w$]*$`)

func jsonStr(v any) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return strings.TrimSpace(b.String())
}

// mongoShow выводит значение в стиле mongosh.
func mongoShow(v any, indent int, tick func()) string {
	tick()
	switch x := v.(type) {
	case nil, missingT:
		return "null"
	case bool:
		return strconv.FormatBool(x)
	case objectID:
		return "ObjectId('" + string(x) + "')"
	case mongoDate:
		return "ISODate('" + string(x) + "')"
	case *mregex:
		return x.src
	case float64:
		if x == math.Trunc(x) {
			return strconv.FormatFloat(x, 'f', 0, 64)
		}
		return pyFloat(math.Round(x*1e6) / 1e6)
	case int64:
		return strconv.FormatInt(x, 10)
	case string:
		return jsonStr(x)
	}
	pad, end := strings.Repeat("  ", indent+1), strings.Repeat("  ", indent)
	wrap := func(open, shut string, body []string, limit int, block bool) string {
		if len(body) == 0 {
			return open + shut
		}
		flat := open + " " + strings.Join(body, ", ") + " " + shut
		if !block && len([]rune(flat)) <= limit && !strings.Contains(flat, "\n") {
			return flat
		}
		return open + "\n" + pad + strings.Join(body, ",\n"+pad) + "\n" + end + shut
	}
	var body []string
	if a, ok := v.([]any); ok {
		block := false
		for _, y := range a {
			_, d := y.(*mdoc)
			block = block || d
			body = append(body, mongoShow(y, indent+1, tick))
		}
		return wrap("[", "]", body, 76, block)
	}
	d := v.(*mdoc)
	for _, k := range d.keys {
		name := k
		if !mongoIdent.MatchString(k) {
			name = jsonStr(k)
		}
		body = append(body, name+": "+mongoShow(d.m[k], indent+1, tick))
	}
	return wrap("{", "}", body, 90, false)
}

func (db *mongo) same(a, b any) bool {
	db.tick()
	if x, ok := a.(*mdoc); ok {
		y, ok := b.(*mdoc)
		if !ok || len(x.m) != len(y.m) {
			return false
		}
		for k, v := range x.m {
			w, ok := y.m[k]
			if !ok || !db.same(v, w) {
				return false
			}
		}
		return true
	}
	if x, ok := a.([]any); ok {
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !db.same(x[i], y[i]) {
				return false
			}
		}
		return true
	}
	if mrank(a) == 2 && mrank(b) == 2 && !(isInt(a) && isInt(b)) {
		return math.Abs(mfloat(a)-mfloat(b)) < 1e-6
	}
	return db.cmp(a, b) == 0
}

func (db *mongo) sameDocs(a, b any, ordered bool) bool {
	x, ok1 := a.([]any)
	y, ok2 := b.([]any)
	if ordered || !ok1 || !ok2 {
		return db.same(a, b)
	}
	left := append([]any(nil), y...)
next:
	for _, v := range x {
		for i, w := range left {
			if db.same(v, w) {
				left = append(left[:i], left[i+1:]...)
				continue next
			}
		}
		return false
	}
	return len(left) == 0
}

// mtry превращает панику разбора в текст ошибки.
func mtry(f func()) (msg string) {
	defer func() {
		if r := recover(); r != nil {
			e, ok := r.(mongoError)
			if !ok {
				panic(r)
			}
			msg = string(e)
		}
	}()
	f()
	return ""
}

func runMongo(code string, task *Item) (Result, error) {
	db, res := newMongo(), Result{}
	var results []any
	if msg := mtry(func() {
		results = db.execute(code)
		lines := make([]string, len(results))
		for i, r := range results {
			lines[i] = mongoShow(r, 0, db.tick)
		}
		res.Output = cutRunes(strings.Join(lines, "\n"), 20000)
	}); msg != "" {
		return Result{Error: "MongoServerError: " + msg}, nil
	}
	if task == nil {
		return res, nil
	}
	db.steps = 0
	ref := newMongo()
	show := func(v any) string { return cutRunes(mongoShow(v, 0, ref.tick), 1500) }
	if msg := mtry(func() {
		want := ref.execute(task.Solution)
		if task.Check != "" {
			x, y := db.execute(task.Check), ref.execute(task.Check)
			a, b := x[len(x)-1], y[len(y)-1]
			if !db.sameDocs(a, b, false) {
				res.Message = "База не в том состоянии. Должно быть:\n" + show(b)
				return
			}
		} else {
			ordered := strings.Contains(task.Solution, "sort")
			a, b := results[len(results)-1], want[len(want)-1]
			if !db.sameDocs(a, b, ordered) {
				x, ok1 := a.([]any)
				y, ok2 := b.([]any)
				switch {
				case ok1 && ok2 && len(x) != len(y):
					res.Message = fmt.Sprintf("Документов %d, а ожидается %d.", len(x), len(y))
				case ordered && db.sameDocs(a, b, false):
					res.Message = "Документы верные, но порядок не тот: проверь sort."
				default:
					res.Message = "Результат отличается. Должно быть:\n" + show(b)
				}
				return
			}
		}
		res.OK = true
	}); msg != "" {
		res.OK, res.Message = false, "Проверка не удалась: "+msg
	}
	return res, nil
}
