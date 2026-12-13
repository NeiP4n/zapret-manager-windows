'use strict';

ZM.page('system', {
  title: 'Система',
  mounted() { ZM.syncThemeControls(); syncSystemThemeArt(); },
  themeChanged() { syncSystemThemeArt(); },
  themeCommitted() { syncStylePresetRows(); },
  async render() {
    const [s, i] = await Promise.all([ZM.api('system_status'), ZM.api('sysinfo')]);
    const skins = [['dark', 'Тёмная'], ['light', 'Светлая'], ['auto', 'Системная'], ['ultrakill', 'ULTRAKILL']];
    return `${selfBanner()}<div class="zm-cards c2">
      ${card('Компьютер', `<div class="kv">
        <span>Система</span><span>${esc(i.os)} ${esc(i.build)}</span><span>Имя</span><span>${esc(i.host)}</span>
        <span>Время</span><span>${esc(s.time)}</span><span>Работает</span><span>${dur(i.uptime)}</span>
        <span>Папка данных</span><span class="mono">${esc(i.base)}</span><span>Панель</span><span class="mono">http://127.0.0.1:${s.port}</span>
        <span>Служба</span><span>${s.service ? badge('ok', 'установлена, автозапуск') : badge('warn', 'не установлена')}</span>
        <span>Режим работы</span><span>${s.host_mode === 'console' ? 'Трей (без окна)' : s.host_mode === 'service' ? 'Служба Windows' : '—'}</span></div>
        <p class="hint">${s.host_mode === 'console' ? 'Программа живёт в значке у часов: клик открывает панель, в меню значка — Zapret, VPN и «Выключить всё». Окна у программы нет.' : 'Программа работает службой Windows в фоне; управление — значок в трее и эта панель.'}</p>
        <div class="zm-actions">${btn('conn', 'Проверить связь')}${btn('time', 'Синхронизировать время')}${s.host_mode === 'console' ? btn('tosvc', 'Работа без значка (служба)') : ''}<span id="connRes" class="muted"></span></div>`)}
      ${card('Сеть и Zapret', `
        ${tog('q', 'Блокировать QUIC (UDP 443 и 80)', 'Браузеры перейдут с QUIC на TCP, который обрабатывает Zapret. Правила «ZM Block…» в брандмауэре Windows', s.quic_blocked, 'quic')}
        ${tog('v6', 'IPv6 в Zapret', 'Включайте, только если провайдер даёт рабочий IPv6', s.ipv6_enabled, 'ipv6')}
        ${tog('ex', 'Expert mode', 'Разрешает одновременно Zapret и Zapret2 и прочие опасные сочетания', s.expert_mode, 'expert')}`)}
      ${card('Оформление', `${field('Стиль интерфейса', sel('skin', skins, ZM.theme, 'skin'))}
        <p class="hint">ULTRAKILL — интерфейс в стиле меню игры: тёмные терминальные карточки, красные заголовки, шкала стиля D → ULTRAKILL и HUD здоровья.</p>
        <div id="systemThemeArt"></div>
        ${await stylePresetsHtml()}`)}
      ${card('Зеркало GitHub', `<p class="hint">Если github.com и raw.githubusercontent.com открываются медленно или не открываются, загрузки пойдут через прокси-зеркало.</p>
        ${field('Источник загрузок', sel('mir', s.mirrors.map(m => [m.ID, m.Name]), s.mirror))}
        <div class="zm-actions">${btn('mirror', 'Применить')}</div>`)}
    </div>
    ${card('Zapret Manager', `<div class="zm-row">Версия <b>${esc(i.version)}</b>${ZM.self ? (ZM.self.newer ? ' ' + badge('warn', 'доступна ' + ZM.self.latest) : ZM.self.latest ? ' ' + badge('ok', 'последняя') : '') : ''}</div>
      <div class="zm-actions">${ZM.self && ZM.self.newer ? `<button class="btn pri" data-selfupd="1">Обновить до ${esc(ZM.self.latest)}</button>` : ''}${btn('selfchk', 'Проверить обновления')}</div>`)}
    ${card('Версии компонентов', `<div id="vers">${ZM.versCache ? versTable(ZM.versCache) : '<p class="hint">Нажмите «Проверить», чтобы сравнить с последними релизами.</p>'}</div>`, btn('vers', 'Проверить', 'sm'))}
    ${card('Списки и блобы', await listsHtml())}
    ${card('Резервная копия настроек', `<div id="bkp">${await backupsHtml()}</div>
      <div class="zm-actions">${btn('bkcreate', 'Создать копию', 'pri')}${btn('bkup', 'Загрузить копию (.zmb)')}<input type="file" id="bkfile" accept=".zmb,.zip" hidden></div>
      <p class="hint">Копия — файл .zmb: настройки, стратегии и конфиги туннелей AmneziaWG. Перед рискованными действиями (восстановление, обновление программы, удаление Zapret) панель делает автобэкап сама; автоматических копий хранится 5. Перед восстановлением видны различия с текущими настройками.</p>`)}
    ${await updCardHtml(s.host_mode)}
    ${card('Журналы', `<div class="grid-btns">${[['manager', 'Zapret Manager'], ['winws', 'winws'], ['winws2', 'winws2'], ['mihomo', 'Mihomo'], ['byedpi', 'ByeDPI'], ['tg-go', 'TG (Go)'], ['tg-rs', 'TG (Rust)']].map(([n, t]) => btn('log', t, '', { n })).join('')}</div>`)}
    ${card('Удаление', `<p>Удалит Zapret Manager и все компоненты, вернёт DNS адаптеров, hosts-блоки останутся, правила брандмауэра и системный прокси будут убраны.</p>
      <div class="zm-actions">${btn('uninstall', 'Удалить Zapret Manager полностью', 'dng')}</div>`)}`;
  },
  act: {
    async bkcreate() {
      const name = await ZM.prompt('Новая резервная копия', 'Имя копии (можно оставить пустым)', '');
      if (name === null) return;
      if (await ZM.call('backup_create', { name }, { ok: 'Копия создана', reload: false }))
        document.getElementById('bkp').innerHTML = await backupsHtml();
    },
    bkup() {
      const i = document.getElementById('bkfile');
      i.onchange = () => {
        const f = i.files[0]; if (!f) return;
        if (f.size > 8 * 1024 * 1024) return ZM.toast('Файл больше 8 МБ — это не копия настроек', 'err');
        const rd = new FileReader();
        rd.onload = async () => {
          const r = await ZM.api('backup_preview', { data: rd.result }).catch(e => { ZM.toast(e.message, 'err'); return null; });
          if (r) backupPreviewModal(r);
        };
        rd.readAsDataURL(f);
      };
      i.click();
    },
    async bkdown(b) {
      const r = await ZM.api('backup_export', { name: b.dataset.f }).catch(e => { ZM.toast(e.message, 'err'); return null; });
      if (!r) return;
      const bin = atob(r.b64); const arr = new Uint8Array(bin.length);
      for (let k = 0; k < bin.length; k++) arr[k] = bin.charCodeAt(k);
      const a = document.createElement('a');
      a.href = URL.createObjectURL(new Blob([arr], { type: 'application/octet-stream' }));
      a.download = r.filename; a.click();
      setTimeout(() => URL.revokeObjectURL(a.href), 5000);
    },
    async bkprev(b) {
      const r = await ZM.api('backup_preview', { name: b.dataset.f }).catch(e => { ZM.toast(e.message, 'err'); return null; });
      if (r) { r._file = b.dataset.f; backupPreviewModal(r); }
    },
    async bkdel(b) {
      if (!await ZM.confirm('Удалить копию?', 'Файл копии будет удалён безвозвратно.', 'Удалить', true)) return;
      if (await ZM.call('backup_delete', { name: b.dataset.f }, { ok: 'Копия удалена', reload: false }))
        document.getElementById('bkp').innerHTML = await backupsHtml();
    },
    updsave() { ZM.call('upd_set', { check_h: +val('updchk'), night: val('updngt'), time: val('updtime') }, { ok: 'Расписание сохранено' }); },
    async cdn() { const r = await ZM.call('skin_steam_cdn', { skin: 'ultrakill' }, { reload: false }); if (r) { ZM.toast(`Скачано артов: ${r.imported}`, 'ok'); await UK.loadArt(); ZM.refresh(); } },
    async steam() { const r = await ZM.call('skin_steam_import', { skin: 'ultrakill' }, { reload: false }); if (r) { ZM.toast(`Артов взято из Steam: ${r.imported}`, 'ok'); await UK.loadArt(); ZM.refresh(); } },
    pick(b) { const i = document.createElement('input'); i.type = 'file'; i.accept = 'image/png,image/jpeg,image/gif'; i.onchange = () => {
      const f = i.files[0]; if (!f) return;
      if (f.size > 6 * 1024 * 1024) return ZM.toast('Картинка больше 6 МБ', 'err');
      const rd = new FileReader();
      rd.onload = async () => { if (await ZM.call('skin_upload', { skin: 'ultrakill', slot: b.dataset.slot, data: rd.result }, { ok: 'Картинка загружена', reload: false })) { await UK.loadArt(); ZM.refresh(); } };
      rd.readAsDataURL(f); }; i.click(); },
    async unart(b) { if (await ZM.call('skin_remove', { skin: 'ultrakill', slot: b.dataset.slot }, { ok: 'Убрано', reload: false })) { await UK.loadArt(); ZM.refresh(); } },
    async psave() {
      const name = (document.getElementById('presetName').value || '').trim();
      if (!name) return ZM.toast('Укажите имя профиля стиля', 'err');
      if (ZM.themeSet) return ZM.toast('Дождитесь сохранения темы', 'err');
      if (await ZM.call('style_preset_save', { name }, { ok: 'Профиль стиля сохранён', reload: false })) ZM.refresh();
    },
    async papply(b) {
      if (ZM.themeSet) return ZM.toast('Дождитесь сохранения темы', 'err');
      const name = b.dataset.name;
      if (!await ZM.call('style_preset_apply', { name }, { title: 'Применение профиля стиля', mode: 'auto', reload: false })) return;
      // The service owns the applied preference, including auto presets.
      await ZM.pollDash();
      if (ZM.theme === 'ultrakill') await UK.loadArt();
      ZM.refresh();
    },
    async pdel(b) {
      if (!await ZM.confirm('Удалить профиль стиля?', 'Профиль «' + b.dataset.name + '» и его копии картинок будут удалены. Текущее оформление не изменится.', 'Удалить', true)) return;
      if (await ZM.call('style_preset_delete', { name: b.dataset.name }, { ok: 'Профиль стиля удалён', reload: false })) ZM.refresh();
    },
    async selfchk(b) { b.disabled = true; try { ZM.self = await ZM.api('self_check', { force: true }); ZM.toast(ZM.self.newer ? 'Доступна версия ' + ZM.self.latest : 'У вас последняя версия', 'ok'); ZM.refresh(); ZM.pollDash(); } catch (e) { ZM.toast(e.message, 'err'); } b.disabled = false; },
    async conn() {
      const o = document.getElementById('connRes'); o.innerHTML = '<span class="spin"></span>';
      const c = await ZM.api('connectivity').catch(() => null);
      o.innerHTML = c ? `IPv4: ${c.ipv4_ok ? c.ipv4_ms + ' мс' : 'нет'} · IPv6: ${c.ipv6_ok ? c.ipv6_ms + ' мс' : 'нет'}` : 'ошибка';
    },
    time() { ZM.call('time_sync', {}, { ok: 'Время синхронизировано' }); },
    async tosvc() {
      if (!await ZM.confirm('Перейти в режим службы?', 'Zapret Manager продолжит работать службой Windows в фоне, значок в трее останется. Панель закроется и переподключится через несколько секунд.', 'Перейти в службу')) return;
      try { await ZM.api('host_to_service'); } catch (e) { /* the answer may race the host exit — that is fine */ }
      ZM.toast('Переключаемся в службу: панель переподключится через несколько секунд', 'ok');
    },
    quic(b) { ZM.call('quic_toggle', {}, { ok: b.checked ? 'QUIC заблокирован' : 'QUIC разблокирован' }); },
    ipv6() { ZM.call('ipv6_toggle', {}, { ok: 'Готово' }); },
    expert() { ZM.call('expert_toggle', {}, { ok: 'Готово' }); },
    async skin(b) { await ZM.selectTheme(b.value); },
    mirror() { ZM.call('mirror_set', { id: val('mir') }, { ok: 'Источник загрузок изменён' }); },
    log(b) { logViewer(b.dataset.n); },
    async vers(b) { b.disabled = true; try { const r = await ZM.api('versions', { refresh: true }); ZM.versCache = r.items; document.getElementById('vers').innerHTML = versTable(r.items); } catch (e) { ZM.toast(e.message, 'err'); } b.disabled = false; },
    async uninstall() {
      if (!await ZM.confirm('Удалить Zapret Manager?', 'Будут остановлены и удалены Zapret, Zapret2, прокси, Mihomo и служба. Настройки сети вернутся к исходным.', 'Удалить всё', true)) return;
      if (!await ZM.confirm('Точно?', 'Отменить это нельзя.', 'Да, удалить', true)) return;
      ZM.call('uninstall_all', {}, { title: 'Удаление Zapret Manager', mode: 'auto' });
    },
  },
});

