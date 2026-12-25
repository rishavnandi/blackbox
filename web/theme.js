(() => {
  let mode = "system";
  try {
    const saved = localStorage.getItem("blackbox_theme");
    const legacy = localStorage.getItem("blackbox_dark");
    if (["system", "light", "dark"].includes(saved)) mode = saved;
    else if (legacy === "1") mode = "dark";
    else if (legacy === "0") mode = "light";
  } catch {}

  const prefersDark = window.matchMedia?.("(prefers-color-scheme: dark)")?.matches;
  const dark = mode === "dark" || (mode === "system" && prefersDark);
  document.documentElement.dataset.theme = mode;
  document.documentElement.style.colorScheme = dark ? "dark" : "light";
  const meta = document.querySelector('meta[name="theme-color"]');
  if (meta) meta.content = dark ? "#171715" : "#f6f4ee";
})();
