package main

import "encoding/json"

type Host struct {
	ID               string  `json:"id"`
	Hostname         string  `json:"hostname"`
	Name             string  `json:"name"`
	Status           string  `json:"status"`
	OS               string  `json:"os"`
	Kernel           string  `json:"kernel"`
	Arch             string  `json:"arch"`
	UptimeSeconds    float64 `json:"uptime_seconds"`
	CPUPercent       float64 `json:"cpu_percent"`
	MemoryUsedBytes  int64   `json:"memory_used_bytes"`
	MemoryTotalBytes int64   `json:"memory_total_bytes"`
	DiskUsedBytes    int64   `json:"disk_used_bytes"`
	DiskTotalBytes   int64   `json:"disk_total_bytes"`
	ContainerCount   int     `json:"container_count"`
	LastSeen         string  `json:"last_seen"`
	Source           string  `json:"source"`
}

type Metric struct {
	ID               int64   `json:"id"`
	HostID           string  `json:"host_id"`
	CapturedAt       string  `json:"captured_at"`
	CPUPercent       float64 `json:"cpu_percent"`
	Load1            float64 `json:"load1"`
	Load5            float64 `json:"load5"`
	Load15           float64 `json:"load15"`
	MemoryUsedBytes  int64   `json:"memory_used_bytes"`
	MemoryTotalBytes int64   `json:"memory_total_bytes"`
	DiskUsedBytes    int64   `json:"disk_used_bytes"`
	DiskTotalBytes   int64   `json:"disk_total_bytes"`
	NetRXBytes       int64   `json:"net_rx_bytes"`
	NetTXBytes       int64   `json:"net_tx_bytes"`
	ProcessCount     int     `json:"process_count"`
	ContainerCount   int     `json:"container_count"`
}

type Change struct {
	ID          int64           `json:"id"`
	HostID      string          `json:"host_id"`
	CreatedAt   string          `json:"created_at"`
	Category    string          `json:"category"`
	Title       string          `json:"title"`
	Description string          `json:"description"`
	Severity    string          `json:"severity"`
	Source      string          `json:"source"`
	Metadata    json.RawMessage `json:"metadata"`
}

type Incident struct {
	ID           int64  `json:"id"`
	HostID       string `json:"host_id"`
	Status       string `json:"status"`
	Severity     string `json:"severity"`
	Title        string `json:"title"`
	Description  string `json:"description"`
	StartedAt    string `json:"started_at"`
	UpdatedAt    string `json:"updated_at"`
	ResolvedAt   string `json:"resolved_at,omitempty"`
	Source       string `json:"source"`
	Acknowledged bool   `json:"acknowledged"`
}

type Probe struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Target    string  `json:"target"`
	Type      string  `json:"type"`
	HostID    string  `json:"host_id"`
	Status    string  `json:"status"`
	LatencyMS float64 `json:"latency_ms"`
	CheckedAt string  `json:"checked_at"`
	Message   string  `json:"message"`
}

type Alert struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Metric      string  `json:"metric"`
	Operator    string  `json:"operator"`
	Threshold   float64 `json:"threshold"`
	Severity    string  `json:"severity"`
	Status      string  `json:"status"`
	HostID      string  `json:"host_id,omitempty"`
	TriggeredAt string  `json:"triggered_at,omitempty"`
	LastValue   float64 `json:"last_value"`
	Message     string  `json:"message"`
	Enabled     bool    `json:"enabled"`
}

type JournalEntry struct {
	ID        int64  `json:"id"`
	HostID    string `json:"host_id"`
	Timestamp string `json:"timestamp"`
	Priority  string `json:"priority"`
	Unit      string `json:"unit"`
	Message   string `json:"message"`
	BootID    string `json:"boot_id"`
}

type Container struct {
	ID               string  `json:"id"`
	HostID           string  `json:"host_id"`
	Name             string  `json:"name"`
	Image            string  `json:"image"`
	State            string  `json:"state"`
	Status           string  `json:"status"`
	CreatedAt        string  `json:"created_at"`
	CPUPercent       float64 `json:"cpu_percent"`
	MemoryUsedBytes  int64   `json:"memory_used_bytes"`
	MemoryLimitBytes int64   `json:"memory_limit_bytes"`
	NetRXBytes       int64   `json:"net_rx_bytes"`
	NetTXBytes       int64   `json:"net_tx_bytes"`
	BlockReadBytes   int64   `json:"block_read_bytes"`
	BlockWriteBytes  int64   `json:"block_write_bytes"`
	UpdatedAt        string  `json:"updated_at"`
}

type Summary struct {
	HostCount         int     `json:"host_count"`
	HostsUp           int     `json:"hosts_up"`
	HostsDown         int     `json:"hosts_down"`
	CPUPercent        float64 `json:"cpu_percent"`
	MemoryUsedBytes   int64   `json:"memory_used_bytes"`
	MemoryTotalBytes  int64   `json:"memory_total_bytes"`
	OpenIncidents     int     `json:"open_incidents"`
	ContainersRunning int     `json:"containers_running"`
	ProbesUp          int     `json:"probes_up"`
	ProbesTotal       int     `json:"probes_total"`
	UpdatedAt         string  `json:"updated_at"`
}
