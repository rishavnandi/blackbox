package main

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"time"
)

const defaultRetentionDays = 30

func retentionDays() int {
	days, err := strconv.Atoi(os.Getenv("BLACKBOX_RETENTION_DAYS"))
	if err != nil || days < 1 || days > 3650 {
		return defaultRetentionDays
	}
	return days
}

func retentionCutoff(now time.Time) time.Time {
	return now.UTC().AddDate(0, 0, -retentionDays())
}

func retainedTimestamp(value string, now time.Time) bool {
	at, err := time.Parse(time.RFC3339Nano, value)
	return err == nil && !at.Before(retentionCutoff(now))
}

// pruneRetention removes expired history while keeping active incidents intact.
// Resolved incidents age out from their resolution time, so an old but active
// incident still appears in the dashboard until it is actually resolved.
func (s *Store) pruneRetention(ctx context.Context, now time.Time) error {
	cutoff := retentionCutoff(now).Format(time.RFC3339Nano)
	statements := []string{
		`DELETE FROM metrics WHERE coalesce(julianday(captured_at),0) < julianday(?)`,
		`DELETE FROM journal WHERE coalesce(julianday(timestamp),0) < julianday(?)`,
		`DELETE FROM changes WHERE coalesce(julianday(created_at),0) < julianday(?)`,
		`DELETE FROM incidents WHERE status='resolved' AND coalesce(julianday(nullif(resolved_at,'')),julianday(updated_at),0) < julianday(?)`,
		`DELETE FROM docker_events WHERE coalesce(julianday(received_at),0) < julianday(?)`,
		`DELETE FROM log_events WHERE coalesce(julianday(received_at),0) < julianday(?)`,
		`DELETE FROM container_crashes WHERE coalesce(julianday(event_at),0) < julianday(?)`,
	}
	for _, statement := range statements {
		if _, err := s.db.ExecContext(ctx, statement, cutoff); err != nil {
			return fmt.Errorf("prune retained history: %w", err)
		}
	}
	return nil
}
