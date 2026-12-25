package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type Collector struct {
	cfg          Config
	store        *Store
	hostID       string
	hostname     string
	docker       *http.Client
	dockerStream *http.Client
	cpuMu        sync.Mutex
	lastTotal    uint64
	lastIdle     uint64
}

func NewCollector(cfg Config, store *Store) *Collector {
	hostname := hostHostname(cfg)
	identity := strings.TrimSpace(cfg.HostLabel)
	if identity == "" {
		identity = readFirst(filepath.Join(cfg.HostRoot, "etc", "machine-id"), filepath.Join(cfg.HostRoot, "etc", "hostname"))
	}
	if identity == "" {
		identity = hostname
	}
	if identity == "" {
		identity = "blackbox-local"
	}
	sum := sha256.Sum256([]byte(identity))
	hostID := "host-" + hex.EncodeToString(sum[:6])
	if strings.TrimSpace(cfg.HostLabel) != "" {
		hostname = strings.TrimSpace(cfg.HostLabel)
	}
	client, streamClient := newDockerClients(cfg.DockerSocket)
	return &Collector{
		cfg: cfg, store: store, hostID: hostID, hostname: hostname,
		docker: client, dockerStream: streamClient,
	}
}

func (c *Collector) LocalHostID() string { return c.hostID }

func (c *Collector) Run(ctx context.Context) {
	go c.runDockerEvents(ctx)
	go c.runPackageLogs(ctx)
	ticker := time.NewTicker(c.cfg.SampleEvery)
	defer ticker.Stop()
	go c.runJournal(ctx)
	for {
		c.sample(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (c *Collector) sample(ctx context.Context) {
	now := time.Now().UTC()
	metric := c.readMetric(now)
	dockerOK := c.dockerPing(ctx)
	containers, listOK := c.readContainers(ctx, now)
	dockerOK = dockerOK && listOK
	metric.ContainerCount = runningContainerCount(containers)
	for _, ctr := range containers {
		if err := c.store.saveContainer(ctx, ctr); err != nil {
			log.Printf("store container: %v", err)
		}
	}
	if dockerOK {
		c.removeMissingContainers(ctx, containers)
		c.store.reconcileReplacements(ctx, c.hostID, now)
	}
	host := c.makeHost(metric, now)
	host.ContainerCount = runningContainerCount(containers)
	if err := c.store.saveHost(ctx, host); err != nil {
		log.Printf("store host: %v", err)
	}
	if err := c.store.saveMetric(ctx, &metric); err != nil {
		log.Printf("store metric: %v", err)
	}
	c.evaluateAlerts(ctx, host, metric)
	c.runProbes(ctx, dockerOK, now)
	c.resolveQuietRestartLoops(ctx, now)
}

func (c *Collector) readMetric(now time.Time) Metric {
	proc := c.procDir()
	cpuPercent := c.readCPUPercent(filepath.Join(proc, "stat"))
	memUsed, memTotal := readMemory(filepath.Join(proc, "meminfo"))
	load1, load5, load15 := readLoads(filepath.Join(proc, "loadavg"))
	diskUsed, diskTotal := readDisk(c.cfg.DataDir)
	netRX, netTX := readNetwork(filepath.Join(proc, "net", "dev"))
	processes := countProcesses(proc)
	return Metric{
		HostID: c.hostID, CapturedAt: now.Format(time.RFC3339Nano), CPUPercent: cpuPercent,
		Load1: load1, Load5: load5, Load15: load15, MemoryUsedBytes: memUsed, MemoryTotalBytes: memTotal,
		DiskUsedBytes: diskUsed, DiskTotalBytes: diskTotal, NetRXBytes: netRX, NetTXBytes: netTX,
		ProcessCount: processes,
	}
}

func (c *Collector) makeHost(m Metric, at time.Time) Host {
	osName := readOSName(filepath.Join(c.cfg.HostRoot, "etc", "os-release"))
	if osName == "" {
		osName = runtime.GOOS
	}
	kernel := readFirst(filepath.Join(c.procDir(), "sys", "kernel", "osrelease"))
	if kernel == "" {
		kernel = runtime.GOOS
	}
	return Host{
		ID: c.hostID, Hostname: c.hostname, Name: c.hostname, Status: "up", OS: osName,
		Kernel: kernel, Arch: runtime.GOARCH, UptimeSeconds: readFloat(filepath.Join(c.procDir(), "uptime")),
		CPUPercent: m.CPUPercent, MemoryUsedBytes: m.MemoryUsedBytes, MemoryTotalBytes: m.MemoryTotalBytes,
		DiskUsedBytes: m.DiskUsedBytes, DiskTotalBytes: m.DiskTotalBytes, LastSeen: at.Format(time.RFC3339Nano), Source: "local",
	}
}

func (c *Collector) procDir() string {
	if isDir(c.cfg.HostProc) {
		return c.cfg.HostProc
	}
	return "/proc"
}

func (c *Collector) sysDir() string {
	if isDir(c.cfg.HostSys) {
		return c.cfg.HostSys
	}
	return "/sys"
}

func hostHostname(cfg Config) string {
	if value := strings.TrimSpace(cfg.HostLabel); value != "" {
		return value
	}
	if value := readFirst(filepath.Join(cfg.HostRoot, "etc", "hostname")); value != "" {
		return value
	}
	value, _ := os.Hostname()
	if value == "" {
		return "localhost"
	}
	return value
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func readFirst(paths ...string) string {
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err == nil {
			if value := strings.TrimSpace(string(data)); value != "" {
				return value
			}
		}
	}
	return ""
}

func readOSName(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "PRETTY_NAME=") {
			return strings.Trim(strings.TrimPrefix(line, "PRETTY_NAME="), `"'`)
		}
	}
	return ""
}

func readFloat(path string) float64 {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(data))
	if len(fields) == 0 {
		return 0
	}
	value, _ := strconv.ParseFloat(fields[0], 64)
	return value
}

