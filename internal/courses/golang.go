package courses

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"go/types"
	"sort"
	"strings"
)

// Учебный Go: разбор и проверка типов — стандартные go/parser и go/types, исполняет
// программу собственный обход дерева. Ни файлов, ни сети, ни настоящего компилятора.
// Горутины работают строго по одной и переключаются только на каналах, sync и time.Sleep,
// поэтому вывод повторяем, время виртуальное, а взаимная блокировка обнаруживается.

type stubImporter struct {
	fset *token.FileSet
	pkgs map[string]*types.Package
}

func stubNames() string {
	out := make([]string, 0, len(goStubs))
	for k := range goStubs {
		out = append(out, k)
	}
	sort.Strings(out)
	return strings.Join(out, ", ")
}

func (im *stubImporter) Import(path string) (*types.Package, error) {
	if p := im.pkgs[path]; p != nil {
		return p, nil
	}
	src, ok := goStubs[path]
	if !ok {
		return nil, fmt.Errorf("пакета %q в тренажёре нет. Есть: %s", path, stubNames())
	}
	f, err := parser.ParseFile(im.fset, path+".go", src, 0)
	if err != nil {
		return nil, err
	}
	p, err := (&types.Config{Importer: im, IgnoreFuncBodies: true}).Check(path, im.fset, []*ast.File{f}, nil)
	if err != nil {
		return nil, err
	}
	im.pkgs[path] = p
	return p, nil
}

type goProgram struct {
	fset  *token.FileSet
	file  *ast.File
	info  *types.Info
	pkg   *types.Package
	imp   *stubImporter
	funcs map[types.Object]*ast.FuncDecl
}

const maxNesting = 400

func compileGo(src string) (*goProgram, string) {
	fset := token.NewFileSet()
	line := func(p token.Pos) int { return fset.Position(p).Line }
	f, err := parser.ParseFile(fset, "main.go", src, parser.SkipObjectResolution)
	if err != nil {
		if s := err.Error(); strings.HasPrefix(s, "main.go:") {
			var ln, col int
			fmt.Sscanf(s, "main.go:%d:%d:", &ln, &col)
			if i := strings.Index(s, ": "); i > 0 {
				msg, _, _ := strings.Cut(s[i+2:], " (and ")
				return nil, fmt.Sprintf("строка %d: syntax error: %s", ln, msg)
			}
		}
		return nil, err.Error()
	}
	if f.Name.Name != "main" {
		return nil, "строка 1: в тренажёре программа должна быть package main"
	}
	bad, depth := "", 0
	ast.Inspect(f, func(n ast.Node) bool {
		if n == nil {
			depth--
			return true
		}
		if depth++; depth > maxNesting {
			bad = "программа слишком глубоко вложена"
		}
		if bad != "" {
			depth--
			return false
		}
		say := func(what string) {
			bad = fmt.Sprintf("строка %d: %s", line(n.Pos()), what)
		}
		switch x := n.(type) {
		case *ast.FuncType:
			if x.TypeParams != nil {
				say("дженерики в тренажёре не поддерживаются — попробуй в настоящем Go")
			}
		case *ast.TypeSpec:
			if x.TypeParams != nil {
				say("дженерики в тренажёре не поддерживаются — попробуй в настоящем Go")
			}
		case *ast.BranchStmt:
			if x.Tok == token.GOTO {
				say("goto в тренажёре нет")
			}
		}
		return true
	})
	if bad != "" {
		return nil, bad
	}
	p := &goProgram{fset: fset, file: f, funcs: map[types.Object]*ast.FuncDecl{}, info: &types.Info{
		Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{},
		Selections: map[*ast.SelectorExpr]*types.Selection{}, Implicits: map[ast.Node]types.Object{},
	}}
	type diag struct {
		pos token.Pos
		msg string
	}
	var errs []diag
	p.imp = &stubImporter{fset, map[string]*types.Package{}}
	conf := types.Config{Importer: p.imp, GoVersion: "go1.25",
		Error: func(err error) {
			if e, ok := err.(types.Error); ok {
				if len(errs) < 100 {
					errs = append(errs, diag{e.Pos, e.Msg})
				}
			}
		}}
	p.pkg, err = conf.Check("main", fset, []*ast.File{f}, p.info)
	if err != nil {
		sort.SliceStable(errs, func(i, j int) bool { return errs[i].pos < errs[j].pos })
		var out []string
		for _, e := range errs {
			msg := e.msg
			if strings.HasPrefix(msg, "\t") {
				continue
			}
			if name, ok := strings.CutPrefix(msg, "undefined: "); ok && goStubs[name] != "" {
				msg += fmt.Sprintf(" (добавь import %q)", name)
			}
			if i := strings.Index(msg, "пакета "); i > 0 {
				msg = strings.TrimSuffix(msg[i:], ")")
			}
			if out = append(out, fmt.Sprintf("строка %d: %s", line(e.pos), msg)); len(out) == 3 {
				break
			}
		}
		if len(out) == 0 {
			return nil, err.Error()
		}
		return nil, strings.Join(out, "\n")
	}
	hasMain := false
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok {
			if fd.Body == nil {
				return nil, fmt.Sprintf("строка %d: missing function body", line(fd.Pos()))
			}
			p.funcs[p.info.Defs[fd.Name]] = fd
			hasMain = hasMain || fd.Recv == nil && fd.Name.Name == "main"
		}
	}
	if !hasMain {
		return nil, "function main is undeclared in the main package"
	}
	return p, ""
}

// constValue превращает константу go/types в значение исполнителя.
func constValue(v constant.Value, t types.Type) any {
	b, ok := t.Underlying().(*types.Basic)
	if !ok { // константа сразу стала значением интерфейса
		return constValue(v, types.Default(basicOf(v)))
	}
	switch {
	case b.Info()&types.IsBoolean != 0:
		return constant.BoolVal(v)
	case b.Info()&types.IsString != 0:
		return constant.StringVal(v)
	case b.Info()&types.IsInteger != 0:
		v = constant.ToInt(v)
		if n, ok := constant.Int64Val(v); ok {
			return n
		}
		u, _ := constant.Uint64Val(v)
		return int64(u)
	case b.Info()&types.IsFloat != 0:
		f, _ := constant.Float64Val(constant.ToFloat(v))
		if b.Kind() == types.Float32 {
			return float64(float32(f))
		}
		return f
	}
	return nil
}

func basicOf(v constant.Value) types.Type {
	switch v.Kind() {
	case constant.Bool:
		return types.Typ[types.UntypedBool]
	case constant.String:
		return types.Typ[types.UntypedString]
	case constant.Int:
		return types.Typ[types.UntypedInt]
	}
	return types.Typ[types.UntypedFloat]
}

func executeGo(src string) (out, failure string) {
	p, bad := compileGo(src)
	if bad != "" {
		return "", bad
	}
	return newVM(p).run()
}

func normOut(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " \t\r")
	}
	return strings.Join(lines, "\n")
}

func runGo(code string, task *Item) (Result, error) {
	out, bad := executeGo(code)
	res := Result{Output: out, Error: bad}
	if task == nil || bad != "" {
		return res, nil
	}
	want := task.Check
	if want == "" {
		var refErr string
		if want, refErr = executeGo(task.Solution); refErr != "" {
			return Result{}, fmt.Errorf("эталон %s: %s", task.ID, refErr)
		}
	}
	if normOut(out) == normOut(want) {
		res.OK = true
	} else {
		res.Message = "Вывод отличается. Ожидается:\n" + cutRunes(normOut(want), 1500)
	}
	return res, nil
}