// ---------- резервная копия и расписание обновлений (П11) ----------
// Подписи скачиваемых данных (П12): когда список скачан и сколько в нём
// стратегий; без локальной копии работает встроенный набор.
async function listsHtml() {
  const r = await ZM.api('lists_info').catch(() => null);
  if (!r) return '<p class="hint">Не удалось прочитать состояние списков.</p>';
  const rows = (r.lists || []).map(li => row(esc(li.name),
    li.at ? `скачан ${when(li.at)} · стратегий: ${li.count}` : `встроенный набор · стратегий: ${li.count}`)).join('');
  const b = r.blobs || {};
  return `${rows}${row('Блобы Zapret2', `включено ${b.enabled || 0} из ${b.total || 0} · файлов на месте: ${b.have || 0}`)}
    <p class="hint">Списки обновляются кнопками на странице Zapret; блобы проверяются и докачиваются в карточке «Блобы» на странице Zapret2.</p>`;
}

async function backupsHtml() {
  const r = await ZM.api('backup_list').catch(() => ({ items: [] }));
  const items = r.items || [];
  if (!items.length) return '<p class="hint">Копий пока нет — создайте первую кнопкой ниже.</p>';
  return `<div class="scroll"><table class="zm"><tr><th>Копия</th><th>Создана</th><th>Размер</th><th></th></tr>${items.map(b => `
    <tr><td>${esc(b.name)}${b.auto ? ' ' + badge('warn', 'авто') : ''}<br><span class="muted">${b.files} файлов · Zapret Manager ${esc(b.app || '—')}</span></td>
    <td>${when(b.created)}</td><td>${bytes(b.size)}</td>
    <td style="white-space:nowrap">${btn('bkdown', 'Скачать', 'sm', { f: b.file })} ${btn('bkprev', 'Различия и восстановление', 'sm', { f: b.file })} ${btn('bkdel', '✕', 'sm dng', { f: b.file })}</td></tr>`).join('')}</table></div>`;
}

