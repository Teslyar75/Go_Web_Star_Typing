package courses

import (
	"errors"
	"fmt"
	"go/types"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// goStubs — объявления библиотек тренажёра: по ним проверяются типы, тела — в goNatives.
var goStubs = map[string]string{
	"fmt": `package fmt
type Stringer interface{ String() string }
type wrapError struct{ msg string; err error }
func (e *wrapError) Error() string
func (e *wrapError) Unwrap() error
func Println(a ...any) (n int, err error)
func Print(a ...any) (n int, err error)
func Printf(format string, a ...any) (n int, err error)
func Sprintf(format string, a ...any) string
func Sprint(a ...any) string
func Sprintln(a ...any) string
func Errorf(format string, a ...any) error`,
	"errors": `package errors
type errorString struct{ s string }
func (e *errorString) Error() string
func New(text string) error
func Is(err, target error) bool
func As(err error, target any) bool
func Unwrap(err error) error`,
	"runtime": `package runtime
type errorText string
func (e errorText) Error() string
func (e errorText) RuntimeError()
func NumGoroutine() int
func Gosched()`,
	"strings": `package strings
type Builder struct{ s any }
func (b *Builder) WriteString(s string) (int, error)
func (b *Builder) WriteByte(c byte) error
func (b *Builder) WriteRune(r rune) (int, error)
func (b *Builder) String() string
func (b *Builder) Len() int
func (b *Builder) Reset()
func (b *Builder) Grow(n int)
func Contains(s, x string) bool
func ContainsRune(s string, r rune) bool
func ContainsAny(s, x string) bool
func HasPrefix(s, x string) bool
func HasSuffix(s, x string) bool
func EqualFold(s, x string) bool
func Compare(a, b string) int
func Index(s, x string) int
func IndexByte(s string, c byte) int
func IndexRune(s string, r rune) int
func LastIndex(s, x string) int
func Count(s, x string) int
func ToUpper(s string) string
func ToLower(s string) string
func Title(s string) string
func TrimSpace(s string) string
func Trim(s, x string) string
func TrimLeft(s, x string) string
func TrimRight(s, x string) string
func TrimPrefix(s, x string) string
func TrimSuffix(s, x string) string
func Repeat(s string, n int) string
func Replace(s, a, b string, n int) string
func ReplaceAll(s, a, b string) string
func Split(s, sep string) []string
func SplitN(s, sep string, n int) []string
func Fields(s string) []string
func Join(a []string, sep string) string
func Cut(s, sep string) (before, after string, found bool)
func Map(f func(rune) rune, s string) string`,
	"strconv": `package strconv
type NumError struct{ Func, Num string; Err error }
func (e *NumError) Error() string
func (e *NumError) Unwrap() error
var ErrSyntax, ErrRange error
func Itoa(n int) string
func Atoi(s string) (int, error)
func ParseInt(s string, base, bits int) (int64, error)
func ParseFloat(s string, bits int) (float64, error)
func ParseBool(s string) (bool, error)
func FormatInt(n int64, base int) string
func FormatBool(b bool) string
func Quote(s string) string`,
	"sort": `package sort
type Interface interface{ Len() int; Less(i, j int) bool; Swap(i, j int) }
func Sort(x Interface)
func Stable(x Interface)
func Ints(x []int)
func Float64s(x []float64)
func Strings(x []string)
func Slice(x any, less func(i, j int) bool)
func SliceStable(x any, less func(i, j int) bool)
func SearchInts(a []int, x int) int
func Search(n int, f func(int) bool) int`,
	"math": `package math
const (
 Pi = 3.14159265358979323846264338327950288419716939937510582097494459
 E = 2.71828182845904523536028747135266249775724709369995957496696763
 Sqrt2 = 1.41421356237309504880168872420969807856967187537694807317667974
 MaxInt = 1<<63 - 1
 MinInt = -1 << 63
 MaxInt8 = 1<<7 - 1
 MinInt8 = -1 << 7
 MaxInt16 = 1<<15 - 1
 MinInt16 = -1 << 15
 MaxInt32 = 1<<31 - 1
 MinInt32 = -1 << 31
 MaxInt64 = 1<<63 - 1
 MinInt64 = -1 << 63
 MaxUint8 = 1<<8 - 1
 MaxUint16 = 1<<16 - 1
 MaxUint32 = 1<<32 - 1
 MaxUint64 = 1<<64 - 1
 MaxFloat64 = 0x1p1023 * (1 + (1 - 0x1p-52))
 SmallestNonzeroFloat64 = 0x1p-1022 * 0x1p-52
)
func Sqrt(x float64) float64
func Cbrt(x float64) float64
func Abs(x float64) float64
func Floor(x float64) float64
func Ceil(x float64) float64
func Trunc(x float64) float64
func Round(x float64) float64
func Exp(x float64) float64
func Log(x float64) float64
func Log2(x float64) float64
func Log10(x float64) float64
func Sin(x float64) float64
func Cos(x float64) float64
func Tan(x float64) float64
func Atan(x float64) float64
func Atan2(y, x float64) float64
func Pow(x, y float64) float64
func Hypot(x, y float64) float64
func Mod(x, y float64) float64
func Max(x, y float64) float64
func Min(x, y float64) float64
func Inf(sign int) float64
func NaN() float64
func IsNaN(x float64) bool
func IsInf(x float64, sign int) bool`,
	"sync": `package sync
type Locker interface{ Lock(); Unlock() }
type Mutex struct{ s any }
func (m *Mutex) Lock()
func (m *Mutex) Unlock()
func (m *Mutex) TryLock() bool
type RWMutex struct{ s any }
func (m *RWMutex) Lock()
func (m *RWMutex) Unlock()
func (m *RWMutex) RLock()
func (m *RWMutex) RUnlock()
type WaitGroup struct{ s any }
func (w *WaitGroup) Add(n int)
func (w *WaitGroup) Done()
func (w *WaitGroup) Wait()
func (w *WaitGroup) Go(f func())
type Once struct{ s any }
func (o *Once) Do(f func())`,
	"sync/atomic": `package atomic
type Int64 struct{ v int64 }
func (x *Int64) Add(d int64) int64
func (x *Int64) Load() int64
func (x *Int64) Store(v int64)
type Int32 struct{ v int32 }
func (x *Int32) Add(d int32) int32
func (x *Int32) Load() int32
func (x *Int32) Store(v int32)
func AddInt64(p *int64, d int64) int64
func AddInt32(p *int32, d int32) int32
func LoadInt64(p *int64) int64
func LoadInt32(p *int32) int32`,
	"time": `package time
type Duration int64
const (
 Nanosecond Duration = 1
 Microsecond = 1000 * Nanosecond
 Millisecond = 1000 * Microsecond
 Second = 1000 * Millisecond
 Minute = 60 * Second
 Hour = 60 * Minute
)
func (d Duration) String() string
func (d Duration) Seconds() float64
func (d Duration) Minutes() float64
func (d Duration) Hours() float64
func (d Duration) Milliseconds() int64
type Time struct{ ns int64 }
func (t Time) Sub(u Time) Duration
func Now() Time
func Since(t Time) Duration
func Sleep(d Duration)
func After(d Duration) <-chan Time`,
	"os": `package os
func Exit(code int)`,
	"unicode": `package unicode
func IsUpper(r rune) bool
func IsLower(r rune) bool
func IsLetter(r rune) bool
func IsDigit(r rune) bool
func IsSpace(r rune) bool
func IsPunct(r rune) bool
func ToUpper(r rune) rune
func ToLower(r rune) rune`,
}

var goErrVars = map[string]string{"strconv.ErrSyntax": "invalid syntax", "strconv.ErrRange": "value out of range"}

type nativeFn = func(g *gor, a []any) []any

// goNatives заполняется в init: тела вызывают исполнитель, а он — эту таблицу.
var goNatives map[string]nativeFn

func (m *vm) stub(pkg, name string) types.Type {
	p, err := m.p.imp.Import(pkg)
	if err != nil {
		panic(goFatal(err.Error()))
	}
	return p.Scope().Lookup(name).Type()
}

func (m *vm) newError(s string) any {
	return ifaceV{types.NewPointer(m.stub("errors", "errorString")), &structV{[]any{s}}}
}

func (m *vm) rtErr(format string, a ...any) any {
	return ifaceV{m.stub("runtime", "errorText"), fmt.Sprintf(format, a...)}
}

// wrap оборачивает обычную функцию Go над числами, строками и []string.
func wrap(fn any) nativeFn {
	f := reflect.ValueOf(fn)
	ft := f.Type()
	return func(g *gor, a []any) []any {
		in := make([]reflect.Value, len(a))
		for i, v := range a {
			t := ft.In(i)
			if s, ok := v.(sliceV); ok {
				list := make([]string, s.n)
				for k, x := range s.items() {
					list[k] = x.(string)
				}
				in[i] = reflect.ValueOf(list)
				continue
			}
			in[i] = reflect.ValueOf(v).Convert(t)
		}
		out := f.Call(in)
		res := make([]any, 0, len(out)+1)
		for _, o := range out {
			switch o.Kind() {
			case reflect.String:
				g.m.alloc(o.Len() / 8)
				res = append(res, o.String())
			case reflect.Bool:
				res = append(res, o.Bool())
			case reflect.Float64:
				res = append(res, o.Float())
			case reflect.Slice:
				a := &arrayV{make([]any, o.Len())}
				g.m.alloc(o.Len())
				for i := range a.e {
					a.e[i] = o.Index(i).String()
				}
				res = append(res, sliceV{a, 0, len(a.e), len(a.e)})
			case reflect.Interface:
				res = append(res, g.m.stdError(o.Interface()))
			default:
				res = append(res, o.Int())
			}
		}
		if len(res) == 0 {
			res = append(res, nil)
		}
		return res
	}
}

func (m *vm) stdError(e any) any {
	if e == nil {
		return nil
	}
	var ne *strconv.NumError
	if errors.As(e.(error), &ne) {
		p, _ := m.p.imp.Import("strconv")
		name := "ErrSyntax"
		if errors.Is(ne, strconv.ErrRange) {
			name = "ErrRange"
		}
		return ifaceV{types.NewPointer(m.stub("strconv", "NumError")),
			&structV{[]any{ne.Func, ne.Num, m.pkgVar(p.Scope().Lookup(name)).v}}}
	}
	return m.newError(e.(error).Error())
}

func (g *gor) unwrap(e any) any {
	i, ok := e.(ifaceV)
	if !ok || !hasMethod(i.t, "Unwrap") {
		return nil
	}
	fn := g.bindMethod(i.v, i.t, "Unwrap")
	if fn.sig.Results().Len() != 1 || !types.IsInterface(fn.sig.Results().At(0).Type()) {
		return nil
	}
	return g.call(fn, nil)[0]
}

func errChain(g *gor, e any, f func(ifaceV) bool) bool {
	for n := 0; n < 1000; n++ {
		i, ok := e.(ifaceV)
		if !ok {
			return false
		}
		if f(i) {
			return true
		}
		e = g.unwrap(e)
	}
	return false
}

// sorter сортирует срез на месте: less смотрит в него по индексам.
type sorter struct {
	n    int
	less func(i, j int) bool
	swap func(i, j int)
}

func (s sorter) Len() int           { return s.n }
func (s sorter) Less(i, j int) bool { return s.less(i, j) }
func (s sorter) Swap(i, j int)      { s.swap(i, j) }

// lock — состояние мьютекса: писатель, читатели и очередь.
type lock struct {
	w     bool
	r     int
	queue []func() bool
	gs    []*gor
}

func state[T any](recv any) *T {
	s := recv.(*structV)
	if s.f[0] == nil {
		s.f[0] = new(T)
	}
	return s.f[0].(*T)
}

func (l *lock) wake(m *vm) {
	for len(l.queue) > 0 && l.queue[0]() {
		m.ready = append(m.ready, l.gs[0])
		l.queue, l.gs = l.queue[1:], l.gs[1:]
	}
}

func (l *lock) get(g *gor, try func() bool) {
	g.m.tick()
	if len(l.queue) == 0 && try() {
		return
	}
	l.queue, l.gs = append(l.queue, try), append(l.gs, g)
	g.park()
}

func (l *lock) tryW() bool {
	if l.w || l.r > 0 {
		return false
	}
	l.w = true
	return true
}

func (l *lock) tryR() bool {
	if l.w {
		return false
	}
	l.r++
	return true
}

type group struct {
	n  int
	gs []*gor
}

func (w *group) add(m *vm, n int) {
	if w.n += n; w.n < 0 {
		panic(&goPanic{v: ifaceV{types.Typ[types.String], "sync: negative WaitGroup counter"}})
	}
	if w.n == 0 {
		m.ready = append(m.ready, w.gs...)
		w.gs = nil
	}
}

var void = []any{nil}

func init() {
	n := map[string]nativeFn{}
	goNatives = n
	for name, f := range map[string]any{
		"strings.Contains": strings.Contains, "strings.ContainsRune": strings.ContainsRune, "strings.ContainsAny": strings.ContainsAny,
		"strings.HasPrefix": strings.HasPrefix, "strings.HasSuffix": strings.HasSuffix, "strings.EqualFold": strings.EqualFold,
		"strings.Compare": strings.Compare, "strings.Index": strings.Index, "strings.IndexByte": strings.IndexByte,
		"strings.IndexRune": strings.IndexRune, "strings.LastIndex": strings.LastIndex, "strings.Count": strings.Count,
		"strings.ToUpper": strings.ToUpper, "strings.ToLower": strings.ToLower, "strings.Title": strings.Title, //nolint:staticcheck
		"strings.TrimSpace": strings.TrimSpace, "strings.Trim": strings.Trim, "strings.TrimLeft": strings.TrimLeft,
		"strings.TrimRight": strings.TrimRight, "strings.TrimPrefix": strings.TrimPrefix, "strings.TrimSuffix": strings.TrimSuffix,
		"strings.Split": strings.Split, "strings.SplitN": strings.SplitN, "strings.Fields": strings.Fields, "strings.Cut": strings.Cut,
		"strconv.Itoa": strconv.Itoa, "strconv.Atoi": strconv.Atoi, "strconv.ParseInt": strconv.ParseInt,
		"strconv.ParseFloat": strconv.ParseFloat, "strconv.ParseBool": strconv.ParseBool, "strconv.FormatInt": strconv.FormatInt,
		"strconv.FormatBool": strconv.FormatBool, "strconv.Quote": strconv.Quote,
		"math.Sqrt": math.Sqrt, "math.Cbrt": math.Cbrt, "math.Abs": math.Abs, "math.Floor": math.Floor, "math.Ceil": math.Ceil,
		"math.Trunc": math.Trunc, "math.Round": math.Round, "math.Exp": math.Exp, "math.Log": math.Log, "math.Log2": math.Log2,
		"math.Log10": math.Log10, "math.Sin": math.Sin, "math.Cos": math.Cos, "math.Tan": math.Tan, "math.Atan": math.Atan,
		"math.Atan2": math.Atan2, "math.Pow": math.Pow, "math.Hypot": math.Hypot, "math.Mod": math.Mod, "math.Max": math.Max,
		"math.Min": math.Min, "math.Inf": math.Inf, "math.NaN": math.NaN, "math.IsNaN": math.IsNaN, "math.IsInf": math.IsInf,
		"unicode.IsUpper": unicode.IsUpper, "unicode.IsLower": unicode.IsLower, "unicode.IsLetter": unicode.IsLetter,
		"unicode.IsDigit": unicode.IsDigit, "unicode.IsSpace": unicode.IsSpace, "unicode.IsPunct": unicode.IsPunct,
		"unicode.ToUpper": unicode.ToUpper, "unicode.ToLower": unicode.ToLower,
	} {
		n[name] = wrap(f)
	}
	big := func(name string, size func(a []any) int, f any) {
		w := wrap(f)
		n[name] = func(g *gor, a []any) []any { g.m.alloc(size(a)); return w(g, a) }
	}
	sl := func(v any) int { return len(v.(string)) }
	big("strings.Repeat", func(a []any) int {
		c := a[1].(int64)
		if c < 0 {
			panic(&goPanic{v: ifaceV{types.Typ[types.String], "strings: negative Repeat count"}})
		}
		return int(min(float64(sl(a[0]))*float64(c), goMem+1))
	}, strings.Repeat)
	grow := func(a []any) int {
		if len(a[2].(string)) <= len(a[1].(string)) {
			return sl(a[0]) / 8
		}
		return int(min(float64(sl(a[0])+1)*float64(sl(a[2])+1), goMem+1))
	}
	big("strings.Replace", grow, strings.Replace)
	big("strings.ReplaceAll", grow, strings.ReplaceAll)
	big("strings.Join", func(a []any) int {
		s := a[0].(sliceV)
		t := s.n * sl(a[1])
		for _, x := range s.items() {
			t += sl(x)
		}
		return t
	}, strings.Join)
	n["strings.Map"] = func(g *gor, a []any) []any {
		return one(strings.Map(func(r rune) rune {
			return rune(g.call(a[0].(*funcV), one(int64(r)))[0].(int64))
		}, a[1].(string)))
	}
	put := func(name string, f func(g *gor, b *strings.Builder, a []any) []any) {
		n["(*strings.Builder)."+name] = func(g *gor, a []any) []any {
			if a[0] == nil {
				rtPanic(nilDeref)
			}
			b := state[strings.Builder](a[0])
			before := b.Len()
			out := f(g, b, a[1:])
			g.m.alloc(max(0, b.Len()-before))
			return out
		}
	}
	put("WriteString", func(_ *gor, b *strings.Builder, a []any) []any {
		k, _ := b.WriteString(a[0].(string))
		return []any{int64(k), nil}
	})
	put("WriteByte", func(_ *gor, b *strings.Builder, a []any) []any { b.WriteByte(byte(a[0].(int64))); return void })
	put("WriteRune", func(_ *gor, b *strings.Builder, a []any) []any {
		k, _ := b.WriteRune(rune(a[0].(int64)))
		return []any{int64(k), nil}
	})
	put("String", func(_ *gor, b *strings.Builder, _ []any) []any { return one(b.String()) })
	put("Len", func(_ *gor, b *strings.Builder, _ []any) []any { return one(int64(b.Len())) })
	put("Reset", func(_ *gor, b *strings.Builder, _ []any) []any { b.Reset(); return void })
	put("Grow", func(_ *gor, _ *strings.Builder, _ []any) []any { return void })

	out := func(f func(p *printer, a []any) string) nativeFn {
		return func(g *gor, a []any) []any {
			s := f(&printer{g: g}, a)
			g.m.write(s)
			return []any{int64(len(s)), nil}
		}
	}
	str := func(f func(p *printer, a []any) string) nativeFn {
		return func(g *gor, a []any) []any {
			s := f(&printer{g: g}, a)
			g.m.alloc(len(s) / 8)
			return one(s)
		}
	}
	sprint := func(p *printer, a []any) string { return p.sprint(a[0].(sliceV).items(), false) }
	sprintln := func(p *printer, a []any) string { return p.sprint(a[0].(sliceV).items(), true) }
	sprintf := func(p *printer, a []any) string { return p.sprintf(a[0].(string), a[1].(sliceV).items()) }
	n["fmt.Println"], n["fmt.Print"], n["fmt.Printf"] = out(sprintln), out(sprint), out(sprintf)
	n["fmt.Sprintln"], n["fmt.Sprint"], n["fmt.Sprintf"] = str(sprintln), str(sprint), str(sprintf)
	n["fmt.Errorf"] = func(g *gor, a []any) []any {
		p := &printer{g: g}
		s := sprintf(p, a)
		if p.wrapped == nil {
			return one(g.m.newError(s))
		}
		return one(ifaceV{types.NewPointer(g.m.stub("fmt", "wrapError")), &structV{[]any{s, p.wrapped}}})
	}
	field := func(i int) nativeFn {
		return func(_ *gor, a []any) []any {
			if a[0] == nil {
				rtPanic(nilDeref)
			}
			return one(a[0].(*structV).f[i])
		}
	}
	n["(*fmt.wrapError).Error"], n["(*fmt.wrapError).Unwrap"] = field(0), field(1)
	n["(*errors.errorString).Error"], n["(*strconv.NumError).Unwrap"] = field(0), field(2)
	n["(*strconv.NumError).Error"] = func(g *gor, a []any) []any {
		f := a[0].(*structV).f
		return one("strconv." + f[0].(string) + ": parsing " + strconv.Quote(f[1].(string)) + ": " + (&printer{g: g}).value(f[2], 'v', "", true))
	}
	n["(runtime.errorText).Error"] = func(_ *gor, a []any) []any { return a[:1] }
	n["(runtime.errorText).RuntimeError"] = func(*gor, []any) []any { return void }
	n["runtime.NumGoroutine"] = func(g *gor, _ []any) []any { return one(int64(g.m.count)) }
	n["runtime.Gosched"] = func(g *gor, _ []any) []any { g.yield(); return void }
	n["errors.New"] = func(g *gor, a []any) []any { return one(g.m.newError(a[0].(string))) }
	n["errors.Unwrap"] = func(g *gor, a []any) []any { return one(g.unwrap(a[0])) }
	n["errors.Is"] = func(g *gor, a []any) []any {
		if a[0] == nil || a[1] == nil {
			return one(a[0] == nil && a[1] == nil)
		}
		want := a[1].(ifaceV)
		return one(errChain(g, a[0], func(i ifaceV) bool {
			if types.Identical(i.t, want.t) && types.Comparable(i.t) && equalV(i.v, want.v, i.t) {
				return true
			}
			if !hasMethod(i.t, "Is") {
				return false
			}
			ok, _ := g.call(g.bindMethod(i.v, i.t, "Is"), one(want))[0].(bool)
			return ok
		}))
	}
	n["errors.As"] = func(g *gor, a []any) []any {
		t, ok := a[1].(ifaceV)
		p, isPtr := (*types.Pointer)(nil), false
		if ok {
			p, isPtr = t.t.Underlying().(*types.Pointer)
		}
		if !isPtr || t.v == nil {
			panic(&goPanic{v: ifaceV{types.Typ[types.String], "errors: target must be a non-nil pointer"}})
		}
		return one(errChain(g, a[0], func(i ifaceV) bool {
			if !matches(i, p.Elem()) {
				return false
			}
			if types.IsInterface(p.Elem()) {
				storePtr(t.v, i)
			} else {
				storePtr(t.v, copyV(i.v, i.t))
			}
			return true
		}))
	}

	plain := func(less func(a, b any) bool) nativeFn {
		return func(g *gor, a []any) []any {
			x := a[0].(sliceV).items()
			g.m.steps += len(x)
			sort.SliceStable(x, func(i, j int) bool { return less(x[i], x[j]) })
			return void
		}
	}
	n["sort.Ints"] = plain(func(a, b any) bool { return a.(int64) < b.(int64) })
	n["sort.Float64s"] = plain(func(a, b any) bool { return a.(float64) < b.(float64) })
	n["sort.Strings"] = plain(func(a, b any) bool { return a.(string) < b.(string) })
	n["sort.Slice"] = func(g *gor, a []any) []any {
		i, _ := a[0].(ifaceV)
		s, ok := i.v.(sliceV)
		if !ok {
			panic(&goPanic{v: ifaceV{types.Typ[types.String], "reflect: call of Swapper on non-slice value"}})
		}
		x := s.items()
		sort.Stable(sorter{len(x), func(i, j int) bool {
			return g.call(a[1].(*funcV), []any{int64(i), int64(j)})[0].(bool)
		}, func(i, j int) { x[i], x[j] = x[j], x[i] }})
		return void
	}
	n["sort.SliceStable"] = n["sort.Slice"]
	n["sort.Sort"] = func(g *gor, a []any) []any {
		i, ok := a[0].(ifaceV)
		if !ok {
			rtPanic(nilDeref)
		}
		size, less, swap := g.bindMethod(i.v, i.t, "Len"), g.bindMethod(i.v, i.t, "Less"), g.bindMethod(i.v, i.t, "Swap")
		sort.Stable(sorter{int(g.call(size, nil)[0].(int64)),
			func(x, y int) bool { return g.call(less, []any{int64(x), int64(y)})[0].(bool) },
			func(x, y int) { g.call(swap, []any{int64(x), int64(y)}) }})
		return void
	}
	n["sort.Stable"] = n["sort.Sort"]
	n["sort.Search"] = func(g *gor, a []any) []any {
		return one(int64(sort.Search(int(a[0].(int64)), func(i int) bool { return g.call(a[1].(*funcV), one(int64(i)))[0].(bool) })))
	}
	n["sort.SearchInts"] = func(_ *gor, a []any) []any {
		x := a[0].(sliceV).items()
		return one(int64(sort.Search(len(x), func(i int) bool { return x[i].(int64) >= a[1].(int64) })))
	}

	for _, t := range []string{"Mutex", "RWMutex"} {
		pre := "(*sync." + t + ")."
		n[pre+"Lock"] = func(g *gor, a []any) []any { l := state[lock](a[0]); l.get(g, l.tryW); return void }
		n[pre+"TryLock"] = func(_ *gor, a []any) []any { return one(state[lock](a[0]).tryW()) }
		n[pre+"Unlock"] = func(g *gor, a []any) []any {
			l := state[lock](a[0])
			if !l.w {
				panic(goFatal("fatal error: sync: unlock of unlocked mutex"))
			}
			l.w = false
			l.wake(g.m)
			return void
		}
		n[pre+"RLock"] = func(g *gor, a []any) []any { l := state[lock](a[0]); l.get(g, l.tryR); return void }
		n[pre+"RUnlock"] = func(g *gor, a []any) []any {
			l := state[lock](a[0])
			if l.r--; l.r < 0 {
				panic(goFatal("fatal error: sync: RUnlock of unlocked RWMutex"))
			}
			l.wake(g.m)
			return void
		}
	}
	n["(*sync.WaitGroup).Add"] = func(g *gor, a []any) []any { state[group](a[0]).add(g.m, int(a[1].(int64))); return void }
	n["(*sync.WaitGroup).Done"] = func(g *gor, a []any) []any { state[group](a[0]).add(g.m, -1); return void }
	n["(*sync.WaitGroup).Wait"] = func(g *gor, a []any) []any {
		if w := state[group](a[0]); w.n > 0 {
			w.gs = append(w.gs, g)
			g.park()
		}
		return void
	}
	n["(*sync.WaitGroup).Go"] = func(g *gor, a []any) []any {
		w, f := state[group](a[0]), a[1].(*funcV)
		w.add(g.m, 1)
		g.m.spawn(func(ng *gor) { ng.call(f, nil); w.add(ng.m, -1) }, false)
		return void
	}
	n["(*sync.Once).Do"] = func(g *gor, a []any) []any {
		if o := state[bool](a[0]); !*o {
			*o = true
			g.call(a[1].(*funcV), nil)
		}
		return void
	}

	for _, t := range []struct {
		name string
		typ  types.Type
	}{{"Int64", types.Typ[types.Int64]}, {"Int32", types.Typ[types.Int32]}} {
		pre := "(*sync/atomic." + t.name + ")."
		n[pre+"Add"] = func(_ *gor, a []any) []any {
			s := a[0].(*structV)
			s.f[0] = wrapInt(s.f[0].(int64)+a[1].(int64), t.typ)
			return one(s.f[0])
		}
		n[pre+"Load"] = func(_ *gor, a []any) []any { return one(a[0].(*structV).f[0]) }
		n[pre+"Store"] = func(_ *gor, a []any) []any { a[0].(*structV).f[0] = a[1]; return void }
		n["sync/atomic.Add"+t.name] = func(_ *gor, a []any) []any {
			v := wrapInt(loadPtr(a[0]).(int64)+a[1].(int64), t.typ)
			storePtr(a[0], v)
			return one(v)
		}
		n["sync/atomic.Load"+t.name] = func(_ *gor, a []any) []any { return one(loadPtr(a[0])) }
	}

	dur := func(f func(time.Duration) any) nativeFn {
		return func(_ *gor, a []any) []any { return one(f(time.Duration(a[0].(int64)))) }
	}
	n["(time.Duration).String"] = dur(func(d time.Duration) any { return d.String() })
	n["(time.Duration).Seconds"] = dur(func(d time.Duration) any { return d.Seconds() })
	n["(time.Duration).Minutes"] = dur(func(d time.Duration) any { return d.Minutes() })
	n["(time.Duration).Hours"] = dur(func(d time.Duration) any { return d.Hours() })
	n["(time.Duration).Milliseconds"] = dur(func(d time.Duration) any { return d.Milliseconds() })
	ns := func(v any) int64 { return v.(*structV).f[0].(int64) }
	n["(time.Time).Sub"] = func(_ *gor, a []any) []any { return one(ns(a[0]) - ns(a[1])) }
	n["time.Now"] = func(g *gor, _ []any) []any { return one(&structV{[]any{g.m.now}}) }
	n["time.Since"] = func(g *gor, a []any) []any { return one(g.m.now - ns(a[0])) }
	n["time.Sleep"] = func(g *gor, a []any) []any { g.sleep(a[0].(int64)); return void }
	n["time.After"] = func(g *gor, a []any) []any {
		m := g.m
		c := &chanV{cap: 1, zero: &structV{[]any{int64(0)}}}
		m.after(a[0].(int64), func() { m.trySend(c, &structV{[]any{m.now}}) })
		return one(c)
	}
	n["os.Exit"] = func(_ *gor, a []any) []any { panic(goExit(a[0].(int64))) }
}

// ─── fmt ───

type printer struct {
	g       *gor
	wrapped any
	depth   int
}

func (p *printer) sprint(a []any, ln bool) string {
	var b strings.Builder
	prevStr := true
	for i, v := range a {
		iv, _ := v.(ifaceV)
		_, isStr := iv.v.(string)
		if i > 0 && (ln || !isStr && !prevStr) {
			b.WriteByte(' ')
		}
		prevStr = isStr
		b.WriteString(p.value(v, 'v', "", true))
	}
	if ln {
		b.WriteByte('\n')
	}
	return b.String()
}

func (p *printer) sprintf(f string, args []any) string {
	var b strings.Builder
	k := 0
	for i := 0; i < len(f); {
		if f[i] != '%' {
			j := strings.IndexByte(f[i:], '%')
			if j < 0 {
				j = len(f) - i
			}
			b.WriteString(f[i : i+j])
			i += j
			continue
		}
		i++
		start := i
		for i < len(f) && strings.IndexByte("+-# 0", f[i]) >= 0 {
			i++
		}
		spec := f[start:i]
		number := func() {
			if i < len(f) && f[i] == '*' {
				i++
				if k < len(args) {
					if iv, ok := args[k].(ifaceV); ok {
						if n, ok := iv.v.(int64); ok {
							spec += strconv.Itoa(int(max(-1000, min(1000, n))))
						}
					}
					k++
				}
				return
			}
			s := i
			for i < len(f) && f[i] >= '0' && f[i] <= '9' {
				i++
			}
			if n, err := strconv.Atoi(f[s:i]); err == nil {
				spec += strconv.Itoa(min(n, 1000))
			}
		}
		number()
		if i < len(f) && f[i] == '.' {
			i++
			spec += "."
			number()
		}
		if i >= len(f) {
			b.WriteString("%!(NOVERB)")
			break
		}
		verb, size := rune(f[i]), 1
		for _, r := range f[i:] {
			verb, size = r, len(string(r))
			break
		}
		i += size
		if verb == '%' {
			b.WriteByte('%')
			continue
		}
		if k >= len(args) {
			b.WriteString("%!" + string(verb) + "(MISSING)")
			continue
		}
		v := args[k]
		k++
		if verb == 'w' {
			verb = 'v'
			if p.wrapped == nil {
				p.wrapped = v
			}
		}
		b.WriteString(p.value(v, verb, spec, true))
		if b.Len() > goMem {
			panic(goFatal("программа заняла слишком много памяти"))
		}
	}
	if k < len(args) {
		b.WriteString("%!(EXTRA ")
		for i, v := range args[k:] {
			if i > 0 {
				b.WriteString(", ")
			}
			if iv, ok := v.(ifaceV); ok {
				b.WriteString(typeName(iv.t) + "=")
			}
			b.WriteString(p.value(v, 'v', "", true))
		}
		b.WriteByte(')')
	}
	return b.String()
}

func pad(s, spec string) string { return fmt.Sprintf("%"+strings.Trim(spec, "+# ")+"s", s) }

func (p *printer) value(v any, verb rune, spec string, can bool) string {
	i, ok := v.(ifaceV)
	if !ok {
		switch verb {
		case 'v', 'T':
			if strings.Contains(spec, "#") {
				return "<nil>"
			}
			return pad("<nil>", spec)
		}
		return "%!" + string(verb) + "(<nil>)"
	}
	if verb == 'T' {
		return pad(typeName(i.t), spec)
	}
	return p.format(i.v, i.t, spec, verb, can)
}

func (p *printer) address(v any) string {
	h := uint64(14695981039346656037)
	for _, c := range fmt.Sprintf("%p", v) {
		h = (h ^ uint64(c)) * 1099511628211
	}
	return fmt.Sprintf("0xc000%06x", h&0xfffff8)
}

func nativeOf(v any, t types.Type) any {
	switch x := v.(type) {
	case int64:
		switch t.Underlying().(*types.Basic).Kind() {
		case types.Int32:
			return int32(x)
		case types.Uint8:
			return uint8(x)
		case types.Uint16:
			return uint16(x)
		case types.Uint32:
			return uint32(x)
		case types.Uint, types.Uint64, types.Uintptr:
			return uint64(x)
		case types.Int:
			return int(x)
		}
	case float64:
		if t.Underlying().(*types.Basic).Kind() == types.Float32 {
			return float32(x)
		}
	}
	return v
}

// format печатает значение v типа t; can — разрешено ли звать Error и String.
func (p *printer) format(v any, t types.Type, spec string, verb rune, can bool) string {
	p.g.m.tick()
	if p.depth++; p.depth > 200 {
		panic(goFatal("stack overflow: слишком глубокая структура"))
	}
	defer func() { p.depth-- }()
	if types.IsInterface(t) {
		return p.value(v, verb, spec, can)
	}
	sharp := strings.Contains(spec, "#") && verb == 'v'
	plus := strings.Contains(spec, "+") && verb == 'v'
	_, isPtr := t.Underlying().(*types.Pointer)
	if can && !sharp && strings.ContainsRune("vsqxX", verb) {
		for _, name := range []string{"Error", "String"} {
			if !hasMethod(t, name) {
				continue
			}
			if isPtr && v == nil {
				return pad("<nil>", spec)
			}
			fn := p.g.bindMethod(v, t, name)
			if fn.sig.Params().Len() == 0 && fn.sig.Results().Len() == 1 && binfo(fn.sig.Results().At(0).Type())&types.IsString != 0 {
				s := p.g.call(fn, nil)[0].(string)
				return fmt.Sprintf("%"+strings.ReplaceAll(spec, "+", "")+string(verb), s)
			}
		}
	}
	list := func(items []any, et types.Type, open, sep, shut string) string {
		parts := make([]string, len(items))
		for i, x := range items {
			parts[i] = p.format(x, et, spec, verb, can)
		}
		return open + strings.Join(parts, sep) + shut
	}
	switch u := t.Underlying().(type) {
	case *types.Basic:
		x := nativeOf(v, t)
		if sharp {
			if _, named := t.(*types.Named); named && u.Info()&types.IsNumeric == 0 {
				return fmt.Sprintf("%#v", x)
			}
			if u.Kind() == types.Uint || u.Kind() == types.Uint64 {
				return fmt.Sprintf("%#v", x)
			}
		}
		s := fmt.Sprintf("%"+spec+string(verb), x)
		if strings.HasPrefix(s, "%!") {
			s = strings.Replace(s, reflect.TypeOf(x).String()+"=", typeName(t)+"=", 1)
		}
		return s
	case *types.Struct:
		s := v.(*structV)
		parts := make([]string, len(s.f))
		for i, x := range s.f {
			f := u.Field(i)
			parts[i] = p.format(x, f.Type(), spec, verb, can && f.Exported())
			if plus || sharp {
				parts[i] = f.Name() + ":" + parts[i]
			}
		}
		if sharp {
			return typeName(t) + "{" + strings.Join(parts, ", ") + "}"
		}
		return "{" + strings.Join(parts, " ") + "}"
	case *types.Array:
		if sharp {
			return list(v.(*arrayV).e, u.Elem(), typeName(t)+"{", ", ", "}")
		}
		return list(v.(*arrayV).e, u.Elem(), "[", " ", "]")
	case *types.Slice:
		s := v.(sliceV)
		if b, ok := u.Elem().Underlying().(*types.Basic); ok && b.Kind() == types.Byte && strings.ContainsRune("sqxX", verb) {
			raw := make([]byte, s.n)
			for i, x := range s.items() {
				raw[i] = byte(x.(int64))
			}
			return fmt.Sprintf("%"+spec+string(verb), raw)
		}
		if sharp {
			if s.a == nil {
				return typeName(t) + "(nil)"
			}
			return list(s.items(), u.Elem(), typeName(t)+"{", ", ", "}")
		}
		return list(s.items(), u.Elem(), "[", " ", "]")
	case *types.Map:
		m := v.(*mapV)
		if m == nil {
			if sharp {
				return typeName(t) + "(nil)"
			}
			return "map[]"
		}
		var idx []int
		for i := range m.keys {
			if !m.dead[i] {
				idx = append(idx, i)
			}
		}
		sort.SliceStable(idx, func(a, b int) bool { return keyLess(m.keys[idx[a]], m.keys[idx[b]]) })
		parts := make([]string, len(idx))
		for i, k := range idx {
			parts[i] = p.format(m.keys[k], u.Key(), spec, verb, can) + ":" + p.format(m.vals[k], u.Elem(), spec, verb, can)
		}
		if sharp {
			return typeName(t) + "{" + strings.Join(parts, ", ") + "}"
		}
		return "map[" + strings.Join(parts, " ") + "]"
	case *types.Pointer:
		if v == nil {
			if sharp {
				return "(" + typeName(t) + ")(nil)"
			}
			return pad("<nil>", spec)
		}
		if p.depth == 1 && verb != 'p' {
			switch u.Elem().Underlying().(type) {
			case *types.Struct, *types.Array, *types.Slice, *types.Map:
				return "&" + p.format(loadPtr(v), u.Elem(), spec, verb, can)
			}
		}
		if x, ok := v.(ptrV); ok {
			v = x.obj
		}
		return pad(p.address(v), spec)
	}
	if isNil(v) {
		if sharp {
			return "(" + typeName(t) + ")(nil)"
		}
		return pad("<nil>", spec)
	}
	return pad(p.address(v), spec)
}

func keyLess(a, b any) bool {
	if x, ok := a.(ifaceV); ok {
		if y, ok := b.(ifaceV); ok {
			return keyLess(x.v, y.v)
		}
		return false
	}
	switch x := a.(type) {
	case int64:
		y, ok := b.(int64)
		return ok && x < y
	case float64:
		y, ok := b.(float64)
		return ok && x < y
	case string:
		y, ok := b.(string)
		return ok && x < y
	case bool:
		y, ok := b.(bool)
		return ok && !x && y
	case *structV:
		y := b.(*structV)
		for i := range x.f {
			if keyLess(x.f[i], y.f[i]) {
				return true
			}
			if keyLess(y.f[i], x.f[i]) {
				return false
			}
		}
	case *arrayV:
		y := b.(*arrayV)
		for i := range x.e {
			if keyLess(x.e[i], y.e[i]) {
				return true
			}
			if keyLess(y.e[i], x.e[i]) {
				return false
			}
		}
	}
	return false
}
