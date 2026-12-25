package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type Store struct{ db *sql.DB }

func openStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "blackbox.db"))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := db.ExecContext(ctx, `PRAGMA journal_mode=WAL; PRAGMA synchronous=NORMAL; PRAGMA busy_timeout=5000; PRAGMA foreign_keys=ON;`); err != nil {
		db.Close()
		return nil, fmt.Errorf("configure sqlite: %w", err)
	}
	s := &Store{db: db}
	if err := s.migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) close() error { return s.db.Close() }

func (s *Store) migrate(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS hosts (
 id TEXT PRIMARY KEY, hostname TEXT NOT NULL DEFAULT '', name TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'unknown',
 os TEXT NOT NULL DEFAULT '', kernel TEXT NOT NULL DEFAULT '', arch TEXT NOT NULL DEFAULT '', uptime_seconds REAL NOT NULL DEFAULT 0,
 cpu_percent REAL NOT NULL DEFAULT 0, memory_used_bytes INTEGER NOT NULL DEFAULT 0, memory_total_bytes INTEGER NOT NULL DEFAULT 0,
 disk_used_bytes INTEGER NOT NULL DEFAULT 0, disk_total_bytes INTEGER NOT NULL DEFAULT 0, container_count INTEGER NOT NULL DEFAULT 0,
 last_seen TEXT NOT NULL DEFAULT '', source TEXT NOT NULL DEFAULT 'local'
);
CREATE TABLE IF NOT EXISTS metrics (
 id INTEGER PRIMARY KEY AUTOINCREMENT, host_id TEXT NOT NULL, captured_at TEXT NOT NULL, cpu_percent REAL NOT NULL DEFAULT 0,
 load1 REAL NOT NULL DEFAULT 0, load5 REAL NOT NULL DEFAULT 0, load15 REAL NOT NULL DEFAULT 0,
 memory_used_bytes INTEGER NOT NULL DEFAULT 0, memory_total_bytes INTEGER NOT NULL DEFAULT 0,
 disk_used_bytes INTEGER NOT NULL DEFAULT 0, disk_total_bytes INTEGER NOT NULL DEFAULT 0,
 net_rx_bytes INTEGER NOT NULL DEFAULT 0, net_tx_bytes INTEGER NOT NULL DEFAULT 0,
 process_count INTEGER NOT NULL DEFAULT 0, container_count INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS metrics_host_time ON metrics(host_id, captured_at DESC);
CREATE TABLE IF NOT EXISTS changes (
 id INTEGER PRIMARY KEY AUTOINCREMENT, host_id TEXT NOT NULL, created_at TEXT NOT NULL, category TEXT NOT NULL DEFAULT 'system',
 title TEXT NOT NULL, description TEXT NOT NULL DEFAULT '', severity TEXT NOT NULL DEFAULT 'info', source TEXT NOT NULL DEFAULT '', metadata TEXT NOT NULL DEFAULT '{}'
);
CREATE INDEX IF NOT EXISTS changes_time ON changes(created_at DESC);
CREATE TABLE IF NOT EXISTS incidents (
 id INTEGER PRIMARY KEY AUTOINCREMENT, host_id TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'open', severity TEXT NOT NULL DEFAULT 'warning',
 title TEXT NOT NULL, description TEXT NOT NULL DEFAULT '', started_at TEXT NOT NULL, updated_at TEXT NOT NULL,
 resolved_at TEXT NOT NULL DEFAULT '', source TEXT NOT NULL DEFAULT '', acknowledged INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS incidents_status_time ON incidents(status, updated_at DESC);
CREATE TABLE IF NOT EXISTS probes (
 id TEXT PRIMARY KEY, name TEXT NOT NULL, target TEXT NOT NULL DEFAULT '', type TEXT NOT NULL DEFAULT '', host_id TEXT NOT NULL DEFAULT '',
 status TEXT NOT NULL DEFAULT 'unknown', latency_ms REAL NOT NULL DEFAULT 0, checked_at TEXT NOT NULL DEFAULT '', message TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS alerts (
 id TEXT PRIMARY KEY, name TEXT NOT NULL, metric TEXT NOT NULL, operator TEXT NOT NULL, threshold REAL NOT NULL,
 severity TEXT NOT NULL DEFAULT 'warning', status TEXT NOT NULL DEFAULT 'ok', host_id TEXT NOT NULL DEFAULT '',
 triggered_at TEXT NOT NULL DEFAULT '', last_value REAL NOT NULL DEFAULT 0, message TEXT NOT NULL DEFAULT '', enabled INTEGER NOT NULL DEFAULT 1
);
CREATE TABLE IF NOT EXISTS journal (
 id INTEGER PRIMARY KEY AUTOINCREMENT, host_id TEXT NOT NULL, timestamp TEXT NOT NULL, priority TEXT NOT NULL DEFAULT '',
 unit TEXT NOT NULL DEFAULT '', message TEXT NOT NULL, boot_id TEXT NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX IF NOT EXISTS journal_dedupe ON journal(host_id, timestamp, unit, message);
CREATE INDEX IF NOT EXISTS journal_time ON journal(timestamp DESC);
CREATE TABLE IF NOT EXISTS containers (
 id TEXT PRIMARY KEY, host_id TEXT NOT NULL, name TEXT NOT NULL DEFAULT '', image TEXT NOT NULL DEFAULT '', state TEXT NOT NULL DEFAULT '',
 status TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL DEFAULT '', cpu_percent REAL NOT NULL DEFAULT 0,
 memory_used_bytes INTEGER NOT NULL DEFAULT 0, memory_limit_bytes INTEGER NOT NULL DEFAULT 0,
 net_rx_bytes INTEGER NOT NULL DEFAULT 0, net_tx_bytes INTEGER NOT NULL DEFAULT 0,
 block_read_bytes INTEGER NOT NULL DEFAULT 0, block_write_bytes INTEGER NOT NULL DEFAULT 0, updated_at TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS containers_host_state ON containers(host_id, state);
CREATE TABLE IF NOT EXISTS docker_events (
 event_key TEXT PRIMARY KEY, received_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS container_crashes (
 id INTEGER PRIMARY KEY AUTOINCREMENT, host_id TEXT NOT NULL, container_id TEXT NOT NULL, event_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS container_crashes_recent ON container_crashes(host_id,container_id,event_at DESC);
CREATE TABLE IF NOT EXISTS log_events (
 event_key TEXT PRIMARY KEY, received_at TEXT NOT NULL
);
`)
	if err != nil {
		return fmt.Errorf("create schema: %w", err)
	}
	defaults := []Alert{
		{ID: "system-cpu", Name: "High CPU usage", Metric: "cpu_percent", Operator: ">", Threshold: 95, Severity: "warning", Status: "ok", Enabled: true},
		{ID: "system-memory", Name: "High memory usage", Metric: "memory_percent", Operator: ">", Threshold: 90, Severity: "warning", Status: "ok", Enabled: true},
		{ID: "system-disk", Name: "Low disk headroom", Metric: "disk_percent", Operator: ">", Threshold: 90, Severity: "critical", Status: "ok", Enabled: true},
	}
	for _, a := range defaults {
		if err := s.saveAlert(ctx, a); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) saveHost(ctx context.Context, h Host) error {
	if h.Status == "" {
		h.Status = "up"
	}
	if h.Source == "" {
		h.Source = "ingest"
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO hosts
(id,hostname,name,status,os,kernel,arch,uptime_seconds,cpu_percent,memory_used_bytes,memory_total_bytes,disk_used_bytes,disk_total_bytes,container_count,last_seen,source)
VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET
hostname=excluded.hostname,name=excluded.name,status=excluded.status,os=excluded.os,kernel=excluded.kernel,arch=excluded.arch,
uptime_seconds=excluded.uptime_seconds,cpu_percent=excluded.cpu_percent,memory_used_bytes=excluded.memory_used_bytes,
memory_total_bytes=excluded.memory_total_bytes,disk_used_bytes=excluded.disk_used_bytes,disk_total_bytes=excluded.disk_total_bytes,
container_count=excluded.container_count,last_seen=excluded.last_seen,source=excluded.source`,
		h.ID, h.Hostname, h.Name, h.Status, h.OS, h.Kernel, h.Arch, h.UptimeSeconds, h.CPUPercent, h.MemoryUsedBytes,
		h.MemoryTotalBytes, h.DiskUsedBytes, h.DiskTotalBytes, h.ContainerCount, h.LastSeen, h.Source)
	return err
}

func (s *Store) saveMetric(ctx context.Context, m *Metric) error {
	if m.CapturedAt == "" {
		m.CapturedAt = time.Now().UTC().Format(time.RFC3339Nano)
	}
	if !retainedTimestamp(m.CapturedAt, time.Now()) {
		return nil
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO metrics
(host_id,captured_at,cpu_percent,load1,load5,load15,memory_used_bytes,memory_total_bytes,disk_used_bytes,disk_total_bytes,net_rx_bytes,net_tx_bytes,process_count,container_count)
VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, m.HostID, m.CapturedAt, m.CPUPercent, m.Load1, m.Load5, m.Load15, m.MemoryUsedBytes,
		m.MemoryTotalBytes, m.DiskUsedBytes, m.DiskTotalBytes, m.NetRXBytes, m.NetTXBytes, m.ProcessCount, m.ContainerCount)
	if err != nil {
		return err
	}
	m.ID, _ = res.LastInsertId()
	return nil
}

func (s *Store) saveChange(ctx context.Context, c Change) error {
	if c.CreatedAt == "" {
		c.CreatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	}
	if !retainedTimestamp(c.CreatedAt, time.Now()) {
		return nil
	}
	if len(c.Metadata) == 0 || !json.Valid(c.Metadata) {
		c.Metadata = json.RawMessage(`{}`)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO changes(host_id,created_at,category,title,description,severity,source,metadata) VALUES(?,?,?,?,?,?,?,?)`,
		c.HostID, c.CreatedAt, c.Category, c.Title, c.Description, c.Severity, c.Source, string(c.Metadata))
	return err
}

func (s *Store) openIncident(ctx context.Context, hostID, severity, title, description, source string, at time.Time) error {
	stamp := at.UTC().Format(time.RFC3339Nano)
	_, err := s.db.ExecContext(ctx, `INSERT INTO incidents(host_id,status,severity,title,description,started_at,updated_at,source)
SELECT ?, 'open', ?, ?, ?, ?, ?, ? WHERE NOT EXISTS
(SELECT 1 FROM incidents WHERE host_id=? AND source=? AND status='open')`, hostID, severity, title, description, stamp, stamp, source, hostID, source)
	return err
}

func (s *Store) closeIncident(ctx context.Context, hostID, source string, at time.Time) error {
	stamp := at.UTC().Format(time.RFC3339Nano)
	_, err := s.db.ExecContext(ctx, `UPDATE incidents SET status='resolved',updated_at=?,resolved_at=? WHERE host_id=? AND source=? AND status='open'`, stamp, stamp, hostID, source)
	return err
}

func (s *Store) saveProbe(ctx context.Context, p Probe) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO probes(id,name,target,type,host_id,status,latency_ms,checked_at,message) VALUES(?,?,?,?,?,?,?,?,?)
ON CONFLICT(id) DO UPDATE SET name=excluded.name,target=excluded.target,type=excluded.type,host_id=excluded.host_id,
status=excluded.status,latency_ms=excluded.latency_ms,checked_at=excluded.checked_at,message=excluded.message`,
		p.ID, p.Name, p.Target, p.Type, p.HostID, p.Status, p.LatencyMS, p.CheckedAt, p.Message)
	return err
}

func (s *Store) saveAlert(ctx context.Context, a Alert) error {
	if a.Status == "" {
		a.Status = "ok"
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO alerts(id,name,metric,operator,threshold,severity,status,host_id,triggered_at,last_value,message,enabled)
VALUES(?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name,metric=excluded.metric,operator=excluded.operator,
threshold=excluded.threshold,severity=excluded.severity,host_id=excluded.host_id,enabled=excluded.enabled`,
		a.ID, a.Name, a.Metric, a.Operator, a.Threshold, a.Severity, a.Status, a.HostID, a.TriggeredAt, a.LastValue, a.Message, boolInt(a.Enabled))
	return err
}

func (s *Store) updateAlertState(ctx context.Context, a Alert) error {
	_, err := s.db.ExecContext(ctx, `UPDATE alerts SET status=?,host_id=?,triggered_at=?,last_value=?,message=? WHERE id=?`,
		a.Status, a.HostID, a.TriggeredAt, a.LastValue, a.Message, a.ID)
	return err
}

func (s *Store) saveJournal(ctx context.Context, j JournalEntry) error {
	if j.Timestamp == "" {
		j.Timestamp = time.Now().UTC().Format(time.RFC3339Nano)
	}
	if !retainedTimestamp(j.Timestamp, time.Now()) {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO journal(host_id,timestamp,priority,unit,message,boot_id) VALUES(?,?,?,?,?,?)`,
		j.HostID, j.Timestamp, j.Priority, j.Unit, strings.TrimSpace(j.Message), j.BootID)
	return err
}

func (s *Store) saveContainer(ctx context.Context, c Container) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO containers(id,host_id,name,image,state,status,created_at,cpu_percent,memory_used_bytes,memory_limit_bytes,net_rx_bytes,net_tx_bytes,block_read_bytes,block_write_bytes,updated_at)
VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET host_id=excluded.host_id,name=excluded.name,image=excluded.image,
state=excluded.state,status=excluded.status,created_at=excluded.created_at,cpu_percent=excluded.cpu_percent,
memory_used_bytes=excluded.memory_used_bytes,memory_limit_bytes=excluded.memory_limit_bytes,net_rx_bytes=excluded.net_rx_bytes,
net_tx_bytes=excluded.net_tx_bytes,block_read_bytes=excluded.block_read_bytes,block_write_bytes=excluded.block_write_bytes,updated_at=excluded.updated_at`,
		c.ID, c.HostID, c.Name, c.Image, c.State, c.Status, c.CreatedAt, c.CPUPercent, c.MemoryUsedBytes, c.MemoryLimitBytes,
		c.NetRXBytes, c.NetTXBytes, c.BlockReadBytes, c.BlockWriteBytes, c.UpdatedAt)
	return err
}

func (s *Store) markDockerEvent(ctx context.Context, key string, at time.Time) (bool, error) {
	if at.Before(retentionCutoff(time.Now())) {
		return false, nil
	}
	result, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO docker_events(event_key,received_at) VALUES(?,?)`, key, at.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count > 0, err
}

func (s *Store) saveContainerCrash(ctx context.Context, hostID, containerID string, at time.Time) error {
	if at.Before(retentionCutoff(time.Now())) {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO container_crashes(host_id,container_id,event_at) VALUES(?,?,?)`, hostID, containerID, at.UTC().Format(time.RFC3339Nano))
	return err
}

func (s *Store) recentContainerCrashes(ctx context.Context, hostID, containerID string, after time.Time) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM container_crashes WHERE host_id=? AND container_id=? AND event_at>=?`, hostID, containerID, after.UTC().Format(time.RFC3339Nano)).Scan(&count)
	return count, err
}

func (s *Store) markLogEvent(ctx context.Context, key string, at time.Time) (bool, error) {
	if at.Before(retentionCutoff(time.Now())) {
		return false, nil
	}
	result, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO log_events(event_key,received_at) VALUES(?,?)`, key, at.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count > 0, err
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func scanAlert(scanner interface{ Scan(...any) error }) (Alert, error) {
	var a Alert
	var enabled int
	err := scanner.Scan(&a.ID, &a.Name, &a.Metric, &a.Operator, &a.Threshold, &a.Severity, &a.Status, &a.HostID, &a.TriggeredAt, &a.LastValue, &a.Message, &enabled)
	a.Enabled = enabled != 0
	return a, err
}
