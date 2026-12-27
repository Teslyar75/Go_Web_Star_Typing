package courses

import (
	"go/ast"
	"go/token"
	"go/types"
	"math"
	"strings"
	"unicode/utf8"
)

func (fr *frame) typeOf(e ast.Expr) types.Type {
	if tv, ok := fr.info().Types[e]; ok {
		return tv.Type
	}
	if id, ok := e.(*ast.Ident); ok {
		if o := fr.info().ObjectOf(id); o != nil {
			return o.Type()
		}
	}
	panic(goFatal("тренажёр не понял выражение"))
}

// conv приводит значение к типу назначения: упаковка в интерфейс и nil.
func (fr *frame) conv(v any, from, to types.Type) any {
	if b, ok := from.(*types.Basic); ok && b.Kind() == types.UntypedNil {
		return zero(to)
	}
	if types.IsInterface(to) && !types.IsInterface(from) {
		t := types.Default(from)
		return ifaceV{t, copyV(v, t)}
	}
	return v
}

func (fr *frame) expr(e ast.Expr) any { return fr.multi(e, 1)[0] }

func one(v any) []any { return []any{v} }

func (fr *frame) sliceAt(s sliceV, i int64) (*arrayV, int) {
	if i < 0 || i >= int64(s.n) {
		rtPanic("index out of range [%d] with length %d", i, s.n)
	}
	return s.a, s.off + int(i)
}

// addr возвращает указатель на место хранения выражения.
func (fr *frame) addr(e ast.Expr) any {
	e = ast.Unparen(e)
	switch x := e.(type) {
	case *ast.Ident:
		o := fr.info().ObjectOf(x)
		c := fr.lookup(o)
		return refTo(c, 0, c.v, o.Type())
	case *ast.StarExpr:
		p := fr.expr(x.X)
		if p == nil {
			rtPanic(nilDeref)
		}
		return p
	case *ast.CompositeLit:
		v := fr.expr(x)
		return refTo(&cell{v}, 0, v, fr.typeOf(x))
	case *ast.SelectorExpr:
		sel := fr.info().Selections[x]
		if sel == nil {
			o := fr.info().Uses[x.Sel]
			c := fr.g.m.pkgVar(o)
			return refTo(c, 0, c.v, o.Type())
		}
		return fr.fieldAddr(fr.base(x.X), fr.typeOf(x.X), sel.Index())
	case *ast.IndexExpr:
		t := fr.typeOf(x.X)
		i := func() int64 { return fr.expr(x.Index).(int64) }
		switch t.Underlying().(type) {
		case *types.Slice:
			s := fr.expr(x.X).(sliceV)
			a, k := fr.sliceAt(s, i())
			return refTo(a, k, a.e[k], fr.typeOf(x))
		default:
			b := fr.base(x.X)
			if b == nil {
				rtPanic(nilDeref)
			}
			a := b.(*arrayV)
			k := i()
			if k < 0 || k >= int64(len(a.e)) {
				rtPanic("index out of range [%d] with length %d", k, len(a.e))
			}
			return refTo(a, int(k), a.e[k], fr.typeOf(x))
		}
	}
	v := fr.expr(e)
	return refTo(&cell{v}, 0, v, fr.typeOf(e))
}

// base — объект структуры или массива (сам или через указатель) без копирования.
func (fr *frame) base(e ast.Expr) any {
	if _, ok := fr.typeOf(e).Underlying().(*types.Pointer); ok {
		return fr.expr(e)
	}
	if tv := fr.info().Types[e]; tv.Addressable() {
		return fr.addr(e)
	}
	if id, ok := ast.Unparen(e).(*ast.Ident); ok {
		if _, isVar := fr.info().ObjectOf(id).(*types.Var); isVar {
			return fr.addr(e)
		}
	}
	return fr.expr(e)
}

func derefT(t types.Type) types.Type {
	if p, ok := t.Underlying().(*types.Pointer); ok {
		return p.Elem()
	}
	return t
}

