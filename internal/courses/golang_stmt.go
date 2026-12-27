package courses

import (
	"go/ast"
	"go/token"
	"go/types"
	"unicode/utf8"
)

type ctl struct {
	kind  int // 0 — дальше
	label string
}

const (
	cBreak = iota + 1
	cContinue
	cReturn
	cFall
)

func (fr *frame) info() *types.Info { return fr.g.m.p.info }

func (fr *frame) block(list []ast.Stmt) ctl {
	saved := fr.env
	for _, s := range list {
		if c := fr.stmt(s, ""); c.kind != 0 {
			fr.env = saved
			return c
		}
	}
	fr.env = saved
	return ctl{}
}

// rhsType — тип i-го значения справа.
func (fr *frame) rhsType(e ast.Expr, i, n int) types.Type {
	t := fr.typeOf(e)
	if tup, ok := t.(*types.Tuple); ok {
		return tup.At(i).Type()
	}
	if n > 1 && i == 1 {
		return types.Typ[types.Bool]
	}
	return t
}

// exprs вычисляет правую часть: одно выражение может дать несколько значений.
func (fr *frame) exprs(list []ast.Expr, n int) (vals []any, ts []types.Type) {
	if len(list) == 1 && n > 1 {
		vals = fr.multi(list[0], n)
		for i := range vals {
			ts = append(ts, fr.rhsType(list[0], i, n))
		}
		return vals, ts
	}
	for _, e := range list {
		vals = append(vals, fr.expr(e))
		ts = append(ts, fr.typeOf(e))
	}
	return vals, ts
}

func (fr *frame) assignTo(e ast.Expr) func(v any, t types.Type) {
	e = ast.Unparen(e)
	if id, ok := e.(*ast.Ident); ok && id.Name == "_" {
		return func(any, types.Type) {}
	}
	want := fr.typeOf(e)
	if ix, ok := e.(*ast.IndexExpr); ok {
		if mt, ok := fr.typeOf(ix.X).Underlying().(*types.Map); ok {
			m := fr.expr(ix.X).(*mapV)
			k := fr.conv(fr.expr(ix.Index), fr.typeOf(ix.Index), mt.Key())
			return func(v any, t types.Type) {
				fr.g.m.alloc(2)
				m.set(key(k, mt.Key()), copyV(k, mt.Key()), copyV(fr.conv(v, t, want), want))
			}
		}
	}
	p := fr.addr(e)
	return func(v any, t types.Type) { storePtr(p, copyV(fr.conv(v, t, want), want)) }
}

func (fr *frame) decl(d *ast.GenDecl) {
	if d.Tok != token.VAR {
		return
	}
	for _, s := range d.Specs {
		vs := s.(*ast.ValueSpec)
		var vals []any
		var ts []types.Type
		if len(vs.Values) > 0 {
			vals, ts = fr.exprs(vs.Values, len(vs.Names))
		}
		for i, n := range vs.Names {
			o := fr.info().Defs[n]
			if o == nil || n.Name == "_" {
				continue
			}
			if vals == nil {
				fr.g.m.alloc(1)
				fr.declare(o, zero(o.Type()))
			} else {
				fr.declare(o, copyV(fr.conv(vals[i], ts[i], o.Type()), o.Type()))
			}
		}
	}
}

var opAssign = map[token.Token]token.Token{
	token.ADD_ASSIGN: token.ADD, token.SUB_ASSIGN: token.SUB, token.MUL_ASSIGN: token.MUL, token.QUO_ASSIGN: token.QUO,
	token.REM_ASSIGN: token.REM, token.AND_ASSIGN: token.AND, token.OR_ASSIGN: token.OR, token.XOR_ASSIGN: token.XOR,
	token.SHL_ASSIGN: token.SHL, token.SHR_ASSIGN: token.SHR, token.AND_NOT_ASSIGN: token.AND_NOT,
}