// backupPreviewModal shows the diff of a copy against the current settings
// and offers the restore (an auto-backup of the current state is made first).
function backupPreviewModal(r) {
  const names = { new: ['ok', 'новый'], changed: ['warn', 'изменится'], same: ['', 'совпадает'], removed: ['bad', 'удалится'] };
  const rows = (r.diff || []).map(x => `<tr><td class="mono">${esc(x.path)}</td><td>${names[x.status] ? badge(names[x.status][0], names[x.status][1]) : esc(x.status)}</td><td>${x.status === 'new' ? '—' : bytes(x.cur_size)}</td><td>${x.status === 'removed' ? '—' : bytes(x.new_size)}</td></tr>`).join('');
  const d = ZM.modal(`<h3>Резервная копия: ${esc(r.info.name)}</h3>
    <p class="muted">Создана ${when(r.info.created)} · Zapret Manager ${esc(r.info.app || '—')} · файлов: ${r.info.files}</p>
    <p class="muted">Что произойдёт при восстановлении (перед ним панель сделает автобэкап текущего состояния):</p>
    <div class="scroll" style="max-height:300px;overflow:auto"><table class="zm"><tr><th>Файл</th><th></th><th>Сейчас</th><th>Станет</th></tr>${rows}</table></div>
    <div class="zm-actions"><button class="btn" data-x="no">Закрыть</button><button class="btn pri" data-x="yes">Восстановить</button></div>`);
  d.addEventListener('click', async e => {
    const x = e.target.dataset.x; if (!x) return;
    ZM.closeModal();
    if (x !== 'yes') return;
    if (!await ZM.confirm('Восстановить настройки?', 'Текущие настройки будут заменены копией, компоненты переприменятся. Автобэкап текущего состояния делается автоматически.', 'Восстановить')) return;
    await ZM.call('backup_restore', r.id ? { id: r.id, expectedRevision: r.expected_revision } : { name: r._file, expectedRevision: r.expected_revision }, { title: 'Восстановление настроек', mode: 'auto' });
  });
}

