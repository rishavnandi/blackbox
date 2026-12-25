package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRecordingAPI(t *testing.T) {
	s, e := openStore(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer s.close()
	ctx := context.Background()
	s.saveHost(ctx, Host{ID: "first", Status: "up"})
	s.saveJournal(ctx, JournalEntry{HostID: "first", Message: "secret-message"})
	s.saveMetric(ctx, &Metric{HostID: "first", CapturedAt: time.Now().UTC().Format(time.RFC3339), CPUPercent: 45})
	ai := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "secret-message") || !strings.Contains(string(body), "cpu_percent") {
			t.Error("context filtering failed")
		}
		sendJSON(w, 200, record{"answer": "OK"})
	}))
	defer ai.Close()
	h := NewServer(Config{Token: "test", AIURL: ai.URL}, s, nil)
	for _, tc := range []struct {
		method, path, token, body, want string
		status                          int
	}{
		{"GET", "/api/v1/summary", "", "", "required", 401},
		{"GET", "/api/v1/summary", "test", "", "hosts_up\":1", 200},
		{"GET", "/api/v1/metrics?host=first&range=24h", "test", "", "cpu_percent\":45", 200},
		{"GET", "/api/v1/metrics?host=second", "test", "", "[]", 200},
		{"POST", "/api/v1/ai/ask", "test", `{"question":"test","context":"secret-message"}`, "OK", 200},
		{"POST", "/api/v1/ingest", "test", `{"host":{"id":"remote-b","name":"b"}}`, "true", 200},
		{"GET", "/api/v1/hosts", "test", "", "remote-b", 200},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req.Header.Set("Authorization", "Bearer "+tc.token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.want) {
			t.Error(tc.path, w.Code, w.Body.String())
		}
	}
}

func TestAssistantGGUFProxyAndCloudConsent(t *testing.T) {
	type seenRequest struct {
		method string
		path   string
		body   string
	}
	seen := make(chan seenRequest, 8)
	ai := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		seen <- seenRequest{method: r.Method, path: r.URL.RequestURI(), body: string(body)}
		sendJSON(w, 200, record{"status": "ok"})
	}))
	defer ai.Close()
	s, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	h := NewServer(Config{Token: "test", AIURL: ai.URL}, s, nil)
	request := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer test")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	if w := request("GET", "/api/v1/ai/gguf/search?q=qwen3", ""); w.Code != 200 {
		t.Fatalf("search proxy status = %d: %s", w.Code, w.Body.String())
	}
	if w := request("GET", "/api/v1/ai/gguf/status", ""); w.Code != 200 {
		t.Fatalf("status proxy status = %d: %s", w.Code, w.Body.String())
	}
	if w := request("POST", "/api/v1/ai/gguf/import", `{"url":"https://huggingface.co/acme/model/resolve/main/model.gguf","name":"acme-model"}`); w.Code != 200 {
		t.Fatalf("import proxy status = %d: %s", w.Code, w.Body.String())
	}
	if w := request("POST", "/api/v1/ai/ask", `{"question":"hello","model":"opencode/mimo-v2.6-flash-free","cloud_opt_in":true}`); w.Code != 200 {
		t.Fatalf("ask proxy status = %d: %s", w.Code, w.Body.String())
	}
	want := []seenRequest{
		{method: "GET", path: "/gguf/search?q=qwen3"},
		{method: "GET", path: "/gguf/status"},
		{method: "POST", path: "/gguf/import", body: `{"name":"acme-model","url":"https://huggingface.co/acme/model/resolve/main/model.gguf"}`},
	}
	for _, expected := range want {
		got := <-seen
		if got.method != expected.method || got.path != expected.path || (expected.body != "" && got.body != expected.body) {
			t.Fatalf("assistant proxy mismatch: got %#v, want %#v", got, expected)
		}
	}
	ask := <-seen
	if ask.method != "POST" || ask.path != "/ask" || !strings.Contains(ask.body, `"cloud_opt_in":true`) {
		t.Fatalf("cloud opt-in was not forwarded: %#v", ask)
	}
}

func TestProbeRecovery(t *testing.T) {
	s, e := openStore(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer s.close()
	for _, status := range []string{"up", "down", "down", "up"} {
		if e := s.trackProbe(context.Background(), Probe{ID: "p", HostID: "h", Status: status, CheckedAt: time.Now().Format(time.RFC3339Nano)}); e != nil {
			t.Fatal(e)
		}
	}
	var n int
	if e := s.db.QueryRow("SELECT count(*) FROM incidents WHERE status='resolved'").Scan(&n); e != nil || n != 1 {
		t.Fatal(n, e)
	}
}