func (fr *frame) assign(s *ast.AssignStmt) {
	if op, ok := opAssign[s.Tok]; ok {
		t := fr.typeOf(s.Lhs[0])
		set := fr.assignTo(s.Lhs[0])
		old := fr.expr(s.Lhs[0])
		var r any
		if op == token.SHL || op == token.SHR {
			r = fr.expr(s.Rhs[0])
		} else {
			r = fr.conv(fr.expr(s.Rhs[0]), fr.typeOf(s.Rhs[0]), t)
		}
		set(fr.binary(op, old, r, t, fr.typeOf(s.Rhs[0])), t)
		return
	}
	if s.Tok == token.DEFINE {
		vals, ts := fr.exprs(s.Rhs, len(s.Lhs))
		type late struct {
			set func(any, types.Type)
			i   int
		}
		var old []late
		for i, l := range s.Lhs {
			id := l.(*ast.Ident)
			if o := fr.info().Defs[id]; o == nil && id.Name != "_" {
				old = append(old, late{fr.assignTo(id), i})
			} else if o != nil {
				vals[i] = copyV(fr.conv(vals[i], ts[i], o.Type()), o.Type())
			}
		}
		for i, l := range s.Lhs {
			if o := fr.info().Defs[l.(*ast.Ident)]; o != nil && o.Name() != "_" {
				fr.declare(o, vals[i])
			}
		}
		for _, x := range old {
			x.set(vals[x.i], ts[x.i])
		}
		return
	}
	sets := make([]func(any, types.Type), len(s.Lhs))
	for i, l := range s.Lhs {
		sets[i] = fr.assignTo(l)
	}
	vals, ts := fr.exprs(s.Rhs, len(s.Lhs))
	if len(vals) > 1 {
		for i := range vals {
			if isAgg(ts[i]) {
				vals[i] = copyV(vals[i], ts[i])
			}
		}
	}
	for i, set := range sets {
		set(vals[i], ts[i])
	}
}

func (fr *frame) loopCtl(c ctl, label string) (stop bool, out ctl) {
	mine := c.label == "" || c.label == label
	switch {
	case c.kind == cBreak && mine:
		return true, ctl{}
	case c.kind == cContinue && mine, c.kind == 0:
		return false, ctl{}
	}
	return true, c
}

func (fr *frame) stmt(s ast.Stmt, label string) ctl {
	fr.g.m.tick()
	switch s := s.(type) {
	case *ast.ExprStmt:
		fr.multi(s.X, -1)
	case *ast.AssignStmt:
		fr.assign(s)
	case *ast.IncDecStmt:
		t := fr.typeOf(s.X)
		set, old := fr.assignTo(s.X), fr.expr(s.X)
		var one any = int64(1)
		if _, ok := old.(float64); ok {
			one = float64(1)
		}
		op := token.ADD
		if s.Tok == token.DEC {
			op = token.SUB
		}
		set(fr.binary(op, old, one, t, t), t)
	case *ast.DeclStmt:
		fr.decl(s.Decl.(*ast.GenDecl))
	case *ast.BlockStmt:
		return fr.block(s.List)
	case *ast.ReturnStmt:
		return fr.ret_(s)
	case *ast.IfStmt:
		saved := fr.env
		defer func() { fr.env = saved }()
		if s.Init != nil {
			fr.stmt(s.Init, "")
		}
		if fr.expr(s.Cond).(bool) {
			return fr.block(s.Body.List)
		}
		if s.Else != nil {
			return fr.stmt(s.Else, "")
		}
	case *ast.ForStmt:
		return fr.for_(s, label)
	case *ast.RangeStmt:
		return fr.range_(s, label)
	case *ast.SwitchStmt:
		return fr.switch_(s, label)
	case *ast.TypeSwitchStmt:
		return fr.typeSwitch(s, label)
	case *ast.SelectStmt:
		return fr.select_(s, label)
	case *ast.LabeledStmt:
		return fr.stmt(s.Stmt, s.Label.Name)
	case *ast.BranchStmt:
		c := ctl{kind: map[token.Token]int{token.BREAK: cBreak, token.CONTINUE: cContinue, token.FALLTHROUGH: cFall}[s.Tok]}
		if s.Label != nil {
			c.label = s.Label.Name
		}
		return c
	case *ast.SendStmt:
		c := fr.expr(s.Chan).(*chanV)
		et := fr.typeOf(s.Chan).Underlying().(*types.Chan).Elem()
		fr.g.sendTo(c, copyV(fr.conv(fr.expr(s.Value), fr.typeOf(s.Value), et), et))
	case *ast.GoStmt:
		f := fr.prepare(s.Call)
		fr.g.m.spawn(func(g *gor) { f(g, nil) }, false)
	case *ast.DeferStmt:
		f := fr.prepare(s.Call)
		fr.defers = append(fr.defers, func() { f(fr.g, fr) })
		fr.g.m.alloc(1)
	}
	return ctl{}
}