async function updCardHtml(hostMode) {
  const u = await ZM.api('upd_get').catch(() => null);
  if (!u) return '';
  return card('Обновления по расписанию', `
    ${hostMode === 'console' ? '<p class="hint">В режиме трея ночное автообновление только уведомляет: строка о доступном обновлении появится в событиях на дашборде, а применить его можно здесь, вручную.</p>' : ''}
    ${field('Проверка версий', sel('updchk', [[0, 'Только при открытии панели'], [6, 'Каждые 6 часов'], [12, 'Каждые 12 часов'], [24, 'Раз в сутки']], u.check_h))}
    ${tog('updngt', 'Ночные автообновления', 'В заданное время панель обновит компоненты и себя, если вышли новые версии. Каждый шаг пишется в журнал ниже и в события на дашборде; перед обновлением делается автобэкап настроек', u.night, 'updntog')}
    ${field('Время ночного обновления', `<input type="text" id="updtime" value="${esc(u.time || '04:40')}" style="width:90px" placeholder="04:40">`)}
    <div class="zm-actions">${btn('updsave', 'Сохранить', 'pri')}<span class="muted">${u.last_check ? 'Последняя проверка по расписанию: ' + when(u.last_check) : 'Проверок по расписанию ещё не было'}</span></div>
    <pre class="log" style="max-height:180px;overflow:auto">${(u.log || []).map(esc).join('\n') || 'Журнал обновлений пуст'}</pre>`);
}