func (c *Collector) readCPUPercent(path string) float64 {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	fields := strings.Fields(strings.SplitN(string(data), "\n", 2)[0])
	if len(fields) < 5 || fields[0] != "cpu" {
		return 0
	}
	var values []uint64
	for _, field := range fields[1:] {
		v, err := strconv.ParseUint(field, 10, 64)
		if err != nil {
			v = 0
		}
		values = append(values, v)
	}
	var total uint64
	for _, value := range values {
		total += value
	}
	idle := values[3]
	if len(values) > 4 {
		idle += values[4]
	}
	c.cpuMu.Lock()
	defer c.cpuMu.Unlock()
	if c.lastTotal == 0 || total <= c.lastTotal || idle < c.lastIdle {
		c.lastTotal, c.lastIdle = total, idle
		return 0
	}
	totalDelta, idleDelta := total-c.lastTotal, idle-c.lastIdle
	c.lastTotal, c.lastIdle = total, idle
	if totalDelta == 0 {
		return 0
	}
	return math.Max(0, math.Min(100, (1-float64(idleDelta)/float64(totalDelta))*100))
}

func readMemory(path string) (used, total int64) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, 0
	}
	values := map[string]int64{}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		v, err := strconv.ParseInt(fields[1], 10, 64)
		if err == nil {
			values[strings.TrimSuffix(fields[0], ":")] = v * 1024
		}
	}
	total = values["MemTotal"]
	available := values["MemAvailable"]
	if available == 0 {
		available = values["MemFree"] + values["Buffers"] + values["Cached"]
	}
	used = total - available
	if used < 0 {
		used = 0
	}
	return used, total
}

func readLoads(path string) (float64, float64, float64) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, 0, 0
	}
	fields := strings.Fields(string(data))
	if len(fields) < 3 {
		return 0, 0, 0
	}
	a, _ := strconv.ParseFloat(fields[0], 64)
	b, _ := strconv.ParseFloat(fields[1], 64)
	c, _ := strconv.ParseFloat(fields[2], 64)
	return a, b, c
}

func readDisk(path string) (used, total int64) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		return 0, 0
	}
	blockSize := int64(stat.Bsize)
	total = int64(stat.Blocks) * blockSize
	free := int64(stat.Bfree) * blockSize
	used = total - free
	if used < 0 {
		used = 0
	}
	return used, total
}

func readNetwork(path string) (rx, tx int64) {
	file, err := os.Open(path)
	if err != nil {
		return 0, 0
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.Contains(line, ":") {
			continue
		}
		parts := strings.SplitN(line, ":", 2)
		if strings.TrimSpace(parts[0]) == "lo" {
			continue
		}
		fields := strings.Fields(parts[1])
		if len(fields) < 9 {
			continue
		}
		a, _ := strconv.ParseInt(fields[0], 10, 64)
		b, _ := strconv.ParseInt(fields[8], 10, 64)
		rx += a
		tx += b
	}
	return rx, tx
}

func countProcesses(proc string) int {
	entries, err := os.ReadDir(proc)
	if err != nil {
		return 0
	}
	count := 0
	for _, entry := range entries {
		if entry.IsDir() {
			if _, err := strconv.Atoi(entry.Name()); err == nil {
				count++
			}
		}
	}
	return count
}

