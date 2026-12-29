package gate

import "testing"

func TestAppOrigins(t *testing.T) {
	const page = "https://teslyar75.github.io"
	g, _ := gate(true)
	g.AppOrigins = []string{page}
	ask := func(origin string) (int, string) {
		w := call(g, "OPTIONS", "/api/v1/auth/register", "", "Origin", origin, "Access-Control-Request-Method", "POST")
		return w.Code, w.Header().Get("Access-Control-Allow-Origin")
	}
	if code, allow := ask(page); code != 204 || allow != page {
		t.Fatalf("наша страница: %d %q", code, allow)
	}
	if _, allow := ask("https://evil.example"); allow != "" {
		t.Fatalf("чужая страница получила доступ: %q", allow)
	}
	if w := call(g, "GET", "/api/v1/auth/info", "", "Origin", page); w.Header().Get("Access-Control-Allow-Origin") != page {
		t.Fatal("ответ нашей странице без разрешения")
	}
}
