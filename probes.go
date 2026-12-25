package main

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"strings"
	"time"
)

func nameProbe(ctx context.Context, p Probe, start time.Time) Probe {
	kind, address, _ := strings.Cut(p.Target, "://")
	p.Type = kind
	var err error
	if kind == "dns" {
		var ips []string
		ips, err = net.DefaultResolver.LookupHost(ctx, address)
		p.Message = fmt.Sprintf("%d addresses", len(ips))
	} else {
		var conn net.Conn
		conn, err = (&tls.Dialer{Config: &tls.Config{MinVersion: tls.VersionTLS12}}).DialContext(ctx, "tcp", address)
		if err == nil {
			defer conn.Close()
			expiry := conn.(*tls.Conn).ConnectionState().PeerCertificates[0].NotAfter
			p.Message = "Valid until " + expiry.UTC().Format(time.RFC3339)
			if time.Until(expiry) < 7*24*time.Hour {
				p.Status = "warning"
				p.LatencyMS = float64(time.Since(start).Microseconds()) / 1000
				return p
			}
		}
	}
	p.LatencyMS = float64(time.Since(start).Microseconds()) / 1000
	if err != nil {
		p.Message = err.Error()
		p.Status = "down"
	} else {
		p.Status = "up"
	}
	return p
}
func (s *Store) trackProbe(ctx context.Context, p Probe) error {
	var last string
	s.db.QueryRowContext(ctx, "SELECT status FROM probes WHERE id=?", p.ID).Scan(&last)
	if last != p.Status && (last != "" || p.Status == "down" || p.Status == "warning") {
		stamp, _ := time.Parse(time.RFC3339Nano, p.CheckedAt)
		key := "probe:" + p.ID
		severity := "info"
		if p.Status == "down" || p.Status == "warning" {
			severity = "warning"
			if err := s.openIncident(ctx, p.HostID, severity, p.Name+" probe "+p.Status, p.Message, key, stamp); err != nil {
				return err
			}
		} else if p.Status == "up" {
			if err := s.closeIncident(ctx, p.HostID, key, stamp); err != nil {
				return err
			}
		}
		if err := s.saveChange(ctx, Change{HostID: p.HostID, CreatedAt: p.CheckedAt, Category: "availability", Title: p.Name + " probe " + p.Status, Source: key, Severity: severity, Description: p.Message}); err != nil {
			return err
		}
	}
	return s.saveProbe(ctx, p)
}

// Compose replaces container IDs. A running successor resolves earlier exit
// reports for its stable name, even if the recorder missed the start event.
func (s *Store) reconcileReplacements(ctx context.Context, h string, now time.Time) {
	stamp := now.UTC().Format(time.RFC3339Nano)
	_, _ = s.db.ExecContext(ctx, `UPDATE incidents SET status='resolved',resolved_at=?,updated_at=?
 WHERE status='open' AND host_id=? AND EXISTS (
 SELECT 1 FROM containers c WHERE c.host_id=incidents.host_id AND c.state='running'
 AND c.updated_at >= ? AND c.updated_at >= incidents.started_at
 AND ((incidents.source LIKE 'container-exit:%' AND incidents.title='Container exited: '||c.name)
 OR (incidents.source LIKE 'container-oom:%' AND incidents.title='Container out of memory: '||c.name)
 OR (incidents.source LIKE 'container-restart-loop:%' AND incidents.title='Container restart loop: '||c.name
 AND incidents.source != 'container-restart-loop:'||c.id)))`, stamp, stamp, h, stamp)
}