type dockerContainer struct {
	ID      string   `json:"Id"`
	Names   []string `json:"Names"`
	Image   string   `json:"Image"`
	State   string   `json:"State"`
	Status  string   `json:"Status"`
	Created int64    `json:"Created"`
}

func newDockerClient(socket string) *http.Client {
	client, _ := newDockerClients(socket)
	return client
}

func newDockerClients(socket string) (*http.Client, *http.Client) {
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, "unix", socket)
	}}
	return &http.Client{Transport: transport, Timeout: 5 * time.Second}, &http.Client{Transport: transport}
}

func (c *Collector) dockerRequest(ctx context.Context, method, path string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, method, "http://docker"+path, nil)
	if err != nil {
		return nil, err
	}
	client := c.docker
	if strings.HasPrefix(path, "/events?") {
		client = c.dockerStream
	}
	return client.Do(request)
}

func (c *Collector) dockerPing(ctx context.Context) bool {
	requestCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	response, err := c.dockerRequest(requestCtx, http.MethodGet, "/_ping")
	if err != nil {
		return false
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return false
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 64))
	return err == nil && strings.EqualFold(strings.TrimSpace(string(data)), "OK")
}

func (c *Collector) readContainers(ctx context.Context, now time.Time) ([]Container, bool) {
	requestCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	response, err := c.dockerRequest(requestCtx, http.MethodGet, "/containers/json?all=1")
	if err != nil {
		return nil, false
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, false
	}
	var listed []dockerContainer
	if err := json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(&listed); err != nil {
		return nil, false
	}
	result := make([]Container, len(listed))
	for i, raw := range listed {
		name := strings.TrimPrefix(firstString(raw.Names), "/")
		created := ""
		if raw.Created > 0 {
			created = time.Unix(raw.Created, 0).UTC().Format(time.RFC3339)
		}
		result[i] = Container{ID: raw.ID, HostID: c.hostID, Name: name, Image: raw.Image,
			State: raw.State, Status: raw.Status, CreatedAt: created, UpdatedAt: now.Format(time.RFC3339Nano)}
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for i := range result {
		if result[i].State != "running" {
			continue
		}
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			statsCtx, statsCancel := context.WithTimeout(ctx, 3*time.Second)
			defer statsCancel()
			c.enrichContainer(statsCtx, &result[index])
		}(i)
	}
	wg.Wait()
	return result, true
}

func firstString(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

func runningContainerCount(containers []Container) int {
	count := 0
	for _, container := range containers {
		if container.State == "running" {
			count++
		}
	}
	return count
}

func (c *Collector) enrichContainer(ctx context.Context, container *Container) {
	path := "/containers/" + url.PathEscape(container.ID) + "/stats?stream=false"
	response, err := c.dockerRequest(ctx, http.MethodGet, path)
	if err != nil {
		return
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return
	}
	var stats dockerStats
	if err := json.NewDecoder(io.LimitReader(response.Body, 2<<20)).Decode(&stats); err != nil {
		return
	}
	container.MemoryUsedBytes = int64(stats.MemoryStats.Usage)
	if cache := stats.MemoryStats.Stats["cache"]; cache > 0 && cache < uint64(container.MemoryUsedBytes) {
		container.MemoryUsedBytes -= int64(cache)
	}
	container.MemoryLimitBytes = int64(stats.MemoryStats.Limit)
	container.CPUPercent = dockerCPUPercent(stats)
	for _, network := range stats.Networks {
		container.NetRXBytes += int64(network.RxBytes)
		container.NetTXBytes += int64(network.TxBytes)
	}
	for _, item := range stats.BlkioStats.IoServiceBytesRecursive {
		switch strings.ToLower(item.Op) {
		case "read":
			container.BlockReadBytes += int64(item.Value)
		case "write":
			container.BlockWriteBytes += int64(item.Value)
		}
	}
}

type dockerStats struct {
	CPUStats struct {
		CPUUsage struct {
			TotalUsage  uint64   `json:"total_usage"`
			PercpuUsage []uint64 `json:"percpu_usage"`
		} `json:"cpu_usage"`
		SystemCPUUsage uint64 `json:"system_cpu_usage"`
		OnlineCPUs     uint32 `json:"online_cpus"`
	} `json:"cpu_stats"`
	PreCPUStats struct {
		CPUUsage struct {
			TotalUsage uint64 `json:"total_usage"`
		} `json:"cpu_usage"`
		SystemCPUUsage uint64 `json:"system_cpu_usage"`
	} `json:"precpu_stats"`
	MemoryStats struct {
		Usage uint64            `json:"usage"`
		Limit uint64            `json:"limit"`
		Stats map[string]uint64 `json:"stats"`
	} `json:"memory_stats"`
	Networks map[string]struct {
		RxBytes uint64 `json:"rx_bytes"`
		TxBytes uint64 `json:"tx_bytes"`
	} `json:"networks"`
	BlkioStats struct {
		IoServiceBytesRecursive []struct {
			Op    string `json:"op"`
			Value uint64 `json:"value"`
		} `json:"io_service_bytes_recursive"`
	} `json:"blkio_stats"`
}

func dockerCPUPercent(stats dockerStats) float64 {
	cpuDelta := stats.CPUStats.CPUUsage.TotalUsage - stats.PreCPUStats.CPUUsage.TotalUsage
	systemDelta := stats.CPUStats.SystemCPUUsage - stats.PreCPUStats.SystemCPUUsage
	if systemDelta == 0 || stats.CPUStats.CPUUsage.TotalUsage < stats.PreCPUStats.CPUUsage.TotalUsage || stats.CPUStats.SystemCPUUsage < stats.PreCPUStats.SystemCPUUsage {
		return 0
	}
	cpus := stats.CPUStats.OnlineCPUs
	if cpus == 0 {
		cpus = uint32(len(stats.CPUStats.CPUUsage.PercpuUsage))
	}
	if cpus == 0 {
		cpus = 1
	}
	return (float64(cpuDelta) / float64(systemDelta)) * float64(cpus) * 100
}

func (c *Collector) removeMissingContainers(ctx context.Context, containers []Container) {
	seen := make(map[string]struct{}, len(containers))
	for _, item := range containers {
		seen[item.ID] = struct{}{}
	}
	rows, err := c.store.db.QueryContext(ctx, `SELECT id FROM containers WHERE host_id=?`, c.hostID)
	if err != nil {
		return
	}
	var stale []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			if _, ok := seen[id]; !ok {
				stale = append(stale, id)
			}
		}
	}
	rows.Close()
	for _, id := range stale {
		_, _ = c.store.db.ExecContext(ctx, `DELETE FROM containers WHERE id=? AND host_id=?`, id, c.hostID)
	}
}

