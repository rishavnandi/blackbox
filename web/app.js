(() => {
  const $ = (selector, root = document) => root.querySelector(selector);
  const $$ = (selector, root = document) => [...root.querySelectorAll(selector)];
  const params = new URLSearchParams(location.search);
  const demoName = ["reboots", "deployments", "memory", "outages"].includes(params.get("demo")) ? params.get("demo") : null;
  const state = {
    demo: demoName,
    preview: Boolean(demoName),
    fallback: false,
    loading: false,
    refreshAgain: false,
    authError: false,
    view: "overview",
    hostId: "loki",
    range: "24h",
    metric: "cpu_percent",
    filter: "all",
    hosts: [],
    host: null,
    summary: null,
    metrics: [],
    changes: [],
    incidents: [],
    probes: [],
    alerts: [],
    journal: [],
    containers: [],
    models: [],
    opencodeVersion: "",
    modelId: "default",
    selectedEvent: null,
    selectedPoint: null,
    token: demoName ? "" : (localStorage.getItem("blackbox_token") || window.BLACKBOX_TOKEN || "")
  };
  const apiBase = String(window.BLACKBOX_API_BASE || "").replace(/\/$/, "");
  const GiB = 1024 ** 3;
  const pluralRules = new Intl.PluralRules("en");
  let drawerReturnFocus = null;
  const appearanceQuery = window.matchMedia("(prefers-color-scheme: dark)");

  function plural(count, one, other) {
    return `${count} ${pluralRules.select(count) === "one" ? one : other}`;
  }
  function fmtBytes(bytes, digits = 1) {
    const n = Number(bytes || 0);
    if (!Number.isFinite(n) || n <= 0) return "0 GB";
    return `${(n / GiB).toFixed(digits)} GB`;
  }
  function esc(value) {
    return String(value ?? "").replace(/[&<>"']/g, ch => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[ch]);
  }
  function slug(value) { return String(value || "event").toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, ""); }
  function when(value, options = {}) {
    if (!value) return "—";
    const d = value instanceof Date ? value : new Date(value);
    if (Number.isNaN(d.getTime())) return String(value);
    return new Intl.DateTimeFormat(undefined, { hour: "2-digit", minute: "2-digit", ...(options.date ? { month: "short", day: "numeric" } : {}) }).format(d);
  }
  function relative(value) {
    const time = new Date(value || Date.now()).getTime();
    const mins = Math.max(0, Math.round((Date.now() - time) / 60000));
    if (mins < 1) return "moments ago";
    if (mins < 60) return `${mins} min ago`;
    if (mins < 1440) return `${Math.floor(mins / 60)} hr ago`;
    return `${Math.floor(mins / 1440)} days ago`;
  }
  function fmtDuration(seconds) {
    const s = Math.max(0, Number(seconds || 0));
    const days = Math.floor(s / 86400), hours = Math.floor((s % 86400) / 3600), minutes = Math.floor((s % 3600) / 60);
    return days ? `${days}d ${hours}h` : hours ? `${hours}h ${minutes}m` : `${minutes}m`;
  }
  function showToast(message) {
    const node = $("#toast");
    node.textContent = message;
    node.classList.add("show");
    clearTimeout(showToast.timer);
    showToast.timer = setTimeout(() => node.classList.remove("show"), 2600);
  }
  function setExportOpen(open) {
    const menu = $("#exportMenu");
    const button = $("#exportButton");
    menu.classList.toggle("is-open", open);
    menu.setAttribute("aria-hidden", String(!open));
    button.setAttribute("aria-expanded", String(open));
  }
  function showDrawer(id) {
    setExportOpen(false);
    if ($(".drawer.open")) closeDrawers(false);
    drawerReturnFocus = document.activeElement;
    const drawer = $(`#${id}`);
    $("#shade").hidden = false;
    $("#appShell").inert = true;
    drawer.classList.add("open");
    drawer.setAttribute("aria-hidden", "false");
    drawer.setAttribute("aria-modal", "true");
    $$(`[aria-controls="${id}"]`).forEach(button => button.setAttribute("aria-expanded", "true"));
    const focusTarget = drawer.querySelector("button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), a[href], [tabindex]:not([tabindex='-1'])") || drawer;
    focusTarget.focus({ preventScroll: true });
  }
  function closeDrawers(restoreFocus = true) {
    $$(".drawer.open").forEach(d => {
      d.classList.remove("open");
      d.setAttribute("aria-hidden", "true");
      d.removeAttribute("aria-modal");
      $$(`[aria-controls="${d.id}"]`).forEach(button => button.setAttribute("aria-expanded", "false"));
    });
    $("#shade").hidden = true;
    $("#appShell").inert = false;
    if (restoreFocus && drawerReturnFocus?.isConnected) drawerReturnFocus.focus({ preventScroll: true });
    drawerReturnFocus = null;
  }
  function applyAppearance(mode, persist = false) {
    if (!["system", "light", "dark"].includes(mode)) mode = "system";
    if (persist) {
      document.documentElement.classList.add("theme-switching");
      void document.documentElement.offsetHeight;
    }
    document.documentElement.dataset.theme = mode;
    const dark = mode === "dark" || (mode === "system" && appearanceQuery.matches);
    document.documentElement.dataset.resolvedTheme = dark ? "dark" : "light";
    document.documentElement.style.colorScheme = dark ? "dark" : "light";
    const themeColor = $("meta[name='theme-color']");
    if (themeColor) themeColor.content = dark ? "#000000" : "#ffffff";
    $$('input[name="appearance"]').forEach(input => { input.checked = input.value === mode; });
    if (persist) {
      try {
        localStorage.setItem("blackbox_theme", mode);
        localStorage.removeItem("blackbox_dark");
      } catch {}
      requestAnimationFrame(() => document.documentElement.classList.remove("theme-switching"));
    }
    requestAnimationFrame(drawChart);
  }
  function setupAppearance() {
    applyAppearance(document.documentElement.dataset.theme);
    $$('input[name="appearance"]').forEach(input => input.addEventListener("change", event => applyAppearance(event.target.value, true)));
    const syncSystemAppearance = () => {
      if (document.documentElement.dataset.theme === "system") applyAppearance("system");
    };
    if (appearanceQuery.addEventListener) appearanceQuery.addEventListener("change", syncSystemAppearance);
    else appearanceQuery.addListener(syncSystemAppearance);
  }
  function setAuthNotice(show) {
    $("#authNotice").hidden = !show;
    document.body.classList.toggle("signed-out", show);
  }
  function setToken(token) {
    if (state.preview) { showToast("Token settings are disabled in demo mode"); return false; }
    state.token = token.trim();
    if (state.token) localStorage.setItem("blackbox_token", state.token);
    else localStorage.removeItem("blackbox_token");
    setAuthNotice(false);
    showToast(state.token ? "Recorder token saved" : "Recorder token cleared");
    return true;
  }
  async function api(path, options = {}) {
    const headers = new Headers(options.headers || {});
    if (state.token) headers.set("Authorization", `Bearer ${state.token}`);
    if (options.body && !headers.has("Content-Type")) headers.set("Content-Type", "application/json");
    const response = await fetch(`${apiBase}/api/v1${path}`, { ...options, headers, credentials: "same-origin" });
    if (response.status === 401 || response.status === 403) { state.authError = true; setAuthNotice(true); }
    if (!response.ok) {
      const body = await response.json().catch(() => ({}));
      throw Object.assign(new Error(typeof body.error === "string" ? body.error : `Recorder returned ${response.status}`), {status: response.status});
    }
    return response.json();
  }
  function listEnvelope(value) { return Array.isArray(value) ? value : Array.isArray(value?.items) ? value.items : []; }

  function makeFixture(kind) {
    const now = Date.now();
    const hostName = kind === "memory" ? "Morrow" : kind === "outages" ? "Northstar" : "Loki";
    const host = { id: slug(hostName), name: hostName, hostname: `${hostName.toLowerCase()}.local`, status: kind === "outages" ? "down" : "up", os: "Ubuntu 24.04", kernel: "6.8.0-49-generic", arch: "x86_64", uptime_seconds: 105480, cpu_percent: 12, memory_used_bytes: 1.4 * GiB, memory_total_bytes: 23 * GiB, disk_used_bytes: 18 * GiB, disk_total_bytes: 96 * GiB, container_count: 3, last_seen: new Date(now - 12_000).toISOString(), source: "blackbox-agent" };
    if (kind === "memory") { host.cpu_percent = 28; host.memory_used_bytes = 19.1 * GiB; host.container_count = 5; }
    if (kind === "outages") { host.cpu_percent = 4; host.container_count = 3; }
    const points = [];
    const total = state.range === "7d" ? 168 : state.range === "6h" ? 72 : 96;
    const step = state.range === "7d" ? 3600000 : state.range === "6h" ? 300000 : 900000;
    for (let i = 0; i < total; i++) {
      let cpu = 6 + Math.abs(Math.sin(i * 1.79) * 5) + Math.abs(Math.sin(i * .31) * 3);
      const rebootIndex = Math.round(total * .625);
      if (i === 15 || i === 16 || i === 34 || i === 56) cpu += 10 + (i % 3) * 8;
      if (Math.abs(i - Math.round(total * .31)) < 3) cpu += 14 + Math.abs(2 - Math.abs(i - Math.round(total * .31))) * 9;
      if (Math.abs(i - Math.round(total * .625)) < 2) cpu += kind === "reboots" ? 28 - Math.abs(i - rebootIndex) * 10 : 13;
      if (Math.abs(i - Math.round(total * .89)) < 2) cpu += 12;
      if (kind === "outages" && i > total * .6 && i < total * .78) cpu = 1 + (i % 3);
      if (kind === "memory") cpu = Math.min(61, cpu + 12);
      const memoryPct = kind === "memory" ? 63 + Math.max(0, Math.sin(i / 7) * 18) + (i > total * .72 ? 13 : 0) : 4 + (Math.sin(i * .4) + 1) * 2;
      const stamp = new Date(now - (total - 1 - i) * step);
      points.push({ id: `fixture-metric-${i}`, host_id: host.id, captured_at: stamp.toISOString(), cpu_percent: Math.min(99, cpu), load1: Math.max(.1, cpu / 16), load5: Math.max(.1, cpu / 21), load15: Math.max(.1, cpu / 26), memory_used_bytes: host.memory_total_bytes * memoryPct / 100, memory_total_bytes: host.memory_total_bytes, disk_used_bytes: host.disk_used_bytes, disk_total_bytes: host.disk_total_bytes, process_count: 173 + (i % 8), container_count: host.container_count });
    }
    const eventAt = (fraction) => new Date(now - (total - 1 - Math.round(total * fraction)) * step).toISOString();
    let changes = [], incidents = [], journal = [];
    const addChange = (id, category, title, description, fraction, severity = "info", source = "systemd") => changes.push({ id, host_id: host.id, created_at: eventAt(fraction), category, title, description, severity, source, metadata: { host: host.hostname } });
    if (kind === "deployments") {
      addChange("chg-1", "deployment", "Deploy · code-forge v4.2", "Release promoted to production by deploy key. Container replaced cleanly.", .22, "info", "docker");
      addChange("chg-2", "deployment", "Deploy · media-worker 2.8.0", "Image updated and health check passed in 14 seconds.", .48, "info", "docker");
      addChange("chg-3", "deployment", "Config reload · edge-proxy", "TLS policy and upstream timeout updated.", .73, "info", "systemd");
      addChange("chg-4", "system", "Kernel package installed", "Ubuntu kernel package 6.8.0-49-generic installed; reboot pending.", .86, "warning", "apt");
    } else if (kind === "memory") {
      addChange("chg-1", "system", "Memory pressure rising", "Media worker reached 1.8 GB resident memory; host remained responsive.", .44, "warning", "blackbox");
      addChange("chg-2", "system", "Swap activity detected", "Swap-in rate held above 18 MB/s for 6 minutes.", .62, "warning", "kernel");
      addChange("chg-3", "deployment", "Deploy · media-worker 2.8.0", "New worker image started during elevated memory pressure.", .78, "info", "docker");
      incidents.push({ id: "inc-mem", host_id: host.id, status: "open", severity: "warning", title: "Memory usage above 80%", description: "Morrow memory utilization crossed 80% and remained elevated for 11 minutes.", started_at: eventAt(.67), updated_at: eventAt(.92), source: "memory threshold", acknowledged: false });
    } else if (kind === "outages") {
      addChange("chg-1", "system", "Probe failures began", "HTTPS checks to northstar.local timed out from the recorder.", .56, "critical", "probe");
      addChange("chg-2", "system", "Host became unreachable", "No heartbeat received for 4 minutes; container telemetry paused.", .62, "critical", "blackbox-agent");
      addChange("chg-3", "system", "Host returned", "Recorder reconnected. Three containers reported healthy.", .79, "info", "blackbox-agent");
      incidents.push({ id: "inc-out-1", host_id: host.id, status: "resolved", severity: "critical", title: "Northstar unreachable", description: "Host heartbeat and HTTPS probes failed. Connectivity returned after a 7 minute interruption.", started_at: eventAt(.57), updated_at: eventAt(.8), resolved_at: eventAt(.8), source: "heartbeat", acknowledged: true });
      incidents.push({ id: "inc-out-2", host_id: host.id, status: "open", severity: "warning", title: "Elevated response time", description: "HTTPS response time is above the 500 ms alert threshold.", started_at: eventAt(.89), updated_at: eventAt(.96), source: "probe", acknowledged: false });
    } else {
      addChange("chg-1", "system", "Host reboot", "Graceful restart requested; all tracked services returned healthy.", .625, "warning", "kernel");
      addChange("chg-2", "system", "Container started · code-forge", "Container resumed after host boot.", .639, "info", "docker");
      addChange("chg-3", "system", "Container started · badge-api", "Container resumed after host boot.", .641, "info", "docker");
      addChange("chg-4", "system", "Container started · media-worker", "Container resumed after host boot.", .646, "info", "docker");
      incidents.push({ id: "inc-reboot", host_id: host.id, status: "resolved", severity: "warning", title: "Host reboot observed", description: "Loki restarted cleanly. Service recovery completed in 67 seconds.", started_at: eventAt(.625), updated_at: eventAt(.65), resolved_at: eventAt(.65), source: "kernel", acknowledged: true });
    }
    if (kind === "reboots") {
      const base = eventAt(.625);
      journal = [
        { id: "j1", host_id: host.id, timestamp: base, priority: "notice", unit: "kernel", message: "Initiating system reboot (SIGTERM, graceful).", boot_id: "8d3bf2b1" },
        { id: "j2", host_id: host.id, timestamp: new Date(new Date(base).getTime() + 18000).toISOString(), priority: "info", unit: "systemd", message: "Stopping 3 services (code-forge, badge-api, media-worker).", boot_id: "8d3bf2b1" },
        { id: "j3", host_id: host.id, timestamp: new Date(new Date(base).getTime() + 67000).toISOString(), priority: "info", unit: "systemd", message: "System rebooted successfully (boot ID 4f2a9e3c).", boot_id: "4f2a9e3c" }
      ];
    } else {
      journal = changes.slice(0, 3).map((change, index) => ({ id: `j${index + 1}`, host_id: host.id, timestamp: change.created_at, priority: change.severity, unit: change.source, message: change.description, boot_id: "4f2a9e3c" }));
    }
    const containers = [
      { id: "container-code-forge", host_id: host.id, name: "code-forge", image: "local/code-forge:4.2", state: "running", status: "Up 2 hours", created_at: eventAt(.625), cpu_percent: kind === "memory" ? 8.1 : 2.1, memory_used_bytes: (kind === "memory" ? 1.8 : .34) * GiB, memory_limit_bytes: 4 * GiB, updated_at: new Date(now - 11000).toISOString() },
      { id: "container-badge-api", host_id: host.id, name: "badge-api", image: "local/badge-api:2.3", state: "running", status: "Up 2 hours", created_at: eventAt(.625), cpu_percent: .7, memory_used_bytes: .21 * GiB, memory_limit_bytes: 2 * GiB, updated_at: new Date(now - 11000).toISOString() },
      { id: "container-media-worker", host_id: host.id, name: "media-worker", image: "local/media-worker:2.8.0", state: "running", status: "Up 2 hours", created_at: eventAt(.625), cpu_percent: kind === "memory" ? 14 : 4.3, memory_used_bytes: (kind === "memory" ? 4.3 : .83) * GiB, memory_limit_bytes: 8 * GiB, updated_at: new Date(now - 11000).toISOString() }
    ];
    const probes = [
      { id: "probe-code-forge", name: "Code Forge", target: "http://localhost:3000", type: "http", host_id: host.id, status: kind === "outages" ? "down" : "up", latency_ms: 34, checked_at: new Date(now - 30000).toISOString(), message: "HTTP 200" },
      { id: "probe-badge-api", name: "Badge API", target: "http://localhost:5000", type: "http", host_id: host.id, status: "up", latency_ms: 21, checked_at: new Date(now - 26000).toISOString(), message: "HTTP 200" },
      { id: "probe-media-worker", name: "Media Worker", target: "http://localhost:8090", type: "http", host_id: host.id, status: "up", latency_ms: 58, checked_at: new Date(now - 22000).toISOString(), message: "HTTP 200" }
    ];
    return { host, hosts: [host], summary: { host_count: 1, hosts_up: host.status === "up" ? 1 : 0, hosts_down: host.status === "down" ? 1 : 0, cpu_percent: host.cpu_percent, memory_used_bytes: host.memory_used_bytes, memory_total_bytes: host.memory_total_bytes, open_incidents: incidents.filter(x => x.status === "open").length, containers_running: host.container_count, probes_up: probes.filter(p => p.status === "up").length, probes_total: probes.length, updated_at: host.last_seen }, metrics: points, changes, incidents, journal, probes, containers, alerts: [] };
  }

  function applyFixture(kind, isFallback = false) {
    const fixture = makeFixture(kind);
    Object.assign(state, fixture, { demo: kind, preview: true, fallback: isFallback, hostId: fixture.host.id, models: [{ id: "preview", name: "Preview assistant" }], opencodeVersion: "", modelId: "preview" });
    renderAll();
  }
  function normalizeHost(host) {
    if (!host) return null;
    return { ...host, id: host.id || host.host_id || host.hostname || "host", name: host.name || host.hostname || host.id || "Host" };
  }
  function latestMetric(list, hostId) {
    const subset = list.filter(x => !hostId || !x.host_id || x.host_id === hostId);
    return subset.sort((a, b) => new Date(a.captured_at || 0) - new Date(b.captured_at || 0)).at(-1) || null;
  }
  let discoveryVersion = 0;
  async function discoverModels(force = false) {
    if (state.preview || !state.token || (!force && Date.now() < state.nextDiscovery)) return;
    const version = ++discoveryVersion;
    state.nextDiscovery = Date.now() + 60000;
    state.discovering = true;
    renderModels();
    try {
      const modelsResult = await api(force ? "/ai/models?refresh=1" : "/ai/models");
      if (version !== discoveryVersion) return;
      state.ggufEnabled = Boolean(modelsResult?.gguf_enabled);
      state.opencodeVersion = typeof modelsResult?.opencode_version === "string" ? modelsResult.opencode_version : "";
      state.models = Array.isArray(modelsResult?.models) ? modelsResult.models : listEnvelope(modelsResult);
      state.models = state.models.map(model => typeof model === "string" ? { id: model, name: model } : { id: model.id || model.name || "default", name: model.name || model.id || "Default model" });
    } catch {
      if (version !== discoveryVersion) return;
      state.nextDiscovery = Date.now() + 10000;
      state.models = [];
      state.ggufEnabled = false;
    } finally {
      if (version === discoveryVersion) {
        state.discovering = false;
        renderModels();
      }
    }
  }
  async function loadLive() {
    if (state.loading) { state.refreshAgain = true; return; }
    state.loading = true;
    state.authError = false;
    try {
      const [summaryResult, hostsResult] = await Promise.all([api("/summary").catch(() => null), api("/hosts").catch(() => null)]);
      if (!summaryResult && !hostsResult) throw new Error("Recorder unavailable");
      const hosts = listEnvelope(hostsResult).map(normalizeHost);
      if (hosts.length) {
        state.hosts = hosts;
        if (!hosts.some(host => host.id === state.hostId)) state.hostId = hosts[0].id;
        state.host = hosts.find(host => host.id === state.hostId) || hosts[0];
      } else {
        state.hosts = [];
        state.host = normalizeHost({ id: state.hostId, name: "Recorder" });
      }
      void discoverModels();
      const hostQuery = encodeURIComponent(state.hostId);
      const [metricsResult, changesResult, incidentsResult, probesResult, alertsResult, journalResult, containersResult] = await Promise.all([
        api(`/metrics?host=${hostQuery}&range=${encodeURIComponent(state.range)}`).catch(() => null),
        api(`/changes?host=${hostQuery}&limit=120`).catch(() => null), api(`/incidents?status=all&limit=120`).catch(() => null),
        api("/probes").catch(() => null), api("/alerts").catch(() => null), api(`/journal?host=${hostQuery}&limit=120`).catch(() => null),
        api("/containers").catch(() => null)
      ]);
      state.summary = summaryResult || {};
      state.metrics = listEnvelope(metricsResult).sort((a, b) => new Date(a.captured_at) - new Date(b.captured_at));
      state.changes = listEnvelope(changesResult);
      state.incidents = listEnvelope(incidentsResult).filter(item => !item.host_id || item.host_id === state.hostId);
      state.probes = listEnvelope(probesResult).filter(item => !item.host_id || item.host_id === state.hostId);
      state.alerts = listEnvelope(alertsResult).filter(item => !item.host_id || item.host_id === state.hostId);
      state.journal = listEnvelope(journalResult).sort((a, b) => new Date(a.timestamp) - new Date(b.timestamp));
      state.containers = listEnvelope(containersResult).filter(item => !item.host_id || item.host_id === state.hostId);
      if (!state.host) state.host = normalizeHost(state.hosts[0]) || normalizeHost({ id: state.hostId, name: "Recorder" });
      state.demo = null;
      state.preview = false;
      state.fallback = false;
      setAuthNotice(state.authError);
      renderAll();
    } catch (error) {
      if (error.status === 401 || error.status === 403 || !state.token) setAuthNotice(true);
      state.demo = null;
      state.preview = false;
      state.fallback = false;
      state.hosts = [];
      state.host = normalizeHost({ id: "recorder", name: "Recorder", status: "down" });
      state.hostId = state.host.id;
      state.summary = {};
      state.metrics = [];
      state.changes = [];
      state.incidents = [];
      state.probes = [];
      state.alerts = [];
      state.journal = [];
      state.containers = [];
      state.models = [];
      renderAll();
      if (state.authError) showToast("Check the recorder token"); else if (error.status !== 401 && error.status !== 403) showToast("Could not reach a Blackbox recorder");
    } finally {
      state.loading = false;
      if (state.refreshAgain) { state.refreshAgain = false; if (!document.hidden) loadLive(); }
    }
  }

  function seriesTokens(css) {
    if (state.metric === "memory") return { stroke: css.getPropertyValue("--series-memory").trim(), rgb: css.getPropertyValue("--series-memory-rgb").trim() || "225, 86, 124" };
    if (state.metric === "load1") return { stroke: css.getPropertyValue("--series-load").trim(), rgb: css.getPropertyValue("--series-load-rgb").trim() || "255, 152, 56" };
    return { stroke: css.getPropertyValue("--series-cpu").trim(), rgb: css.getPropertyValue("--series-cpu-rgb").trim() || "117, 83, 255" };
  }
  function toChartValue(point) {
    if (state.metric === "memory") {
      const used = Number(point.memory_used_bytes || 0), total = Number(point.memory_total_bytes || state.host?.memory_total_bytes || 1);
      return total ? used / total * 100 : 0;
    }
    if (state.metric === "load1") return Number(point.load1 || 0);
    return Number(point.cpu_percent || 0);
  }
  function chartMax() {
    if (state.metric !== "load1") return 100;
    return Math.max(4, ...state.metrics.map(toChartValue).filter(Number.isFinite)) * 1.15;
  }
  function fraction(stamp) {
    const rows = state.metrics;
    if (rows.length < 2) return .5;
    const first = Date.parse(rows[0].captured_at);
    return (Date.parse(stamp) - first) / Math.max(1, Date.parse(rows.at(-1).captured_at) - first);
  }
  function nearest(f) {
    const rows = state.metrics;
    let lo = 0, hi = rows.length - 1;
    while (lo < hi) {
      const mid = Math.floor((lo + hi) / 2);
      if (fraction(rows[mid].captured_at) < f) lo = mid + 1;
      else hi = mid;
    }
    return lo && f - fraction(rows[lo - 1].captured_at) < fraction(rows[lo].captured_at) - f ? lo - 1 : lo;
  }
  function sampleLabel(point) {
    const load = state.metric === "load1";
    return toChartValue(point).toFixed(load ? 2 : 1) + (load ? "" : "%");
  }
  function drawChart() {
    const canvas = $("#metricsChart");
    if (!canvas) return;
    const box = canvas.getBoundingClientRect();
    if (!box.width || !box.height) return;
    const ratio = Math.max(1, window.devicePixelRatio || 1);
    canvas.width = Math.round(box.width * ratio);
    canvas.height = Math.round(box.height * ratio);
    const ctx = canvas.getContext("2d");
    ctx.setTransform(ratio, 0, 0, ratio, 0, 0);
    const width = box.width, height = box.height, left = 46, right = 4, top = 8, bottom = 6, plotW = width - left - right, plotH = height - top - bottom;
    const css = getComputedStyle(document.documentElement);
    const grid = css.getPropertyValue("--border-subtle").trim();
    const muted = css.getPropertyValue("--text-muted").trim();
    const { stroke, rgb } = seriesTokens(css);
    $("#chartWrap").style.setProperty("--cursor-color", stroke);
    ctx.clearRect(0, 0, width, height);
    ctx.font = '11px "IBM Plex Mono", ui-monospace, SFMono-Regular, Menlo, monospace';
    ctx.textAlign = "right";
    ctx.textBaseline = "middle";
    for (let index = 0; index <= 4; index++) {
      const y = Math.round(top + plotH * index / 4) + 0.5;
      ctx.save();
      ctx.beginPath();
      if (index > 0 && index < 4) ctx.setLineDash([2, 4]);
      ctx.moveTo(left, y);
      ctx.lineTo(width - right, y);
      ctx.strokeStyle = grid;
      ctx.lineWidth = 1;
      ctx.stroke();
      ctx.restore();
      const value = state.metric === "load1" ? `${(chartMax() * (1 - index / 4)).toFixed(1)}` : `${100 - index * 25}%`;
      ctx.fillStyle = muted;
      ctx.fillText(value, left - 10, y);
    }
    const rows = state.metrics;
    if (!rows.length) { canvas._plot = null; return; }
    const max = chartMax();
    const pointAt = point => ({
      x: left + fraction(point.captured_at) * plotW,
      y: top + plotH * (1 - Math.min(max, Math.max(0, toChartValue(point))) / max)
    });
    const first = pointAt(rows[0]), last = pointAt(rows.at(-1));
    ctx.beginPath();
    ctx.moveTo(first.x, top + plotH);
    ctx.lineTo(first.x, first.y);
    rows.slice(1).forEach(point => {
      const { x, y } = pointAt(point);
      ctx.lineTo(x, y);
    });
    ctx.lineTo(last.x, top + plotH);
    ctx.closePath();
    const area = ctx.createLinearGradient(0, top, 0, top + plotH);
    area.addColorStop(0, `rgba(${rgb}, 0.18)`);
    area.addColorStop(1, `rgba(${rgb}, 0)`);
    ctx.fillStyle = area;
    ctx.fill();
    ctx.beginPath();
    rows.forEach((point, index) => {
      const { x, y } = pointAt(point);
      if (!index || (fraction(point.captured_at) - fraction(rows[index-1].captured_at)) * rows.length > 3) ctx.moveTo(x, y);
      else ctx.lineTo(x, y);
    });
    ctx.strokeStyle = stroke;
    ctx.lineWidth = 1.85;
    ctx.lineJoin = "round";
    ctx.lineCap = "round";
    ctx.stroke();
    if (state.selectedPoint != null && state.selectedPoint < rows.length) {
      const pt = pointAt(rows[state.selectedPoint]);
      ctx.beginPath();
      ctx.arc(pt.x, pt.y, 4, 0, Math.PI * 2);
      ctx.fillStyle = stroke;
      ctx.fill();
    }
    canvas._plot = { left, right, top, bottom, plotW, plotH, max };
  }
  function setupChartInteraction() {
    const canvas = $("#metricsChart");
    const cursor = document.createElement("span");
    cursor.className = "chart-cursor";
    cursor.hidden = true;
    canvas.after(cursor);
    const controls = $(".chart-controls");
    function positionSelection() {
      const active = controls.querySelector(".selected");
      if (!active || !controls.offsetWidth) return;
      controls.style.setProperty("--offset", active.offsetLeft + "px");
      controls.style.setProperty("--segment", active.offsetWidth + "px");
    }
    controls.querySelectorAll("button").forEach(item => item.setAttribute("aria-pressed", item.classList.contains("selected")));
    new ResizeObserver(positionSelection).observe(controls);
    controls.addEventListener("click", positionSelection);
    requestAnimationFrame(positionSelection);

    canvas.addEventListener("keydown", event => {
      if (!state.metrics.length || !["Escape","ArrowLeft","ArrowRight"].includes(event.key)) return;
      event.preventDefault();
      const step = event.key === "ArrowLeft" ? -1 : 1;
      state.selectedPoint = event.key === "Escape" ? null : Math.min(state.metrics.length - 1, Math.max(0, (state.selectedPoint ?? (step < 0 ? state.metrics.length : -1)) + step));
      renderChart();
    });
    canvas.addEventListener("pointermove", event => {
      if (!state.metrics.length || !canvas._plot) return;
      const rect = canvas.getBoundingClientRect(), plot = canvas._plot;
      const x = Math.max(plot.left, Math.min(plot.left + plot.plotW, event.clientX - rect.left));
      const index = nearest((x - plot.left) / plot.plotW);
      const point = state.metrics[index];
      const tooltip = $("#chartTooltip");
      tooltip.textContent = when(point.captured_at, {date:state.range==="7d"}) + " · " + sampleLabel(point);
      const sampleX = plot.left + fraction(point.captured_at) * plot.plotW;
      const sampleY = plot.top + plot.plotH * (1 - Math.min(1, Math.max(0, toChartValue(point) / plot.max)));
      cursor.hidden = false;
      cursor.style.transform = `translateX(${sampleX}px)`;
      cursor.style.setProperty("--ordinate", `${sampleY}px`);
      tooltip.style.display = "block";
      tooltip.style.left = `${Math.max(4, Math.min(rect.width - tooltip.offsetWidth - 4, sampleX + 12))}px`;
      tooltip.style.top = `${Math.max(6, sampleY - 34)}px`;
    });
    const clearCursor = () => { cursor.hidden = true; $("#chartTooltip").style.display = "none"; };
    canvas.addEventListener("pointerleave", clearCursor);
    canvas.addEventListener("pointercancel", clearCursor);
    canvas.addEventListener("keydown", clearCursor);
    canvas.addEventListener("click", clearCursor);
    canvas.addEventListener("click", event => {
      if (!state.metrics.length || !canvas._plot) return;
      const plot = canvas._plot, rect = canvas.getBoundingClientRect();
      state.selectedPoint = nearest((event.clientX - rect.left - plot.left) / plot.plotW);
      renderChart();
    });
  }
  function eventTime(event) { return event.created_at || event.started_at || event.timestamp || event.captured_at || new Date().toISOString(); }
  function allEvents() {
    const changes = state.changes.map(item => ({ ...item, kind: "change", time: item.created_at || item.timestamp, title: item.title || item.category || "Recorded change", description: item.description || item.message || "", source: item.source || item.unit || "system" }));
    const incidents = state.incidents.map(item => ({ ...item, kind: "incident", time: item.started_at || item.updated_at, title: item.title || "Incident", description: item.description || "", source: item.source || "recorder" }));
    const journal = state.journal.map(item => ({ ...item, kind: "journal", time: item.timestamp, title: item.unit || "Journal entry", description: item.message || "", source: item.unit || "journal" }));
    const seen = new Set();
    return [...changes, ...incidents, ...journal].filter(item => {
      const key = `${item.kind}-${item.id || item.time}-${item.title}`;
      if (seen.has(key)) return false; seen.add(key); return true;
    }).sort((a, b) => new Date(a.time || eventTime(a)) - new Date(b.time || eventTime(b)));
  }
  function importantEvent() {
    const incident = state.incidents.find(item => /reboot|unreachable|memory|outage/i.test(`${item.title} ${item.description}`));
    const change = state.changes.find(item => /reboot|outage|memory pressure/i.test(`${item.title} ${item.description}`));
    return incident || change || state.changes[0] || null;
  }
  function setBar(id, pct, warnAt = 75, dangerAt = 90) {
    const bar = $(id);
    if (!bar) return;
    const clamped = Math.max(0, Math.min(100, Number(pct || 0)));
    bar.style.width = `${clamped.toFixed(1)}%`;
    bar.classList.toggle("is-warn", clamped >= warnAt && clamped < dangerAt);
    bar.classList.toggle("is-danger", clamped >= dangerAt);
  }
  function renderHost() {
    const host = state.host || {};
    const isDown = host.status === "down";
    $("#hostName").textContent = host.name || host.hostname || "Recorder";
    $("#hostStatus").textContent = isDown ? "Offline" : state.preview ? "Recording" : host.status === "up" ? "Recording" : (host.status || "Connected");
    $("#hostStatusDot").classList.toggle("down", isDown);
    $("#hostStatusPill").classList.toggle("is-down", isDown);
    $("#previewPill").hidden = !state.preview;
    $("#previewPill").textContent = state.fallback ? "Local preview" : "Demo";

    const metaParts = [host.os, host.kernel, host.uptime_seconds ? `Up ${fmtDuration(host.uptime_seconds)}` : ""].filter(Boolean);
    $("#hostMeta").textContent = metaParts.join(" · ");

    const hosts = state.hosts.length ? state.hosts : [host];
    const hostSelect = $("#hostSelect");
    if (state.preview) {
      const cases = {deployments:"Deployments",reboots:"Reboot",memory:"Memory spike",outages:"Outage"};
      hostSelect.replaceChildren(...Object.entries(cases).map(([key,title]) => new Option(title, key)));
      hostSelect.value = state.demo;
      hostSelect.setAttribute("aria-label", "Sample recording");
      hostSelect.hidden = false;
    } else {
      hostSelect.replaceChildren(...hosts.map(item => new Option(item.name || item.hostname || item.id, item.id)));
      hostSelect.value = state.hostId;
      hostSelect.hidden = hosts.length < 2;
    }

    const latest = latestMetric(state.metrics, state.hostId) || {};
    const cpu = Number(latest.cpu_percent ?? host.cpu_percent ?? state.summary?.cpu_percent ?? 0);
    const load1 = latest.load1 != null ? Number(latest.load1) : null;
    const memoryUsed = Number(latest.memory_used_bytes ?? host.memory_used_bytes ?? state.summary?.memory_used_bytes ?? 0);
    const memoryTotal = Number(latest.memory_total_bytes ?? host.memory_total_bytes ?? state.summary?.memory_total_bytes ?? 0);
    const diskUsed = Number(latest.disk_used_bytes ?? host.disk_used_bytes ?? 0);
    const diskTotal = Number(latest.disk_total_bytes ?? host.disk_total_bytes ?? 0);
    const containers = Number(latest.container_count ?? host.container_count ?? state.summary?.containers_running ?? state.containers.length ?? 0);

    const memPct = memoryTotal > 0 ? (memoryUsed / memoryTotal) * 100 : 0;
    const diskPct = diskTotal > 0 ? (diskUsed / diskTotal) * 100 : 0;
    const probesUp = state.probes.filter(p => p.status === "up" || p.status === "ok" || p.status === "healthy").length;
    const probesTotal = state.probes.length;
    const probePct = probesTotal > 0 ? (probesUp / probesTotal) * 100 : (containers > 0 ? 100 : 0);

    $("#cpuValue").textContent = `${Math.round(cpu)}%`;
    $("#cpuSub").textContent = load1 != null ? `Load ${load1.toFixed(2)}` : "10s sample";
    setBar("#cpuBar", cpu, 70, 90);

    $("#memoryValue").textContent = `${fmtBytes(memoryUsed).replace(" GB", "")} / ${fmtBytes(memoryTotal)}`;
    $("#memorySub").textContent = memoryTotal > 0 ? `${Math.round(memPct)}% used` : "—";
    setBar("#memoryBar", memPct, 75, 90);

    $("#diskValue").textContent = `${fmtBytes(diskUsed).replace(" GB", "")} / ${fmtBytes(diskTotal)}`;
    $("#diskSub").textContent = diskTotal > 0 ? `${Math.round(diskPct)}% used` : "—";
    setBar("#diskBar", diskPct, 80, 92);

    $("#containerValue").textContent = `${containers} running`;
    $("#containerSub").textContent = probesTotal ? `${probesUp}/${probesTotal} probes up` : "Docker inventory";
    const probeBar = $("#probeBar");
    if (probeBar) {
      probeBar.style.width = `${probePct.toFixed(1)}%`;
      probeBar.classList.toggle("is-danger", probesTotal > 0 && probesUp < probesTotal);
      probeBar.classList.toggle("is-ok", !(probesTotal > 0 && probesUp < probesTotal));
    }

    const openIncidents = state.incidents.filter(item => item.status === "open").length;
    const badge = $("#incidentNavBadge");
    if (badge) {
      badge.hidden = openIncidents === 0;
      badge.textContent = String(openIncidents);
    }

    const updated = state.summary?.updated_at || host.last_seen;
    $("#updatedAt").textContent = updated ? `Recorder updated ${relative(updated)}` : "Recorder updated moments ago";
    $("#chatContext").textContent = host.name || host.hostname || "Host";
  }
  function renderChart() {
    const legend = state.metric === "memory" ? "Memory utilization" : state.metric === "load1" ? "System load · 1 min" : "CPU utilization";
    $("#chartLegendText").textContent = legend;
    $("#legendDot").dataset.metric = state.metric;
    $("#metricsChart").setAttribute("aria-label", `${legend} over time`);

    const values = state.metrics.map(toChartValue).filter(Number.isFinite);
    const statsEl = $("#chartStats");
    if (statsEl) {
      if (values.length) {
        const peak = Math.max(...values);
        const avg = values.reduce((a, b) => a + b, 0) / values.length;
        const unit = state.metric === "load1" ? "" : "%";
        const digits = state.metric === "load1" ? 2 : 1;
        statsEl.textContent = `Avg ${avg.toFixed(digits)}${unit} · Peak ${peak.toFixed(digits)}${unit}`;
      } else {
        statsEl.textContent = "";
      }
    }

    const event = importantEvent();
    if (state.selectedPoint == null) state.selectedEvent = event;
    const marker = $("#chartMarker");
    const chartWidth = $("#metricsChart").getBoundingClientRect().width;
    if (!state.metrics.length) state.selectedPoint = null;
    if (state.selectedPoint != null) state.selectedPoint = Math.min(state.metrics.length - 1, state.selectedPoint);
    const sample = state.metrics[state.selectedPoint];
    const stamp = sample?.captured_at || event?.created_at || event?.started_at;
    const at = fraction(stamp);
    marker.hidden = !stamp || state.metrics.length < 2 || !(at >= 0 && at <= 1);
    const x = 46 + at * Math.max(1, chartWidth - 50);
    marker.style.left = x + "px";
    const caption = marker.querySelector(".marker-label");
    caption.style.transform = x > chartWidth / 2 ? "translateX(calc(-100% - 12px))" : "";
    caption.innerHTML = stamp ? esc(when(stamp, {date:state.range==="7d"})) + " <b>" + esc(sample ? sampleLabel(sample) : event.title) + "</b>" : "";
    const labels = $("#chartTicks");
    labels.replaceChildren();
    const points = state.metrics;
    if (points.length > 1) {
      const start = new Date(points[0].captured_at), end = new Date(points.at(-1).captured_at);
      const total = end - start;
      const multipleDays = total > 36 * 3600000;
      const tickCount = Math.min(points.length, window.innerWidth < 650 ? 3 : multipleDays ? 8 : 7);
      const formatter = new Intl.DateTimeFormat(undefined, multipleDays ? {month:"short",day:"numeric"} :
        {hour:"2-digit",minute:"2-digit",hourCycle:"h23",...(total < 360000 ? {second:"2-digit"} : {})});
      labels.innerHTML = Array.from({ length: tickCount }, (_, i) => {
        const date = new Date(start.getTime() + total * i / (tickCount - 1));
        return `<span>${esc(formatter.format(date))}</span>`;
      }).join("");
      labels.lastElementChild?.classList.add("now-tick");
    }
    requestAnimationFrame(drawChart);
  }
  function renderSequence() {
    const rows = state.journal.slice(-4);
    $("#sequenceSection h2").textContent = state.demo === "reboots" || (!state.demo && rows.some(item => /reboot|boot/i.test(item.message || ""))) ? "Boot sequence" : "Latest journal";
    $("#sequenceList").innerHTML = rows.length
      ? rows.map(item => `<div class="sequence-row" data-evidence="journal:${esc(item.id || slug(item.message))}"><time class="sequence-time">${esc(new Date(item.timestamp).toLocaleTimeString([], {hourCycle:"h23"}))}</time><span class="sequence-source">${esc(item.unit || item.source || "systemd")}</span><span class="sequence-message" title="${esc(item.message || item.description || "")}">${esc(item.message || item.description || "Recorded event")}</span><button type="button" class="evidence-link" aria-label="Inspect event">→</button></div>`).join("")
      : `<p class="empty-state">No journal entries recorded in this time range.</p>`;
  }
  function containerServices() {
    const sameService = (left, right) => slug(left) === slug(right) || slug(left).includes(slug(right)) || slug(right).includes(slug(left));
    const containers = state.containers.map(item => {
      const name = item.name || item.id;
      const probe = state.probes.find(candidate => sameService(String(candidate.name || candidate.target || ""), name));
      return { id: item.id, name, image: item.image, state: (probe?.status === "down" ? "down" : item.state || item.status || "running"), probeStatus: probe?.status, latency: probe?.latency_ms, cpu: item.cpu_percent, memory: item.memory_used_bytes, memoryLimit: item.memory_limit_bytes, updated_at: item.updated_at || item.created_at };
    });
    const unmatchedProbes = state.probes.filter(probe => !containers.some(item => sameService(item.name, probe.name || probe.target))).map(item => ({ id: item.id, name: item.name, image: item.target || item.type || "Health probe", state: item.status, probeStatus: item.status, latency: item.latency_ms, updated_at: item.checked_at }));
    if (containers.length || unmatchedProbes.length) return [...containers, ...unmatchedProbes];
    return state.preview ? ["Code Forge", "Badge API", "Media Worker"].map((name, index) => ({ id: String(index), name, image: "local service", state: "running", cpu: [2.1, .7, 4.3][index], memory: [.34, .21, .83][index] * GiB })) : [];
  }
  function renderServices() {
    const services = containerServices();
    $("#serviceMeta").textContent = `${plural(services.length, "service", "services")} tracked`;
    if (!services.length) { $("#serviceTable").innerHTML = `<p class="empty-state">No containers or health probes have reported for this host yet.</p>`; return; }
    const header = `<div class="service-row header"><span>Service</span><span>State</span><span>CPU</span><span>Memory</span><span>Recent changes</span></div>`;
    $("#serviceTable").innerHTML = header + services.map(item => {
      const active = String(item.state || "").toLowerCase().includes("run") || item.state === "up" || item.state === "ok" || item.state === "healthy";
      const statusText = item.probeStatus ? `Probe ${item.probeStatus}` : active ? "Running" : (item.state || "Unknown");
      const changeCount = state.changes.filter(c => c.metadata?.name === item.name || c.title?.includes(item.name)).length;
      return `<div class="service-row"><div class="service-name-cell"><span class="status-dot ${active ? "" : "down"}"></span><div><strong>${esc(item.name)}</strong><span title="${esc(item.image || "")}">${esc(item.image || "Tracked process")}</span></div></div><span class="small-status ${active ? "" : "is-down"}"><i class="status-dot ${active ? "" : "down"}" aria-hidden="true"></i>${esc(statusText)}</span><span class="service-value">${item.cpu == null ? (item.latency != null ? `${Math.round(item.latency)} ms` : "—") : `${Number(item.cpu).toFixed(1)}%`}</span><span class="service-value">${item.memory ? fmtBytes(item.memory) : "—"}</span><span class="service-value">${changeCount}</span></div>`;
    }).join("");
  }
  function renderChanges() {
    const categories = [...new Set(state.changes.map(item => item.category).filter(Boolean))];
    if (!categories.includes(state.filter)) state.filter = "all";
    const filter = state.filter;
    const choices = ["all", ...categories];
    const filters = $("#changeFilters");
    if (filters.dataset.keys !== JSON.stringify(choices)) {
      filters.dataset.keys = JSON.stringify(choices);
      filters.innerHTML = choices.map(key => `<button type="button" data-filter="${esc(key)}" class="${key === filter ? "active" : ""}">${esc(key.charAt(0).toUpperCase() + key.slice(1))}</button>`).join("");
    }
    filters.hidden = categories.length < 2;
    const rows = state.changes.filter(item => filter === "all" || item.category === filter);
    if (!rows.length) { $("#changeList").innerHTML = `<p class="empty-state">No ${filter === "all" ? "recorded" : esc(filter)} changes in this time range.</p>`; return; }
    $("#changeList").innerHTML = rows.slice().sort((a, b) => new Date(b.created_at || b.timestamp) - new Date(a.created_at || a.timestamp)).map(item => `<article class="change-card" data-severity="${esc(item.severity || "info")}" data-evidence="change:${esc(item.id || slug(item.title))}"><time>${esc(when(item.created_at || item.timestamp, { date: true }))}</time><div><h3>${esc(item.title || item.category || "Recorded change")}</h3><p>${esc(item.description || "No description recorded.")}</p></div><span class="tag">${esc(item.category || item.source || "system")}</span><button type="button" class="evidence-link" aria-label="Inspect event">→</button></article>`).join("");
  }
  function renderIncidents() {
    const open = state.incidents.filter(item => item.status === "open").length;
    const countNode = $("#incidentCount");
    countNode.textContent = open ? `${plural(open, "open incident", "open incidents")}` : "All clear";
    countNode.classList.toggle("has-open", open > 0);
    if (!state.incidents.length) { $("#incidentList").innerHTML = `<p class="empty-state">No incidents recorded for this host.</p>`; return; }
    $("#incidentList").innerHTML = state.incidents.slice().sort((a, b) => new Date(b.started_at) - new Date(a.started_at)).map(item => `<article class="incident-card ${item.status === "resolved" ? "resolved" : ""}" data-evidence="incident:${esc(item.id || slug(item.title))}"><span class="incident-symbol" aria-hidden="true">${item.status === "resolved" ? "✓" : "!"}</span><div><h3>${esc(item.title || "Incident")}</h3><p>${esc(item.description || "No incident detail recorded.")}</p><div class="incident-detail"><span>${esc(item.status || "open")}</span><span>Started ${esc(when(item.started_at, { date: true }))}</span><span>${esc(item.source || item.severity || "recorder")}</span></div></div><button type="button" class="evidence-link">Inspect →</button></article>`).join("");
  }
  function renderTimeline() {
    const query = $("#eventSearch").value.trim().toLowerCase();
    const source = state.source || "all";
    const events = allEvents().filter(item => (source === "all" || item.kind === source) &&
      [item.title, item.description, item.source].some(field => String(field || "").toLowerCase().includes(query)));
    if (!$("#eventTypes").childElementCount) {
      for (const [key, label] of Object.entries({all:"All",incident:"Incidents",change:"Changes",journal:"Journal"})) {
        const button = document.createElement("button");
        button.type = "button";
        button.textContent = label;
        button.dataset.kind = key;
        button.onclick = () => { state.source = key; renderTimeline(); };
        $("#eventTypes").append(button);
      }
    }
    for (const button of $$("#eventTypes button")) button.setAttribute("aria-pressed", String(button.dataset.kind === source));
    if (!events.length) { $("#timelineBoard").innerHTML = `<p class="empty-state">No matching events.</p>`; return; }
    const grouped = new Map();
    const day = new Intl.DateTimeFormat(undefined, { weekday: "short", month: "short", day: "numeric" });
    events.slice().reverse().forEach(item => {
      const date = new Date(item.time || eventTime(item));
      const key = day.format(date);
      if (!grouped.has(key)) grouped.set(key, []);
      grouped.get(key).push(item);
    });
    $("#timelineBoard").innerHTML = [...grouped.entries()].map(([label, group]) => `<div class="timeline-day"><div class="timeline-day-label">${esc(label)}</div><div class="timeline-events">${group.map(item => `<div role="button" tabindex="0" class="timeline-event ${item.kind === "incident" ? "is-incident" : ""}" data-kind="${esc(item.kind)}" data-severity="${esc(item.severity || item.priority || "info")}" data-evidence="${item.kind}:${esc(item.id || slug(item.title))}"><div class="timeline-event-head"><time>${esc(when(item.time || eventTime(item)))}</time><strong>${esc(item.title || item.unit || "Recorded event")}</strong></div><p>${esc(item.description || "")}</p></div>`).join("")}</div></div>`).join("");
  }
  const modelLibrary = window.createModelLibrary({state, api, discoverModels});
  function renderModels() { modelLibrary.render(); }
  function renderAll() {
    $$('[data-view-panel]').forEach(panel => panel.classList.toggle("is-visible", panel.dataset.viewPanel === state.view));
    renderHost();
    renderModels();
    switch (state.view) {
      case "overview": renderChart(); renderSequence(); break;
      case "timeline": renderTimeline(); break;
      case "services": renderServices(); break;
      case "changes": renderChanges(); break;
      case "incidents": renderIncidents(); break;
    }
    $("#tokenSetting").hidden = state.preview;
    if (state.preview) $("#tokenEditor").hidden = true;
    $$(".nav-link").forEach(button => button.classList.toggle("is-active", button.dataset.view === state.view));
    const crumb = $("#viewCrumb");
    if (crumb) crumb.textContent = state.view.charAt(0).toUpperCase() + state.view.slice(1);
  }
  function navigate(view) {
    if (!state.preview && !state.token) { setAuthNotice(true); return; }
    state.view = view;
    renderAll();
    $(".primary-nav").classList.remove("open");
    $("#mobileMenu")?.setAttribute("aria-expanded", "false");
    window.scrollTo({ top: 0, behavior: "auto" });
  }
  function evidenceFor(id) {
    return allEvents().find(item => item.kind + ":" + (item.id || slug(item.title)) === id);
  }
  function openEvidence(id) {
    const item = evidenceFor(id) || state.selectedEvent || {};
    $("#evidenceTitle").textContent = item.title || item.unit || "Event detail";
    $("#evidenceTime").textContent = `${when(item.time || eventTime(item), { date: true })} · ${item.source || item.unit || item.category || "recorder"}`;
    $("#evidenceDescription").textContent = item.description || item.message || "The recorder captured this event for later review.";
    $("#evidenceMeta").innerHTML = [item.category, item.severity, item.status, item.host_id].filter(Boolean).map(x => `<span class="tag">${esc(x)}</span>`).join("");
    $("#evidenceRaw").textContent = JSON.stringify(item, null, 2);
    state.selectedEvent = item;
    showDrawer("evidenceDrawer");
  }
  function download(name, content, type) {
    const blob = new Blob([content], { type });
    const url = URL.createObjectURL(blob);
    const link = document.createElement("a"); link.href = url; link.download = name; link.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
    showToast(`Exported ${name}`);
  }
  function exportData(format = "json") {
    const base = { host: state.host, summary: state.summary, metrics: state.metrics, changes: state.changes, incidents: state.incidents, journal: state.journal };
    if (format === "csv") {
      const rows = [["captured_at", "cpu_percent", "memory_used_bytes", "memory_total_bytes", "disk_used_bytes", "disk_total_bytes", "container_count"], ...state.metrics.map(item => [item.captured_at, item.cpu_percent, item.memory_used_bytes, item.memory_total_bytes, item.disk_used_bytes, item.disk_total_bytes, item.container_count])];
      const csv = rows.map(row => row.map(value => `"${String(value ?? "").replace(/"/g, '""')}"`).join(",")).join("\n");
      download(`blackbox-${slug(state.host?.name || state.host?.hostname)}-metrics.csv`, csv, "text/csv;charset=utf-8");
    } else if (format === "markdown") {
      const host = state.host?.name || state.host?.hostname || "Recorder";
      const changes = state.changes.slice().sort((a, b) => new Date(b.created_at || b.timestamp) - new Date(a.created_at || a.timestamp)).map(item => `- **${when(item.created_at || item.timestamp, { date: true })} — ${item.title || item.category || "Recorded change"}** (${item.category || item.source || "system"})\n  ${item.description || ""}`).join("\n");
      const incidents = state.incidents.map(item => `- **${item.title || "Incident"}** — ${item.status || "open"}; started ${when(item.started_at, { date: true })}. ${item.description || ""}`).join("\n");
      const journal = state.journal.slice(-40).map(item => `- ${when(item.timestamp, { date: true })} · ${item.unit || "system"}: ${item.message || ""}`).join("\n");
      const body = `# Blackbox recorder report\n\nHost: ${host}\nStatus: ${state.host?.status || "unknown"}\nTime range: ${state.range}\nExported: ${new Date().toISOString()}\n\n## Current metrics\n\n- CPU: ${state.host?.cpu_percent ?? "—"}%\n- Memory: ${fmtBytes(state.host?.memory_used_bytes)} / ${fmtBytes(state.host?.memory_total_bytes)}\n- Disk: ${fmtBytes(state.host?.disk_used_bytes)} / ${fmtBytes(state.host?.disk_total_bytes)}\n- Containers: ${state.host?.container_count ?? 0}\n\n## Changes\n\n${changes || "No changes recorded."}\n\n## Incidents\n\n${incidents || "No incidents recorded."}\n\n## Journal\n\n${journal || "No journal entries recorded."}\n`;
      download(`blackbox-${slug(host)}-report.md`, body, "text/markdown;charset=utf-8");
    } else if (format === "pdf") {
      window.print();
    } else download(`blackbox-${slug(state.host?.name || state.host?.hostname)}-export.json`, JSON.stringify(base, null, 2), "application/json");
  }
  function answerForDemo(question) {
    if (/probe|failing|health/i.test(question)) {
      const failed = state.probes.filter(probe => probe.status === "down");
      return failed.length ? failed.map(probe => probe.name + " failed its latest " + probe.type.toUpperCase() + " check.").join(" ") :
        "All " + state.probes.length + " probes are passing. " + state.probes.map(probe => probe.name + " responded in " + probe.latency_ms + " ms").join(", ") + ".";
    }
    if (/change|deploy|update/i.test(question)) return state.changes.slice(-3).reverse().map(change => when(change.created_at) + "  " + change.title).join("\n");
    if (/container|running/i.test(question)) return state.containers.filter(c => c.state === "running").map(c => c.name).join(", ") + " are running.";
    if (state.demo === "reboots") return "At " + when(state.journal[0].timestamp) + ", Loki began a graceful reboot. The kernel and systemd logs show three services stopping and a new boot ID 67 seconds later. All three services restarted.";
    return [...state.incidents, ...state.changes.slice(0,2)].map(event => event.description).join(" ");
  }
  async function ask(question) {
    if (!modelLibrary.ready() || state.asking) return;
    state.asking = true;
    modelLibrary.render();
    const messages = $("#chatMessages");
    const user = document.createElement("div"); user.className = "user-message"; user.textContent = question; messages.append(user);
    const pending = document.createElement("div"); pending.className = "assistant-message"; pending.dataset.pending = "true"; pending.textContent = "Reading the recorder…"; messages.append(pending); messages.scrollTop = messages.scrollHeight;
    try {
      const result = state.preview ? { answer: answerForDemo(question) } : await api("/ai/ask", { method: "POST", body: JSON.stringify({ question, host_id: state.hostId, model: state.modelId, cloud_opt_in: modelLibrary.consent() }) });
      pending.textContent = result.answer || result.message || "I couldn't find enough recorder context to answer that.";
    } catch (error) {
      pending.textContent = error.status === 401 || error.status === 403 ? "Connect your recorder token from Settings, then ask again." : error.status === 429 ? error.message : "No answer received. Check the model connection or try another model.";
    }
    delete pending.dataset.pending;
    state.asking = false;
    modelLibrary.render();
    messages.scrollTop = messages.scrollHeight;
  }
  function setupEvents() {
    $$(".nav-link").forEach(button => button.addEventListener("click", () => navigate(button.dataset.view)));
    $("#mobileMenu").addEventListener("click", () => {
      const open = $(".primary-nav").classList.toggle("open");
      $("#mobileMenu").setAttribute("aria-expanded", String(open));
    });
    $("#hostSelect").addEventListener("change", event => {
      state.selectedPoint = null;
      state.selectedEvent = null;
      state.source = state.filter = "all";
      $("#eventSearch").value = "";
      $("#chatMessages").replaceChildren();
      $("#chatQuestion").value = "";
      if (state.preview) {
        const sample = event.target.value;
        const next = new URL(location.href);
        next.searchParams.set("demo", sample);
        history.replaceState(null, "", next);
        applyFixture(sample);
      } else {
        state.hostId = event.target.value;
        loadLive();
      }
    });
    $("#rangeSelect").addEventListener("change", event => { state.selectedPoint = null; state.range = event.target.value; if (state.preview) applyFixture(state.demo || "reboots", state.fallback); else loadLive(); });
    $$(".chart-metric").forEach(button => button.addEventListener("click", () => {
      state.metric = button.dataset.metric;
      $$(".chart-metric").forEach(item => { item.classList.toggle("selected", item === button); item.setAttribute("aria-pressed", String(item === button)); });
      renderChart();
    }));
    $("#askOpen").addEventListener("click", () => showDrawer("chatDrawer"));
    $("#settingsButton").addEventListener("click", () => showDrawer("settingsDrawer"));
    $("#shade").addEventListener("click", () => closeDrawers());
    $$('[data-close]').forEach(button => button.addEventListener("click", () => closeDrawers()));
    setupAppearance();
    $("#editToken").addEventListener("click", () => { if (state.preview) return; $("#tokenEditor").hidden = !$("#tokenEditor").hidden; $("#settingsToken").value = state.token; $("#settingsToken").focus(); });
    $("#saveToken").addEventListener("click", async () => { if (!setToken($("#settingsToken").value)) return; closeDrawers(); await loadLive(); });
    $("#clearToken").addEventListener("click", () => { $("#settingsToken").value = ""; setToken(""); location.reload(); });
    $("#tokenForm").addEventListener("submit", async event => { event.preventDefault(); if (!setToken($("#tokenInput").value)) return; $("#tokenInput").value = ""; await loadLive(); });
    $("#exportButton").addEventListener("click", () => setExportOpen(!$("#exportMenu").classList.contains("is-open")));
    $("#exportMenu").addEventListener("click", event => {
      const button = event.target.closest("button[data-export]");
      if (!button) return;
      setExportOpen(false);
      exportData(button.dataset.export);
    });
    document.addEventListener("click", event => { if (!event.target.closest(".export-wrap")) setExportOpen(false); });
    $("#eventSearch").addEventListener("input", renderTimeline);
    $("#timelineBoard").addEventListener("keydown", e => {
      if (e.target.matches("[data-evidence]") && ["Enter"," "].includes(e.key)) { e.preventDefault(); e.target.click(); }
    });
    $("#copyEvidence")?.addEventListener("click", async () => {
      try {
        await navigator.clipboard.writeText($("#evidenceRaw").textContent || "");
        showToast("Copied evidence JSON");
      } catch {
        showToast("Unable to access clipboard");
      }
    });
    $("#openAllEvents").addEventListener("click", () => navigate("timeline"));
    $("#evidenceReplay").addEventListener("click", () => { closeDrawers(); navigate("timeline"); });
    $("#changeFilters").addEventListener("click", event => {
      const button = event.target.closest("button[data-filter]");
      if (!button) return;
      state.filter = button.dataset.filter;
      $$("#changeFilters button").forEach(item => item.classList.toggle("active", item === button));
      renderChanges();
    });
    $("#chatForm").addEventListener("submit", async event => { event.preventDefault(); const input = $("#chatQuestion"); const value = input.value.trim(); if (!value) return; input.value = ""; await ask(value); });
    $$(".suggestion-row button").forEach(button => button.addEventListener("click", () => ask(button.dataset.question)));
    document.addEventListener("click", event => { const target = event.target.closest("[data-evidence]"); if (target) openEvidence(target.dataset.evidence); });
    window.addEventListener("resize", () => requestAnimationFrame(renderChart));
    document.addEventListener("keydown", event => {
      const activeDrawer = $(".drawer.open");
      if (event.key === "Tab" && activeDrawer) {
        const focusable = $$("button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), a[href], [tabindex]:not([tabindex='-1'])", activeDrawer)
          .filter(node => !node.closest("[hidden]") && !(node.type === "radio" && !node.checked));
        if (!focusable.length) { event.preventDefault(); activeDrawer.focus(); return; }
        if (event.shiftKey && document.activeElement === focusable[0]) { event.preventDefault(); focusable[focusable.length - 1].focus(); }
        else if (!event.shiftKey && document.activeElement === focusable[focusable.length - 1]) { event.preventDefault(); focusable[0].focus(); }
      }
      if (event.key === "Escape") { setExportOpen(false); closeDrawers(); }
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") { event.preventDefault(); showDrawer("chatDrawer"); $("#chatQuestion").focus(); }
    });
  }
  setupEvents();
  $("#rangeSelect").value = state.range;
  setupChartInteraction();
  if (state.demo) {
    applyFixture(state.demo);
    const initialView = params.get("view");
    if (["services","timeline","incidents","changes"].includes(initialView)) navigate(initialView);
    if (initialView === "chat") showDrawer("chatDrawer");
  } else {
    if (!state.token) { setAuthNotice(true); $("#view-overview").classList.remove("is-visible"); } else loadLive();
    window.setInterval(() => { if (!document.hidden && !state.preview && state.token) loadLive(); }, 10000);
  }
})();
