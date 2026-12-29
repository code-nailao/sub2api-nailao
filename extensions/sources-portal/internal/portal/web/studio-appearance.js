// Run before either shell paints, independently of the connection handshake.
(() => {
  const root = document.documentElement;
  // frameElement is null outside a same-origin frame. Only read the managed
  // wrapper and the colors it inherits, never arbitrary styles or user data.
  const frame = window.frameElement;
  const host = frame?.ownerDocument.location.origin === location.origin && frame.closest(".studio-embed-shell");
  if (host) {
    const hostRoot = host.ownerDocument.documentElement;
    const colors = ["page", "surface", "line", "strong", "muted", "active-icon"];
    function sync() {
      const style = window.parent.getComputedStyle(host);
      root.dataset.theme = hostRoot.classList.contains("dark") ? "dark" : "light";
      if (hostRoot.dataset.themeColor === "ink") root.dataset.themeColor = "ink";
      else delete root.dataset.themeColor;
      for (const name of colors) {
        const key = `--console-${name}`;
        const value = style.getPropertyValue(key).trim();
        if (CSS.supports("color", value)) root.style.setProperty(key, value);
        else root.style.removeProperty(key);
      }
      window.dispatchEvent(new Event("sources:studio-palette"));
    }
    const observer = new MutationObserver(sync);
    function start() {
      sync();
      observer.observe(hostRoot, { attributes: true, attributeFilter: ["class", "data-theme-color", "data-theme-neutral"] });
    }
    start();
    window.addEventListener("pagehide", () => observer.disconnect());
    window.addEventListener("pageshow", event => { if (event.persisted) start(); });
    return;
  }

  const params = new URLSearchParams(location.search);
  let theme = params.get("theme"), color = params.get("theme_color");
  try {
    if (theme !== "light" && theme !== "dark") theme = localStorage.getItem("theme");
    color ??= localStorage.getItem("theme-color");
  } catch { /* Storage may be disabled. */ }
  if (color === "ink") root.dataset.themeColor = "ink";
  const dark = theme === "dark" || (theme !== "light" && window.matchMedia?.("(prefers-color-scheme: dark)").matches);
  root.dataset.theme = dark ? "dark" : "light";
})();