type dockerEvent struct {
	Type     string `json:"Type"`
	Action   string `json:"Action"`
	Status   string `json:"status"`
	Time     int64  `json:"time"`
	TimeNano int64  `json:"timeNano"`
	Actor    struct {
		ID         string            `json:"ID"`
		Attributes map[string]string `json:"Attributes"`
	} `json:"Actor"`
}

func (c *Collector) runDockerEvents(ctx context.Context) {
	filters := url.QueryEscape(`{"type":["container"]}`)
	since := time.Now().Add(-30 * time.Second).Unix()
	for ctx.Err() == nil {
		requestCtx, cancel := context.WithCancel(ctx)
		response, err := c.dockerRequest(requestCtx, http.MethodGet, "/events?since="+strconv.FormatInt(since, 10)+"&filters="+filters)
		if err != nil {
			cancel()
			sleepContext(ctx, 2*time.Second)
			continue
		}
		if response.StatusCode != http.StatusOK {
			response.Body.Close()
			cancel()
			sleepContext(ctx, 4*time.Second)
			continue
		}
		decoder := json.NewDecoder(bufio.NewReader(response.Body))
		for {
			var event dockerEvent
			if err := decoder.Decode(&event); err != nil {
				break
			}
			c.handleDockerEvent(ctx, event)
			if event.Time > 0 && event.Time > since {
				since = event.Time
			}
		}
		response.Body.Close()
		cancel()
		sleepContext(ctx, 2*time.Second)
	}
}

func sleepContext(ctx context.Context, delay time.Duration) {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}