// ---------- профили стилей (1.2.0) ----------
// Профиль — снимок оформления: стиль интерфейса и копии всех картинок
// скина. Хранится внутри приложения (state\style_presets) и входит в
// резервные копии настроек .zmb.
const PRESET_THEME_NAMES = { auto: 'Claude · как в системе', light: 'Claude · светлый', dark: 'Claude · тёмный', ultrakill: 'ULTRAKILL' };
async function stylePresetRows() {
  const r = await ZM.api('style_preset_list').catch(() => ({ items: [] }));
  const items = r.items || [];
  return items.length ? `<div class="scroll"><table class="zm"><tr><th>Профиль</th><th>Стиль</th><th></th></tr>${items.map(p => `
    <tr><td>${esc(p.name)}${p.active ? ' ' + badge('ok', 'текущий') : ''}<br><span class="muted">картинок: ${p.files || 0}</span></td>
    <td>${esc(PRESET_THEME_NAMES[p.theme] || p.theme)}</td>
    <td style="white-space:nowrap">${btn('papply', 'Применить', 'sm', { name: p.name })} ${btn('pdel', '✕', 'sm dng', { name: p.name })}</td></tr>`).join('')}</table></div>`
    : '<p class="hint">Профилей пока нет — настройте оформление и сохраните его под именем.</p>';
}