func (fr *frame) ret_(s *ast.ReturnStmt) ctl {
	n := fr.resSig.Len()
	if len(s.Results) == 0 {
		return ctl{kind: cReturn}
	}
	vals, ts := fr.exprs(s.Results, n)
	for i := range vals {
		t := fr.resSig.At(i).Type()
		vals[i] = copyV(fr.conv(vals[i], ts[i], t), t)
	}
	if fr.res != nil {
		for i, c := range fr.res {
			c.v = vals[i]
		}
	} else {
		fr.ret = vals
	}
	return ctl{kind: cReturn}
}

func (fr *frame) for_(s *ast.ForStmt, label string) ctl {
	saved := fr.env
	defer func() { fr.env = saved }()
	if s.Init != nil {
		fr.stmt(s.Init, "")
	}
	loop := fr.env
	for {
		fr.g.m.tick()
		if s.Cond != nil && !fr.expr(s.Cond).(bool) {
			return ctl{}
		}
		c := fr.block(s.Body.List)
		if stop, out := fr.loopCtl(c, label); stop {
			return out
		}
		// Go 1.22: у каждого прохода своя копия переменных цикла
		fresh := saved
		var stack []*env
		for e := loop; e != saved; e = e.next {
			stack = append(stack, e)
		}
		for i := len(stack) - 1; i >= 0; i-- {
			fresh = &env{stack[i].obj, &cell{copyV(stack[i].c.v, stack[i].obj.Type())}, fresh}
		}
		loop, fr.env = fresh, fresh
		if s.Post != nil {
			fr.stmt(s.Post, "")
		}
	}
}

