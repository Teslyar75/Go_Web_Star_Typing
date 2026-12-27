package textproc

import "testing"

func TestProcessBasic(t *testing.T) {
	got := Process("Hello, World!", nil)
	if got != "hello world" {
		t.Fatalf("%q", got)
	}
}

func TestSegment(t *testing.T) {
	s := Segment("Hello. World!\n\nNext para.", "en")
	if len(s.Paragraphs) != 2 || len(s.Sentences) < 2 {
		t.Fatalf("%+v", s)
	}
}

func TestPrepareGlue(t *testing.T) {
	got, fixes := Prepare("Distastethis and 1984was", nil)
	if len(fixes) == 0 || got != Process("Distastethis and 1984was", nil) {
		t.Fatalf("%q %v", got, fixes)
	}
	if got, fixes := Prepare("Distastethis", map[string]bool{"glue": false}); got != "distastethis" || len(fixes) != 0 {
		t.Fatalf("%q %v", got, fixes)
	}
	if got := dehyphenate("nine-\nteenth"); got != "nineteenth" {
		t.Fatalf("%q", got)
	}
}
