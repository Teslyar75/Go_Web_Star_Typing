package courses

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"math"
	"strings"
	"time"
)

const (
	goSteps      = 6_000_000
	goTime       = 6 * time.Second
	goRoutines   = 200
	goOut        = 20000
	goMem        = 8_000_000
	goDepth      = 4000
	goDeadlocked = "fatal error: all goroutines are asleep - deadlock!"
)

// Значения: bool, string, int64 (все целые), float64, *structV, *arrayV, sliceV, *mapV,
// ptrV, *funcV, *chanV, ifaceV. Указатель на структуру или массив — сам *structV / *arrayV.
type (
	cell    struct{ v any }
	structV struct{ f []any }
	arrayV  struct{ e []any }
	sliceV  struct {
		a      *arrayV
		off, n int
		c      int
	}
	mapV struct {
		idx  map[any]int
		keys []any
		vals []any
		live int
		dead []bool
	}
	ptrV struct {
		obj any // *cell, *structV или *arrayV
		i   int
	}
	ifaceV struct {
		t types.Type
		v any
	}
	funcV struct {
		sig    *types.Signature
		body   *ast.BlockStmt
		typ    *ast.FuncType
		recv   *ast.FieldList
		env    *env
		bound  []any
		native func(g *gor, args []any) []any
	}
	env struct {
		obj  types.Object
		c    *cell
		next *env
	}
)

type goPanic struct {
	v       any // ifaceV или nil
	runtime string
}
type goFatal string
type goExit int
type goKill struct{}

type vm struct {
	p       *goProgram
	globals map[types.Object]*cell
	out     strings.Builder
	outN    int
	steps   int
	mem     int
	start   time.Time
	now     int64
	ready   []*gor
	timers  []*timer
	seq     int
	count   int
	done    chan struct{}
	result  chan string
	ended   bool
}

type timer struct {
	at   int64
	seq  int
	fire func()
}

type gor struct {
	m     *vm
	wake  chan struct{}
	depth int
	main  bool
	owner *frame
}

type frame struct {
	g      *gor
	env    *env
	res    []*cell
	resSig *types.Tuple
	ret    []any
	defers []func()
	panic  *goPanic
	owner  *frame // чья отложенная функция: нужен recover
}

func newVM(p *goProgram) *vm {
	return &vm{p: p, globals: map[types.Object]*cell{}, done: make(chan struct{}), result: make(chan string, 1), start: time.Now()}
}

func (m *vm) write(s string) {
	if m.outN += len(s); m.outN > goOut {
		m.out.WriteString(cutRunes(s, 1000))
		panic(goFatal("вывод длиннее 20 000 символов — остановлено (бесконечный цикл?)"))
	}
	m.out.WriteString(s)
}

func (m *vm) alloc(n int) {
	if n < 0 || n > goMem {
		panic(goFatal("программа заняла слишком много памяти"))
	}
	if m.mem += n; m.mem > goMem {
		panic(goFatal("программа заняла слишком много памяти"))
	}
}

func (m *vm) tick() {
	if m.steps++; m.steps > goSteps || m.steps&8191 == 0 && time.Since(m.start) > goTime {
		panic(goFatal("программа выполняется слишком долго — остановлено (бесконечный цикл?)"))
	}
}

// ─── планировщик: в каждый момент работает одна горутина ───

func (m *vm) finish(msg string) {
	if !m.ended {
		m.ended = true
		m.result <- msg
		close(m.done)
	}
}

func (m *vm) spawn(f func(g *gor), main bool) {
	if m.count++; m.count > goRoutines {
		panic(goFatal("слишком много горутин (до 200)"))
	}
	g := &gor{m: m, wake: make(chan struct{}, 1), main: main}
	m.ready = append(m.ready, g)
	go func() {
		defer func() {
			r := recover()
			if _, killed := r.(goKill); killed || m.ended {
				return
			}
			switch x := r.(type) {
			case nil:
				if main {
					m.finish("")
					return
				}
				m.count--
				m.next()
			case goFatal:
				m.finish(string(x))
			case goExit:
				if x == 0 {
					m.finish("")
				} else {
					m.finish(fmt.Sprintf("exit status %d", int(x)))
				}
			case *goPanic:
				m.finish(m.panicText(x))
			default:
				m.finish(fmt.Sprintf("внутренняя ошибка тренажёра: %v", x))
			}
		}()
		g.wait()
		f(g)
	}()
}

func (g *gor) wait() {
	select {
	case <-g.wake:
	case <-g.m.done:
		panic(goKill{})
	}
}