func (c *Collector) handleDockerEvent(ctx context.Context, event dockerEvent) {
	if event.Type != "container" || event.Actor.ID == "" {
		return
	}
	action := event.Action
	if action == "" {
		action = event.Status
	}
	// Docker event strings can include a command after a colon for exec events.
	// Drop that suffix before it can be recorded in changes or event keys.
	if action == "exec_start" || action == "exec_create" || strings.HasPrefix(action, "exec_start:") || strings.HasPrefix(action, "exec_create:") {
		action, _, _ = strings.Cut(action, ":")
	}
	name := strings.TrimPrefix(event.Actor.Attributes["name"], "/")
	image := event.Actor.Attributes["image"]
	created := time.Now().UTC()
	if event.TimeNano > 0 {
		created = time.Unix(0, event.TimeNano).UTC()
	} else if event.Time > 0 {
		created = time.Unix(event.Time, 0).UTC()
	}
	eventTime := event.TimeNano
	if eventTime <= 0 && event.Time > 0 {
		eventTime = event.Time * int64(time.Second)
	}
	key := fmt.Sprintf("%s:%s:%d", event.Actor.ID, action, eventTime)
	inserted, err := c.store.markDockerEvent(ctx, key, created)
	if err != nil || !inserted {
		return
	}
	metadata, _ := json.Marshal(map[string]any{"container_id": event.Actor.ID, "name": name, "image": image, "action": action})
	_ = c.store.saveChange(ctx, Change{HostID: c.hostID, CreatedAt: created.Format(time.RFC3339Nano), Category: "container",
		Title: fmt.Sprintf("Container %s%s", action, namedSuffix(name)), Description: event.Actor.ID, Severity: "info", Source: "docker:event", Metadata: metadata})
	if action == "oom" {
		_ = c.store.openIncident(ctx, c.hostID, "critical", fmt.Sprintf("Container out of memory: %s", valueOr(name, event.Actor.ID[:min(len(event.Actor.ID), 12)])),
			"Docker reported an out-of-memory event.", "container-oom:"+event.Actor.ID, created)
	}
	if action == "die" {
		exitCode := event.Actor.Attributes["exitCode"]
		if exitCode != "" && exitCode != "0" {
			_ = c.store.openIncident(ctx, c.hostID, "warning", fmt.Sprintf("Container exited: %s", valueOr(name, event.Actor.ID[:min(len(event.Actor.ID), 12)])),
				"Container process exited with code "+exitCode, "container-exit:"+event.Actor.ID, created)
			if err := c.store.saveContainerCrash(ctx, c.hostID, event.Actor.ID, created); err == nil {
				count, countErr := c.store.recentContainerCrashes(ctx, c.hostID, event.Actor.ID, created.Add(-5*time.Minute))
				if countErr == nil && count >= 3 {
					_ = c.store.openIncident(ctx, c.hostID, "critical", fmt.Sprintf("Container restart loop: %s", valueOr(name, event.Actor.ID[:min(len(event.Actor.ID), 12)])),
						fmt.Sprintf("Container exited %d times in five minutes.", count), "container-restart-loop:"+event.Actor.ID, created)
				}
			}
		}
	}
	if action == "start" {
		_ = c.store.closeIncident(ctx, c.hostID, "container-exit:"+event.Actor.ID, created)
		_ = c.store.closeIncident(ctx, c.hostID, "container-oom:"+event.Actor.ID, created)
	}
	if action == "destroy" {
		_, _ = c.store.db.ExecContext(ctx, `DELETE FROM containers WHERE id=?`, event.Actor.ID)
		return
	}
	state := ""
	switch action {
	case "create":
		state = "created"
	case "start", "restart":
		state = "running"
	case "die", "stop":
		state = "exited"
	case "pause":
		state = "paused"
	case "unpause":
		state = "running"
	}
	if state != "" {
		_, _ = c.store.db.ExecContext(ctx, `UPDATE containers SET state=?,status=?,updated_at=? WHERE id=?`, state, action, created.Format(time.RFC3339Nano), event.Actor.ID)
	} else if strings.HasPrefix(action, "health_status") {
		_, _ = c.store.db.ExecContext(ctx, `UPDATE containers SET status=?,updated_at=? WHERE id=?`, strings.TrimSpace(strings.TrimPrefix(action, "health_status")), created.Format(time.RFC3339Nano), event.Actor.ID)
	}
}

func (c *Collector) resolveQuietRestartLoops(ctx context.Context, now time.Time) {
	_, _ = c.store.db.ExecContext(ctx, `DELETE FROM container_crashes WHERE event_at < ?`, now.Add(-24*time.Hour).Format(time.RFC3339Nano))
	rows, err := c.store.db.QueryContext(ctx, `SELECT host_id,substr(source,24),source FROM incidents WHERE status='open' AND source LIKE 'container-restart-loop:%'`)
	if err != nil {
		return
	}
	type incidentKey struct{ host, container, source string }
	var pending []incidentKey
	for rows.Next() {
		var item incidentKey
		if rows.Scan(&item.host, &item.container, &item.source) == nil {
			pending = append(pending, item)
		}
	}
	rows.Close()
	for _, item := range pending {
		var latest string
		err := c.store.db.QueryRowContext(ctx, `SELECT coalesce(max(event_at),'') FROM container_crashes WHERE host_id=? AND container_id=?`, item.host, item.container).Scan(&latest)
		if err != nil || latest == "" {
			continue
		}
		stamp, err := time.Parse(time.RFC3339Nano, latest)
		if err == nil && now.Sub(stamp) >= 10*time.Minute {
			_ = c.store.closeIncident(ctx, item.host, item.source, now)
		}
	}
}