func (fr *frame) range_(s *ast.RangeStmt, label string) ctl {
	xt := fr.typeOf(s.X)
	x := fr.expr(s.X)
	saved := fr.env
	defer func() { fr.env = saved }()
	step := func(k, v any, kt, vt types.Type) (bool, ctl) {
		fr.g.m.tick()
		fr.env = saved
		put := func(e ast.Expr, v any, t types.Type) {
			if e == nil {
				return
			}
			if id, ok := e.(*ast.Ident); ok && s.Tok == token.DEFINE {
				if o := fr.info().Defs[id]; o != nil && id.Name != "_" {
					fr.declare(o, copyV(fr.conv(v, t, o.Type()), o.Type()))
				}
				return
			}
			fr.assignTo(e)(v, t)
		}
		put(s.Key, k, kt)
		put(s.Value, v, vt)
		return fr.loopCtl(fr.block(s.Body.List), label)
	}
	intT := types.Typ[types.Int]
	switch u := xt.Underlying().(type) {
	case *types.Basic:
		if u.Info()&types.IsString != 0 {
			str := x.(string)
			for i := 0; i < len(str); {
				r, n := utf8.DecodeRuneInString(str[i:])
				if stop, out := step(int64(i), int64(r), intT, types.Typ[types.Int32]); stop {
					return out
				}
				i += n
			}
			return ctl{}
		}
		kt := xt
		if u.Info()&types.IsUntyped != 0 {
			kt = intT
		}
		for i := int64(0); i < x.(int64); i++ {
			if stop, out := step(i, nil, kt, nil); stop {
				return out
			}
		}
	case *types.Slice:
		sl := x.(sliceV)
		for i := 0; i < sl.n; i++ {
			if stop, out := step(int64(i), sl.a.e[sl.off+i], intT, u.Elem()); stop {
				return out
			}
		}
	case *types.Array, *types.Pointer:
		at, isArr := u.(*types.Array)
		if !isArr {
			at = u.(*types.Pointer).Elem().Underlying().(*types.Array)
		} else if s.Value != nil {
			x = copyV(x, xt)
		}
		for i := 0; i < int(at.Len()); i++ {
			var v any
			if s.Value != nil {
				if x == nil {
					rtPanic(nilDeref)
				}
				v = x.(*arrayV).e[i]
			}
			if stop, out := step(int64(i), v, intT, at.Elem()); stop {
				return out
			}
		}
	case *types.Map:
		m := x.(*mapV)
		if m == nil {
			return ctl{}
		}
		for i := 0; i < len(m.keys); i++ {
			if m.dead[i] {
				continue
			}
			if stop, out := step(m.keys[i], m.vals[i], u.Key(), u.Elem()); stop {
				return out
			}
		}
	case *types.Chan:
		for {
			v, ok := fr.g.recvFrom(x.(*chanV))
			if !ok {
				return ctl{}
			}
			if stop, out := step(v, nil, u.Elem(), nil); stop {
				return out
			}
		}
	case *types.Signature:
		var stopped bool
		var out ctl
		yield := &funcV{sig: u.Params().At(0).Type().Underlying().(*types.Signature), native: func(_ *gor, args []any) []any {
			ps := u.Params().At(0).Type().Underlying().(*types.Signature).Params()
			var k, v any
			var kt, vt types.Type
			if len(args) > 0 {
				k, kt = args[0], ps.At(0).Type()
			}
			if len(args) > 1 {
				v, vt = args[1], ps.At(1).Type()
			}
			stopped, out = step(k, v, kt, vt)
			return []any{!stopped}
		}}
		fr.g.call(x.(*funcV), []any{yield})
		return out
	}
	return ctl{}
}

func (fr *frame) clauses(list []ast.Stmt, hit int, label string) ctl {
	for hit >= 0 && hit < len(list) {
		c := fr.block(list[hit].(*ast.CaseClause).Body)
		if c.kind == cFall {
			hit++
			continue
		}
		if c.kind == cBreak && (c.label == "" || c.label == label) {
			return ctl{}
		}
		return c
	}
	return ctl{}
}

func defaultClause(list []ast.Stmt) int {
	for i, cs := range list {
		if cs.(*ast.CaseClause).List == nil {
			return i
		}
	}
	return -1
}

func (fr *frame) switch_(s *ast.SwitchStmt, label string) ctl {
	saved := fr.env
	defer func() { fr.env = saved }()
	if s.Init != nil {
		fr.stmt(s.Init, "")
	}
	var tag any = true
	var tt types.Type = types.Typ[types.Bool]
	if s.Tag != nil {
		tag, tt = fr.expr(s.Tag), fr.typeOf(s.Tag)
	}
	hit := defaultClause(s.Body.List)
find:
	for i, cs := range s.Body.List {
		for _, e := range cs.(*ast.CaseClause).List {
			if fr.compare(tag, fr.expr(e), tt, fr.typeOf(e)) {
				hit = i
				break find
			}
		}
	}
	return fr.clauses(s.Body.List, hit, label)
}

