package main

import (
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Listen       string
	DataDir      string
	Token        string
	HostLabel    string
	SampleEvery  time.Duration
	HostProc     string
	HostSys      string
	HostRoot     string
	JournalDir   string
	APTLogDir    string
	DPKGLog      string
	DockerSocket string
	AIURL        string
	AIAPIKey     string
	ProbeSpecs   []string
}

func loadConfig() Config {
	c := Config{
		Listen:       env("BLACKBOX_LISTEN", ":7310"),
		DataDir:      env("BLACKBOX_DATA_DIR", "/data"),
		Token:        os.Getenv("BLACKBOX_TOKEN"),
		HostLabel:    strings.TrimSpace(os.Getenv("BLACKBOX_HOST")),
		SampleEvery:  durationEnv("BLACKBOX_SAMPLE_INTERVAL", 10*time.Second),
		HostProc:     env("BLACKBOX_HOST_PROC", "/host/proc"),
		HostSys:      env("BLACKBOX_HOST_SYS", "/host/sys"),
		HostRoot:     env("BLACKBOX_HOST_ROOT", "/host/root"),
		JournalDir:   env("BLACKBOX_JOURNAL_DIR", "/host/root/var/log/journal"),
		APTLogDir:    env("BLACKBOX_APT_LOG_DIR", "/host/root/var/log/apt"),
		DPKGLog:      env("BLACKBOX_DPKG_LOG", "/host/root/var/log/dpkg.log"),
		DockerSocket: env("BLACKBOX_DOCKER_SOCKET", "/var/run/docker.sock"),
		AIURL:        env("BLACKBOX_AI_URL", "http://ai:8080"),
		AIAPIKey:     os.Getenv("BLACKBOX_AI_API_KEY"),
	}
	if c.SampleEvery < time.Second {
		c.SampleEvery = time.Second
	}
	if c.DataDir == "" {
		c.DataDir = "/data"
	}
	if specs := strings.TrimSpace(os.Getenv("BLACKBOX_PROBES")); specs != "" {
		for _, spec := range strings.Split(specs, ",") {
			if strings.TrimSpace(spec) != "" {
				c.ProbeSpecs = append(c.ProbeSpecs, strings.TrimSpace(spec))
			}
		}
	}
	return c
}

func env(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func durationEnv(key string, fallback time.Duration) time.Duration {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	if d, err := time.ParseDuration(value); err == nil {
		return d
	}
	if n, err := strconv.Atoi(value); err == nil && n > 0 {
		return time.Duration(n) * time.Second
	}
	return fallback
}
