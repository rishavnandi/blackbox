const incidents = {
  deployments: {
    number: "01",
    title: "Release <em>rollback.</em>",
    kicker: "Replay / Incident 01",
    summary: "A new release reached production at 09:12 UTC. Error rates rose two minutes later; the previous image was restored at 09:19.",
    clock: "09:12",
    position: 704,
    sequence: "Release sequence",
    label: "deploy / 09:12 utc",
    metrics: { cpu: "48%", memory: "1.9 / 23 GB", disk: "18 / 96 GB", containers: "3 running" },
    events: [
      ["09:12:08", "deploy", "transcriber v1.8.4 started from image sha256:6c0e…", "View deploy ↗"],
      ["09:14:31", "proxy", "5xx responses rose from 0.2% to 18.6%", "View logs ↗"],
      ["09:16:02", "kernel", "transcriber RSS crossed 1.2 GB and kept climbing", "View process ↗"],
      ["09:19:44", "deploy", "rollback to v1.8.3 completed; error rate recovered", "View deploy ↗"]
    ],
    facts: [["First bad request", "09:14:31 UTC"], ["Release", "transcriber v1.8.4"], ["Rollback", "09:19:44 UTC"], ["Window", "7m 36s"], ["Recorded host", "Loki"]]
  },
  reboots: {
    number: "02",
    title: "Host <em>reboot.</em>",
    kicker: "Replay / Incident 02",
    summary: "A clean restart at 06:44 UTC. Follow the services down and back into a healthy state.",
    clock: "06:44",
    position: 587,
    sequence: "Boot sequence",
    label: "host / 06:44 utc",
    metrics: { cpu: "12%", memory: "1.4 / 23 GB", disk: "18 / 96 GB", containers: "3 running" },
    events: [
      ["06:44:00", "kernel", "Initiating system reboot (SIGTERM, graceful).", "View kernel ↗"],
      ["06:44:18", "systemd", "Stopping 3 services: forgejo, badge-api, transcriber.", "View services ↗"],
      ["06:45:07", "systemd", "System rebooted successfully; boot ID 4f2a9e3c.", "View boot ↗"],
      ["06:45:21", "docker", "All 3 containers reported healthy after restart.", "View health ↗"]
    ],
    facts: [["Requested by", "root / unattended-upgrades"], ["Shutdown", "18 seconds"], ["Boot ID", "4f2a9e3c"], ["Services restored", "3 / 3"], ["Recorded host", "Loki"]]
  },
  memory: {
    number: "03",
    title: "Memory <em>pressure.</em>",
    kicker: "Replay / Incident 03",
    summary: "A gradual rise in resident memory ended in an OOM kill at 02:53 UTC. The container and process are captured in the same window.",
    clock: "02:53",
    position: 410,
    sequence: "Pressure sequence",
    label: "memory / 02:53 utc",
    metrics: { cpu: "31%", memory: "22.8 / 23 GB", disk: "18 / 96 GB", containers: "2 running" },
    events: [
      ["02:31:16", "docker", "transcriber crossed 1.0 GB RSS; steady growth continued.", "View process ↗"],
      ["02:46:52", "kernel", "Memory pressure entered the critical band.", "View kernel ↗"],
      ["02:53:09", "kernel", "oom-killer selected worker 1842 in transcriber.", "View OOM ↗"],
      ["02:54:27", "docker", "Container restarted; memory returned below 2 GB.", "View health ↗"]
    ],
    facts: [["Process", "transcriber / worker 1842"], ["Peak RSS", "21.6 GB"], ["OOM kill", "02:53:09 UTC"], ["Container", "transcriber"], ["Recorded host", "Loki"]]
  },
  outages: {
    number: "04",
    title: "API <em>outage.</em>",
    kicker: "Replay / Incident 04",
    summary: "The health check failed at 14:26 UTC. Follow the dependency timeout, retries, and recovery in one continuous recording.",
    clock: "14:26",
    position: 942,
    sequence: "Outage sequence",
    label: "proxy / 14:26 utc",
    metrics: { cpu: "22%", memory: "2.1 / 23 GB", disk: "18 / 96 GB", containers: "3 running" },
    events: [
      ["14:24:53", "proxy", "Upstream latency crossed the 2 second threshold.", "View proxy ↗"],
      ["14:26:11", "health", "Three consecutive checks failed for /api/health.", "View checks ↗"],
      ["14:27:03", "transcriber", "Database connection pool exhausted; retrying.", "View logs ↗"],
      ["14:31:38", "health", "Requests recovered after the connection pool cleared.", "View recovery ↗"]
    ],
    facts: [["Impact began", "14:26:11 UTC"], ["Affected route", "/api/health"], ["Dependency", "Postgres / pool full"], ["Recovery", "14:31:38 UTC"], ["Recorded host", "Loki"]]
  }
};

