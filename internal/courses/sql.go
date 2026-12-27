package courses

import (
	"context"
	"database/sql"
	"encoding/hex"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	_ "modernc.org/sqlite" // драйвер SQLite без CGO
)

const (
	maxRows   = 200
	timeLimit = 3 * time.Second
)

type sqlResult struct {
	cols    []string
	rows    [][]any
	more    bool
	changed int64
}

type sqlStand struct {
	db  *sql.DB
	con *sql.Conn
}

func openStand(ctx context.Context) (*sqlStand, error) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	con, err := db.Conn(ctx)
	if err != nil {
		db.Close()
		return nil, err
	}
	s := &sqlStand{db, con}
	for _, q := range []string{sqlSchema, "PRAGMA foreign_keys = ON", "PRAGMA max_page_count = 8192"} {
		if _, err := con.ExecContext(ctx, q); err != nil {
			s.close()
			return nil, err
		}
	}
	return s, nil
}

func (s *sqlStand) close() { s.con.Close(); s.db.Close() }

// splitSQL делит скрипт по «;», не ломая строки, комментарии и тела триггеров.
func splitSQL(text string) []string {
	var out []string
	start, depth, trigger := 0, 0, false
	var words []string
	add := func(end int) {
		if s := text[start:end]; bareSQL(s) != "" {
			out = append(out, s)
		}
		start, depth, trigger, words = end, 0, false, nil
	}
	for i := 0; i < len(text); {
		ch := text[i]
		switch {
		case ch == '\'' || ch == '"' || ch == '`':
			i++
			for i < len(text) && text[i] != ch {
				i++
			}
			i++
		case ch == '[':
			for i < len(text) && text[i] != ']' {
				i++
			}
			i++
		case strings.HasPrefix(text[i:], "--"):
			for i < len(text) && text[i] != '\n' {
				i++
			}
		case strings.HasPrefix(text[i:], "/*"):
			if e := strings.Index(text[i+2:], "*/"); e >= 0 {
				i += e + 4
			} else {
				i = len(text)
			}
		case ch == ';':
			i++
			if !trigger || depth == 0 {
				add(i)
			}
		case ch == '_' || ch|32 >= 'a' && ch|32 <= 'z':
			j := i
			for j < len(text) && (text[j] == '_' || text[j]|32 >= 'a' && text[j]|32 <= 'z' || text[j] >= '0' && text[j] <= '9') {
				j++
			}
			w := strings.ToUpper(text[i:j])
			if len(words) < 4 {
				words = append(words, w)
				if w == "TRIGGER" && words[0] == "CREATE" {
					trigger = true
				}
			}
			if trigger {
				switch w {
				case "BEGIN", "CASE":
					depth++
				case "END":
					depth--
				}
			}
			i = j
		default:
			i++
		}
	}
	if start < len(text) {
		add(len(text))
	}
	return out
}

var sqlNoise = regexp.MustCompile(`(?s)--[^\n]*|/\*.*?(?:\*/|$)`)

// bareSQL — текст без комментариев и пустых «;».
func bareSQL(s string) string {
	return strings.Trim(sqlNoise.ReplaceAllString(s, " "), " ;\t\r\n")
}

var (
	sqlExplain = regexp.MustCompile(`(?i)^explain(\s+query\s+plan)?\s+`)
	sqlDenied  = regexp.MustCompile(`(?i)^(attach|detach)\b|^vacuum\b.*\binto\b|\bload_extension\s*\(|^pragma\s+(\w+\s*\.\s*)?["'\[` + "`" + `]?(max_page_count|page_size|temp_store_directory|data_store_directory|cache_size|mmap_size)["'\]` + "`" + `]?\s*[=(]`)
	sqlQuery   = regexp.MustCompile(`(?i)^(select|with|values|pragma|explain)\b|\breturning\b`)
	sqlChange  = regexp.MustCompile(`(?i)^(insert|update|delete|replace)\b|^with\b`)
)

