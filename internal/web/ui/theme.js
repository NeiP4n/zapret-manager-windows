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
    root.removeAttribute('data-skin');
    if (theme === 'auto') root.removeAttribute('data-theme');
    else root.setAttribute('data-theme', theme === 'ultrakill' ? 'dark' : theme);
  }
  function save(theme) {
    try { localStorage.setItem('zm-theme', theme); } catch (e) {}
  }
  function applyCompact(palette) {
    root.classList.toggle('zm-compact', palette?.compact === true);
  }
  // Random styles are concrete light/dark palettes, not a third base theme.
  // Use one hue for surfaces, a related hue for accent, and fixed safe
  // lightness bands so text is readable on every generated surface.
  function randomAppearance(current = {}, random = Math.random) {
    const pick = values => values[Math.min(values.length - 1, Math.floor(random() * values.length))];
    const theme = pick(['dark', 'light']);
    const dark = theme === 'dark';
    const hue = Math.floor(random() * 360);
    const accentHue = (hue + pick([0, 25, 45, 180, 215])) % 360;
    const hex = (h, s, l) => {
      s /= 100; l /= 100;
      const a = s * Math.min(l, 1 - l);
      return '#' + [0, 8, 4].map(n => {
        const k = (n + h / 30) % 12;
        const v = l - a * Math.max(-1, Math.min(k - 3, 9 - k, 1));
        return Math.round(255 * v).toString(16).padStart(2, '0');
      }).join('');
    };
    const tint = pick([5, 9, 13]);
    return { theme, palette: {
      ...current,
      background: hex(hue, tint, dark ? 13 : 95),
      panel: hex(hue, tint, dark ? 19 : 99),
      sidebar: hex(hue, tint, dark ? 9 : 91),
      text: hex(hue, tint, dark ? 96 : 12),
      muted: hex(hue, tint, dark ? 75 : 34),
      accent: hex(accentHue, dark ? 45 : 55, dark ? 81 : 24),
      border: hex(hue, tint, dark ? 35 : 74),
      radius: pick([8, 12, 16, 20]),
      backdrop: pick(['flat', 'glow', 'gradient']),
      font: pick(['system', 'serif', 'mono']),
      sidebar_position: pick(['left', 'right', 'top', 'bottom']),
      // Do not change density or remove the user's media file. Solid
      // surfaces guarantee the contrast of the new color combination.
      compact: current.compact === true,
      glass: false, panel_transparency: 0,
    }};
  }
  paint(initial);
  return { initial, server: initial, valid, paint, save, applyCompact, randomAppearance };
})();
