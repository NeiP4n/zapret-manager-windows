'use strict';
// Bootstrap before style.css so the first paint uses the saved theme.
// The service remains the authority for explicit saved styles. Its legacy
// "auto" default is also used for existing system-theme profiles; preserve
// those when the browser has an auto preference, otherwise start dark.
const ZMTheme = (() => {
  const root = document.documentElement;
  const valid = t => ['dark', 'light', 'auto', 'ultrakill'].includes(t);
  const server = root.getAttribute('data-skin') || root.getAttribute('data-theme') || 'auto';
  let stored;
  try { stored = localStorage.getItem('zm-theme'); } catch (e) {}
  const initial = valid(server) && server !== 'auto' ? server : stored === 'auto' ? 'auto' : 'dark';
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
  return { initial, server: valid(server) ? server : 'auto', valid, paint, save };
})();
