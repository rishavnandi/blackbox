package main

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

type serviceAPI struct {
	cfg Config
	s   *Store
}
type record map[string]any

func NewServer(cfg Config, s *Store, _ *Collector) http.Handler {
	a := serviceAPI{cfg, s}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { sendJSON(w, 200, record{"status": "ok"}) })
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if key := os.Getenv("BLACKBOX_RECEIVE_KEY"); len(key) >= 32 && r.Method == "POST" && r.URL.Path == "/api/v1/ingest" && subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+key)) == 1 {
			r.Body = http.MaxBytesReader(w, r.Body, 262144)
			a.ingest(w, r)
			return
		}
		if cfg.Token == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+cfg.Token)) != 1 {
			sendJSON(w, 401, record{"error": "Recorder token required"})
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 262144)
		route := strings.TrimPrefix(r.URL.Path, "/api/v1/")
		if strings.HasPrefix(route, "ai/") {
			a.assistant(w, r, route)
			return
		}
		if route == "ingest" && r.Method == "POST" {
			a.ingest(w, r)
			return
		}
		if r.Method != "GET" {
			sendJSON(w, 405, record{"error": "Read only"})
			return
		}
		if route == "summary" {
			sendJSON(w, 200, a.summary(r.Context()))
			return
		}
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		if limit < 1 || limit > 10000 {
			limit = 500
		}
		if route == "history" {
			route = "changes"
		}
		if _, ok := ordering[route]; !ok {
			sendJSON(w, 404, record{"error": "Unknown recording"})
			return
		}
		query := r.URL.Query()
		host := query.Get("host_id")
		if host == "" {
			host = query.Get("host")
		}
		since := query.Get("since")
		if route == "metrics" && query.Get("range") != "" {
			since = map[string]string{"24h": "24h", "6h": "6h", "7d": "168h"}[query.Get("range")]
			if since != "" {
				d, _ := time.ParseDuration(since)
				since = time.Now().UTC().Add(-d).Format(time.RFC3339)
				if query.Get("limit") == "" {
					limit = 1200
				}
			}
		}
		rows, err := a.rows(r.Context(), route, host, since, limit)
		if err != nil {
			sendJSON(w, 500, record{"error": "Could not load recording"})
			return
		}
		sendJSON(w, 200, record{"items": rows})
	})
	mux.Handle("/", http.FileServer(http.Dir("./web")))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; object-src 'none'; frame-ancestors 'none'; base-uri 'none'")
		mux.ServeHTTP(w, r)
	})
}
func sendJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

var ordering = map[string]string{"hosts": "last_seen", "metrics": "captured_at", "changes": "created_at", "incidents": "started_at", "journal": "timestamp", "containers": "updated_at", "alerts": "triggered_at", "probes": "checked_at"}

