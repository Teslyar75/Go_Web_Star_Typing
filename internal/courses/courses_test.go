package courses

import (
	"regexp"
	"strings"
	"testing"
)

// Каждое эталонное решение обязано пройти собственную проверку, каждая заготовка — нет.
func TestSolutions(t *testing.T) {
	for _, c := range Courses {
		if n := ItemCount(c.ID); n == 0 {
			t.Fatalf("%s: пусто", c.ID)
		}
		for _, l := range Lessons(c.ID) {
			for _, it := range l.Items {
				for _, r := range append(append([]string{}, it.Require...), it.Forbid...) {
					rx, _, _ := strings.Cut(r, " :: ")
					if _, err := regexp.Compile("(?s)" + strings.TrimSpace(rx)); err != nil {
						t.Errorf("%s %s: %v", c.ID, it.ID, err)
					}
				}
				if it.Kind != "code" {
					continue
				}
				if why := it.Rules(it.Solution, c.Lang); why != "" {
					t.Errorf("%s %s: %s", c.ID, it.ID, why)
				}
				if ClientSide(c.Lang) {
					continue
				}
				res, err := Run(c.ID, it.Solution, it)
				if err != nil || !res.OK {
					t.Errorf("%s %s: err=%v res=%+v", c.ID, it.ID, err, res)
				}
				if it.Start != "" {
					if res, _ := Run(c.ID, it.Start, it); res.OK {
						t.Errorf("%s %s: заготовка уже засчитана", c.ID, it.ID)
					}
				}
			}
		}
	}
}

func TestGoLanguage(t *testing.T) {
	src := `package main
import ("fmt"; "errors"; "strings"; "sort"; "sync"; "time"; "strconv")
type Shape interface{ Area() float64 }
type Sq struct{ S float64 }
func (s Sq) Area() float64 { return s.S * s.S }
type Named struct { Sq; Name string; tags []string }
func (n *Named) Rename(s string) { n.Name = s }
type Node struct { V int; Next *Node }
type E struct{ Code int }
func (e *E) Error() string { return "code " + strconv.Itoa(e.Code) }
type Day int
func (d Day) String() string { return [...]string{"Mon", "Tue"}[d] }
const ( A = iota; B; C )
func div(a, b int) (r int, err error) {
	defer func() { if x := recover(); x != nil { err = fmt.Errorf("поймал: %v", x) } }()
	return a / b, nil
}
func sum(xs ...int) (t int) { for _, x := range xs { t += x }; return }
func main() {
	n := Named{Sq{2}, "a", nil}
	n.Rename("b")
	var s Shape = n
	fmt.Println(n, s.Area(), sum([]int{1, 2, 3}...), sum())
	fmt.Printf("%+v %#v %T %v %5d|%-5s|%05.2f %q %x\n", n, n.Sq, s, Day(1), 42, "ab", 3.14159, "hi", 255)
	fmt.Println(div(1, 0))
	list := &Node{1, &Node{2, nil}}
	for p := list; p != nil; p = p.Next { fmt.Print(p.V, " ") }
	fmt.Println()
	m := map[string][]int{"z": {1}, "a": {2, 3}}
	m["z"] = append(m["z"], 9)
	delete(m, "q")
	fmt.Println(m, len(m), A, B, C)
	err := fmt.Errorf("обёртка: %w", &E{7})
	var e *E
	fmt.Println(errors.As(err, &e), e.Code, err)
	var fs []func() int
	for i := 0; i < 3; i++ { fs = append(fs, func() int { return i * i }) }
	for _, f := range fs { fmt.Print(f(), ",") }
	fmt.Println(strings.ToUpper("да"), len("да"))
	a := [3]int{1, 2, 3}
	b := a
	b[0] = 9
	sl := a[:2]
	sl = append(sl, 7)
	fmt.Println(a, b, sl, cap(sl))
	var u8 uint8 = 250
	u8 += 10
	fmt.Println(u8, 7/2, -7/2, -7%3, 7.0/2)
	var wg sync.WaitGroup
	var mu sync.Mutex
	total := 0
	for i := range 5 { wg.Add(1); go func() { defer wg.Done(); mu.Lock(); total += i; mu.Unlock() }() }
	wg.Wait()
	ch := make(chan int)
	go func() { for i := 0; i < 3; i++ { ch <- i }; close(ch) }()
	for v := range ch { fmt.Print(v) }
	select { case <-time.After(time.Second): fmt.Println(" timeout", total) }
	var x any = 3.5
	switch v := x.(type) { case int: fmt.Println("int", v); case float64, string: fmt.Println("other", v) }
	ps := []struct{ N string; A int }{{"x", 3}, {"y", 1}}
	sort.Slice(ps, func(i, j int) bool { return ps[i].A < ps[j].A })
	fmt.Println(ps)
outer:
	for i := 0; i < 3; i++ { for j := 0; j < 3; j++ { if j == 1 { continue outer }; if i == 2 { break outer }; fmt.Print(i, j, ";") } }
	fmt.Println()
	for i, r := range "аб" { fmt.Print(i, string(r), " ") }
	_, err = strconv.Atoi("x1")
	fmt.Println(err)
	defer fmt.Println("deferred")
	var np *Node
	fmt.Println(np.V)
}`
	want := `{{2} b []} 4 6 0
{Sq:{S:2} Name:b tags:[]} main.Sq{S:2} main.Named Tue    42|ab   |03.14 "hi" ff
0 поймал: runtime error: integer divide by zero
1 2 
map[a:[2 3] z:[1 9]] 2 0 1 2
true 7 обёртка: code 7
0,1,4,ДА 4
[1 2 7] [9 2 3] [1 2 7] 3
4 3 -3 -1 3.5
012 timeout 10
other 3.5
[{y 1} {x 3}]
0 0;1 0;
0а 2б strconv.Atoi: parsing "x1": invalid syntax
deferred
`
	out, bad := executeGo(src)
	if out != want {
		t.Errorf("вывод:\n%s\nошибка: %s\nождали:\n%s", out, bad, want)
	}
	if bad != "panic: runtime error: "+nilDeref {
		t.Errorf("ошибка %q", bad)
	}
}

