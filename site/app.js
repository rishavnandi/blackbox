const categories = [...document.querySelectorAll("[data-incident-copy]")];
const incidentLabel = document.querySelector("[data-incident-label]");
const defaultLabel = "Choose an incident above";

function showIncidentLabel(link) {
  if (incidentLabel) incidentLabel.textContent = link?.dataset.incidentCopy || defaultLabel;
}

categories.forEach((link) => {
  link.addEventListener("pointerenter", () => showIncidentLabel(link));
  link.addEventListener("pointerleave", () => showIncidentLabel(document.activeElement?.matches?.("[data-incident-copy]") ? document.activeElement : null));
  link.addEventListener("focus", () => showIncidentLabel(link));
  link.addEventListener("blur", () => showIncidentLabel(null));
});

const copyButton = document.getElementById("copy-install");
const copyToast = document.getElementById("copy-toast");
const installCommand = "git clone https://github.com/rishavnandi/blackbox.git\ncd blackbox\n./install.sh";

if (copyButton && copyToast) {
  copyButton.addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(installCommand);
      copyButton.firstChild.textContent = "Copied ";
    } catch {
      const range = document.createRange();
      range.selectNodeContents(document.querySelector(".code-card code") || document.querySelector("pre code"));
      const selection = window.getSelection();
      selection.removeAllRanges();
      selection.addRange(range);
      copyToast.textContent = "Commands selected. Copy with your keyboard.";
    }

    window.clearTimeout(copyButton.copyTimer);
    copyButton.copyTimer = window.setTimeout(() => {
      copyToast.textContent = "";
      copyButton.firstChild.textContent = "Copy commands ";
    }, 2600);
  });
}