func namedSuffix(name string) string {
	if name == "" {
		return ""
	}
	return " " + name
}

func valueOr(value, fallback string) string {
	if value != "" {
		return value
	}
	return fallback
}

func (c *Collector) runJournal(ctx context.Context) {
	interval := c.cfg.SampleEvery * 3
	if interval < 15*time.Second {
		interval = 15 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		c.collectJournal(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (c *Collector) collectJournal(ctx context.Context) {
	if !isDir(c.cfg.JournalDir) {
		return
	}
	commandCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	output, err := exec.CommandContext(commandCtx, "journalctl", "--directory="+c.cfg.JournalDir, "-o", "json", "-n", "100", "--no-pager").Output()
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(output), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var raw map[string]json.RawMessage
		if json.Unmarshal([]byte(line), &raw) != nil {
			continue
		}
		message := jsonString(raw["MESSAGE"])
		if message == "" {
			continue
		}
		timestamp := time.Now().UTC()
		if micros, err := strconv.ParseInt(jsonString(raw["__REALTIME_TIMESTAMP"]), 10, 64); err == nil && micros > 0 {
			timestamp = time.UnixMicro(micros).UTC()
		}
		unit := jsonString(raw["_SYSTEMD_UNIT"])
		if unit == "" {
			unit = jsonString(raw["SYSLOG_IDENTIFIER"])
		}
		entry := JournalEntry{HostID: c.hostID, Timestamp: timestamp.Format(time.RFC3339Nano),
			Priority: jsonString(raw["PRIORITY"]), Unit: unit, Message: message, BootID: jsonString(raw["_BOOT_ID"])}
		if err := c.store.saveJournal(ctx, entry); err != nil {
			log.Printf("store journal: %v", err)
		}
	}
}

func (c *Collector) runPackageLogs(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		c.collectPackageLogs(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (c *Collector) collectPackageLogs(ctx context.Context) {
	aptPath := filepath.Join(c.cfg.APTLogDir, "history.log")
	if data, err := readTail(aptPath, 2<<20); err == nil {
		c.parseAPTHistory(ctx, string(data))
	}
	if data, err := readTail(c.cfg.DPKGLog, 2<<20); err == nil {
		c.parseDPKGLog(ctx, string(data))
	}
}

func readTail(path string, limit int64) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	offset := int64(0)
	if info.Size() > limit {
		offset = info.Size() - limit
	}
	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		return nil, err
	}
	reader := bufio.NewReader(file)
	if offset > 0 {
		if _, err := reader.ReadString('\n'); err != nil && err != io.EOF {
			return nil, err
		}
	}
	return io.ReadAll(reader)
}

func (c *Collector) parseAPTHistory(ctx context.Context, contents string) {
	var started string
	operations := map[string][]string{}
	flush := func() {
		if started == "" || len(operations) == 0 {
			operations = map[string][]string{}
			return
		}
		at, err := time.ParseInLocation("2006-01-02 15:04:05", started, time.Local)
		if err != nil {
			at = time.Now()
		}
		keys := make([]string, 0, len(operations))
		for key := range operations {
			keys = append(keys, key)
		}
		// Stable ordering also makes the persisted event key deterministic.
		sort.Strings(keys)
		var titleParts, detailParts []string
		for _, key := range keys {
			names := uniqueStrings(operations[key])
			if len(names) > 20 {
				names = names[:20]
			}
			titleParts = append(titleParts, key)
			detailParts = append(detailParts, strings.Join(names, ", "))
		}
		seed := "apt:" + started + ":" + strings.Join(keys, ",") + ":" + strings.Join(detailParts, ",")
		key := fmt.Sprintf("apt:%x", sha256.Sum256([]byte(seed)))
		if inserted, markErr := c.store.markLogEvent(ctx, key, at); markErr == nil && inserted {
			_ = c.store.saveChange(ctx, Change{HostID: c.hostID, CreatedAt: at.UTC().Format(time.RFC3339Nano), Category: "packages",
				Title: "Package activity: " + strings.Join(titleParts, ", "), Description: strings.Join(detailParts, " | "),
				Severity: "info", Source: "apt:history.log"})
		}
		operations = map[string][]string{}
	}
	for _, line := range strings.Split(contents, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "Start-Date: ") {
			flush()
			started = strings.TrimSpace(strings.TrimPrefix(line, "Start-Date: "))
			continue
		}
		if strings.HasPrefix(line, "End-Date: ") {
			flush()
			started = ""
			continue
		}
		for _, label := range []string{"Install", "Upgrade", "Remove", "Purge"} {
			prefix := label + ": "
			if strings.HasPrefix(line, prefix) {
				operations[strings.ToLower(label)] = append(operations[strings.ToLower(label)], aptPackageNames(strings.TrimPrefix(line, prefix))...)
				break
			}
		}
	}
	flush()
}

func aptPackageNames(value string) []string {
	var names []string
	for _, item := range strings.Split(value, ",") {
		item = strings.TrimSpace(strings.SplitN(item, "(", 2)[0])
		fields := strings.Fields(item)
		if len(fields) > 0 && fields[0] != "" {
			names = append(names, fields[0])
		}
	}
	return names
}

func (c *Collector) parseDPKGLog(ctx context.Context, contents string) {
	for _, line := range strings.Split(contents, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		action := strings.ToLower(fields[2])
		switch action {
		case "install", "upgrade", "remove", "purge":
		default:
			continue
		}
		at, err := time.ParseInLocation("2006-01-02 15:04:05", fields[0]+" "+fields[1], time.Local)
		if err != nil {
			continue
		}
		name := fields[3]
		key := fmt.Sprintf("dpkg:%x", sha256.Sum256([]byte(line)))
		inserted, markErr := c.store.markLogEvent(ctx, key, at)
		if markErr != nil || !inserted {
			continue
		}
		_ = c.store.saveChange(ctx, Change{HostID: c.hostID, CreatedAt: at.UTC().Format(time.RFC3339Nano), Category: "packages",
			Title: fmt.Sprintf("Package %s: %s", action, name), Description: name, Severity: "info", Source: "dpkg:dpkg.log"})
	}
}

func uniqueStrings(values []string) []string {
	seen := map[string]struct{}{}
	result := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func jsonString(raw json.RawMessage) string {
	var value string
	if json.Unmarshal(raw, &value) == nil {
		return value
	}
	var values []string
	if json.Unmarshal(raw, &values) == nil && len(values) > 0 {
		return strings.Join(values, " ")
	}
	return ""
}

func (c *Collector) runProbes(ctx context.Context, dockerOK bool, now time.Time) {
	checks := []Probe{
		{ID: "host-proc", Name: "Host process metrics", Target: c.cfg.HostProc, Type: "filesystem", Status: "up", Message: "Readable"},
		{ID: "host-data", Name: "Persistent data filesystem", Target: c.cfg.DataDir, Type: "filesystem", Status: "up", Message: "Readable"},
	}
	if !isDir(c.cfg.HostProc) {
		checks[0].Status, checks[0].Message = "down", "Host proc mount is unavailable"
	}
	if _, err := os.Stat(c.cfg.DataDir); err != nil {
		checks[1].Status, checks[1].Message = "down", err.Error()
	}
	dockerProbe := Probe{ID: "docker-api", Name: "Docker API", Target: c.cfg.DockerSocket, Type: "docker", Status: "down", Message: "Docker socket unavailable"}
	if dockerOK {
		dockerProbe.Status, dockerProbe.Message = "up", "Docker API responded"
	}
	checks = append(checks, dockerProbe)
	journalProbe := Probe{ID: "host-journal", Name: "Host journal", Target: c.cfg.JournalDir, Type: "journal", Status: "unknown", Message: "Journal directory unavailable"}
	if isDir(c.cfg.JournalDir) {
		if _, err := exec.LookPath("journalctl"); err == nil {
			journalProbe.Status, journalProbe.Message = "up", "Journal directory and reader available"
		}
	}
	checks = append(checks, journalProbe)
	port := "7310"
	if _, hostPort, err := net.SplitHostPort(c.cfg.Listen); err == nil && hostPort != "" {
		port = hostPort
	}
	if strings.HasPrefix(c.cfg.Listen, ":") && strings.TrimPrefix(c.cfg.Listen, ":") != "" {
		port = strings.TrimPrefix(c.cfg.Listen, ":")
	}
	if self, ok := c.runConfiguredProbe(ctx, "Blackbox API=http://127.0.0.1:"+port+"/healthz"); ok {
		self.ID = "blackbox-api"
		self.Name = "Blackbox API"
		checks = append(checks, self)
	}
	for _, spec := range c.cfg.ProbeSpecs {
		probe, ok := c.runConfiguredProbe(ctx, spec)
		if ok {
			checks = append(checks, probe)
		}
	}
	for i := range checks {
		checks[i].HostID = c.hostID
		checks[i].CheckedAt = now.Format(time.RFC3339Nano)
		if err := c.store.trackProbe(ctx, checks[i]); err != nil {
			log.Printf("store probe: %v", err)
		}
	}
}

func (c *Collector) runConfiguredProbe(ctx context.Context, spec string) (Probe, bool) {
	name, target, ok := strings.Cut(spec, "=")
	name, target = strings.TrimSpace(name), strings.TrimSpace(target)
	if !ok || name == "" || target == "" {
		return Probe{}, false
	}
	probe := Probe{ID: "custom-" + safeID(name), Name: name, Target: target, Status: "down"}
	start := time.Now()
	probe.Type = "http"
	probeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var err error
	if strings.HasPrefix(target, "dns://") || strings.HasPrefix(target, "tls://") {
		return nameProbe(probeCtx, probe, start), true
	} else if strings.HasPrefix(target, "tcp://") {
		probe.Type = "tcp"
		var conn net.Conn
		conn, err = (&net.Dialer{Timeout: 2 * time.Second}).DialContext(probeCtx, "tcp", strings.TrimPrefix(target, "tcp://"))
		if conn != nil {
			conn.Close()
		}
	} else {
		var request *http.Request
		request, err = http.NewRequestWithContext(probeCtx, http.MethodGet, target, nil)
		if err == nil {
			var response *http.Response
			response, err = (&http.Client{Timeout: 3 * time.Second}).Do(request)
			if response != nil {
				response.Body.Close()
				if response.StatusCode < 200 || response.StatusCode >= 400 {
					err = fmt.Errorf("HTTP %d", response.StatusCode)
				}
			}
		}
	}
	probe.LatencyMS = float64(time.Since(start).Microseconds()) / 1000
	if err != nil {
		probe.Message = err.Error()
		return probe, true
	}
	probe.Status, probe.Message = "up", "Probe succeeded"
	return probe, true
}

func safeID(value string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(value) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
		if b.Len() >= 40 {
			break
		}
	}
	result := strings.Trim(b.String(), "-")
	if result == "" {
		return "probe"
	}
	return result
}

func (c *Collector) evaluateAlerts(ctx context.Context, host Host, metric Metric) {
	rows, err := c.store.db.QueryContext(ctx, `SELECT id,name,metric,operator,threshold,severity,status,host_id,triggered_at,last_value,message,enabled FROM alerts`)
	if err != nil {
		return
	}
	var alerts []Alert
	for rows.Next() {
		alert, scanErr := scanAlert(rows)
		if scanErr == nil {
			alerts = append(alerts, alert)
		}
	}
	rows.Close()
	values := map[string]float64{
		"cpu_percent":    metric.CPUPercent,
		"memory_percent": percentage(metric.MemoryUsedBytes, metric.MemoryTotalBytes),
		"disk_percent":   percentage(metric.DiskUsedBytes, metric.DiskTotalBytes),
		"load1":          metric.Load1, "load5": metric.Load5, "load15": metric.Load15,
	}
	now := time.Now().UTC()
	for _, alert := range alerts {
		if !alert.Enabled || (alert.HostID != "" && alert.HostID != host.ID) {
			continue
		}
		value, ok := values[alert.Metric]
		if !ok {
			continue
		}
		firing := compare(value, alert.Operator, alert.Threshold)
		wasFiring := alert.Status == "firing" && alert.HostID == host.ID
		alert.HostID = host.ID
		alert.LastValue = value
		if firing {
			alert.Status = "firing"
			if !wasFiring || alert.TriggeredAt == "" {
				alert.TriggeredAt = now.Format(time.RFC3339Nano)
			}
			alert.Message = fmt.Sprintf("%s is %.2f; threshold %s %.2f", alert.Metric, value, alert.Operator, alert.Threshold)
			_ = c.store.openIncident(ctx, host.ID, alert.Severity, alert.Name, alert.Message, "alert:"+alert.ID, now)
		} else {
			alert.Status = "ok"
			alert.TriggeredAt = ""
			alert.Message = ""
			_ = c.store.closeIncident(ctx, host.ID, "alert:"+alert.ID, now)
		}
		_ = c.store.updateAlertState(ctx, alert)
	}
}

func percentage(used, total int64) float64 {
	if total <= 0 {
		return 0
	}
	return (float64(used) / float64(total)) * 100
}

func compare(value float64, operator string, threshold float64) bool {
	switch operator {
	case ">":
		return value > threshold
	case ">=":
		return value >= threshold
	case "<":
		return value < threshold
	case "<=":
		return value <= threshold
	case "==":
		return value == threshold
	default:
		return false
	}
}