// next передаёт ход следующей готовой горутине.
func (m *vm) next() {
	for len(m.ready) == 0 {
		if len(m.timers) == 0 {
			m.finish(goDeadlocked)
			return
		}
		k := 0
		for i, t := range m.timers {
			if t.at < m.timers[k].at || t.at == m.timers[k].at && t.seq < m.timers[k].seq {
				k = i
			}
		}
		t := m.timers[k]
		m.timers = append(m.timers[:k], m.timers[k+1:]...)
		m.now = max(m.now, t.at)
		t.fire()
	}
	g := m.ready[0]
	m.ready = m.ready[1:]
	g.wake <- struct{}{}
}

// park останавливает горутину, пока её не вернут в ready.
func (g *gor) park() {
	g.m.next()
	g.wait()
}

func (g *gor) yield() {
	g.m.ready = append(g.m.ready, g)
	g.park()
}

func (m *vm) after(d int64, f func()) {
	m.seq++
	m.timers = append(m.timers, &timer{m.now + max(d, 0), m.seq, f})
}

func (g *gor) sleep(d int64) {
	g.m.after(d, func() { g.m.ready = append(g.m.ready, g) })
	g.park()
}

func (m *vm) run() (string, string) {
	m.spawn(func(g *gor) {
		fr := &frame{g: g}
		for _, d := range m.p.file.Decls {
			if gd, ok := d.(*ast.GenDecl); ok && gd.Tok == token.VAR {
				for _, s := range gd.Specs {
					for _, n := range s.(*ast.ValueSpec).Names {
						if o := m.p.info.Defs[n]; o != nil {
							m.globals[o] = &cell{zero(o.Type())}
						}
					}
				}
			}
		}
		for _, in := range m.p.info.InitOrder {
			vals := fr.multi(in.Rhs, len(in.Lhs))
			for i, v := range in.Lhs {
				if c := m.globals[v]; c != nil {
					c.v = fr.conv(vals[i], fr.rhsType(in.Rhs, i, len(in.Lhs)), v.Type())
				}
			}
		}
		for _, d := range m.p.file.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Recv == nil && fd.Name.Name == "init" {
				g.call(m.declFunc(fd), nil)
			}
		}
		g.call(m.declFunc(m.p.funcs[m.p.pkg.Scope().Lookup("main")]), nil)
	}, true)
	m.next()
	msg := <-m.result
	return cutRunes(m.out.String(), goOut), msg
}

func (m *vm) declFunc(fd *ast.FuncDecl) *funcV {
	return &funcV{sig: m.p.info.Defs[fd.Name].Type().(*types.Signature), body: fd.Body, typ: fd.Type, recv: fd.Recv}
}

func (m *vm) panicText(p *goPanic) (out string) {
	if p.runtime != "" {
		return "panic: runtime error: " + p.runtime
	}
	i, ok := p.v.(ifaceV)
	if !ok {
		return "panic: nil"
	}
	text := ""
	func() {
		defer func() {
			if recover() != nil {
				text = "?"
			}
		}()
		text = (&printer{g: &gor{m: m}}).value(i, 'v', "", true)
	}()
	if b, ok := i.t.(*types.Basic); ok {
		if b.Info()&types.IsString != 0 {
			return "panic: " + text
		}
		return fmt.Sprintf("panic: %s(%s)", b.Name(), text)
	}
	if n, ok := i.t.Underlying().(*types.Basic); ok && !hasMethod(i.t, "Error") {
		if n.Info()&types.IsString != 0 {
			text = fmt.Sprintf("%q", text)
		}
		return fmt.Sprintf("panic: %s(%s)", typeName(i.t), text)
	}
	return "panic: " + text
}

func rtPanic(format string, a ...any) { panic(&goPanic{runtime: fmt.Sprintf(format, a...)}) }

const nilDeref = "invalid memory address or nil pointer dereference"

// ─── вызовы ───

