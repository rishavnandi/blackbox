package main

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// Remote collectors send summary metrics only. A receiver key never grants read access.
func reportHost(ctx context.Context, s *Store, id string) {
	endpoint := strings.TrimSuffix(os.Getenv("BLACKBOX_RECEIVER"), "/")
	if endpoint == "" {
		return
	}
	u, err := url.Parse(endpoint)
	key := os.Getenv("BLACKBOX_REPORT_KEY")
	if err != nil || u.Scheme != "https" || u.Host == "" || len(key) < 32 {
		log.Print("Remote reporting requires HTTPS and a 32+ character key")
		return
	}
	a := serviceAPI{s: s}
	client := &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			hosts, e := a.rows(ctx, "hosts", id, "", 1)
			if e != nil || len(hosts) == 0 {
				continue
			}
			samples, e := a.rows(ctx, "metrics", id, "", 1)
			if e != nil || len(samples) == 0 {
				continue
			}
			hosts[0]["id"] = "remote-" + id
			payload, _ := json.Marshal(record{"host": hosts[0], "metric": samples[0]})
			req, err := http.NewRequestWithContext(ctx, "POST", endpoint+"/api/v1/ingest", bytes.NewReader(payload))
			if err != nil {
				continue
			}
			req.Header.Set("Authorization", "Bearer "+key)
			req.Header.Set("Content-Type", "application/json")
			res, err := client.Do(req)
			if err != nil {
				log.Print("Remote report failed")
				continue
			}
			res.Body.Close()
			if res.StatusCode != 200 {
				log.Print("Receiver rejected report: ", res.StatusCode)
			}
		}
	}
}
