package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func watchExtras(ctx context.Context, s *Store, id string) {
	days, err := strconv.Atoi(os.Getenv("BLACKBOX_RETENTION_DAYS"))
	if err != nil || days < 1 || days > 3650 {
		days = 30
	}
	if _, err = s.db.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS observations (host TEXT, path TEXT, value TEXT, PRIMARY KEY(host,path))"); err != nil {
		log.Print(err)
		return
	}
	cutoff := func() string { return time.Now().UTC().AddDate(0, 0, -days).Format(time.RFC3339) }
	j := os.Getenv("BLACKBOX_JOURNAL_DIR")
	if j == "" {
		j = "/host/root/var/log/journal"
	}
	timeout, cancel := context.WithTimeout(ctx, 20*time.Second)
	raw, _ := exec.CommandContext(timeout, "journalctl", "--directory="+j, "--list-boots", "-o", "json", "--no-pager").Output()
	cancel()
	var boots []struct {
		First int64  `json:"first_entry"`
		ID    string `json:"boot_id"`
	}
	if json.Unmarshal(raw, &boots) == nil {
		for _, b := range boots {
			ts := time.UnixMicro(b.First).UTC().Format(time.RFC3339Nano)
			if ts >= cutoff() {
				s.db.ExecContext(ctx, `INSERT INTO changes(host_id,created_at,category,title,description,source) SELECT ?,?,'system','Boot recorded','First journal record for this boot','boot' WHERE NOT EXISTS (SELECT 1 FROM changes WHERE host_id=? AND source='boot' AND created_at=?)`, id, ts, id, ts)
			}
		}
	}
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for n := 0; ; n++ {
		if n%60 == 0 {
			for table, col := range map[string]string{"metrics": "captured_at", "journal": "timestamp", "changes": "created_at"} {
				if _, e := s.db.ExecContext(ctx, "DELETE FROM "+table+" WHERE "+col+" < ?", cutoff()); e != nil {
					log.Print(e)
				}
			}
		}
		scanWatched(ctx, s, id, "/watch")
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func scanWatched(ctx context.Context, s *Store, id, root string) {
	current := map[string]string{}
	var total int64
	count := 0
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		count++
		if count > 10000 {
			return fmt.Errorf("watch directory too large")
		}
		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		info, e := d.Info()
		if e != nil {
			return e
		}
		total += info.Size()
		if info.Size() > 1048576 || strings.HasPrefix(d.Name(), ".") {
			return nil
		}
		switch strings.ToLower(filepath.Ext(path)) {
		case ".conf", ".json", ".yml", ".yaml", ".toml", ".ini", ".service":
		default:
			return nil
		}
		data, e := os.ReadFile(path)
		if e != nil {
			return e
		}
		current[path] = fmt.Sprintf("%x", sha256.Sum256(data))
		return nil
	})
	if err != nil {
		if !os.IsNotExist(err) {
			log.Print("Configuration watch: ", err)
		}
		return
	}
	previous := map[string]string{}
	rows, e := s.db.QueryContext(ctx, "SELECT path,value FROM observations WHERE host=?", id)
	if e != nil {
		return
	}
	for rows.Next() {
		var k, v string
		if rows.Scan(&k, &v) == nil {
			previous[k] = v
		}
	}
	rows.Close()
	current["size"] = strconv.FormatInt(total, 10)
	for k, v := range current {
		if previous[k] == v {
			continue
		}
		if previous["size"] != "" {
			title := "Configuration changed"
			desc := k
			cat := "config"
			if previous[k] == "" {
				title = "Configuration added"
			}
			if k == "size" {
				cat = "storage"
				title = "Watched directory size changed"
				desc = fmt.Sprintf("%s → %s bytes", previous[k], v)
			}
			if err := s.saveChange(ctx, Change{HostID: id, Title: title, Category: cat, Description: desc, Severity: "info", Source: "watch"}); err != nil {
				return
			}
		}
		s.db.ExecContext(ctx, "INSERT OR REPLACE INTO observations VALUES(?,?,?)", id, k, v)
	}
	for k := range previous {
		if _, ok := current[k]; !ok {
			s.saveChange(ctx, Change{HostID: id, Title: "Configuration removed", Category: "config", Description: k, Severity: "info", Source: "watch"})
			s.db.ExecContext(ctx, "DELETE FROM observations WHERE host=? AND path=?", id, k)
		}
	}
}