func (fr *frame) fieldAddr(obj any, t types.Type, path []int) any {
	for n, i := range path {
		s, ok := obj.(*structV)
		if !ok {
			rtPanic(nilDeref)
		}
		ft := derefT(t).Underlying().(*types.Struct).Field(i).Type()
		if n == len(path)-1 {
			return refTo(s, i, s.f[i], ft)
		}
		obj, t = s.f[i], ft
	}
	return obj
}

// bindMethod находит метод у значения v типа t (или у указателя на него) и связывает получателя.
func (g *gor) bindMethod(v any, t types.Type, name string) *funcV {
	if i, ok := v.(ifaceV); ok && types.IsInterface(t) {
		return g.bindMethod(i.v, i.t, name)
	}
	if types.IsInterface(t) {
		rtPanic(nilDeref)
	}
	o, path, _ := types.LookupFieldOrMethod(t, true, g.m.p.pkg, name)
	fn, ok := o.(*types.Func)
	if !ok { // неэкспортируемые методы заглушек
		if n, isN := derefT(t).(*types.Named); isN {
			for i := 0; i < n.NumMethods(); i++ {
				if n.Method(i).Name() == name {
					fn, path = n.Method(i), []int{i}
				}
			}
		}
	}
	if fn == nil {
		panic(goFatal("тренажёр не нашёл метод " + name))
	}
	for _, i := range path[:len(path)-1] {
		s, ok := v.(*structV)
		if !ok {
			rtPanic(nilDeref)
		}
		ft := derefT(t).Underlying().(*types.Struct).Field(i).Type()
		v, t = s.f[i], ft
		if _, isPtr := ft.Underlying().(*types.Pointer); !isPtr && !types.IsInterface(ft) {
			v, t = refTo(s, i, v, ft), types.NewPointer(ft)
		}
	}
	if types.IsInterface(t) {
		return g.bindMethod(v, t, name)
	}
	sig := fn.Type().(*types.Signature)
	rt := sig.Recv().Type()
	_, wantPtr := rt.Underlying().(*types.Pointer)
	_, havePtr := t.Underlying().(*types.Pointer)
	if wantPtr && !havePtr {
		v = refTo(&cell{v}, 0, v, t)
	} else if !wantPtr {
		if havePtr {
			if v == nil {
				rtPanic(nilDeref)
			}
			v = loadPtr(v)
		}
		v = copyV(v, rt)
	}
	if fd := g.m.p.funcs[fn]; fd != nil {
		f := g.m.declFunc(fd)
		f.bound = []any{v}
		return f
	}
	nat := goNatives[fn.FullName()]
	if nat == nil {
		panic(goFatal("метода " + fn.FullName() + " в тренажёре нет"))
	}
	return &funcV{sig: sig, bound: []any{v}, native: nat}
}

func matches(i ifaceV, t types.Type) bool {
	if it, ok := t.Underlying().(*types.Interface); ok {
		return types.Implements(i.t, it)
	}
	return types.Identical(i.t, t)
}

