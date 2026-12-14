'use strict';

const UIModeOnboarding = {
  open() {
    const d = ZM.modal(`<h3>Какой интерфейс выбрать?</h3>
      <p class="hint">Режим можно будет поменять позже в разделе «Система». Настройки подключения при выборе не изменятся.</p>
      <div class="zm-cards c2">
        <button class="zm-card" data-ui-mode="simple" style="text-align:left;color:var(--text);cursor:pointer">
          <h3>Простой</h3><p class="hint">Понятные названия, схемы и подсказки для основных действий.</p>
          <span class="btn pri">Выбрать простой</span>
        </button>
        <button class="zm-card" data-ui-mode="advanced" style="text-align:left;color:var(--text);cursor:pointer">
          <h3>Расширенный</h3><p class="hint">Все текущие настройки и подробное управление компонентами.</p>
          <span class="btn">Выбрать расширенный</span>
        </button>
      </div>`);
    d.addEventListener('click', async e => {
      const choice = e.target.closest('[data-ui-mode]');
      if (!choice || choice.disabled) return;
      const buttons = d.querySelectorAll('[data-ui-mode]');
      buttons.forEach(b => { b.disabled = true; });
      try {
        await ZM.setUIMode(choice.dataset.uiMode);
        ZM.closeModal();
        await ZM.go(location.hash.slice(1) || 'dash');
      } catch (err) {
        buttons.forEach(b => { b.disabled = false; });
        ZM.toast(err.message, 'err');
      }
    });
  },
};
