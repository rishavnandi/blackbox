(() => {
  const SCENARIOS = {
    reboots: { label: "loki.local · Host reboot", status: "ok" },
    deployments: { label: "loki.local · Deployments", status: "ok" },
    memory: { label: "morrow.local · Memory spike", status: "warn" },
    outages: { label: "northstar.local · Outage", status: "down" },
  };

  const SNIPPETS = {
    install: "git clone https://github.com/rishavnandi/blackbox.git\ncd blackbox\n./install.sh",
    cli: "export BLACKBOX_TOKEN=<your-token>\npython3 blackboxctl.py summary\npython3 blackboxctl.py incidents --limit 10\npython3 blackboxctl.py mcp",
  };

  let activeScenario = "reboots";
  let activeSnippet = "install";

  const frame = document.getElementById("dashboardFrame");
  const fullLink = document.getElementById("exhibitFullLink");
  const hostLabel = document.getElementById("exhibitHostLabel");
  const liveDot = document.querySelector(".live-dot");
  const heroPills = [...document.querySelectorAll("[data-scenario]")];
  const exhibitTabs = [...document.querySelectorAll("[data-demo-switch]")];

  function selectScenario(name, scrollToExhibit = false) {
    if (!SCENARIOS[name]) return;
    activeScenario = name;
    const meta = SCENARIOS[name];
    if (hostLabel) hostLabel.textContent = meta.label;
    if (liveDot) {
      liveDot.classList.toggle("is-down", meta.status === "down");
      liveDot.classList.toggle("is-warn", meta.status === "warn");
    }
    const query = `demo=${encodeURIComponent(name)}`;
    if (frame) frame.src = `/demo/?${query}&embed=1`;
    if (fullLink) fullLink.href = `/demo/?${query}`;

    heroPills.forEach((pill) => {
      const on = pill.dataset.scenario === name;
      pill.classList.toggle("is-active", on);
      if (on) pill.setAttribute("aria-current", "true");
      else pill.removeAttribute("aria-current");
    });

    exhibitTabs.forEach((tab) => {
      const on = tab.dataset.demoSwitch === name;
      tab.classList.toggle("is-active", on);
      tab.setAttribute("aria-pressed", String(on));
    });

    if (scrollToExhibit) {
      const demo = document.getElementById("demo");
      if (demo) {
        demo.scrollIntoView({
          behavior: window.matchMedia("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth",
          block: "start",
        });
      }
    }
  }

  heroPills.forEach((pill) => {
    pill.addEventListener("click", (event) => {
      event.preventDefault();
      selectScenario(pill.dataset.scenario, true);
    });
  });

  exhibitTabs.forEach((tab) => {
    tab.addEventListener("click", () => selectScenario(tab.dataset.demoSwitch, false));
  });

  const navToggle = document.getElementById("navToggle");
  const siteNav = document.getElementById("siteNav");
  if (navToggle && siteNav) {
    navToggle.addEventListener("click", () => {
      const open = siteNav.classList.toggle("is-open");
      navToggle.setAttribute("aria-expanded", String(open));
    });
    siteNav.addEventListener("click", (event) => {
      if (event.target.closest("a")) {
        siteNav.classList.remove("is-open");
        navToggle.setAttribute("aria-expanded", "false");
      }
    });
    document.addEventListener("keydown", (event) => {
      if (event.key === "Escape" && siteNav.classList.contains("is-open")) {
        siteNav.classList.remove("is-open");
        navToggle.setAttribute("aria-expanded", "false");
        navToggle.focus();
      }
    });
  }

  const snippetTabs = [...document.querySelectorAll("[data-snippet]")];
  const snippetInstall = document.getElementById("snippet-install");
  const snippetCli = document.getElementById("snippet-cli");
  const copyButton = document.getElementById("copy-install");
  const copyStatus = document.getElementById("copy-status");

  snippetTabs.forEach((tab) => {
    tab.addEventListener("click", () => {
      activeSnippet = tab.dataset.snippet === "cli" ? "cli" : "install";
      snippetTabs.forEach((item) => {
        const on = item.dataset.snippet === activeSnippet;
        item.classList.toggle("is-active", on);
        item.setAttribute("aria-selected", String(on));
      });
      if (snippetInstall) snippetInstall.hidden = activeSnippet !== "install";
      if (snippetCli) snippetCli.hidden = activeSnippet !== "cli";
    });
  });

  if (copyButton) {
    let copyTimer;
    function setCopyState(stateName) {
      copyButton.querySelectorAll("[data-copy-state]").forEach((el) => {
        el.classList.toggle("is-on", el.dataset.copyState === stateName);
      });
    }
    copyButton.addEventListener("click", async () => {
      const text = SNIPPETS[activeSnippet] || SNIPPETS.install;
      try {
        await navigator.clipboard.writeText(text);
        setCopyState("copied");
        if (copyStatus) copyStatus.textContent = "Copied commands to clipboard";
      } catch {
        const node = (activeSnippet === "cli" ? snippetCli : snippetInstall)?.querySelector("code");
        if (node) {
          const range = document.createRange();
          range.selectNodeContents(node);
          const sel = window.getSelection();
          sel?.removeAllRanges();
          sel?.addRange(range);
        }
        if (copyStatus) copyStatus.textContent = "Commands selected. Press Ctrl+C or Cmd+C to copy.";
      }
      window.clearTimeout(copyTimer);
      copyTimer = window.setTimeout(() => {
        setCopyState("idle");
        if (copyStatus) copyStatus.textContent = "";
      }, 2200);
    });
  }
})();
