package main

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestPruneRetention(t *testing.T) {
	t.Setenv("BLACKBOX_RETENTION_DAYS", "30")
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()
	ctx := context.Background()
	now := time.Date(2026, time.December, 25, 12, 0, 0, 0, time.UTC)
	old := now.AddDate(0, 0, -31).Format(time.RFC3339Nano)
	recent := now.AddDate(0, 0, -29).Format(time.RFC3339Nano)
	startedLongAgo := now.AddDate(0, 0, -90).Format(time.RFC3339Nano)
	resolvedRecently := now.AddDate(0, 0, -10).Format(time.RFC3339Nano)

	for _, row := range []struct {
		table string
		query string
		args  []any
	}{
		{"metrics", `INSERT INTO metrics(host_id,captured_at) VALUES('h',?),('h',?)`, []any{old, recent}},
		{"journal", `INSERT INTO journal(host_id,timestamp,message) VALUES('h',?,'old'),('h',?,'recent')`, []any{old, recent}},
		{"changes", `INSERT INTO changes(host_id,created_at,title) VALUES('h',?,'old'),('h',?,'recent')`, []any{old, recent}},
		{"incidents", `INSERT INTO incidents(host_id,status,title,started_at,updated_at,resolved_at) VALUES
			('h','resolved','old resolved',?,?,?),('h','resolved','recently resolved',?,?,?),('h','open','still open',?,?, '')`,
			[]any{startedLongAgo, old, old, startedLongAgo, resolvedRecently, resolvedRecently, startedLongAgo, startedLongAgo}},
		{"docker_events", `INSERT INTO docker_events(event_key,received_at) VALUES('old',?),('recent',?)`, []any{old, recent}},
		{"log_events", `INSERT INTO log_events(event_key,received_at) VALUES('old',?),('recent',?)`, []any{old, recent}},
		{"container_crashes", `INSERT INTO container_crashes(host_id,container_id,event_at) VALUES('h','c',?),('h','c',?)`, []any{old, recent}},
	} {
		if _, err := store.db.ExecContext(ctx, row.query, row.args...); err != nil {
			t.Fatalf("seed %s: %v", row.table, err)
		}
	}

	if err := store.pruneRetention(ctx, now); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"metrics", "journal", "changes", "docker_events", "log_events", "container_crashes"} {
		var count int
		if err := store.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&count); err != nil || count != 1 {
			t.Errorf("%s rows after pruning = %d, err = %v; want 1 recent row", table, count, err)
		}
	}
	var incidents, openIncidents int
	if err := store.db.QueryRowContext(ctx, "SELECT count(*) FROM incidents").Scan(&incidents); err != nil || incidents != 2 {
		t.Errorf("incidents after pruning = %d, err = %v; want recent resolved and open rows", incidents, err)
	}
	if err := store.db.QueryRowContext(ctx, "SELECT count(*) FROM incidents WHERE status='open'").Scan(&openIncidents); err != nil || openIncidents != 1 {
		t.Errorf("open incidents after pruning = %d, err = %v; want 1", openIncidents, err)
	}
}

func TestExpiredRecordsAndDedupeKeysAreIgnored(t *testing.T) {
	t.Setenv("BLACKBOX_RETENTION_DAYS", "30")
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()
	ctx := context.Background()
	oldTime := time.Now().UTC().AddDate(0, 0, -31)
	old := oldTime.Format(time.RFC3339Nano)
	if inserted, err := store.markDockerEvent(ctx, "old-docker-event", oldTime); err != nil || inserted {
		t.Fatalf("old Docker event inserted = %v, err = %v; want false", inserted, err)
	}
	if inserted, err := store.markLogEvent(ctx, "old-log-event", oldTime); err != nil || inserted {
		t.Fatalf("old log event inserted = %v, err = %v; want false", inserted, err)
	}
	if err := store.saveMetric(ctx, &Metric{HostID: "h", CapturedAt: old}); err != nil {
		t.Fatal(err)
	}
	if err := store.saveJournal(ctx, JournalEntry{HostID: "h", Timestamp: old, Message: "old"}); err != nil {
		t.Fatal(err)
	}
	if err := store.saveChange(ctx, Change{HostID: "h", CreatedAt: old, Title: "old"}); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"metrics", "journal", "changes", "docker_events", "log_events"} {
		var count int
		if err := store.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&count); err != nil || count != 0 {
			t.Errorf("%s rows after old replay = %d, err = %v; want 0", table, count, err)
		}
	}
}

func TestExpiredPackageLogEntriesAreNotReimported(t *testing.T) {
	t.Setenv("BLACKBOX_RETENTION_DAYS", "30")
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()
	c := NewCollector(loadConfig(), store)
	old := time.Now().AddDate(0, 0, -31).Format("2006-01-02 15:04:05")
	apt := fmt.Sprintf("Start-Date: %s\nInstall: nginx (1.0)\nEnd-Date: %s\n", old, old)
	c.parseAPTHistory(context.Background(), apt)
	c.parseDPKGLog(context.Background(), old+" install nginx <none> 1.0\n")
	var changes, keys int
	if err := store.db.QueryRow("SELECT count(*) FROM changes WHERE category='packages'").Scan(&changes); err != nil {
		t.Fatal(err)
	}
	if err := store.db.QueryRow("SELECT count(*) FROM log_events").Scan(&keys); err != nil {
		t.Fatal(err)
	}
	if changes != 0 || keys != 0 {
		t.Fatalf("old package data was reimported: changes=%d dedupe_keys=%d", changes, keys)
	}
}