async function stylePresetsHtml() {
  return `<hr class="zm-sep"><b>Профили стилей</b>
    <p class="hint">Профиль сохраняет текущий стиль интерфейса и все картинки скина внутри приложения — их можно вернуть в один клик, они входят в резервные копии настроек.</p>
    <div id="systemStylePresetRows">${await stylePresetRows()}</div>
    <div class="zm-actions" style="margin-top:8px"><input type="text" id="presetName" maxlength="40" placeholder="Имя профиля, например «Мой красный»" style="flex:1;min-width:180px">${btn('psave', 'Сохранить текущий стиль', 'pri')}</div>`;
}

// Only update theme-dependent content. A change from another tab must not
// reset unrelated controls or the unsaved style preset name.
async function syncStylePresetRows() {
  const box = document.getElementById('systemStylePresetRows');
  if (!box) return;
  const request = (box.themeRequest || 0) + 1;
  box.themeRequest = request;
  const html = await stylePresetRows();
  if (document.getElementById('systemStylePresetRows') === box && box.themeRequest === request) box.innerHTML = html;
}

async function syncSystemThemeArt() {
  const box = document.getElementById('systemThemeArt');
  if (!box || box.dataset.theme === ZM.theme) return;
  box.dataset.theme = ZM.theme;
  const request = (box.themeRequest || 0) + 1;
  box.themeRequest = request;
  box.innerHTML = '';
  if (ZM.theme !== 'ultrakill') return;
  const html = await artSlots();
  if (document.getElementById('systemThemeArt') === box && box.themeRequest === request && ZM.theme === 'ultrakill') box.innerHTML = html;
}

// Карточки слотов строятся из декларации скина: список слотов, их подписи
// и порядок приходят в ответе skin_list (сервер отдаёт данные skinDecls),
// локальной таблицы имён здесь нет и быть не должно.
async function artSlots() {
  const r = await ZM.api('skin_list', { skin: 'ultrakill' }).catch(() => ({ slots: [], have: {} }));
  const v = Date.now();
  return `<hr class="zm-sep"><b>Арты ULTRAKILL</b>
    <p class="hint">Официальные арты игры скачиваются на этот ПК из Steam (или берутся из вашей библиотеки), можно загрузить и свои. В программу и репозиторий они не входят.</p>
    <div class="zm-actions" style="margin-top:6px">${btn('cdn', 'Скачать арты игры из Steam', 'pri')}${btn('steam', 'Взять из установленного Steam')}</div>
    <p class="hint">Без картинок скин использует встроенные оригинальные арты Zapret Manager.</p>
    <div class="tiles" style="margin-top:12px">${(r.slots || []).map(sl => `<div class="tile slot" style="cursor:default">
      <span class="tt">${esc(sl.label || sl.id)}</span>
      ${r.have[sl.id] ? `<div class="tp" style="background:url('/skin/ultrakill/${sl.id}?v=${v}') center/contain no-repeat"></div>` : '<div class="tp"><span class="ts">не задано</span></div>'}
      <span class="ta">${btn('pick', r.have[sl.id] ? 'Заменить' : 'Загрузить', 'sm', { slot: sl.id })}${r.have[sl.id] ? btn('unart', '✕', 'sm dng', { slot: sl.id }) : ''}</span></div>`).join('')}</div>`;
}