// multi вычисляет выражение; n == 2 просит форму «значение, ok».
func (fr *frame) multi(e ast.Expr, n int) []any {
	tv := fr.info().Types[e]
	if tv.Value != nil {
		return one(constValue(tv.Value, tv.Type))
	}
	fr.g.m.tick()
	switch x := e.(type) {
	case *ast.ParenExpr:
		return fr.multi(x.X, n)
	case *ast.Ident:
		switch o := fr.info().ObjectOf(x).(type) {
		case *types.Nil:
			if b, ok := tv.Type.(*types.Basic); ok && b.Kind() == types.UntypedNil {
				return one(nil)
			}
			return one(zero(tv.Type))
		case *types.Func:
			return one(fr.g.m.declFunc(fr.g.m.p.funcs[o]))
		case *types.Var:
			return one(fr.lookup(o).v)
		}
	case *ast.FuncLit:
		return one(&funcV{sig: tv.Type.(*types.Signature), body: x.Body, typ: x.Type, env: fr.env})
	case *ast.CompositeLit:
		return one(fr.composite(x, tv.Type))
	case *ast.SelectorExpr:
		return one(fr.selector(x))
	case *ast.StarExpr:
		return one(loadPtr(fr.expr(x.X)))
	case *ast.UnaryExpr:
		return fr.unary(x, n)
	case *ast.BinaryExpr:
		return one(fr.binaryExpr(x, tv.Type))
	case *ast.IndexExpr:
		return fr.index(x, n)
	case *ast.SliceExpr:
		return one(fr.slice(x))
	case *ast.TypeAssertExpr:
		v := fr.expr(x.X)
		i, ok := v.(ifaceV)
		t := fr.typeOf(x.Type)
		if ok && matches(i, t) {
			if types.IsInterface(t) {
				return []any{i, true}
			}
			return []any{copyV(i.v, t), true}
		}
		if n == 2 {
			return []any{zero(t), false}
		}
		st := typeName(fr.typeOf(x.X))
		if st == "any" {
			st = "interface {}"
		}
		if !ok {
			panic(&goPanic{v: fr.g.m.rtErr("interface conversion: %s is nil, not %s", st, typeName(t))})
		}
		if types.IsInterface(t) {
			m, _ := types.MissingMethod(i.t, t.Underlying().(*types.Interface), true)
			panic(&goPanic{v: fr.g.m.rtErr("interface conversion: %s is not %s: missing method %s", typeName(i.t), typeName(t), m.Name())})
		}
		panic(&goPanic{v: fr.g.m.rtErr("interface conversion: %s is %s, not %s", st, typeName(i.t), typeName(t))})
	case *ast.CallExpr:
		return fr.prepare(x)(fr.g, fr)
	}
	panic(goFatal("такое выражение в тренажёре не поддерживается"))
}

func (fr *frame) composite(x *ast.CompositeLit, t types.Type) any {
	ptr := false
	if p, ok := t.Underlying().(*types.Pointer); ok { // []*T{{...}}
		t, ptr = p.Elem(), true
	}
	_ = ptr // структура и указатель на неё — один объект
	val := func(e ast.Expr, want types.Type) any {
		return copyV(fr.conv(fr.expr(e), fr.typeOf(e), want), want)
	}
	switch u := t.Underlying().(type) {
	case *types.Struct:
		fr.g.m.alloc(u.NumFields() + 1)
		s := zero(t).(*structV)
		for i, el := range x.Elts {
			if kv, ok := el.(*ast.KeyValueExpr); ok {
				for k := 0; k < u.NumFields(); k++ {
					if u.Field(k).Name() == kv.Key.(*ast.Ident).Name {
						s.f[k] = val(kv.Value, u.Field(k).Type())
					}
				}
				continue
			}
			s.f[i] = val(el, u.Field(i).Type())
		}
		return s
	case *types.Map:
		m := newMap()
		for _, el := range x.Elts {
			kv := el.(*ast.KeyValueExpr)
			k := val(kv.Key, u.Key())
			fr.g.m.alloc(2)
			m.set(key(k, u.Key()), k, val(kv.Value, u.Elem()))
		}
		return m
	}
	var et types.Type
	size := 0
	if a, ok := t.Underlying().(*types.Array); ok {
		et, size = a.Elem(), int(a.Len())
	} else {
		et = t.Underlying().(*types.Slice).Elem()
	}
	at := func(e ast.Expr) int { return int(constValue(fr.info().Types[e].Value, types.Typ[types.Int]).(int64)) }
	if _, ok := t.Underlying().(*types.Slice); ok {
		i := 0
		for _, el := range x.Elts {
			if kv, ok := el.(*ast.KeyValueExpr); ok {
				i = at(kv.Key)
			}
			i++
			size = max(size, i)
		}
	}
	fr.g.m.alloc(size + 1)
	a := &arrayV{make([]any, size)}
	i := 0
	for _, el := range x.Elts {
		if kv, ok := el.(*ast.KeyValueExpr); ok {
			i, el = at(kv.Key), kv.Value
		}
		a.e[i] = val(el, et)
		i++
	}
	for k := range a.e {
		if a.e[k] == nil {
			a.e[k] = zero(et)
		}
	}
	if _, ok := t.Underlying().(*types.Array); ok {
		return a
	}
	return sliceV{a, 0, size, size}
}

