'use strict';

// One saved ID controls the logo and favicon. Classic preserves the
// existing theme-dependent logo and original favicon.
const ZMAppIcon = (() => {
  const variants = Object.freeze({ classic: 'Стандартный', blue: 'Синий', graphite: 'Графитовый' });
  const root = document.documentElement;
  const logo = document.getElementById('appLogo');
  const favicon = document.getElementById('appFavicon');
  const classicHref = favicon && favicon.getAttribute('href');
  let current = null, pending = false;
  const valid = id => Object.prototype.hasOwnProperty.call(variants, id);
  const url = id => '/app-icon/' + id + '.ico';

  function syncChoices() {
    document.querySelectorAll('[data-act="appIconSelect"]').forEach(button => {
      const selected = button.dataset.icon === current;
      button.classList.toggle('on', selected);
      button.setAttribute('aria-pressed', String(selected));
      button.disabled = pending;
    });
  }

  function apply(id) {
    id = valid(id) ? id : 'classic';
    if (id !== current) {
      current = id;
      root.dataset.appIcon = id;
      if (logo) {
        logo.textContent = id === 'classic' ? 'Z' : '';
        if (id !== 'classic') {
          const image = document.createElement('img');
          image.src = url(id); image.alt = '';
          logo.appendChild(image);
        }
      }
      if (favicon) favicon.setAttribute('href', id === 'classic' ? classicHref : url(id));
    }
    syncChoices();
  }

  function choices() {
    return '<p class="hint">Один значок для трея, ярлыков и панели. Выбор сохраняется между запусками.</p>' +
      '<div class="zm-actions zm-app-icon-choices">' +
      Object.entries(variants).map(([id, label]) =>
        '<button type="button" class="btn' + (id === current ? ' on' : '') + '" data-act="appIconSelect" data-icon="' + id + '" aria-pressed="' + String(id === current) + '"' + (pending ? ' disabled' : '') + '>' +
        (id === 'classic' ? '<span class="zm-app-icon-preview">Z</span>' : '<img class="zm-app-icon-preview" src="' + url(id) + '" alt="">') + label + '</button>'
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
  return { apply, choices, choose };
})();