func sqlErr(err error) string {
	msg := err.Error()
	msg = strings.TrimPrefix(msg, "SQL logic error: ")
	msg = strings.TrimPrefix(msg, "constraint failed: ")
	if i := strings.LastIndex(msg, " ("); i > 0 && strings.HasSuffix(msg, ")") {
		if _, e := strconv.Atoi(msg[i+2 : len(msg)-1]); e == nil {
			msg = msg[:i]
		}
	}
	return "SQL: " + msg
}

func (s *sqlStand) run(text string) (results []sqlResult, failure string) {
	ctx, cancel := context.WithTimeout(context.Background(), timeLimit)
	defer cancel()
	fail := func(err error) string {
		if ctx.Err() != nil {
			return "Запрос остановлен: выполнялся дольше 3 секунд (нет условия соединения?)"
		}
		return sqlErr(err)
	}
	for _, stmt := range splitSQL(text) {
		bare := bareSQL(stmt)
		if sqlDenied.MatchString(sqlExplain.ReplaceAllString(strings.ReplaceAll(bare, "\n", " "), "")) {
			return results, "SQL: not authorized"
		}
		if !sqlQuery.MatchString(bare) || sqlChange.MatchString(bare) && !returnsRows(bare) {
			r, err := s.con.ExecContext(ctx, stmt)
			if err != nil {
				return results, fail(err)
			}
			if sqlChange.MatchString(bare) {
				n, _ := r.RowsAffected()
				results = append(results, sqlResult{changed: n})
			}
			continue
		}
		rs, err := s.con.QueryContext(ctx, stmt)
		if err != nil {
			return results, fail(err)
		}
		cols, _ := rs.Columns()
		res := sqlResult{cols: cols}
		for rs.Next() {
			if len(res.rows) == maxRows {
				res.more = true
				break
			}
			vals, ptrs := make([]any, len(cols)), make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rs.Scan(ptrs...); err != nil {
				rs.Close()
				return results, fail(err)
			}
			res.rows = append(res.rows, vals)
		}
		err = rs.Err()
		rs.Close()
		if err != nil {
			return results, fail(err)
		}
		if len(cols) > 0 {
			results = append(results, res)
		}
	}
	return results, ""
}

var sqlMain = regexp.MustCompile(`(?i)\b(insert|update|delete|replace)\s+(or\s+\w+\s+)?(into|from|\w+\s+set)\b`)

// returnsRows — WITH … SELECT и запросы с RETURNING отдают таблицу.
func returnsRows(bare string) bool {
	low := strings.ToLower(bare)
	if regexp.MustCompile(`\breturning\b`).MatchString(low) {
		return true
	}
	return strings.HasPrefix(low, "with") && !sqlMain.MatchString(bare)
}

