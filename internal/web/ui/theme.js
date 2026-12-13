'use strict';
// Bootstrap before style.css so the first paint uses the saved theme.
// The service is authoritative for every saved style, including "auto".
// Only an absent/unknown bootstrap marker falls back to dark.
const ZMTheme = (() => {
  const root = document.documentElement;
  const valid = t => ['dark', 'light', 'auto', 'ultrakill'].includes(t);
  const marker = root.getAttribute('data-skin') || root.getAttribute('data-theme');
  const initial = valid(marker) ? marker : 'dark';
  function paint(theme) {
    if (theme === 'ultrakill') {
      root.setAttribute('data-skin', 'ultrakill');
      root.setAttribute('data-theme', 'dark');
    } else {
      root.removeAttribute('data-skin');
      if (theme === 'auto') root.removeAttribute('data-theme');
      else root.setAttribute('data-theme', theme);
    }
  }
  function save(theme) {
    try { localStorage.setItem('zm-theme', theme); } catch (e) {}
  }
  paint(initial);
  return { initial, server: initial, valid, paint, save };
})();
