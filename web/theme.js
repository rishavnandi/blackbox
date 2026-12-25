(() => {
  let mode = "dark";
  try {
    const saved = localStorage.getItem("blackbox_theme");
    const legacy = localStorage.getItem("blackbox_dark");
    if (["system", "light", "dark"].includes(saved)) mode = saved;
    else if (legacy === "1") mode = "dark";
    else if (legacy === "0") mode = "light";
  } catch {}

  const params = new URLSearchParams(location.search);
  if (params.get("embed") === "1") {
    mode = "dark";
    document.documentElement.dataset.embed = "1";
  }

  const prefersDark = window.matchMedia?.("(prefers-color-scheme: dark)")?.matches;
  const dark = mode === "dark" || (mode === "system" && prefersDark);
  document.documentElement.dataset.theme = mode;
  document.documentElement.dataset.resolvedTheme = dark ? "dark" : "light";
  document.documentElement.style.colorScheme = dark ? "dark" : "light";
  const meta = document.querySelector('meta[name="theme-color"]');
  if (meta) meta.content = dark ? "#000000" : "#ffffff";
})();