const initialIncident = new URLSearchParams(window.location.search).get("demo") || "reboots";
const activeIncident = incidents[initialIncident] ? initialIncident : "reboots";
const incident = incidents[activeIncident];

function makeChart() {
  const svg = document.querySelector(".metrics-chart");
  if (!svg) return;
  const line = svg.querySelector(".chart-line");
  const area = svg.querySelector(".chart-area");
  const points = [];
  for (let x = 0; x <= 1000; x += 4) {
    let wave = 7 + Math.abs(Math.sin(x * .071)) * 3 + Math.abs(Math.sin(x * .019)) * 4;
    const peaks = [[170, 29, 15], [360, 49, 25], [408, 25, 18], [670, 33, 24], [840, 12, 22], [940, 18, 12]];
    for (const [center, height, spread] of peaks) {
      const distance = Math.abs(x - center);
      if (distance < spread) wave += height * (1 - distance / spread);
    }
    const noise = ((Math.sin(x * 1.73) + Math.sin(x * .47) * .6 + Math.cos(x * .21) * .4) + 2) * 2.2;
    points.push([x, Math.max(4, 100 - Math.min(93, wave + noise)) * 1.7]);
  }
  const path = points.map(([x, y], i) => `${i ? "L" : "M"}${x} ${y}`).join(" ");
  line.setAttribute("d", path);
  area.setAttribute("d", `${path} L1000 178 L0 178 Z`);
}

function formatRecordingTime(position) {
  const firstMinutes = 18 * 60;
  const spanMinutes = 21 * 60 + 42;
  const totalMinutes = firstMinutes + Math.round((position / 1000) * spanMinutes);
  const dayMinutes = ((totalMinutes % 1440) + 1440) % 1440;
  const hours = String(Math.floor(dayMinutes / 60)).padStart(2, "0");
  const minutes = String(dayMinutes % 60).padStart(2, "0");
  const seconds = String(Math.round(((position / 1000) * spanMinutes * 60) % 60)).padStart(2, "0");
  return `${hours}:${minutes}:${seconds}`;
}

function renderIncident() {
  const title = document.getElementById("demo-title");
  if (!title) return;
  document.title = `${incident.title.replaceAll("<em>", "").replaceAll("</em>", "")} — Blackbox`;
  title.innerHTML = incident.title;
  document.getElementById("demo-kicker").textContent = incident.kicker;
  document.getElementById("demo-summary").textContent = incident.summary;
  document.getElementById("sequence-title").textContent = incident.sequence;
  document.getElementById("sequence-label").textContent = incident.label;
  document.getElementById("evidence-count").textContent = `${String(incident.events.length).padStart(2, "0")} events`;
  document.querySelectorAll("[data-demo-link]").forEach((link) => {
    if (link.dataset.demoLink === activeIncident) link.setAttribute("aria-current", "page");
    else link.removeAttribute("aria-current");
  });

  const eventList = document.getElementById("evidence-list");
  if (eventList) eventList.innerHTML = incident.events.map(([time, source, detail, action]) => `<article class="evidence-item"><time>${time}</time><strong>${source}</strong><p>${detail}</p><a href="#recording">${action}</a></article>`).join("");
  const factList = document.getElementById("fact-list");
  if (factList) factList.innerHTML = incident.facts.map(([label, value]) => `<div><dt>${label}</dt><dd>${value}</dd></div>`).join("");

  const sequenceEvents = document.getElementById("sequence-events");
  if (sequenceEvents) sequenceEvents.innerHTML = incident.events.slice(0, 3).map(([time, source, detail, action]) => {
    const [main, aside] = detail.split("; ");
    return `<div class="sequence-event"><time>${time}</time><span>${source}</span><p>${main}${aside ? ` <em>(${aside.replace(/[.]$/, "")}.)</em>` : ""}</p><a href="#evidence">${action}</a></div>`;
  }).join("");

  document.querySelectorAll("[data-metric]").forEach((metric) => {
    const key = metric.dataset.metric;
    metric.textContent = incident.metrics[key];
  });
  const slider = document.getElementById("time-scrubber");
  if (slider) slider.value = incident.position;
  updateScrubber();
}