func (g *gor) call(fn *funcV, args []any) (out []any) {
	if fn == nil {
		rtPanic(nilDeref)
	}
	if len(fn.bound) > 0 {
		args = append(append([]any{}, fn.bound...), args...)
	}
	if fn.native != nil {
		g.owner = nil
		return fn.native(g, args)
	}
	g.m.tick()
	if g.depth++; g.depth > goDepth {
		panic(goFatal("stack overflow: слишком глубокая рекурсия"))
	}
	defer func() { g.depth-- }()
	fr := &frame{g: g, env: fn.env, resSig: fn.sig.Results(), owner: g.owner}
	g.owner = nil
	i := 0
	bind := func(fl *ast.FieldList) {
		if fl == nil {
			return
		}
		for _, f := range fl.List {
			for _, n := range f.Names {
				if o := g.m.p.info.Defs[n]; o != nil && n.Name != "_" {
					fr.declare(o, args[i])
				}
				i++
			}
			if len(f.Names) == 0 {
				i++
			}
		}
	}
	bind(fn.recv)
	bind(fn.typ.Params)
	if fn.typ.Results != nil {
		k := 0
		for _, f := range fn.typ.Results.List {
			for _, n := range f.Names {
				c := &cell{zero(fr.resSig.At(k).Type())}
				if o := g.m.p.info.Defs[n]; o != nil {
					fr.env = &env{o, c, fr.env}
				}
				fr.res = append(fr.res, c)
				k++
			}
		}
	}
	defer func() {
		if r := recover(); r != nil {
			p, ok := r.(*goPanic)
			if !ok {
				panic(r)
			}
			fr.panic = p
		}
		fr.runDefers()
		if fr.panic != nil {
			panic(fr.panic)
		}
		out = fr.results()
	}()
	fr.block(fn.body.List)
	return nil
}

func (fr *frame) results() []any {
	if fr.res != nil {
		out := make([]any, len(fr.res))
		for i, c := range fr.res {
			out[i] = c.v
		}
		return out
	}
	if fr.ret == nil && fr.resSig.Len() > 0 { // паника перехвачена: нулевые результаты
		out := make([]any, fr.resSig.Len())
		for i := range out {
			out[i] = zero(fr.resSig.At(i).Type())
		}
		return out
	}
	return fr.ret
}

func (fr *frame) runDefers() {
	for len(fr.defers) > 0 {
		d := fr.defers[len(fr.defers)-1]
		fr.defers = fr.defers[:len(fr.defers)-1]
		func() {
			defer func() {
				fr.g.owner = nil
				if r := recover(); r != nil {
					p, ok := r.(*goPanic)
					if !ok {
						panic(r)
					}
					fr.panic = p
				}
			}()
			fr.g.owner = fr
			d()
		}()
	}
}

func (fr *frame) declare(o types.Object, v any) {
	fr.env = &env{o, &cell{v}, fr.env}
}

func (fr *frame) lookup(o types.Object) *cell {
	for e := fr.env; e != nil; e = e.next {
		if e.obj == o {
			return e.c
		}
	}
	if c := fr.g.m.globals[o]; c != nil {
		return c
	}
	panic(goFatal("тренажёр не нашёл переменную " + o.Name()))
}

// ─── значения ───

func zero(t types.Type) any {
	switch u := t.Underlying().(type) {
	case *types.Basic:
		switch {
		case u.Info()&types.IsBoolean != 0:
			return false
		case u.Info()&types.IsString != 0:
			return ""
		case u.Info()&types.IsInteger != 0:
			return int64(0)
		case u.Info()&types.IsFloat != 0:
			return float64(0)
		}
	case *types.Struct:
		s := &structV{make([]any, u.NumFields())}
		for i := range s.f {
			s.f[i] = zero(u.Field(i).Type())
		}
		return s
	case *types.Array:
		if u.Len() > goMem {
			panic(goFatal("программа заняла слишком много памяти"))
		}
		a := &arrayV{make([]any, u.Len())}
		for i := range a.e {
			a.e[i] = zero(u.Elem())
		}
		return a
	case *types.Slice:
		return sliceV{}
	case *types.Map:
		return (*mapV)(nil)
	case *types.Signature:
		return (*funcV)(nil)
	case *types.Chan:
		return (*chanV)(nil)
	}
	return nil // указатели и интерфейсы
}

func isAgg(t types.Type) bool {
	switch t.Underlying().(type) {
	case *types.Struct, *types.Array:
		return true
	}
	return false
}

// copyV — копия значения при присваивании: структуры и массивы копируются целиком.
func copyV(v any, t types.Type) any {
	switch u := t.Underlying().(type) {
	case *types.Struct:
		s := v.(*structV)
		c := &structV{make([]any, len(s.f))}
		for i, x := range s.f {
			c.f[i] = copyV(x, u.Field(i).Type())
		}
		return c
	case *types.Array:
		s := v.(*arrayV)
		c := &arrayV{make([]any, len(s.e))}
		if !isAgg(u.Elem()) {
			copy(c.e, s.e)
			return c
		}
		for i, x := range s.e {
			c.e[i] = copyV(x, u.Elem())
		}
		return c
	}
	return v
}

