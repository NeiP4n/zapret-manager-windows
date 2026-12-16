'use strict';

function systemAntivirusCard() {
  return card('Почему антивирус может предупреждать', `
    <p class="hint">Предупреждение требует проверки. Срабатывание может быть ложным, но сам факт использования сетевых компонентов не доказывает безопасность файла.</p>
    <div class="security-flow" aria-label="Как проверяется файл">
      <span>Файл и подпись</span><b aria-hidden="true">→</b><span>Проверка репутации и поведения</span><b aria-hidden="true">→</b><span>Вердикт антивируса</span>
    </div>
    <h3>Что может вызвать предупреждение</h3>
    <ul class="security-list">
      <li><b>Драйверы и сетевой перехват.</b> Компоненты Zapret могут использовать WinDivert для обработки пакетов. Драйверы и перехват сети привлекают внимание защитного ПО.</li>
      <li><b>Права и системные изменения.</b> Менеджер может запускать службы, менять сетевые настройки и правила брандмауэра. Антивирус учитывает такие действия при анализе поведения.</li>
      <li><b>Подпись и репутация.</b> Новый или неподписанный файл может иметь мало данных о распространении. Разные продукты используют разные методы проверки и могут выдавать разные оценки.</li>
      <li><b>Изменённый файл.</b> Подмена загрузки или вредоносный компонент тоже могут вызвать сигнал. Проверяйте источник каждого файла.</li>
    </ul>
    <details class="security-glossary"><summary>Что означают SHA-256 и PowerShell</summary>
      <div class="security-flow"><span>Файл</span><b>→</b><span>SHA-256 · отпечаток</span><b>→</b><span>Сравнение</span></div>
      <p>SHA-256 вычисляет короткий отпечаток содержимого. Изменение файла меняет отпечаток. Сравнивайте его с суммой из доверенного источника.</p>
      <div class="security-flow"><span>PowerShell</span><b>→</b><span>Команда Get-FileHash</span><b>→</b><span>Сумма файла</span></div>
      <p>PowerShell — оболочка Windows. Команда Get-FileHash читает файл и вычисляет сумму. Сама проверка суммы не запускает файл.</p></details>
    <h3>Как проверить безопасно</h3>
    <ol class="security-list">
      <li>Запишите название обнаружения, путь файла и время события в журнале антивируса. Уточните, какой именно компонент обнаружен.</li>
      <li>Сравните SHA-256 с контрольной суммой, опубликованной доверенным автором релиза. В PowerShell используйте <code>Get-FileHash -Algorithm SHA256</code> с путём к файлу.</li>
      <li>В свойствах файла проверьте цифровую подпись, если она есть. Проверьте имя издателя и действительность подписи. Отсутствие подписи само по себе не подтверждает безопасность.</li>
      <li>При сомнении не запускайте файл. Отправьте образец производителю антивируса, включая Kaspersky, через официальный канал проверки ложных срабатываний. Не передавайте конфиденциальные файлы в публичные сервисы.</li>
    </ol>
    <p class="hint">Обновите базы и повторите проверку. Не отключайте защиту целиком и не добавляйте широкие исключения. При несовпадении суммы удалите сомнительную загрузку и получите файл из доверенного источника.</p>
  `);
}

ZM.page('system', {
  title: 'Система',
  async render() {
    const [s, i] = await Promise.all([ZM.api('system_status'), ZM.api('sysinfo')]);
    return `${selfBanner()}${card('Режим интерфейса', `<p class="hint">Выберите простой интерфейс с подсказками или расширенный со всеми подробными настройками. Переключение применяется сразу.</p>
      <div class="zm-actions"><button class="btn ${ZM.uiMode === 'simple' ? 'on' : ''}" data-act="uiModeSelect" data-mode="simple">Простой</button><button class="btn ${ZM.uiMode !== 'simple' ? 'on' : ''}" data-act="uiModeSelect" data-mode="advanced">Расширенный</button></div>`)}
    <div class="zm-cards c2">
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
      <div class="zm-actions">${btn('uninstall', 'Удалить Zapret Manager полностью', 'dng')}</div>`)}
    <details class="system-security-details"><summary>Почему антивирус может предупреждать и состояние защиты</summary><div id="security-info">Проверяем сведения Windows…</div>${systemAntivirusCard()}</details>`;
  },
  act: {
    async uiModeSelect(b) {
      if (b.dataset.mode === ZM.uiMode) return;
      const r = await ZM.setUIMode(b.dataset.mode).catch(e => { ZM.toast(e.message, 'err'); return null; });
      if (!r) return;
      ZM.toast('Режим интерфейса изменён', 'ok');
      ZM.refresh();
    },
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
      const nav=ZM.navigationEpoch,render=ZM.renderEpoch,name=b.dataset.f;
      const current=()=>ZM.cur==='system'&&ZM.navigationEpoch===nav&&ZM.renderEpoch===render;
      const r = await ZM.api('backup_preview', { name }).catch(e => { if(current())ZM.toast(e.message, 'err'); return null; });
      if (r && current()) { r._file = name; backupPreviewModal(r); }
    },
    async bkdel(b) {
      if (!await ZM.confirm('Удалить копию?', 'Файл копии будет удалён безвозвратно.', 'Удалить', true)) return;
      if (await ZM.call('backup_delete', { name: b.dataset.f }, { ok: 'Копия удалена', reload: false }))
        document.getElementById('bkp').innerHTML = await backupsHtml();
    },
    updsave() { ZM.call('upd_set', { check_h: +val('updchk'), night: val('updngt'), time: val('updtime') }, { ok: 'Расписание сохранено' }); },
    async selfchk(b) {
      const nav=ZM.navigationEpoch,render=ZM.renderEpoch;
      b.disabled=true;
      try{
        ZM.self=await ZM.api('self_check',{force:true});
        ZM.toast(ZM.self.newer?'Доступна версия '+ZM.self.latest:'У вас последняя версия','ok');
        if(ZM.cur==='system'&&ZM.navigationEpoch===nav&&ZM.renderEpoch===render)await ZM.refresh();
        ZM.pollDash();
      }catch(e){ZM.toast(e.message,'err');}
      finally{b.disabled=false;}
    },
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