func (m *vm) pkgVar(o types.Object) *cell {
	if c := m.globals[o]; c != nil {
		return c
	}
	c := &cell{zero(o.Type())}
	if s, ok := goErrVars[o.Pkg().Path()+"."+o.Name()]; ok {
		c.v = m.newError(s)
	}
	m.globals[o] = c
	return c
}

func (fr *frame) selector(x *ast.SelectorExpr) any {
	sel := fr.info().Selections[x]
	if sel == nil {
		switch o := fr.info().Uses[x.Sel].(type) {
		case *types.Func:
			return &funcV{sig: o.Type().(*types.Signature), native: native(o)}
		case *types.Var:
			return fr.g.m.pkgVar(o).v
		}
		panic(goFatal("в тренажёре нет " + x.Sel.Name))
	}
	switch sel.Kind() {
	case types.FieldVal:
		return loadPtr(fr.fieldAddr(fr.base(x.X), fr.typeOf(x.X), sel.Index()))
	case types.MethodVal:
		return fr.method(x)
	}
	t := sel.Recv() // T.Method — первый аргумент становится получателем
	name := x.Sel.Name
	return &funcV{sig: sel.Type().(*types.Signature), native: func(g *gor, a []any) []any {
		return g.call(g.bindMethod(a[0], t, name), a[1:])
	}}
}

func (fr *frame) method(x *ast.SelectorExpr) *funcV {
	t := fr.typeOf(x.X)
	if _, isPtr := t.Underlying().(*types.Pointer); !isPtr && !types.IsInterface(t) {
		if tv := fr.info().Types[x.X]; tv.Addressable() {
			return fr.g.bindMethod(fr.addr(x.X), types.NewPointer(t), x.Sel.Name)
		}
	}
	return fr.g.bindMethod(fr.expr(x.X), t, x.Sel.Name)
}

func native(o *types.Func) func(*gor, []any) []any {
	if f := goNatives[o.FullName()]; f != nil {
		return f
	}
	panic(goFatal("функции " + o.FullName() + " в тренажёре нет"))
}

func (fr *frame) unary(x *ast.UnaryExpr, n int) []any {
	switch x.Op {
	case token.AND:
		if c, ok := ast.Unparen(x.X).(*ast.CompositeLit); ok {
			v := fr.expr(c)
			return one(refTo(&cell{v}, 0, v, fr.typeOf(c)))
		}
		return one(fr.addr(x.X))
	case token.ARROW:
		v, ok := fr.g.recvFrom(fr.expr(x.X).(*chanV))
		return []any{v, ok}
	}
	v, t := fr.expr(x.X), fr.typeOf(x)
	switch x.Op {
	case token.NOT:
		return one(!v.(bool))
	case token.SUB:
		if f, ok := v.(float64); ok {
			return one(-f)
		}
		return one(wrapInt(-v.(int64), t))
	case token.XOR:
		return one(wrapInt(^v.(int64), t))
	}
	return one(v)
}

func (fr *frame) binaryExpr(x *ast.BinaryExpr, t types.Type) any {
	switch x.Op {
	case token.LAND:
		return fr.expr(x.X).(bool) && fr.expr(x.Y).(bool)
	case token.LOR:
		return fr.expr(x.X).(bool) || fr.expr(x.Y).(bool)
	}
	a, b := fr.expr(x.X), fr.expr(x.Y)
	ta, tb := fr.typeOf(x.X), fr.typeOf(x.Y)
	switch x.Op {
	case token.EQL:
		return fr.compare(a, b, ta, tb)
	case token.NEQ:
		return !fr.compare(a, b, ta, tb)
	case token.LSS, token.LEQ, token.GTR, token.GEQ:
		return order(x.Op, a, b, ta)
	}
	return fr.binary(x.Op, a, b, t, tb)
}

func untypedNil(t types.Type) bool {
	b, ok := t.(*types.Basic)
	return ok && b.Kind() == types.UntypedNil
}

func (fr *frame) compare(a, b any, ta, tb types.Type) bool {
	switch ta.Underlying().(type) {
	case *types.Slice, *types.Map, *types.Signature:
		return isNil(a) && isNil(b)
	}
	if untypedNil(ta) || untypedNil(tb) {
		return isNil(a) && isNil(b)
	}
	ia, ib := types.IsInterface(ta), types.IsInterface(tb)
	if ia != ib {
		if ia {
			b = fr.conv(b, tb, ta)
		} else {
			a, ta = fr.conv(a, ta, tb), tb
		}
	}
	return equalV(a, b, ta)
}