function updateScrubber() {
  const slider = document.getElementById("time-scrubber");
  if (!slider) return;
  const position = Number(slider.value);
  const output = document.getElementById("scrubber-output");
  const displayedTime = position === incident.position ? `${incident.clock}:00` : formatRecordingTime(position);
  if (output) output.textContent = `${displayedTime} UTC`;
  document.querySelectorAll("[data-cursor]").forEach((cursor) => {
    cursor.style.left = `${position / 10}%`;
    const label = cursor.querySelector("[data-cursor-label]") || cursor.querySelector("span");
    if (label) label.textContent = displayedTime.slice(0, 5);
  });
  document.querySelectorAll(".event-hatch").forEach((marker) => { marker.style.left = `${position / 10}%`; });
  const magnitude = Math.max(0, 1 - Math.abs(position - incident.position) / 240);
  const metrics = document.querySelectorAll("[data-metric]");
  metrics.forEach((metric) => {
    const key = metric.dataset.metric;
    if (key === "cpu") {
      const eventCpu = Number.parseInt(incident.metrics.cpu, 10);
      const baseCpu = activeIncident === "deployments" ? 9 : activeIncident === "memory" ? 8 : activeIncident === "outages" ? 11 : 8;
      metric.textContent = `${Math.round(baseCpu + magnitude * (eventCpu - baseCpu))}%`;
    }
    if (key === "memory" && activeIncident === "memory") metric.textContent = `${(1.4 + magnitude * 21.4).toFixed(1)} / 23 GB`;
    if (key === "memory" && activeIncident !== "memory") metric.textContent = incident.metrics.memory;
    if (key === "containers") metric.textContent = activeIncident === "memory" && magnitude > .55 ? "2 running" : incident.metrics.containers;
  });
}

function setupScrubber() {
  const slider = document.getElementById("time-scrubber");
  if (!slider) return;
  if (!document.getElementById("demo-title")) slider.value = incident.position;
  slider.addEventListener("input", updateScrubber);
  const chart = document.querySelector(".chart-main");
  if (chart) chart.addEventListener("click", (event) => {
    if (event.target.closest(".chart-ticks")) return;
    const bounds = chart.getBoundingClientRect();
    slider.value = String(Math.max(0, Math.min(1000, Math.round(((event.clientX - bounds.left) / bounds.width) * 1000))));
    updateScrubber();
  });
  updateScrubber();
}

function setupChat() {
  const form = document.getElementById("ask-form");
  const thread = document.getElementById("chat-thread");
  if (!form || !thread) return;
  const input = document.getElementById("ask-input");
  const promptButtons = document.querySelectorAll("[data-question]");
  function answerFor(question) {
    const text = question.toLowerCase();
    if (text.includes("memory") || text.includes("process") || text.includes("oom")) {
      return "The transcriber worker is the largest memory change in this recording. Its RSS climbs for about 22 minutes, then the kernel selects worker 1842 for an OOM kill at 02:53:09 UTC.";
    }
    if (text.includes("deploy") || text.includes("release") || text.includes("change")) {
      return "transcriber v1.8.4 started at 09:12 UTC. The first 5xx increase appears at 09:14:31, and the v1.8.3 rollback completes at 09:19:44.";
    }
    if (text.includes("outage") || text.includes("down") || text.includes("request")) {
      return "The proxy latency crosses 2 seconds before /api/health fails at 14:26:11 UTC. The transcriber reports an exhausted database pool, then requests recover at 14:31:38.";
    }
    return "At 06:44 UTC, the kernel begins a graceful restart. systemd stops three services, the host returns with boot ID 4f2a9e3c, and Docker reports all three containers healthy.";
  }
  function ask(question) {
    const clean = question.trim();
    if (!clean) return;
    const questionRow = document.createElement("div");
    questionRow.className = "chat-message chat-question";
    questionRow.textContent = clean;
    thread.append(questionRow);
    const answerRow = document.createElement("div");
    answerRow.className = "chat-message chat-answer";
    const marker = document.createElement("span");
    marker.className = "answer-mark";
    marker.textContent = "B";
    const answerText = document.createElement("p");
    answerText.textContent = answerFor(clean);
    const evidence = document.createElement("a");
    evidence.className = "answer-evidence";
    evidence.href = `/demo/?demo=${activeIncident}`;
    evidence.textContent = `Open ${incident.clock} UTC evidence ↗`;
    answerText.append(document.createElement("br"), evidence);
    answerRow.append(marker, answerText);
    thread.append(answerRow);
    thread.scrollTop = thread.scrollHeight;
    input.value = "";
  }
  form.addEventListener("submit", (event) => { event.preventDefault(); ask(input.value); });
  promptButtons.forEach((button) => button.addEventListener("click", () => ask(button.dataset.question)));
}

function setupInstallCopy() {
  const button = document.getElementById("copy-install");
  const toast = document.getElementById("copy-toast");
  if (!button || !toast) return;
  const command = "git clone https://github.com/rishavnandi/blackbox.git\ncd blackbox\n./install.sh";
  button.addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(command);
      toast.textContent = "Installer command copied.";
      button.firstChild.textContent = "Copied ";
    } catch {
      toast.textContent = command;
    }
    window.setTimeout(() => { toast.textContent = ""; button.firstChild.textContent = "Copy "; }, 2600);
  });
}

makeChart();
renderIncident();
setupScrubber();
setupChat();
setupInstallCopy();
