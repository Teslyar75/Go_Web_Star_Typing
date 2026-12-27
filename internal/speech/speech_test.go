package speech

import "testing"

func TestScore(t *testing.T) {
	if s, m := ScoreSentence("I like green apples", "I like green apples", "apples"); s != 100 || len(m) != 4 {
		t.Fatal(s, m)
	}
	if s, _, h := ScoreBest("good morning", []string{"bad", "good morning"}, ""); s != 100 || h != "good morning" {
		t.Fatal(s, h)
	}
	if ScoreWord("house", []string{"house"}, nil) != 100 || ScoreWord("house", []string{"xyz"}, nil) > 50 {
		t.Fatal("word")
	}
	if _, c := Verdict(90); c != "green" {
		t.Fatal(c)
	}
	if s, _ := LangSentence("Das ist ein Haus", "das ist ein haus", "de"); s != 100 {
		t.Fatal(s)
	}
	if s, _ := LangWord("Haus", []string{"haus"}, "de"); s != 100 {
		t.Fatal(s)
	}
	if FoldKey("Café") != FoldKey("cafe") {
		t.Fatal(FoldKey("Café"))
	}
}