func pyFloat(f float64) string {
	if f == math.Trunc(f) && math.Abs(f) < 1e16 {
		return strconv.FormatFloat(f, 'f', 1, 64)
	}
	if a := math.Abs(f); a >= 1e16 || a < 1e-4 {
		return strconv.FormatFloat(f, 'e', -1, 64)
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

func sqlCell(v any) string {
	switch x := v.(type) {
	case nil:
		return "NULL"
	case []byte:
		return "x'" + hex.EncodeToString(x) + "'"
	case float64:
		return pyFloat(x)
	case time.Time:
		return x.Format("2006-01-02 15:04:05")
	}
	return fmt.Sprint(v)
}

func padRight(s string, w int) string {
	if n := utf8.RuneCountInString(s); n < w {
		return s + strings.Repeat(" ", w-n)
	}
	return s
}

func cutRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func formatSQL(results []sqlResult) string {
	var parts []string
	for _, r := range results {
		if r.cols == nil {
			parts = append(parts, fmt.Sprintf("OK, изменено строк: %d", r.changed))
			continue
		}
		cells := [][]string{r.cols}
		for _, row := range r.rows {
			line := make([]string, len(row))
			for i, v := range row {
				line[i] = sqlCell(v)
			}
			cells = append(cells, line)
		}
		w := make([]int, len(r.cols))
		for _, line := range cells {
			for i, c := range line {
				w[i] = min(40, max(w[i], utf8.RuneCountInString(c)))
			}
		}
		var lines []string
		for k, line := range cells {
			out := make([]string, len(line))
			for i, c := range line {
				out[i] = padRight(cutRunes(c, 40), w[i])
			}
			lines = append(lines, strings.TrimRight(strings.Join(out, " │ "), " "))
			if k == 0 {
				for i := range out {
					out[i] = strings.Repeat("─", w[i])
				}
				lines = append(lines, strings.Join(out, "─┼─"))
			}
		}
		tail := ""
		if r.more {
			tail = " (показаны первые)"
		}
		parts = append(parts, strings.Join(lines, "\n")+fmt.Sprintf("\n(%d строк%s)", len(r.rows), tail))
	}
	return strings.Join(parts, "\n\n")
}

// rowKey — строка для сравнения: 1 и 1.0 равны, как в Python.
func rowKey(row []any) string {
	var b strings.Builder
	for _, v := range row {
		switch x := v.(type) {
		case float64:
			fmt.Fprintf(&b, "n%s|", strconv.FormatFloat(math.Round(x*1e6)/1e6, 'g', -1, 64))
		case int64:
			fmt.Fprintf(&b, "n%s|", strconv.FormatFloat(float64(x), 'g', -1, 64))
		case string:
			fmt.Fprintf(&b, "s%q|", x)
		default:
			fmt.Fprintf(&b, "%T%s|", v, sqlCell(v))
		}
	}
	return b.String()
}

func rowKeys(rows [][]any) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = rowKey(r)
	}
	return out
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func lastTable(rs []sqlResult) *sqlResult {
	for i := len(rs) - 1; i >= 0; i-- {
		if rs[i].cols != nil {
			return &rs[i]
		}
	}
	return nil
}

func compareTables(mine, want *sqlResult, ordered bool) string {
	if want == nil {
		return ""
	}
	if mine == nil {
		return "Запрос не вернул таблицу: нужен SELECT."
	}
	if len(mine.cols) != len(want.cols) {
		return fmt.Sprintf("Столбцов %d, а нужно %d: %s", len(mine.cols), len(want.cols), strings.Join(want.cols, ", "))
	}
	a, b := rowKeys(mine.rows), rowKeys(want.rows)
	if len(a) != len(b) {
		return fmt.Sprintf("Строк получилось %d, а ожидается %d.", len(a), len(b))
	}
	if equalStrings(a, b) {
		return ""
	}
	sort.Strings(a)
	sort.Strings(b)
	if equalStrings(a, b) {
		if ordered {
			return "Строки верные, но порядок не тот: проверь ORDER BY."
		}
		return ""
	}
	return "Число строк верное, но значения отличаются. Проверь столбцы, условия и порядок полей."
}

func runSQL(code string, task *Item) (Result, error) {
	ctx := context.Background()
	con, err := openStand(ctx)
	if err != nil {
		return Result{}, err
	}
	defer con.close()
	results, failure := con.run(code)
	res := Result{Output: formatSQL(results), Error: failure}
	if failure != "" || task == nil {
		return res, nil
	}
	ref, err := openStand(ctx)
	if err != nil {
		return Result{}, err
	}
	defer ref.close()
	want, refErr := ref.run(task.Solution)
	if refErr != "" {
		return Result{}, fmt.Errorf("эталон %s: %s", task.ID, refErr)
	}
	if task.Check != "" {
		mine, bad := con.run(task.Check)
		wantC, _ := ref.run(task.Check)
		if bad != "" {
			res.Message = "База не в том состоянии: " + bad
			return res, nil
		}
		for i := 0; i < min(len(mine), len(wantC)); i++ {
			b := wantC[i]
			if b.cols != nil && !(equalStrings(mine[i].cols, b.cols) && equalStrings(rowKeys(mine[i].rows), rowKeys(b.rows))) {
				res.Message = "Состояние базы отличается от ожидаемого:\n" + formatSQL([]sqlResult{b})
				return res, nil
			}
		}
	} else if why := compareTables(lastTable(results), lastTable(want),
		strings.Contains(strings.ToLower(task.Solution), "order by")); why != "" {
		res.Message = why
		return res, nil
	}
	res.OK = true
	return res, nil
}
