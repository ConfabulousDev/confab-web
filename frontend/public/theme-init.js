// Theme bootstrap: sets data-theme on <html> before first paint so a saved
// or system dark theme never flashes light. Loaded from index.html as the
// first, classic (non-module, non-deferred) script so it blocks rendering.
// An external file, not inline, because the backend CSP is script-src 'self'
// (vnh4). contexts/ThemeContext.tsx takes over after React mounts.
(function() {
  var stored = localStorage.getItem('confab-theme');
  var theme = (stored === 'light' || stored === 'dark')
    ? stored
    : (window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light');
  document.documentElement.setAttribute('data-theme', theme);
})();