func (a serviceAPI) rows(ctx context.Context, table, host, since string, limit int) ([]record, error) {
	col, ok := ordering[table]
	if !ok {
		return nil, fmt.Errorf("unknown collection")
	}
	query := "SELECT * FROM " + table + " WHERE 1=1"
	args := []any{}
	if host != "" && host != "all" {
		key := "host_id"
		if table == "hosts" {
			key = "id"
		}
		query += " AND " + key + "=?"
		args = append(args, host)
	}
	if d, err := time.ParseDuration(since); err == nil {
		since = time.Now().UTC().Add(-d).Format(time.RFC3339)
	}
	if _, err := time.Parse(time.RFC3339, since); err == nil {
		query += " AND " + col + ">=?"
		args = append(args, since)
	}
	if table == "metrics" && since != "" && limit == 1200 {
		t, e := time.Parse(time.RFC3339, since)
		if e == nil {
			bucket := max(1, int(time.Since(t).Seconds()/1199))
			query = "SELECT * FROM metrics WHERE id IN (SELECT max(id) FROM (" + query + ") GROUP BY host_id,unixepoch(captured_at)/?)"
			args = append(args, bucket)
		}
	}
	rows, err := a.s.db.QueryContext(ctx, query+" ORDER BY "+col+" DESC LIMIT ?", append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	out := []record{}
	for rows.Next() {
		vals := make([]any, len(names))
		ptr := make([]any, len(names))
		for i := range vals {
			ptr[i] = &vals[i]
		}
		if err := rows.Scan(ptr...); err != nil {
			return nil, err
		}
		row := record{}
		for i, k := range names {
			v := vals[i]
			switch k {
			case "metadata":
				v = json.RawMessage(fmt.Sprint(v))
			case "enabled", "acknowledged":
				v = v == int64(1)
			}
			row[k] = v
		}
		if table == "hosts" && row["source"] == "remote" {
			if stamp, e := time.Parse(time.RFC3339Nano, fmt.Sprint(row["last_seen"])); e == nil && time.Since(stamp) > 2*time.Minute {
				row["status"] = "down"
			}
		}
		out = append(out, row)
	}
	return out, rows.Err()
}
func (a serviceAPI) summary(ctx context.Context) Summary {
	var x Summary
	db := a.s.db
	db.QueryRowContext(ctx, `SELECT count(*),count(*) FILTER(WHERE status IN ('up','online','healthy','recording') AND (source!='remote' OR unixepoch(last_seen)>unixepoch()-120)),coalesce(avg(cpu_percent),0),coalesce(sum(memory_used_bytes),0),coalesce(sum(memory_total_bytes),0),coalesce(max(last_seen),'') FROM hosts`).Scan(&x.HostCount, &x.HostsUp, &x.CPUPercent, &x.MemoryUsedBytes, &x.MemoryTotalBytes, &x.UpdatedAt)
	x.HostsDown = x.HostCount - x.HostsUp
	db.QueryRowContext(ctx, "SELECT count(*) FROM incidents WHERE status='open'").Scan(&x.OpenIncidents)
	db.QueryRowContext(ctx, "SELECT count(*) FROM containers WHERE state='running'").Scan(&x.ContainersRunning)
	db.QueryRowContext(ctx, "SELECT count(*),count(*) FILTER(WHERE status IN ('ok','up','healthy')) FROM probes").Scan(&x.ProbesTotal, &x.ProbesUp)
	return x
}
func (a serviceAPI) ingest(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Host    Host
		Metric  Metric
		Changes []Change
	}
	if json.NewDecoder(r.Body).Decode(&input) != nil || !strings.HasPrefix(input.Host.ID, "remote-") || len(input.Host.ID) > 128 || len(input.Changes) > 100 {
		sendJSON(w, 400, record{"error": "Use remote- host ID"})
		return
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	h := input.Host
	h.Source = "remote"
	h.LastSeen = now
	input.Metric.HostID = h.ID
	input.Metric.CapturedAt = now
	ctx := r.Context()
	err := a.s.saveHost(ctx, h)
	if err == nil {
		err = a.s.saveMetric(ctx, &input.Metric)
	}
	for _, c := range input.Changes {
		if err != nil {
			break
		}
		c.HostID = h.ID
		c.Source = "remote"
		err = a.s.saveChange(ctx, c)
	}
	if err != nil {
		sendJSON(w, 500, record{"error": "Ingestion failed"})
		return
	}
	sendJSON(w, 200, record{"ok": true})
}
func (a serviceAPI) assistant(w http.ResponseWriter, r *http.Request, route string) {
	var body io.Reader
	if route == "ai/ask" && r.Method == "POST" {
		var input struct {
			Question   string `json:"question"`
			Model      string `json:"model"`
			HostID     string `json:"host_id"`
			CloudOptIn bool   `json:"cloud_opt_in"`
		}
		if json.NewDecoder(r.Body).Decode(&input) != nil || len(input.Question) > 4000 || strings.TrimSpace(input.Question) == "" {
			sendJSON(w, 400, record{"error": "Question required"})
			return
		}
		evidence := record{"summary": a.summary(r.Context())}
		for _, name := range []string{"changes", "incidents", "metrics", "probes", "containers"} {
			rows, _ := a.rows(r.Context(), name, input.HostID, "", 10)
			for _, row := range rows {
				for k := range row {
					switch k {
					case "category", "created_at", "started_at", "updated_at", "captured_at", "cpu_percent", "memory_used_bytes", "memory_total_bytes", "status", "severity", "name", "state", "latency_ms":
					default:
						delete(row, k)
					}
				}
			}
			evidence[name] = rows
		}
		raw, _ := json.Marshal(record{"question": input.Question, "model": input.Model, "cloud_opt_in": input.CloudOptIn, "context": evidence})
		body = bytes.NewReader(raw)
	} else if (route == "ai/models" || route == "ai/gguf/search" || route == "ai/gguf/status") && r.Method == "GET" {
		// GET requests are passed through below. Keep search parameters intact.
	} else if route == "ai/gguf/import" && r.Method == "POST" {
		var input struct {
			URL  string `json:"url"`
			Name string `json:"name"`
		}
		raw, err := io.ReadAll(io.LimitReader(r.Body, 8193))
		if err != nil || len(raw) > 8192 {
			sendJSON(w, 413, record{"error": "Import request too large"})
			return
		}
		if json.Unmarshal(raw, &input) != nil || strings.TrimSpace(input.URL) == "" {
			sendJSON(w, 400, record{"error": "Hugging Face GGUF URL required"})
			return
		}
		clean, _ := json.Marshal(record{"url": input.URL, "name": input.Name})
		body = bytes.NewReader(clean)
	} else {
		sendJSON(w, 404, record{"error": "Unknown assistant action"})
		return
	}
	target := strings.TrimRight(a.cfg.AIURL, "/") + strings.TrimPrefix(route, "ai")
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	req, err := http.NewRequestWithContext(r.Context(), r.Method, target, body)
	if err == nil {
		req.Header.Set("Content-Type", "application/json")
		if a.cfg.AIAPIKey != "" {
			req.Header.Set("Authorization", "Bearer "+a.cfg.AIAPIKey)
		}
		res, e := (&http.Client{Timeout: 90 * time.Second}).Do(req)
		if e == nil {
			defer res.Body.Close()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(res.StatusCode)
			io.Copy(w, io.LimitReader(res.Body, 1<<20))
			return
		}
	}
	sendJSON(w, 503, record{"error": "Assistant offline. Enable the chat profile or check the provider."})
}