func order(op token.Token, a, b any, t types.Type) bool {
	c := 0
	switch x := a.(type) {
	case int64:
		y := b.(int64)
		if unsigned(t) {
			c = sign(uint64(x) < uint64(y), uint64(x) > uint64(y))
		} else {
			c = sign(x < y, x > y)
		}
	case float64:
		y := b.(float64)
		if math.IsNaN(x) || math.IsNaN(y) {
			return false
		}
		c = sign(x < y, x > y)
	case string:
		c = strings.Compare(x, b.(string))
	}
	switch op {
	case token.LSS:
		return c < 0
	case token.LEQ:
		return c <= 0
	case token.GTR:
		return c > 0
	}
	return c >= 0
}

func (fr *frame) binary(op token.Token, a, b any, t, tb types.Type) any {
	switch x := a.(type) {
	case string:
		y := b.(string)
		fr.g.m.alloc((len(x) + len(y)) / 8)
		if len(x)+len(y) > goMem {
			panic(goFatal("программа заняла слишком много памяти"))
		}
		return x + y
	case float64:
		y := b.(float64)
		var r float64
		switch op {
		case token.ADD:
			r = x + y
		case token.SUB:
			r = x - y
		case token.MUL:
			r = x * y
		case token.QUO:
			r = x / y
		}
		if bt, ok := t.Underlying().(*types.Basic); ok && bt.Kind() == types.Float32 {
			r = float64(float32(r))
		}
		return r
	}
	x, y := a.(int64), b.(int64)
	u := unsigned(t)
	var r int64
	switch op {
	case token.ADD:
		r = x + y
	case token.SUB:
		r = x - y
	case token.MUL:
		r = x * y
	case token.QUO, token.REM:
		if y == 0 {
			rtPanic("integer divide by zero")
		}
		switch {
		case u && op == token.QUO:
			r = int64(uint64(x) / uint64(y))
		case u:
			r = int64(uint64(x) % uint64(y))
		case y == -1:
			if op == token.QUO {
				r = -x
			}
		case op == token.QUO:
			r = x / y
		default:
			r = x % y
		}
	case token.AND:
		r = x & y
	case token.OR:
		r = x | y
	case token.XOR:
		r = x ^ y
	case token.AND_NOT:
		r = x &^ y
	case token.SHL, token.SHR:
		if y < 0 && !unsigned(tb) {
			rtPanic("negative shift amount")
		}
		n := uint64(y)
		switch {
		case op == token.SHL:
			r = x << n
		case u:
			r = int64(uint64(x) >> n)
		default:
			r = x >> n
		}
	}
	return wrapInt(r, t)
}

func (fr *frame) index(x *ast.IndexExpr, n int) []any {
	t := fr.typeOf(x.X)
	switch u := t.Underlying().(type) {
	case *types.Map:
		m := fr.expr(x.X).(*mapV)
		k := fr.conv(fr.expr(x.Index), fr.typeOf(x.Index), u.Key())
		v, ok := m.get(key(k, u.Key()))
		if !ok {
			v = zero(u.Elem())
		}
		return []any{v, ok}
	case *types.Basic:
		s, i := fr.expr(x.X).(string), fr.expr(x.Index).(int64)
		if i < 0 || i >= int64(len(s)) {
			rtPanic("index out of range [%d] with length %d", i, len(s))
		}
		return one(int64(s[i]))
	case *types.Slice:
		s := fr.expr(x.X).(sliceV)
		a, k := fr.sliceAt(s, fr.expr(x.Index).(int64))
		return one(a.e[k])
	}
	return one(loadPtr(fr.addr(x)))
}

