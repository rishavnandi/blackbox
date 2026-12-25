window.createModelLibrary = ({state, api, discoverModels}) => {
  const $ = selector => document.querySelector(selector);
  const picker = $("#modelSelect"), consent = $("#cloudConsent input");
  const form = $("#modelSearch"), search = $("#modelSearch input"), results = $("#modelResults");
  const confirm = $("#confirmModel"), status = $("#importState"), progress = $("#importProgress");
  const versionBadge = $("#opencodeVersion"), refreshBtn = $("#refreshModels");
  const cloud = id => id.startsWith("opencode/");
  const ready = () => state.models.length > 0 && (!cloud(state.modelId) || consent.checked);
  const size = n => n > 0 ? (n / 1048576).toLocaleString(undefined,{maximumFractionDigits:0}) + " MiB" : "Size unknown";
  let fingerprint, url, importing = false, timer, request;

  function choose(id) {
    consent.checked = false;
    state.modelId = id;
    render();
  }
  function row(name, detail, click) {
    const button = document.createElement("button"), label = document.createElement("span"), info = document.createElement("small");
    button.type = "button";
    label.textContent = name;
    info.textContent = detail;
    button.append(label,info);
    button.addEventListener("click",click);
    return button;
  }
  function render() {
    const options = state.models;
    if (!options.some(m => m.id === state.modelId)) {
      state.modelId = options[0]?.id || "default";
      consent.checked = false;
    }
    const key = JSON.stringify([options,state.modelId,state.ggufEnabled,state.preview,state.discovering,state.opencodeVersion]);
    if (key !== fingerprint) {
      fingerprint = key;
      const list = $("#availableModels");
      picker.replaceChildren();
      list.replaceChildren();
      for (const {id,name} of options) {
        const title = name.replace(/^opencode\//,"").replace(/-free$/,"");
        const source = state.preview ? "Demo" : cloud(id) ? "OpenCode · Free" : state.ggufEnabled ? "Ollama" : "Configured";
        picker.add(new Option(title,id));
        const button = row(title,source,()=>{choose(id);show(false)});
        button.setAttribute("aria-pressed",id===state.modelId);
        list.append(button);
      }
      if (!options.length) picker.add(new Option(state.discovering ? "Finding models…" : "No model available","default"));
      picker.value = state.modelId;
      $("#cloudConsent").hidden = !cloud(state.modelId);
      $(".ai-context-warning").textContent = state.preview ? "Sample answers only. Your questions stay in this browser." :
        state.discovering && !options.length ? "Checking available models…" : !options.length ? "No model connected. Check the chat profile on your host." :
        cloud(state.modelId) ? "This provider receives your question, host summary, and event details. Free access depends on availability." :
        "Your configured endpoint receives your question and host context.";
      form.hidden = state.preview || !state.ggufEnabled;
      $("#searchHelp").textContent = state.preview ? "Model downloads are available on your own recorder." :
        !state.ggufEnabled ? "Enable the Ollama profile to import GGUF models." :
        "Search public repositories or paste a link to a .gguf file.";
      if (versionBadge) {
        versionBadge.hidden = !state.opencodeVersion;
        if (state.opencodeVersion) versionBadge.textContent = `OpenCode v${state.opencodeVersion}`;
      }
    }
    picker.disabled = !options.length || state.asking;
    $("#libraryOpen").disabled = Boolean(state.asking);
    if (refreshBtn) {
      refreshBtn.hidden = Boolean(state.preview);
      refreshBtn.disabled = Boolean(state.discovering || state.asking);
      refreshBtn.textContent = state.discovering ? "Refreshing…" : "Refresh";
    }
    $("#chatForm button").disabled = !ready() || state.asking;
    document.querySelectorAll(".suggestion-row button").forEach(b=>b.disabled = !ready() || state.asking);
  }
  function show(open) {
    $("#conversation").hidden = open;
    $("#library").hidden = !open;
    $("#chatDrawerTitle").textContent = open ? "Models" : "Ask Blackbox";
    $("#chatDrawer").scrollTop = 0;
    if (open) $("#availableModels [aria-pressed=true]")?.scrollIntoView({block:"nearest"});
    if (open && !state.preview && !state.discovering) void discoverModels(true);
    if (open && state.ggufEnabled && !state.preview && !importing) poll(false);
    (open ? $("#libraryBack") : $("#chatQuestion")).focus({preventScroll:true});
  }
  $("#libraryOpen").onclick = () => show(true);
  $("#libraryBack").onclick = () => show(false);
  if (refreshBtn) refreshBtn.onclick = () => { if (!state.preview && !state.discovering) void discoverModels(true); };
  picker.onchange = () => choose(picker.value);
  consent.onchange = render;
  $("#chatQuestion").onkeydown = event => {
    if (event.key === "Enter" && !event.shiftKey && !event.isComposing) {
      event.preventDefault();
      if (ready() && !state.asking) $("#chatForm").requestSubmit();
    }
  };
  $("#chatDrawer").addEventListener("keydown",event=>{
    if (event.key === "Escape" && !$("#library").hidden) {
      event.stopPropagation();
      show(false);
    }
  });
  function selectFile(link,bytes) {
    const file = new URL(link);
    if (file.origin !== "https://huggingface.co" || file.username || file.password ||
        !/^\/[^/]+\/[^/]+\/(resolve|blob)\/[^/]+\/.+\.gguf$/i.test(file.pathname)) throw Error("Use a public Hugging Face link ending in .gguf.");
    const name = decodeURIComponent(file.pathname.split("/").pop());
    url = file.origin + file.pathname.replace("/blob/","/resolve/");
    $("#fileName").textContent = name + " · " + size(bytes);
    $("#localName").value = name.slice(0,-5).toLowerCase().replace(/[^a-z0-9._-]+/g,"-").replace(/^[^a-z0-9]+/,"").slice(0,50);
    results.replaceChildren();
    confirm.hidden = false;
    confirm.querySelector("button").disabled = importing;
    status.textContent = "";
    $("#chatDrawer").scrollTop = $("#chatDrawer").scrollHeight;
  }
  async function browse() {
    if (!state.ggufEnabled || state.preview || importing) return;
    request?.abort();
    const controller = request = new AbortController();
    let query = search.value.trim();
    confirm.hidden = true;
    results.replaceChildren();
    if (!query) return;
    status.textContent = "Searching Hugging Face…";
    try {
      if (/^https?:/i.test(query)) {
        const link = new URL(query);
        const repo = link.pathname.match(/^\/([\w.-]+\/[\w.-]+)(?:\/tree\/main)?\/?$/);
        if (link.origin !== "https://huggingface.co" || !repo) return selectFile(query);
        query = repo[1];
      }
      const data = await api("/ai/gguf/search?q="+encodeURIComponent(query),{signal:controller.signal});
      if (controller !== request) return;
      for (const repo of data.models || []) {
        if (!repo.gguf?.length) continue;
        const box = document.createElement("details"), label = document.createElement("summary");
        label.textContent = repo.repo_id + " (" + repo.gguf.length + ")";
        box.append(label);
        const card = document.createElement("a");
        card.href = "https://huggingface.co/" + repo.repo_id;
        card.target = "_blank";
        card.rel = "noreferrer";
        card.textContent = "Model card and license ↗";
        box.append(card);
        for (const file of repo.gguf) {
          const button = row(file.filename, size(file.size),()=>{
            try {selectFile(file.download_url,file.size)} catch (err) {status.textContent = err.message}
          });
          if (file.importable === false) {
            button.disabled = true;
            button.querySelector("small").textContent = file.reason || "Unsupported file";
          }
          box.append(button);
        }
        results.append(box);
      }
      status.textContent = results.childElementCount ? "" : "No compatible files found. Try a different model or paste a direct link.";
    } catch (err) { if (!controller.signal.aborted) status.textContent = err.message; }
  }
  form.onsubmit = event => {event.preventDefault();browse()};
  form.ondragover = event => {event.preventDefault();form.classList.add("dragging")};
  form.ondragleave = () => form.classList.remove("dragging");
  form.ondrop = event => {
    event.preventDefault();
    form.classList.remove("dragging");
    if (importing) return;
    search.value = (event.dataTransfer.getData("text/uri-list") || event.dataTransfer.getData("text/plain")).split(/\r?\n/).find(line=>line && !line.startsWith("#")) || "";
    browse();
  };
  function busy(value) {
    importing = value;
    progress.hidden = !value;
    search.disabled = form.querySelector("button").disabled = confirm.querySelector("button").disabled = value;
  }
  async function poll(follow) {
    clearTimeout(timer);
    try {
      const job = await api("/ai/gguf/status");
      if (!follow && importing) return;
      if (job.status === "importing") {
        busy(true);
        status.textContent = "Importing " + job.name + (job.total ? " · " + size(job.bytes) + " of " + size(job.total) : "…");
        if (job.total) {progress.max = job.total; progress.value = job.bytes || 0}
        else progress.removeAttribute("value");
        timer = setTimeout(()=>poll(true),1800);
      } else if (follow) {
        busy(false);
        if (job.status !== "complete") throw Error(job.error || "Import interrupted. Check your host and retry.");
        status.textContent = job.name + " is ready.";
        await discoverModels(true);
        if (state.models.some(m=>m.id===job.model)) choose(job.model);
      }
    } catch (err) { if (follow) {busy(false);status.textContent = err.message} }
  }
  confirm.onsubmit = async event => {
    event.preventDefault();
    if (importing || state.preview || !state.ggufEnabled || !url) return;
    busy(true);
    status.textContent = "Starting download…";
    try {
      await api("/ai/gguf/import",{method:"POST",body:JSON.stringify({url,name:$("#localName").value})});
      confirm.hidden = true;
      await poll(true);
    } catch (err) {busy(false); status.textContent = err.message}
  };
  return {render,ready,consent:()=>cloud(state.modelId) && consent.checked};
};
