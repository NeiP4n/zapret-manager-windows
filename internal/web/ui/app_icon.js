'use strict';

// The tray selection also controls the panel logo, startup mark and favicon.
const ZMAppIcon = (() => {
  const variants = Object.freeze({ classic: 'Стандартный', blue: 'Синий', graphite: 'Графитовый' });
  const root = document.documentElement;
  const logo = document.getElementById('appLogo');
  const favicon = document.getElementById('appFavicon');
  const startup = document.getElementById('startup-icon');
  const fallback = favicon?.getAttribute('data-fallback') || favicon?.getAttribute('href');
  // Keep the embedded mark available when an icon is still being generated.
  function recoverIcon(image) {
    if (!fallback || image.src === fallback) return;
    image.src = fallback;
    if (image.parentElement === logo) favicon.setAttribute('href', fallback);
  }
  document.addEventListener?.('error', event => {
    const image = event.target;
    if (image === startup || image.parentElement === logo || image.matches?.('.zm-app-icon-preview')) recoverIcon(image);
  }, true);
  let current = null, pending = false, accent = '#e99b80';
  const valid = id => Object.prototype.hasOwnProperty.call(variants, id) || /^custom-[0-9a-f]{16}$/.test(id);
  const url = id => '/app-icon/' + id + '.png' + (id === 'classic' ? '?accent=' + encodeURIComponent(accent) : '');

  function setPalette(palette, theme) {
    const custom = palette && /^#[0-9a-f]{6}$/i.test(palette.accent || '') ? palette.accent : '';
    const light = theme === 'light' || (theme === 'auto' && typeof matchMedia === 'function' && matchMedia('(prefers-color-scheme: light)').matches);
    const next = custom || (light ? '#c96442' : '#e99b80');
    if (accent !== next) {
      accent = next;
      if (current === 'classic') apply('classic', true);
      const preview = document.querySelector?.('[data-icon="classic"] .zm-app-icon-preview');
      if (preview) preview.src = url('classic');
    }
  }

  function syncChoices() {
    document.querySelectorAll('[data-act="appIconSelect"]').forEach(button => {
      const selected = button.dataset.icon === current;
      button.classList.toggle('on', selected);
      button.setAttribute('aria-pressed', String(selected));
      button.disabled = pending;
    });
  }

  function apply(id, refresh = false) {
    id = valid(id) ? id : 'classic';
    const changed = id !== current;
    if (id !== current || refresh) {
      current = id;
      root.dataset.appIcon = id;
      if (logo) {
        logo.textContent = '';
        const image = document.createElement('img');
        image.src = url(id); image.alt = '';
        logo.appendChild(image);
      }
      if (favicon) favicon.setAttribute('href', url(id));
      if (startup) startup.src = url(id);
    }
    syncChoices();
    if ((changed || refresh) && typeof document.dispatchEvent === 'function' && typeof CustomEvent !== 'undefined') {
      document.dispatchEvent(new CustomEvent('zm-app-icon-change', { detail:id }));
    }
  }

  function choices() {
    return '<p class="hint">Один значок для трея, ярлыков и панели. Выбор сохраняется между запусками.</p>' +
      '<div class="zm-actions zm-app-icon-choices">' +
      Object.entries(variants).map(([id, label]) =>
        '<button type="button" class="btn' + (id === current ? ' on' : '') + '" data-act="appIconSelect" data-icon="' + id + '" aria-pressed="' + String(id === current) + '"' + (pending ? ' disabled' : '') + '>' +
        '<img class="zm-app-icon-preview" src="' + url(id) + '" alt="">' + label + '</button>'
      ).join('') + '</div>';
  }

  async function choose(id) {
    if (!valid(id) || pending) return false;
    pending = true;
    syncChoices();
    try {
      const result = await ZM.call('app_icon_set', { id }, { title: 'Изменение значка', mode: 'quiet', reload: false });
      // Read the committed selection, even if the shortcut update failed.
      const saved = await ZM.api('app_icon_get').catch(() => null);
      if (saved && valid(saved.app_icon)) apply(saved.app_icon);
      if (result && saved && saved.app_icon === id) ZM.toast('Значок сохранён', 'ok');
      return Boolean(result && saved && saved.app_icon === id);
    } finally {
      pending = false;
      syncChoices();
    }
  }

  apply(root.dataset.appIcon);
  function previewURL() {
    const id = current || 'classic';
    return url(id) + (id === 'classic' ? '&' : '?') + 'size=256';
  }
  return { apply, setPalette, choices, choose, previewURL, current:()=>current };
})();