func wrapInt(n int64, t types.Type) int64 {
	b, ok := t.Underlying().(*types.Basic)
	if !ok {
		return n
	}
	switch b.Kind() {
	case types.Int8:
		return int64(int8(n))
	case types.Int16:
		return int64(int16(n))
	case types.Int32:
		return int64(int32(n))
	case types.Uint8:
		return int64(uint8(n))
	case types.Uint16:
		return int64(uint16(n))
	case types.Uint32:
		return int64(uint32(n))
	}
	return n
}

func binfo(t types.Type) types.BasicInfo {
	if b, ok := t.Underlying().(*types.Basic); ok {
		return b.Info()
	}
	return 0
}

func unsigned(t types.Type) bool { return binfo(t)&types.IsUnsigned != 0 }

// key — ключ карты и основа сравнения; паникует на несравнимых значениях.
func key(v any, t types.Type) any {
	switch u := t.Underlying().(type) {
	case *types.Struct:
		var b strings.Builder
		for i, x := range v.(*structV).f {
			fmt.Fprintf(&b, "%#v;", keyPart(key(x, u.Field(i).Type())))
		}
		return "struct:" + b.String()
	case *types.Array:
		var b strings.Builder
		for _, x := range v.(*arrayV).e {
			fmt.Fprintf(&b, "%#v;", keyPart(key(x, u.Elem())))
		}
		return "array:" + b.String()
	case *types.Interface:
		i, ok := v.(ifaceV)
		if !ok {
			return nil
		}
		if !types.Comparable(i.t) {
			rtPanic("hash of unhashable type %s", typeName(i.t))
		}
		return [2]any{types.TypeString(i.t, nil), key(i.v, i.t)}
	}
	return v
}

func keyPart(k any) any {
	switch x := k.(type) {
	case string, int64, float64, bool, nil:
		return k
	case [2]any:
		return fmt.Sprintf("%v|%#v", x[0], keyPart(x[1]))
	case ptrV:
		return fmt.Sprintf("%p/%d", x.obj, x.i)
	}
	return fmt.Sprintf("%p", k)
}

func equalV(a, b any, t types.Type) bool {
	switch u := t.Underlying().(type) {
	case *types.Struct:
		x, y := a.(*structV), b.(*structV)
		for i := range x.f {
			if !equalV(x.f[i], y.f[i], u.Field(i).Type()) {
				return false
			}
		}
		return true
	case *types.Array:
		x, y := a.(*arrayV), b.(*arrayV)
		for i := range x.e {
			if !equalV(x.e[i], y.e[i], u.Elem()) {
				return false
			}
		}
		return true
	case *types.Interface:
		x, ok1 := a.(ifaceV)
		y, ok2 := b.(ifaceV)
		if !ok1 || !ok2 {
			return ok1 == ok2
		}
		if !types.Identical(x.t, y.t) {
			return false
		}
		if !types.Comparable(x.t) {
			rtPanic("comparing uncomparable type %s", typeName(x.t))
		}
		return equalV(x.v, y.v, x.t)
	}
	return a == b
}

func isNil(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case sliceV:
		return x.a == nil
	case *mapV:
		return x == nil
	case *funcV:
		return x == nil
	case *chanV:
		return x == nil
	}
	return false
}

func (m *mapV) get(k any) (any, bool) {
	if m == nil {
		return nil, false
	}
	i, ok := m.idx[k]
	if !ok {
		return nil, false
	}
	return m.vals[i], true
}

func (m *mapV) set(k, orig, v any) {
	if m == nil {
		panic(&goPanic{runtime: "", v: ifaceV{types.Typ[types.String], "assignment to entry in nil map"}})
	}
	if i, ok := m.idx[k]; ok {
		m.vals[i] = v
		return
	}
	m.idx[k] = len(m.keys)
	m.keys, m.vals, m.dead = append(m.keys, orig), append(m.vals, v), append(m.dead, false)
	m.live++
}

func (m *mapV) del(k any) {
	if m == nil {
		return
	}
	if i, ok := m.idx[k]; ok {
		delete(m.idx, k)
		m.dead[i], m.vals[i] = true, nil
		m.live--
	}
}

func newMap() *mapV { return &mapV{idx: map[any]int{}} }