func TestGoLimits(t *testing.T) {
	prog := func(body string) string {
		return "package main\nimport \"fmt\"\nfunc f(n int) int { return f(n+1) }\nfunc main() {\n" + body + "\nfmt.Print()\n}"
	}
	for body, want := range map[string]string{
		"for {}":                            "слишком долго",
		"for { fmt.Println(\"x\") }":        "вывод длиннее",
		"f(1)":                              "stack overflow",
		"c := make(chan int); c <- 1":       "deadlock",
		"x := 1":                            "declared and not used: x",
		"s := make([]int, 1<<40); _ = s":    "памяти",
		"s := \"ab\"; for { s += s }":       "памяти",
		"os.Exit(1)":                        "добавь import \"os\"",
		"var a []int; a[5] = 1":             "index out of range [5] with length 0",
		"panic(\"бум\")":                    "panic: бум",
		"var m map[string]int; m[\"a\"]++":  "assignment to entry in nil map",
		"x := []int{1}; fmt.Println(x[:3])": "slice bounds out of range [:3] with capacity 1",
	} {
		if _, bad := executeGo(prog(body)); !strings.Contains(bad, want) {
			t.Errorf("%s → %q, ждали %q", body, bad, want)
		}
	}
	for src, want := range map[string]string{
		"package main\nimport \"net/http\"\nfunc main() {}":   `пакета "net/http" в тренажёре нет`,
		"package main\nfunc F[T any](x T) {}\nfunc main() {}": "дженерики",
		"package main\nfunc main() {\n x := \n}":              "строка 4: syntax error",
	} {
		if _, bad := executeGo(src); !strings.Contains(bad, want) {
			t.Errorf("%q ждали %q", bad, want)
		}
	}
}

func TestSQLGuards(t *testing.T) {
	for q, want := range map[string]string{
		"ATTACH 'x.db' AS x;":           "not authorized",
		"/* a */ VACUUM INTO 'x.db';":   "not authorized",
		"PRAGMA max_page_count=100000;": "not authorized",
		"WITH RECURSIVE t(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM t) SELECT count(*) FROM t;": "дольше 3 секунд",
		"SELECT * FROM nope;": "no such table: nope",
	} {
		if r, _ := Run("sql", q, nil); !strings.Contains(r.Error, want) {
			t.Errorf("%s → %+v", q, r)
		}
	}
	r, _ := Run("sql", "INSERT INTO planets VALUES(99,'X',1.5,0); SELECT name, distance FROM planets WHERE id=99; DELETE FROM planets WHERE id=99;", nil)
	if r.Error != "" || !strings.Contains(r.Output, "OK, изменено строк: 1") || !strings.Contains(r.Output, "X    │ 1.5") {
		t.Errorf("%+v", r)
	}
}

// Схему сети подписываем «Сеть», страницу — «Страница», как на десктопе; стенд сети уходит в браузер вместе с обвязкой.
func TestNetworks(t *testing.T) {
	prompts := map[string]string{}
	for _, id := range []string{"networks", "css"} {
		for _, l := range Lessons(id) {
			for _, it := range l.Items {
				if it.Kind == "code" && it.Page != "" {
					prompts[id] = it.Prompt
				}
			}
		}
	}
	if !strings.Contains(prompts["networks"], "\n\nСеть:\n```") || !strings.Contains(prompts["css"], "\n\nСтраница:\n```") {
		t.Fatalf("подписи: %q", prompts)
	}
	if !ClientSide(Lang("networks")) || !strings.Contains(WebHarness(), "runNetLab") || !strings.Contains(WebHarness(), "runWebJob") {
		t.Fatal("нет стенда сети")
	}
}
