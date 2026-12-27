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