func (fr *frame) slice(x *ast.SliceExpr) any {
	t := fr.typeOf(x.X)
	get := func(e ast.Expr, def int) int {
		if e == nil {
			return def
		}
		v := fr.expr(e).(int64)
		if v > math.MaxInt32 || v < 0 {
			rtPanic("slice bounds out of range [%d]", v)
		}
		return int(v)
	}
	if binfo(t)&types.IsString != 0 {
		s := fr.expr(x.X).(string)
		lo, hi := get(x.Low, 0), get(x.High, len(s))
		if hi > len(s) {
			rtPanic("slice bounds out of range [:%d] with length %d", hi, len(s))
		}
		if lo > hi {
			rtPanic("slice bounds out of range [%d:%d]", lo, hi)
		}
		return s[lo:hi]
	}
	var s sliceV
	if _, ok := t.Underlying().(*types.Slice); ok {
		s = fr.expr(x.X).(sliceV)
	} else {
		a, ok := fr.base(x.X).(*arrayV)
		if !ok {
			rtPanic(nilDeref)
		}
		s = sliceV{a, 0, len(a.e), len(a.e)}
	}
	lo, hi := get(x.Low, 0), get(x.High, s.n)
	top := get(x.Max, s.c)
	if top > s.c {
		rtPanic("slice bounds out of range [::%d] with capacity %d", top, s.c)
	}
	if hi > top {
		rtPanic("slice bounds out of range [:%d] with capacity %d", hi, s.c)
	}
	if lo > hi {
		rtPanic("slice bounds out of range [%d:%d]", lo, hi)
	}
	return sliceV{s.a, s.off + lo, hi - lo, top - lo}
}

// ─── вызовы и встроенные функции ───

// prepare вычисляет функцию и аргументы сейчас, а сам вызов откладывает: так работают go и defer.
func (fr *frame) prepare(x *ast.CallExpr) func(g *gor, at *frame) []any {
	fun := ast.Unparen(x.Fun)
	tv := fr.info().Types[fun]
	if tv.IsType() {
		v := fr.convert(fr.expr(x.Args[0]), fr.typeOf(x.Args[0]), tv.Type)
		return func(*gor, *frame) []any { return one(v) }
	}
	if tv.IsBuiltin() {
		return fr.builtin(fun, x)
	}
	var fn *funcV
	if s, ok := fun.(*ast.SelectorExpr); ok && fr.info().Selections[s] != nil && fr.info().Selections[s].Kind() == types.MethodVal {
		fn = fr.method(s)
	} else {
		fn = fr.expr(fun).(*funcV)
	}
	sig := fr.typeOf(fun).Underlying().(*types.Signature)
	ps := sig.Params()
	n := ps.Len()
	want := 1
	if len(x.Args) == 1 {
		if tup, ok := fr.typeOf(x.Args[0]).(*types.Tuple); ok {
			want = tup.Len()
		}
	}
	vals, ts := fr.exprs(x.Args, max(want, 1))
	if len(x.Args) == 0 {
		vals, ts = nil, nil
	}
	args := make([]any, 0, n)
	fixed := n
	if sig.Variadic() && x.Ellipsis == token.NoPos {
		fixed = n - 1
	}
	for i := 0; i < fixed; i++ {
		t := ps.At(i).Type()
		args = append(args, copyV(fr.conv(vals[i], ts[i], t), t))
	}
	if fixed < n {
		st := ps.At(n - 1).Type()
		et := st.Underlying().(*types.Slice).Elem()
		if rest := len(vals) - fixed; rest > 0 {
			fr.g.m.alloc(rest)
			a := &arrayV{make([]any, rest)}
			for i := range a.e {
				a.e[i] = copyV(fr.conv(vals[fixed+i], ts[fixed+i], et), et)
			}
			args = append(args, sliceV{a, 0, rest, rest})
		} else {
			args = append(args, sliceV{})
		}
	}
	return func(g *gor, _ *frame) []any { return g.call(fn, args) }
}

