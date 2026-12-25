package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGate(t *testing.T) {
	h := handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	for _, p := range []struct {
		method, path string
		want         int
	}{{"GET", "/events", 200}, {"GET", "/containers/json?all=1", 200}, {"GET", "/containers/abcdef123456/stats", 200}, {"POST", "/containers/create", 403}, {"GET", "/containers/abcdef123456/archive", 403}, {"GET", "/containers/abcdef123456/json", 403}, {"GET", "/containers/../secrets", 403}} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(p.method, p.path, nil))
		if w.Code != p.want {
			t.Error(p, w.Code)
		}
	}
}
