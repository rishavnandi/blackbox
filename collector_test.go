package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCollectorSamplesMountedHostEvidence(t *testing.T) {
	root := t.TempDir()
	proc := filepath.Join(root, "proc")
	hostRoot := filepath.Join(root, "host-root")
	data := filepath.Join(root, "data")
	for _, dir := range []string{proc, hostRoot, filepath.Join(hostRoot, "etc"), data, filepath.Join(proc, "123"), filepath.Join(proc, "sys", "kernel"), filepath.Join(proc, "net")} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, value string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(hostRoot, "etc", "machine-id"), "test-machine-id\n")
	write(filepath.Join(hostRoot, "etc", "hostname"), "test-node\n")
	write(filepath.Join(hostRoot, "etc", "os-release"), "PRETTY_NAME=\"Test Linux\"\n")
	write(filepath.Join(proc, "stat"), "cpu 10 0 5 85 0 0 0 0 0 0\n")
	write(filepath.Join(proc, "meminfo"), "MemTotal: 1024 kB\nMemFree: 256 kB\nMemAvailable: 256 kB\n")
	write(filepath.Join(proc, "loadavg"), "0.10 0.20 0.30 1/2 99\n")
	write(filepath.Join(proc, "uptime"), "123.5 0\n")
	write(filepath.Join(proc, "sys", "kernel", "osrelease"), "test-kernel\n")
	write(filepath.Join(proc, "net", "dev"), " Inter-| Receive | Transmit\n face |bytes packets errs drop fifo frame compressed multicast|bytes packets errs drop fifo colls carrier compressed\n eth0: 500 0 0 0 0 0 0 0 700 0 0 0 0 0 0 0\n lo: 20 0 0 0 0 0 0 0 30 0 0 0 0 0 0 0\n")
	store, err := openStore(filepath.Join(root, "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()
	cfg := loadConfig()
	cfg.DataDir = data
	cfg.HostProc = proc
	cfg.HostRoot = hostRoot
	cfg.HostSys = filepath.Join(root, "sys")
	cfg.JournalDir = filepath.Join(root, "journal")
	cfg.APTLogDir = filepath.Join(root, "apt")
	cfg.DPKGLog = filepath.Join(root, "dpkg.log")
	cfg.DockerSocket = filepath.Join(root, "missing-docker.sock")
	cfg.SampleEvery = time.Hour
	c := NewCollector(cfg, store)
	c.sample(context.Background())

	var host Host
	if err := store.db.QueryRow(`SELECT id,hostname,name,status,os,kernel,uptime_seconds,memory_used_bytes,memory_total_bytes,disk_total_bytes FROM hosts`).
		Scan(&host.ID, &host.Hostname, &host.Name, &host.Status, &host.OS, &host.Kernel, &host.UptimeSeconds, &host.MemoryUsedBytes, &host.MemoryTotalBytes, &host.DiskTotalBytes); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(host.ID, "host-") || host.Hostname != "test-node" || host.Status != "up" || host.OS != "Test Linux" || host.Kernel != "test-kernel" {
		t.Fatalf("unexpected host snapshot: %+v", host)
	}
	if host.MemoryTotalBytes != 1024*1024 || host.MemoryUsedBytes != 768*1024 || host.DiskTotalBytes == 0 || host.UptimeSeconds != 123.5 {
		t.Fatalf("host metrics were not collected: %+v", host)
	}
	var rows, processCount int
	if err := store.db.QueryRow(`SELECT count(*),max(process_count) FROM metrics`).Scan(&rows, &processCount); err != nil {
		t.Fatal(err)
	}
	if rows != 1 || processCount < 1 {
		t.Fatalf("expected one metric row with process count, got rows=%d processes=%d", rows, processCount)
	}
}

func TestDockerEventsCaptureIncidentsWithoutChangingExecState(t *testing.T) {
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()
	cfg := loadConfig()
	cfg.DataDir = t.TempDir()
	cfg.DockerSocket = filepath.Join(t.TempDir(), "missing.sock")
	c := NewCollector(cfg, store)
	now := time.Now().UTC()
	if err := store.saveContainer(context.Background(), Container{ID: "container-1", HostID: c.hostID, Name: "worker", State: "running", Status: "Up"}); err != nil {
		t.Fatal(err)
	}
	attrs := func(extra map[string]string) map[string]string {
		value := map[string]string{"name": "worker", "image": "example/worker:latest"}
		for key, item := range extra {
			value[key] = item
		}
		return value
	}
	c.handleDockerEvent(context.Background(), dockerEvent{
		Type: "container", Action: "exec_start:/bin/sh -c secret", TimeNano: now.UnixNano(),
		Actor: struct {
			ID         string            `json:"ID"`
			Attributes map[string]string `json:"Attributes"`
		}{ID: "container-1", Attributes: attrs(nil)},
	})
	var state string
	if err := store.db.QueryRow(`SELECT state FROM containers WHERE id='container-1'`).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "running" {
		t.Fatalf("exec event changed container state to %q", state)
	}
	var eventTitle string
	if err := store.db.QueryRow(`SELECT title FROM changes WHERE source='docker:event'`).Scan(&eventTitle); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(eventTitle, "/bin/sh") || strings.Contains(eventTitle, "secret") || !strings.Contains(eventTitle, "exec_start") {
		t.Fatalf("exec command leaked into event title: %q", eventTitle)
	}

	for i := int64(1); i <= 3; i++ {
		event := dockerEvent{
			Type: "container", Action: "die", TimeNano: now.Add(time.Duration(i) * time.Minute).UnixNano(),
			Actor: struct {
				ID         string            `json:"ID"`
				Attributes map[string]string `json:"Attributes"`
			}{ID: "container-1", Attributes: attrs(map[string]string{"exitCode": "1"})},
		}
		c.handleDockerEvent(context.Background(), event)
		if i == 2 {
			c.handleDockerEvent(context.Background(), event) // replayed Docker cursor event
		}
	}
	var crashCount int
	if err := store.db.QueryRow(`SELECT count(*) FROM container_crashes WHERE container_id='container-1'`).Scan(&crashCount); err != nil {
		t.Fatal(err)
	}
	if crashCount != 3 {
		t.Fatalf("replayed event was not deduped: crash rows=%d", crashCount)
	}
	var restartLoop int
	if err := store.db.QueryRow(`SELECT count(*) FROM incidents WHERE source='container-restart-loop:container-1' AND status='open' AND severity='critical'`).Scan(&restartLoop); err != nil {
		t.Fatal(err)
	}
	if restartLoop != 1 {
		t.Fatalf("expected restart-loop incident, got %d", restartLoop)
	}

	c.handleDockerEvent(context.Background(), dockerEvent{
		Type: "container", Action: "oom", TimeNano: now.Add(4 * time.Minute).UnixNano(),
		Actor: struct {
			ID         string            `json:"ID"`
			Attributes map[string]string `json:"Attributes"`
		}{ID: "container-1", Attributes: attrs(nil)},
	})
	var oom int
	if err := store.db.QueryRow(`SELECT count(*) FROM incidents WHERE source='container-oom:container-1' AND status='open' AND severity='critical'`).Scan(&oom); err != nil {
		t.Fatal(err)
	}
	if oom != 1 {
		t.Fatalf("expected OOM incident, got %d", oom)
	}
	var metadata string
	if err := store.db.QueryRow(`SELECT metadata FROM changes WHERE title='Container exec_start worker'`).Scan(&metadata); err == nil {
		var values map[string]any
		if json.Unmarshal([]byte(metadata), &values) != nil || strings.Contains(metadata, "secret") || strings.Contains(metadata, "/bin/sh") {
			t.Fatalf("exec command leaked into event metadata: %s", metadata)
		}
	}
}

func TestPackageLogsAreRecordedWithoutCommandLines(t *testing.T) {
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()
	cfg := loadConfig()
	cfg.DataDir = t.TempDir()
	cfg.DockerSocket = filepath.Join(t.TempDir(), "missing.sock")
	c := NewCollector(cfg, store)
	apt := "Start-Date: 2026-12-25 12:00:00\nCommandline: apt-get install package-token=private\nInstall: nginx:amd64 (1.2), curl:amd64 (8.0)\nEnd-Date: 2026-12-25 12:00:03\n"
	c.parseAPTHistory(context.Background(), apt)
	c.parseAPTHistory(context.Background(), apt)
	c.parseDPKGLog(context.Background(), "2026-12-25 12:00:01 install nginx:amd64 <none> 1.2\n")
	var count int
	if err := store.db.QueryRow(`SELECT count(*) FROM changes WHERE category='packages'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("expected deduped apt and dpkg records, got %d", count)
	}
	var contents string
	if err := store.db.QueryRow(`SELECT group_concat(title || ' ' || description,' ') FROM changes WHERE category='packages'`).Scan(&contents); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(contents, "private") || strings.Contains(contents, "apt-get") {
		t.Fatalf("package command line leaked into changes: %q", contents)
	}
}
