package courses

import (
	"math"
	"sort"
)

const (
	day = 86400
	// SolutionLevel — «подсказка», открывающая решение.
	SolutionLevel = 99
)

var intervals = []float64{1, 3, 7, 21, 60}

// Entry — прогресс одного задания.
type Entry struct {
	XP    int     `json:"xp"`
	Box   int     `json:"box"`
	Due   float64 `json:"due"`
	Tries int     `json:"tries"`
	Hints int     `json:"hints"`
	Done  bool    `json:"done"`
}

// State — прогресс курса; формат общий с Python-версией.
type State struct {
	Items  map[string]*Entry `json:"items"`
	Drafts map[string]string `json:"drafts"`
	Lesson string            `json:"lesson"`
}

// Fix заполняет отсутствующие части после чтения из базы.
func (s *State) Fix() *State {
	if s.Items == nil {
		s.Items = map[string]*Entry{}
	}
	if s.Drafts == nil {
		s.Drafts = map[string]string{}
	}
	return s
}

func (s *State) entry(id string) *Entry {
	e := s.Items[id]
	if e == nil {
		e = &Entry{}
		s.Items[id] = e
	}
	return e
}

// NoteHint запоминает самый высокий открытый уровень подсказки.
func (s *State) NoteHint(id string, level int) {
	e := s.entry(id)
	e.Hints = max(e.Hints, level)
}

// Reward — полная награда за самостоятельное решение, четверть за подсмотренное.
func Reward(xp, tries, hints int) int {
	if hints >= SolutionLevel {
		return max(1, xp/4)
	}
	k := math.Max(0.4, 1-0.2*float64(hints)-0.1*float64(min(tries, 3)))
	return max(1, int(math.RoundToEven(float64(xp)*k)))
}

// Record записывает попытку и возвращает начисленный XP (один раз за задание).
func (s *State) Record(id string, ok bool, xp int, now float64) int {
	e := s.entry(id)
	if !ok {
		e.Tries++
		if e.Done {
			e.Box, e.Due = 0, now+day
		}
		return 0
	}
	clean := e.Hints == 0 && e.Tries == 0
	gained := 0
	if !e.Done {
		gained = Reward(xp, e.Tries, e.Hints)
		e.XP, e.Done, e.Box = gained, true, 0
		if clean {
			e.Box = 1
		}
	} else if now >= e.Due {
		if clean {
			e.Box = min(e.Box+1, len(intervals)-1)
		} else {
			e.Box = 0
		}
	}
	e.Box = max(0, min(e.Box, len(intervals)-1))
	e.Due = now + intervals[e.Box]*day
	e.Tries, e.Hints = 0, 0
	return gained
}

// Forget — не повторять: шаг проекта уже сделан, файл написан.
func (s *State) Forget(id string) { s.entry(id).Due += 3650 * day }

// Due — что пора повторить, самые просроченные первыми.
func (s *State) Due(now float64) []string {
	out := []string{}
	for k, e := range s.Items {
		if e.Done && e.Due <= now {
			out = append(out, k)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := s.Items[out[i]].Due, s.Items[out[j]].Due
		return a < b || a == b && out[i] < out[j]
	})
	return out
}

// Score — сумма XP курса.
func (s *State) Score() int {
	n := 0
	for _, e := range s.Items {
		n += e.XP
	}
	return n
}

// Done — решённые задания по алфавиту.
func (s *State) Done() []string {
	out := []string{}
	for k, e := range s.Items {
		if e.Done {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}
