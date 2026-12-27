package api

import "net/http"

// Match — для gate.Native: этот запрос обслуживает чистый Go.
func (a *API) Match(r *http.Request) bool {
	return Handles(r.Method, r.URL.Path)
}