func (fr *frame) typeSwitch(s *ast.TypeSwitchStmt, label string) ctl {
	saved := fr.env
	defer func() { fr.env = saved }()
	if s.Init != nil {
		fr.stmt(s.Init, "")
	}
	var x ast.Expr
	switch a := s.Assign.(type) {
	case *ast.ExprStmt:
		x = a.X
	case *ast.AssignStmt:
		x = a.Rhs[0]
	}
	v := fr.expr(ast.Unparen(x).(*ast.TypeAssertExpr).X)
	iv, notNil := v.(ifaceV)
	hit := defaultClause(s.Body.List)
find:
	for i, cs := range s.Body.List {
		for _, e := range cs.(*ast.CaseClause).List {
			tv := fr.info().Types[e]
			if tv.IsNil() && !notNil || !tv.IsNil() && notNil && matches(iv, tv.Type) {
				hit = i
				break find
			}
		}
	}
	if hit >= 0 {
		cc := s.Body.List[hit].(*ast.CaseClause)
		if o := fr.info().Implicits[cc]; o != nil {
			if notNil && !types.IsInterface(o.Type()) {
				fr.declare(o, copyV(iv.v, o.Type()))
			} else {
				fr.declare(o, v)
			}
		}
	}
	return fr.clauses(s.Body.List, hit, label)
}

func (fr *frame) select_(s *ast.SelectStmt, label string) ctl {
	type branch struct {
		cc   *ast.CommClause
		c    *chanV
		v    any
		send bool
	}
	var bs []branch
	var def *ast.CommClause
	for _, cs := range s.Body.List {
		cc := cs.(*ast.CommClause)
		switch cm := cc.Comm.(type) {
		case nil:
			def = cc
		case *ast.SendStmt:
			et := fr.typeOf(cm.Chan).Underlying().(*types.Chan).Elem()
			c := fr.expr(cm.Chan).(*chanV)
			bs = append(bs, branch{cc, c, copyV(fr.conv(fr.expr(cm.Value), fr.typeOf(cm.Value), et), et), true})
		default:
			bs = append(bs, branch{cc, fr.expr(recvOf(cm).X).(*chanV), nil, false})
		}
	}
	pick := -1
	var got any
	var ok bool
	for i, b := range bs {
		if b.c == nil {
			continue
		}
		if b.send {
			if fr.g.m.trySend(b.c, b.v) {
				pick = i
				break
			}
		} else if v, o, done := fr.g.m.tryRecv(b.c); done {
			pick, got, ok = i, v, o
			break
		}
	}
	if pick < 0 && def == nil {
		done, ws := new(bool), make([]*waiter, len(bs))
		for i, b := range bs {
			ws[i] = &waiter{g: fr.g, v: b.v, done: done, pick: &pick, i: i}
			if b.c == nil {
				continue
			}
			if b.send {
				b.c.send = append(b.c.send, ws[i])
			} else {
				b.c.recv = append(b.c.recv, ws[i])
			}
		}
		fr.g.park()
		got, ok = ws[pick].v, ws[pick].ok
		if bs[pick].send && !ok {
			panic(&goPanic{v: ifaceV{types.Typ[types.String], "send on closed channel"}})
		}
	}
	cc := def
	saved := fr.env
	defer func() { fr.env = saved }()
	if pick >= 0 {
		cc = bs[pick].cc
		if a, is := cc.Comm.(*ast.AssignStmt); is {
			et := fr.typeOf(recvOf(a).X).Underlying().(*types.Chan).Elem()
			vals, ts := []any{got, ok}, []types.Type{et, types.Typ[types.Bool]}
			for i, l := range a.Lhs {
				if a.Tok == token.DEFINE {
					if o := fr.info().Defs[l.(*ast.Ident)]; o != nil && o.Name() != "_" {
						fr.declare(o, vals[i])
					}
				} else {
					fr.assignTo(l)(vals[i], ts[i])
				}
			}
		}
	}
	c := fr.block(cc.Body)
	if c.kind == cBreak && (c.label == "" || c.label == label) {
		return ctl{}
	}
	return c
}

func recvOf(s ast.Stmt) *ast.UnaryExpr {
	var x ast.Expr
	switch a := s.(type) {
	case *ast.ExprStmt:
		x = a.X
	case *ast.AssignStmt:
		x = a.Rhs[0]
	}
	return ast.Unparen(x).(*ast.UnaryExpr)
}