func (fr *frame) builtin(fun ast.Expr, x *ast.CallExpr) func(*gor, *frame) []any {
	name := ""
	switch f := fun.(type) {
	case *ast.Ident:
		name = f.Name
	case *ast.SelectorExpr:
		name = f.Sel.Name
	}
	val := func(v any) func(*gor, *frame) []any { return func(*gor, *frame) []any { return one(v) } }
	m := fr.g.m
	arg := func(i int) any { return fr.expr(x.Args[i]) }
	switch name {
	case "recover":
		return func(_ *gor, at *frame) []any {
			if at == nil || at.owner == nil || at.owner.panic == nil {
				return one(nil)
			}
			p := at.owner.panic
			at.owner.panic = nil
			if p.runtime != "" {
				return one(m.rtErr("runtime error: %s", p.runtime))
			}
			return one(p.v)
		}
	case "panic":
		any_ := types.Universe.Lookup("any").Type()
		v := fr.conv(arg(0), fr.typeOf(x.Args[0]), any_)
		return func(*gor, *frame) []any { panic(&goPanic{v: v}) }
	case "print", "println":
		vals, ts := fr.exprs(x.Args, 1)
		return func(g *gor, _ *frame) []any {
			parts := make([]string, len(vals))
			for i := range vals {
				parts[i] = (&printer{g: g}).format(vals[i], types.Default(ts[i]), "", 'v', false)
			}
			if name == "print" {
				m.write(strings.Join(parts, ""))
			} else {
				m.write(strings.Join(parts, " ") + "\n")
			}
			return one(nil)
		}
	case "close":
		c := arg(0).(*chanV)
		return func(*gor, *frame) []any { m.closeCh(c); return one(nil) }
	case "len", "cap":
		v := arg(0)
		n := 0
		switch s := v.(type) {
		case string:
			n = len(s)
		case sliceV:
			if n = s.n; name == "cap" {
				n = s.c
			}
		case *arrayV:
			n = len(s.e)
		case *mapV:
			if s != nil {
				n = s.live
			}
		case *chanV:
			if s != nil {
				if n = len(s.buf); name == "cap" {
					n = s.cap
				}
			}
		}
		return val(int64(n))
	case "new":
		nt := fr.typeOf(x.Args[0])
		v := zero(types.Default(nt))
		if tv := fr.info().Types[x.Args[0]]; !tv.IsType() {
			t := types.Default(tv.Type)
			v = copyV(arg(0), t)
		}
		m.alloc(2)
		return val(refTo(&cell{v}, 0, v, nt))
	case "make":
		t := fr.typeOf(x.Args[0])
		size := make([]int, 2)
		for i := 1; i < len(x.Args); i++ {
			n, ok := arg(i).(int64)
			if !ok {
				n = int64(arg(i).(float64))
			}
			if n < 0 {
				rtPanic("makeslice: len out of range")
			}
			if n > goMem {
				panic(goFatal("программа заняла слишком много памяти"))
			}
			size[i-1] = int(n)
		}
		switch u := t.Underlying().(type) {
		case *types.Slice:
			if len(x.Args) < 3 {
				size[1] = size[0]
			}
			if size[1] < size[0] {
				rtPanic("makeslice: cap out of range")
			}
			return val(m.newSlice(u.Elem(), size[0], size[1]))
		case *types.Map:
			m.alloc(1)
			return val(newMap())
		case *types.Chan:
			m.alloc(1)
			return val(&chanV{cap: size[0], zero: zero(u.Elem())})
		}
	case "append":
		s := arg(0).(sliceV)
		et := fr.typeOf(x).Underlying().(*types.Slice).Elem()
		var add []any
		if x.Ellipsis != token.NoPos {
			switch y := arg(1).(type) {
			case string:
				for i := 0; i < len(y); i++ {
					add = append(add, int64(y[i]))
				}
			case sliceV:
				add = append(add, y.items()...)
			}
		} else if len(x.Args) > 1 {
			vals, ts := fr.exprs(x.Args[1:], 1)
			for i, v := range vals {
				add = append(add, fr.conv(v, ts[i], et))
			}
		}
		if len(add) == 0 {
			return val(s)
		}
		if s.n+len(add) > s.c {
			c := max(s.n+len(add), 2*s.c)
			if s.c >= 256 {
				c = max(s.n+len(add), s.c+s.c/4+192)
			}
			ns := m.newSlice(et, s.n, c)
			copy(ns.a.e, s.items())
			s = ns
		}
		for i, v := range add {
			s.a.e[s.off+s.n+i] = copyV(v, et)
		}
		s.n += len(add)
		return val(s)
	case "copy":
		d := arg(0).(sliceV)
		var src []any
		et := fr.typeOf(x.Args[0]).Underlying().(*types.Slice).Elem()
		switch y := arg(1).(type) {
		case string:
			for i := 0; i < len(y); i++ {
				src = append(src, int64(y[i]))
			}
		case sliceV:
			src = append(src, y.items()...)
		}
		n := min(d.n, len(src))
		for i := 0; i < n; i++ {
			d.a.e[d.off+i] = copyV(src[i], et)
		}
		return val(int64(n))
	case "delete":
		mv := arg(0).(*mapV)
		kt := fr.typeOf(x.Args[0]).Underlying().(*types.Map).Key()
		k := key(fr.conv(arg(1), fr.typeOf(x.Args[1]), kt), kt)
		return func(*gor, *frame) []any { mv.del(k); return one(nil) }
	case "clear":
		switch v := arg(0).(type) {
		case *mapV:
			if v != nil {
				*v = *newMap()
			}
		case sliceV:
			et := fr.typeOf(x.Args[0]).Underlying().(*types.Slice).Elem()
			for i := 0; i < v.n; i++ {
				v.a.e[v.off+i] = zero(et)
			}
		}
		return val(nil)
	case "min", "max":
		t := fr.typeOf(x)
		best := fr.num(arg(0), t)
		for i := 1; i < len(x.Args); i++ {
			v := fr.num(arg(i), t)
			if name == "min" && order(token.LSS, v, best, t) || name == "max" && order(token.GTR, v, best, t) {
				best = v
			}
		}
		return val(best)
	}
	panic(goFatal("встроенной функции " + name + " в тренажёре нет"))
}

