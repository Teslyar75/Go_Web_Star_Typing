package api

import "testing"

func TestSlidesJPEG(t *testing.T) {
	ok := []byte{0xff, 0xd8, 0xff, 0xd9}
	if !slidesJPEG(ok) {
		t.Fatal("valid jpeg rejected")
	}
	if slidesJPEG([]byte{0xff, 0xd8, 0xff, 0x00}) {
		t.Fatal("truncated jpeg accepted")
	}
	if slidesJPEG([]byte("not-a-jpeg")) {
		t.Fatal("non-jpeg accepted")
	}
}

func TestTTSCacheKeyStable(t *testing.T) {
	a := ttsCacheKey("Hello", "en-US-AriaNeural", 1)
	b := ttsCacheKey("Hello", "en-US-AriaNeural", 1)
	if a == "" || a != b {
		t.Fatalf("cache key %q %q", a, b)
	}
	if ttsCacheKey("Hello", "en-US-AriaNeural", 1.2) == a {
		t.Fatal("rate must change cache key")
	}
}

func TestImpSafePath(t *testing.T) {
	if _, err := impSafe("../secret"); err == nil {
		t.Fatal("parent path accepted")
	}
	got, err := impSafe("pilots/a/profile.json")
	if err != nil || got != "pilots/a/profile.json" {
		t.Fatalf("got %q %v", got, err)
	}
}

func TestDocsWords(t *testing.T) {
	if docsWords("  one two  ") != 2 {
		t.Fatal(docsWords("  one two  "))
	}
	if docsWords("   ") != 0 {
		t.Fatal("empty")
	}
}
