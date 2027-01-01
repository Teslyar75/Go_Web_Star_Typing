package api

import (
	"testing"
	"time"
)

func TestPlanetEnergyComesFromStudy(t *testing.T) {
	day := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	s := planetRead("")
	s.settle(1000, day) // баллы до первого захода не считаются
	if s.Energy != 2 || s.toNext(1000) != 50 {
		t.Fatal(s.Energy, s.toNext(1000))
	}
	s.settle(1060, day)
	if s.Energy != 3 || s.toNext(1060) != 40 {
		t.Fatal("50 баллов — одна энергия, остаток копится", s.Energy, s.toNext(1060))
	}
	s.settle(3000, day)
	if s.Energy != 5 || s.toNext(3000) != 0 {
		t.Fatal("не больше трёх за день", s.Energy, s.toNext(3000))
	}
	s.Energy = 0
	s.settle(3040, day)
	if s.Energy != 0 {
		t.Fatal("сверх нормы сегодня не начисляется")
	}
	s.settle(3090, day.AddDate(0, 0, 1))
	if s.Energy != 1 {
		t.Fatal("назавтра счёт новый", s.Energy)
	}
}

func TestPlanetWorldFollowsTheBook(t *testing.T) {
	for title, want := range map[string]string{"Дюна": "desert", "Гарри Поттер и тайная комната": "towers", "Остров сокровищ": "ocean", "Полесье": "desert", "В лесу": "jungle"} {
		if got, _ := planetWorld([]string{"Учебник", title}); got != want {
			t.Error(title, got, want)
		}
	}
}