func (fr *frame) num(v any, t types.Type) any {
	if n, ok := v.(int64); ok && binfo(t)&types.IsFloat != 0 {
		return float64(n)
	}
	return v
}

func (m *vm) newSlice(et types.Type, n, c int) sliceV {
	m.alloc(c + 1)
	a := &arrayV{make([]any, c)}
	for i := range a.e {
		a.e[i] = zero(et)
	}
	return sliceV{a, 0, n, c}
}

func (s sliceV) items() []any {
	if s.a == nil {
		return nil
	}
	return s.a.e[s.off : s.off+s.n]
}

// convert — явное преобразование T(x).
func (fr *frame) convert(v any, from, to types.Type) any {
	if types.IsInterface(to) || untypedNil(from) {
		return fr.conv(v, from, to)
	}
	m := fr.g.m
	fi, ti := binfo(from), binfo(to)
	switch {
	case ti&types.IsInteger != 0:
		if f, ok := v.(float64); ok {
			return wrapInt(toFloatInt(f), to)
		}
		return wrapInt(v.(int64), to)
	case ti&types.IsFloat != 0:
		f, ok := v.(float64)
		if !ok {
			if n := v.(int64); unsigned(from) {
				f = float64(uint64(n))
			} else {
				f = float64(n)
			}
		}
		if to.Underlying().(*types.Basic).Kind() == types.Float32 {
			f = float64(float32(f))
		}
		return f
	case ti&types.IsString != 0:
		switch s := v.(type) {
		case int64:
			if s < 0 || s > utf8.MaxRune {
				return "\uFFFD"
			}
			return string(rune(s))
		case sliceV:
			m.alloc(s.n)
			et := from.Underlying().(*types.Slice).Elem()
			var b strings.Builder
			for _, x := range s.items() {
				if et.Underlying().(*types.Basic).Kind() == types.Byte {
					b.WriteByte(byte(x.(int64)))
				} else {
					b.WriteRune(rune(x.(int64)))
				}
			}
			return b.String()
		}
	case fi&types.IsString != 0:
		s := v.(string)
		m.alloc(len(s))
		a := &arrayV{}
		if to.Underlying().(*types.Slice).Elem().Underlying().(*types.Basic).Kind() == types.Byte {
			for i := 0; i < len(s); i++ {
				a.e = append(a.e, int64(s[i]))
			}
		} else {
			for _, r := range s {
				a.e = append(a.e, int64(r))
			}
		}
		return sliceV{a, 0, len(a.e), len(a.e)}
	}
	return v
}