// load и store работают через указатель любого вида.
func loadPtr(p any) any {
	switch x := p.(type) {
	case *structV, *arrayV:
		return x
	case ptrV:
		switch o := x.obj.(type) {
		case *cell:
			return o.v
		case *structV:
			return o.f[x.i]
		case *arrayV:
			return o.e[x.i]
		}
	}
	rtPanic(nilDeref)
	return nil
}

func storePtr(p, v any) {
	switch x := p.(type) {
	case *structV:
		copy(x.f, v.(*structV).f)
		return
	case *arrayV:
		copy(x.e, v.(*arrayV).e)
		return
	case ptrV:
		switch o := x.obj.(type) {
		case *cell:
			o.v = v
		case *structV:
			o.f[x.i] = v
		case *arrayV:
			o.e[x.i] = v
		}
		return
	}
	rtPanic(nilDeref)
}

// refTo — указатель на место хранения; у структур и массивов это сам объект.
func refTo(obj any, i int, cur any, t types.Type) any {
	if isAgg(t) {
		return cur
	}
	return ptrV{obj, i}
}

// ─── каналы ───

type waiter struct {
	g    *gor
	v    any
	ok   bool
	done *bool // общий на все ветки select
	pick *int
	i    int
}

type chanV struct {
	buf        []any
	cap        int
	closed     bool
	recv, send []*waiter
	zero       any
}

func popW(q *[]*waiter) *waiter {
	for len(*q) > 0 {
		w := (*q)[0]
		*q = (*q)[1:]
		if !*w.done {
			*w.done = true
			if w.pick != nil {
				*w.pick = w.i
			}
			return w
		}
	}
	return nil
}

func (m *vm) trySend(c *chanV, v any) bool {
	if c.closed {
		panic(&goPanic{v: ifaceV{types.Typ[types.String], "send on closed channel"}})
	}
	if w := popW(&c.recv); w != nil {
		w.v, w.ok = v, true
		m.ready = append(m.ready, w.g)
		return true
	}
	if len(c.buf) < c.cap {
		c.buf = append(c.buf, v)
		return true
	}
	return false
}

func (m *vm) tryRecv(c *chanV) (v any, ok, done bool) {
	if len(c.buf) > 0 {
		v = c.buf[0]
		c.buf = c.buf[1:]
		if w := popW(&c.send); w != nil {
			c.buf = append(c.buf, w.v)
			w.ok = true
			m.ready = append(m.ready, w.g)
		}
		return v, true, true
	}
	if w := popW(&c.send); w != nil {
		w.ok = true
		m.ready = append(m.ready, w.g)
		return w.v, true, true
	}
	if c.closed {
		return c.zero, false, true
	}
	return nil, false, false
}

func (g *gor) sendTo(c *chanV, v any) {
	g.m.tick()
	if c == nil {
		g.park()
	}
	if g.m.trySend(c, v) {
		return
	}
	w := &waiter{g: g, v: v, done: new(bool)}
	c.send = append(c.send, w)
	g.park()
	if !w.ok {
		panic(&goPanic{v: ifaceV{types.Typ[types.String], "send on closed channel"}})
	}
}

func (g *gor) recvFrom(c *chanV) (any, bool) {
	g.m.tick()
	if c == nil {
		g.park()
	}
	if v, ok, done := g.m.tryRecv(c); done {
		return v, ok
	}
	w := &waiter{g: g, done: new(bool)}
	c.recv = append(c.recv, w)
	g.park()
	return w.v, w.ok
}

func (m *vm) closeCh(c *chanV) {
	if c == nil {
		panic(&goPanic{v: ifaceV{types.Typ[types.String], "close of nil channel"}})
	}
	if c.closed {
		panic(&goPanic{v: ifaceV{types.Typ[types.String], "close of closed channel"}})
	}
	c.closed = true
	for w := popW(&c.recv); w != nil; w = popW(&c.recv) {
		w.v, w.ok = c.zero, false
		m.ready = append(m.ready, w.g)
	}
	for w := popW(&c.send); w != nil; w = popW(&c.send) {
		w.ok = false
		m.ready = append(m.ready, w.g)
	}
}

// ─── имена типов ───

func typeName(t types.Type) string {
	return types.TypeString(t, func(p *types.Package) string { return p.Name() })
}

func hasMethod(t types.Type, name string) bool {
	return types.NewMethodSet(t).Lookup(nil, name) != nil
}

func toFloatInt(f float64) int64 {
	if math.IsNaN(f) || f >= math.MaxInt64 || f <= math.MinInt64 {
		return math.MinInt64
	}
	return int64(f)
}
