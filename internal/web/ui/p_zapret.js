'use strict';

const TEST_MODES = [
  ['v_flowseal', 'v1–v10 + Flowseal', 'Все встроенные стратегии и стратегии Flowseal на заблокированных сайтах'],
  ['v', 'v1–v10', 'Только встроенные стратегии'],
  ['flowseal', 'Flowseal', 'Стратегии из zapret-discord-youtube'],
  ['youtube', 'YouTube', 'YouTube-стратегии (Yv01…) на адресах YouTube'],
  ['current', 'Текущая', 'Проверить текущую стратегию, ничего не меняя'],
  ['domain', 'Свои сайты', 'Подобрать стратегию под указанные домены'],
  ['custom', 'Свои стратегии', 'Ваш список стратегий на заблокированных сайтах'],
  ['custom_yt', 'Свои на YouTube', 'Ваш список стратегий на адресах YouTube'],
  ['gvonly', 'gVideo', 'Подбор блока gVideo: отдельно на серверах googlevideo.com или поверх выбранной стратегии YouTube'],
];

const ZAPRET_SECTIONS = [['str','Стратегии','Способы обхода'],['dg','Discord и игры','Discord и игры'],
  ['lists','Списки','Списки сайтов'],['test','Тест и автоподбор','Проверка'],['edit','Редактор','Технические настройки']];
function zapretSectionFooter(current) {
  const i=ZAPRET_SECTIONS.findIndex(s=>s[0]===current), next=ZAPRET_SECTIONS[i+1];
  return `<nav class="zm-section-footer" aria-label="Навигация по настройкам защиты">
    <button class="btn sm" data-act="sectionTop">↑ К категориям</button>
    <span class="muted">Раздел ${i+1} из ${ZAPRET_SECTIONS.length}</span>
    ${next?`<button class="btn sm" data-act="sectionNext">Далее · ${esc(next[1])} ↓</button>`:''}</nav>`;
}

// tKeyFor builds the results key of a test run (backend: testKey) — results of
// the youtube/custom_yt tests are stored per addon selection.
function tKeyFor(mode, ipid, gv) {
  if (mode !== 'youtube' && mode !== 'custom_yt') return mode;
  return mode + (ipid ? '_ipid' : '') + (gv && gv !== 'all' ? '_gv' + gv : '');
}

function autoText(e) {
  const t = { applied: 'применена ' + e.best, kept: 'оставлена текущая', close: 'лучше в пределах погрешности — оставлена текущая', ctrl: 'сайты открываются и без Zapret — не меняли', none: 'не удалось определить', nochange: '#nochange — ничего не меняли', stopped: 'остановлен пользователем', error: 'ошибка' }[e.result] || e.result;
  return esc(t) + (e.best ? ` <span class="muted">(лучшая ${esc(e.best)} ${e.best_ok}/${e.total}, текущая ${e.cur_ok}${e.cur ? ', была ' + esc(e.cur) : ''})</span>` : '');
}

// Only add visual wrap points between complete comma-delimited entries. The
// underlying string (including separators and spaces) stays intact when copied.
function zapretPortDisplay(value) {
  const entries = String(value || '—').match(/[^,]*,|[^,]+$/g) || ['—'];
  return entries.map(port => '<span class="zapret-port-token">'+esc(port)+'</span>').join('<wbr>');
}

ZM.page('zapret', {
  title: 'Zapret',
  tab: 'str',
  dot: d => d && d.zapret.installed ? (d.zapret.running ? 'ok' : 'bad') : '',
  async render() {
    const z = this.z = await ZM.api('zapret_status');
    let head = '';
    head += conflictsBlock(z.conflicts);
    if (z.defender_blocked) head += defBlock('defallow');
    if (!z.installed) {
      if (ZM.uiMode === 'simple') return head + card('Защита сайтов', `
        <p>Zapret помогает открывать сайты, которые провайдер блокирует.</p>
        <div class="zm-actions">${btn('install', 'Установить защиту', 'pri')}</div>`);
      return head + card('Zapret не установлен', `
        <p>Zapret — это <b>winws.exe</b> из проекта bol-van/zapret с драйвером WinDivert. Он меняет первые пакеты соединений так, что DPI провайдера не узнаёт заблокированный сайт. Устанавливается последняя версия с GitHub.</p>
        <div class="zm-actions">${btn('install', 'Установить', 'pri')}${btn('full', 'Установить и настроить (v7 + hosts + Gv1)')}</div>`);
    }
    head += card(`Zapret ${esc(z.version)}`, `
      <div class="zapret-status-fields zapret-status-summary">
        <dl class="zapret-status-meta">
          <div><dt>Стратегия</dt><dd><b>${esc(z.strategy || '—')}</b></dd></div>
          <div><dt>Процесс</dt><dd>${procInfo(z.proc) || '—'}</dd></div>
        </dl>
        <dl class="zapret-status-ports">
          <div><dt>Порты TCP</dt><dd class="mono zapret-port-value">${zapretPortDisplay(z.ports_tcp)}</dd></div>
          <div><dt>Порты UDP</dt><dd class="mono zapret-port-value">${zapretPortDisplay(z.ports_udp)}</dd></div>
        </dl>
        ${(z.nochange || z.ts_warning) ? `<div class="zapret-status-note">
          ${z.nochange ? badge('warn', '#nochange — панель не меняет стратегию') : ''}
          ${z.ts_warning ? '<span>В стратегии есть fooling=ts — если сайты не открываются, попробуйте другую</span>' : ''}
        </div>` : ''}
      </div>

      <div class="zapret-health-strip" aria-label="Состояние дополнений Zapret">
        ${badge(z.running ? 'ok' : 'off', z.running ? 'winws работает' : 'winws остановлен')}
        ${badge(z.quic_yt ? 'ok' : 'off', 'QUIC для YouTube ' + (z.quic_yt ? 'включён' : 'выключен'))}
        ${badge(z.ipv6 ? 'ok' : 'off', 'IPv6 ' + (z.ipv6 ? 'обрабатывается' : 'не обрабатывается'))}
        ${badge(z.rkn_on ? 'ok' : 'off', 'Списки РКН ' + (z.rkn_on ? 'включены' + (z.rkn_count ? ' · ' + z.rkn_count + ' доменов' : '') : 'выключены'))}
        ${badge(z.wssize ? 'ok' : 'off', '--wssize 1:6 ' + (z.wssize ? 'включён' : 'выключен'))}
        ${z.flowseal ? badge('ok', 'Flowseal: ' + z.flowseal) : ''}
      </div>
      <div class="zm-actions">
        ${ZM.uiMode !== 'simple' ? (z.running ? btn('stop', 'Остановить') : btn('start', 'Запустить', 'pri') + (z.enabled ? btn('stop', 'Отключить автозапуск') : '')) + btn('restart', 'Перезапустить') : ''}
        ${btn('install', 'Обновить')}${btn('full', 'Переустановить и настроить')}
        ${btn('log', 'Журнал winws')}<span class="right"></span>${btn('remove', 'Удалить', 'dng')}
      </div>`, stBadge(true, z.running, { off: z.enabled ? 'не запущен' : 'выключен' }));
    if (ZM.uiMode === 'simple') return this.renderSimple(z, head);
    head += tabs('zapret', ZAPRET_SECTIONS.map(s=>[s[0],s[1]]), this.tab);
    return head + await this['tab_' + this.tab](z) + zapretSectionFooter(this.tab);
  },

  async renderSimple(z, head) {
    const flowseal = await ZM.api('strategy_list', { kind: 'flowseal', peek: true }).catch(() => ({ items: [] }));
    const currentV = Number(((z.strategy || '').match(/(?:^|\s)v(10|[1-9])(?=\s|$)/i) || [])[1]) || 0;
    const variants = Array.from({ length: 10 }, (_, i) => [i + 1, `Встроенный v${i + 1}`]);
    const extra = await this['tab_' + this.tab](z);
    return `<div class="zm-simple-feature-page zapret-overview">
      <div class="zapret-summary-stack">
      ${head}
      </div>
      <div class="zapret-controls-stack">
      ${card(`${ZMRoutePresets.icon('shield')}Защита сайтов`, `
        <p class="hint">${z.running ? 'Защита работает.' : 'Защита сейчас выключена.'} Изменение применится сразу.</p>
        <div class="zm-simple-feature-actions">${z.running ? btn('stop', 'Выключить защиту') : btn('start', 'Включить защиту', 'pri') + (z.enabled ? btn('stop', 'Отключить автозапуск') : '')}${btn('restart', 'Перезапустить')}</div>`, stBadge(true, z.running, { off: z.enabled ? 'не запущена' : 'выключена' }))}
      ${card(`${ZMRoutePresets.icon('globe')}Выбрать способ обхода`, `
        <p class="hint">Встроенный вариант задаёт базовые параметры обработки. Профиль Flowseal — готовый набор из отдельного источника, который может менять несколько блоков. Результат зависит от сети.</p>
        <label class="field"><span>Встроенный базовый вариант</span>${sel('simpleZapretVariant', [[0, 'Выберите встроенный вариант'], ...variants], currentV, 'simpleZapretVariant')}</label>
        ${flowseal.items && flowseal.items.length ? `<label class="field"><span>Готовый профиль Flowseal</span>${sel('simpleFlowseal', flowseal.items, z.flowseal, 'simpleFlowseal')}</label>` : ''}
        ${tog('simple-quic', 'Помочь с видео в браузере', 'Некоторые браузеры используют особый режим передачи видео.', z.quic_yt, 'quic')}`)}
      </div>
      <details class="zm-simple-more" data-simple-advanced ${this.simpleAdvancedOpen ? 'open' : ''}>
        <summary>Другие настройки защиты</summary>
        <div class="zm-simple-more-body">${tabs('zapret', ZAPRET_SECTIONS.map(s=>[s[0],s[2]]), this.tab)}${extra}${zapretSectionFooter(this.tab)}</div>
      </details>
    </div>`;
  },
  mounted(el) {
    const more = el.querySelector('[data-simple-advanced]');
    if (more) more.addEventListener('toggle', () => { this.simpleAdvancedOpen = more.open; });
    const custom = el.querySelector('#custom');
    if (custom) {
      const sync = () => {
        const lines = String(custom.value || '').split(/\r?\n/).map(s => s.trim()).filter(Boolean);
        const strategies = lines.filter(s => s.startsWith('#')).length;
        const meta = el.querySelector('#customMeta');
        if (meta) meta.textContent = lines.length
          ? `Стратегий: ${strategies} · строк с параметрами: ${lines.length - strategies}`
          : 'Формат: строка #Название, затем параметры winws по одному в строке.';
        custom.style.height = 'auto';
        const min = 180, max = Math.min(460, Math.round((window.innerHeight || 800) * 0.52));
        custom.style.height = Math.max(min, Math.min(max, custom.scrollHeight || min)) + 'px';
      };
      custom.addEventListener('input', sync);
      sync();
    }
  },

  async tab_str(z) {
    const [fs, yt] = await Promise.all([ZM.api('strategy_list', { kind: 'flowseal', peek: true }), ZM.api('strategy_list', { kind: 'youtube', peek: true })]);
    const cur = (z.strategy || '').trim().split(/\s+/);
    const vbtns = Array.from({ length: 10 }, (_, i) => `v${i + 1}`).map(v =>
      `<button class="btn ${cur.includes(v) ? 'on' : ''}" data-act="setv" data-id="${v.slice(1)}">${v}</button>`).join('');
    const fsItems = fs.items || [], ytItems = yt.items || [];
    const curYv = cur.find(x => /^Yv\d+$/.test(x)) || '';
    return `<div class="zapret-str-layout">
      <div class="zapret-str-stack zapret-str-primary">
      ${card('Встроенные стратегии v1–v10', `<p class="hint">Базовая обработка v1–v10. Блоки YouTube, Discord, игр и QUIC настраиваются отдельно и сохраняются при смене базового варианта.</p><div class="grid-btns">${vbtns}</div>`)}
      ${card('YouTube', `
        <p class="hint">Отдельный профиль для YouTube и Google (список zapret-hosts-google). Сейчас: <b>${esc(curYv || (z.yv_off ? 'выключен' : '—'))}</b></p>
        ${ytItems.length ? `<div class="zm-row">${sel('ytSel', [['off', 'Выключить'], ...ytItems], curYv)}${btn('setyt', 'Применить', 'pri')}</div>` : '<p class="hint">Список YouTube-стратегий не загружен.</p>'}
        ${tog('quic', 'QUIC для YouTube (UDP 443)', 'Браузеры часто грузят видео по QUIC — этот блок обходит блокировку и для него', z.quic_yt, 'quic')}`,
        btn('ytload', ytItems.length ? 'Обновить' : 'Загрузить', 'sm'))}
      ${ZMMini.status({ title: 'QUIC для YouTube', value: z.quic_yt ? 'включён' : 'выключен', sub: 'UDP 443, видео в браузере', state: z.quic_yt ? 'ok' : 'off', optional: true })}
      </div>
      <div class="zapret-str-stack zapret-str-secondary">
      ${card('Стратегии Flowseal', fsItems.length
        ? `<p class="hint">Готовые наборы из zapret-discord-youtube (Windows-проект Flowseal) — профили для Discord, YouTube, сайтов и игр.</p>
           <div class="zm-row">${sel('fsSel', fsItems, z.flowseal)}${btn('setfs', 'Применить', 'pri')}</div>`
        : `<p class="hint">Список ещё не загружен.</p>`, btn('fsload', fsItems.length ? 'Обновить' : 'Загрузить', 'sm'))}
      ${ZMMini.status({ title: 'Профиль Flowseal', value: z.flowseal || 'не применён', sub: fsItems.length ? 'профилей доступно: ' + fsItems.length : 'список профилей не загружен', state: z.flowseal ? 'ok' : 'off', optional: true })}
      ${ZMMini.hint({ title: 'Когда брать Flowseal', text: 'Если встроенные v1–v10 не открывают Discord или YouTube: готовый профиль меняет сразу несколько блоков обработки.', size: 's', optional: true })}
      ${card('Дополнения', `
        ${tog('rkn', `Списки РКН${z.rkn_count ? ` (${z.rkn_count} доменов)` : ''}`, z.rkn_fits ? 'Основной профиль работает только по своему списку и большому списку РКН (zapret4rocket), а не «всё, кроме исключений»' : 'Подходит только для стратегий v1–v10', z.rkn_on, 'rkn')}
        ${tog('wss', 'Блок --wssize 1:6', 'Отдельный профиль, уменьшающий TCP-окно — помогает на части провайдеров', z.wssize, 'wss')}
        ${tog('v6', 'IPv6', 'Обрабатывать и IPv6-трафик (включайте, только если IPv6 у вас работает)', z.ipv6, 'ipv6')}`)}
      </div>
    </div>`;
  },

  async tab_dg() {
    const [d, g] = await Promise.all([ZM.api('discord_status'), ZM.api('game_status')]);
    const dv = d.available.map(x => [x, x]);
    return `<div class="zapret-card-pair">
      ${card('Discord', `
        <p class="hint">Голос (UDP, STUN) и медиа-серверы discord.media. Сейчас: <b>${esc(d.current || (d.active ? 'включено' : 'выключено'))}</b></p>
        <div class="zm-row">${sel('dvSel', [['off', 'Выключить'], ...dv], d.current)}${btn('setdv', 'Применить', 'pri')}</div>
        ${d.active ? `<div class="zm-row"><span class="lbl">Fake для голоса</span>${sel('dvFake', d.fakes, d.current_fake)}${btn('dvfake', 'Сменить')}</div>` : ''}
        <p class="hint">Перебирайте Dv1…Dv17, если голос не подключается или «RTC Connecting».</p>`, d.active ? badge('ok', 'включено') : badge('off', 'выключено'))}
      ${card('Игры', `
        <p class="hint">UDP- и TCP-порты популярных игр (Steam, Battle.net, Riot, Minecraft…). Сейчас: <b>${esc(g.current || (g.active ? 'Flowseal' : 'выключено'))}</b>${g.xtreme ? ' · Xtreme' : ''}</p>
        <div class="grid-btns">${[1, 2, 3, 4].map(n => `<button class="btn ${g.current === 'Gv' + n ? 'on' : ''}" data-act="setgv" data-id="Gv${n}">Gv${n}</button>`).join('')}<button class="btn" data-act="setgv" data-id="off">Выключить</button></div>
        ${g.active ? `<div class="zm-row" style="margin-top:12px"><span class="lbl">Fake для UDP</span>${sel('gvFake', g.fakes, g.fake)}${btn('gvfake', 'Сменить')}</div>
        ${tog('xt', 'Xtreme', 'Расширить игровой профиль на все порты 80, 88, 444–65535 — для игр, которых нет в списке', g.xtreme, 'xtreme')}` : ''}`,
        g.active ? badge('ok', 'включено') : badge('off', 'выключено'))}
    </div>`;
  },

  async tab_lists() {
    const r = await ZM.api('lists_status');
    const names = { exclude: ['Исключения', 'Сайты, которые Zapret не трогает (банки, госуслуги…). Обновляется из репозитория StressOzz.'],
      user: ['Свой список', 'Ваши домены — используются в режиме РКН и в своих стратегиях.'],
      google: ['YouTube / Google', 'Домены для YouTube-профиля и QUIC.'] };
    return r.lists.map(l => card(`${names[l.id][0]} <span class="muted" style="font:400 13px var(--font)">${l.count} записей · ${when(l.mtime)}</span>`, `
      <p class="hint">${names[l.id][1]} <span class="mono">${esc(l.path)}</span></p>
      <div id="ed_${l.id}"></div>
      <div class="zm-actions">
        ${btn('ledit', 'Редактировать', '', { id: l.id })}
        ${l.id === 'exclude' ? btn('lrestore', 'Вернуть исходный', '', { id: l.id }) : ''}
        ${l.id === 'exclude' ? `<span class="muted">Автообновление</span>${sel('xauto', [['off', 'выкл'], ['h2', 'каждые 2 ч'], ['h4', 'каждые 4 ч'], ['h6', 'каждые 6 ч'], ['h12', 'каждые 12 ч']], l.auto, 'xauto')}` : ''}
        <label class="chk right"><input type="checkbox" data-chg="lnc" data-id="${l.id}" ${l.nochange ? 'checked' : ''}> Не изменять (#nochange)</label>
      </div>`)).join('');
  },

  async tab_test() {
    let loadErr = '';
    let st = { auto: {}, has: {}, gv_ids: [], yt_names: [] };
    try { st = await ZM.api('test_status'); }
    catch (e) { loadErr = e.message || String(e); }
    this.tmode = this.tmode || 'v_flowseal';
    if (this.tipid === undefined) this.tipid = st.ipid_want === 'on';
    if (this.tgv === undefined) this.tgv = st.gv_want > 0 ? String(st.gv_want) : '';
    this.tbase = this.tbase || 'none';
    const key = this.tkey = tKeyFor(this.tmode, this.tipid, this.tgv);
    let res = null;
    if (!loadErr) {
      try { res = await ZM.api('test_results', { mode: key }); }
      catch (e) { loadErr = e.message || String(e); }
    }
    const a = st.auto || {}, last = a.last;
    const modes = TEST_MODES.map(([id, t]) => `<button class="btn ${this.tmode === id ? 'on' : ''}" data-act="tmode" data-id="${id}">${t}${st.has[tKeyFor(id, this.tipid, this.tgv)] ? ' ✓' : ''}</button>`).join('');
    const desc = (TEST_MODES.find(m => m[0] === this.tmode) || [])[2];
    let table = '<p class="hint">Результатов этого режима пока нет.</p>';
    const resErr = res && res.error && !/context canceled/i.test(res.error) ? res.error : '';
    if (res && res.items) {
      const best = res.items.filter(i => !i.control).reduce((b, i) => !b || i.ok > b.ok ? i : b, null);
      table = `<p class="hint">Тест от ${when(res.at)}${res.stopped ? ' — остановлен пользователем' : ''}${resErr ? ' · ошибка: ' + esc(resErr) : ''}, адресов: ${res.domains.length}${res.extra ? ', дополнения: ' + esc(res.extra) : ''}</p>
      <div class="scroll"><table class="zm"><tr><th>Стратегия</th><th>Открылось</th><th>Не открылись</th><th></th></tr>${res.items.map(i => `
        <tr class="${best && i === best && i.ok > 0 ? 'best' : ''}"><td>${esc(i.name)}</td><td class="nowrap"><b>${i.ok}</b> / ${i.total}</td>
        <td class="muted" style="font-size:12px">${esc((i.fails || []).slice(0, 12).join(', '))}${(i.fails || []).length > 12 ? '…' : ''}</td>
        <td>${!i.control && canApply(this.tmode, i.name) ? btn('tapply', 'Применить', 'sm', { name: i.name }) : ''}</td></tr>`).join('')}</table></div>`;
    } else if (res && res.stopped) {
      table = `<p class="hint">Тест от ${when(res.at)} — остановлен пользователем.</p>`;
    }
    if (loadErr) table = `<p class="hint" style="color:var(--bad)">Не удалось обновить данные теста: ${esc(loadErr)}</p>` + table;
    return `${card('Тест стратегий', `
      <p class="hint">Каждая стратегия по очереди применяется, winws перезапускается и проверяются заблокированные сайты. Текущие настройки потом возвращаются.</p>
      <div class="grid-btns">${modes}</div>
      <p class="hint">${esc(desc)}</p>
      ${this.tmode === 'domain' ? field('Домены (до 30, через пробел или запятую)', `<input type="text" id="tdoms" style="width:100%" placeholder="rutracker.org, x.com">`) : ''}
      ${(this.tmode === 'youtube' || this.tmode === 'custom_yt') ? `<div class="zm-row"><label class="chk"><input type="checkbox" data-chg="tipid" ${this.tipid ? 'checked' : ''}> ipid — маскировка IP-ID (--ip-id=zero)</label>
        <span class="lbl">gVideo</span>${sel('tgvSel', [['', 'без gVideo'], ...(st.gv_ids || []).map(n => [String(n), 'gVideo' + n]), ['all', 'все варианты (серия)']], this.tgv, 'tgv')}</div>
        <p class="hint">Дополнения добавляются к каждой стратегии теста, а кнопка «Применить» у результата применяет стратегию вместе с ними.</p>` : ''}
      ${this.tmode === 'gvonly' ? `<div class="zm-row"><span class="lbl">Основа</span>${sel('tbaseSel', [['none', 'без основы — только googlevideo.com'], ...(st.yt_names || []).map(n => [n, n])], this.tbase, 'tbase')}
        <label class="chk"><input type="checkbox" data-chg="tipid" ${this.tipid ? 'checked' : ''} ${this.tbase === 'none' ? 'disabled' : ''}> ipid</label></div>` : ''}
      <div class="zm-actions">${st.running ? btn('tstop', 'Остановить тест', 'dng') : btn('tstart', 'Запустить тест', 'pri')}
        ${this.tmode === 'domain' ? btn('tadd', 'Добавить домены в свой список') : ''}${btn('tclear', 'Очистить результаты')}</div>
      <hr class="zm-sep">${table}`)}
    <div class="zapret-card-pair">
    ${card('Автоподбор по расписанию', `
      <p class="hint">Раз в сутки тест подбирает лучшую стратегию. Лидер перепроверяется ещё дважды, итоговая оценка — худший из трёх прогонов; стратегия применяется, только если она заметно лучше текущей (не меньше 2 сайтов или 5%), иначе в выводе остаётся рекомендация.</p>
      <div class="zm-row"><span class="lbl">Времена</span><input type="text" id="abTimes" value="${esc(a.times || a.time || '04:00')}" placeholder="04:00, 12:00, 20:00" style="min-width:190px">
        ${sel('abMode', [['v_flowseal', 'v + Flowseal'], ['v', 'v1–v10'], ['flowseal', 'Flowseal']], a.mode)}</div>
      <div class="zm-row"><span class="lbl">Интервал</span>${sel('abInterval', [['0','без интервала'],['1','каждый час'],['2','каждые 2 ч'],['3','каждые 3 ч'],['4','каждые 4 ч'],['6','каждые 6 ч'],['8','каждые 8 ч'],['12','каждые 12 ч']], String(a.interval_h || 0))}
        <span class="hint">от первого времени</span></div>
      <div class="zm-row"><span class="lbl">Дни</span>${[['1','Пн'],['2','Вт'],['3','Ср'],['4','Чт'],['5','Пт'],['6','Сб'],['7','Вс']].map(([d,t])=>'<label class="chk"><input type="checkbox" class="abDay" value="'+d+'" '+((!a.days || String(a.days).split(',').includes(d))?'checked':'')+'> '+t+'</label>').join('')}</div>
      <div class="zm-actions">${btn('abOn', (a.times||a.time) ? 'Сохранить' : 'Включить', 'pri')}${(a.times||a.time) ? btn('abOff', 'Выключить') : ''}${btn('abRun', 'Запустить сейчас')}</div>
      ${row('Расписание', (a.slots&&a.slots.length) ? badge('ok', a.slots.join(', ')) : badge('off', 'выключен'))}
      ${a.next ? row('Следующий запуск', when(a.next)) : ''}
      ${last ? row('Последний прогон', `${when(last.at)} — ${autoText(last)}`) : ''}
      ${(last ? (a.log || []).slice(1) : (a.log || [])).length ? `<hr class="zm-sep"><p class="hint">Журнал автоподбора (последние 20)</p>${(last ? (a.log || []).slice(1) : (a.log || [])).map(e => row(when(e.at), autoText(e))).join('')}` : ''}`, null, 'schedule-card')}
    ${card('Свои стратегии для теста', `
      <p class="hint">Каждая начинается со строки <span class="mono">#Название</span>, далее параметры winws по одному в строке. Пути можно писать как на роутере (/opt/zapret/files/fake/…).</p>
      <textarea class="mono" id="custom" aria-label="Свои стратегии для теста" placeholder="#my1&#10;--filter-tcp=443&#10;--dpi-desync=fake,multisplit">${esc(st.custom || '')}</textarea>
      <div class="custom-strategies-meta" id="customMeta" role="status" aria-live="polite"></div>
      <div class="zm-actions">${btn('csave', 'Сохранить', 'pri')}</div>`, null, 'custom-strategies-card')}
    </div>`;
  },

  async tab_edit(z) {
    const r = await ZM.api('nfqws_opt_get');
    const p = await ZM.api('ports_get');
    this.pinfo = p;
    return `<div class="zapret-card-pair">
    ${card('Текущая стратегия', `
      <p class="hint">Блок NFQWS_OPT в том же формате, что на роутере: профили разделяются <span class="mono">--new</span>, строки <span class="mono">#…</span> — названия и маркеры. Можно вставить целиком блок из /etc/config/zapret — пути переведутся автоматически.</p>
      <textarea class="mono" id="opt" aria-label="Текущая стратегия Zapret" style="min-height:380px">${esc(r.content)}</textarea>
      <div class="zm-actions">${btn('osave', 'Сохранить и перезапустить', 'pri')}${btn('export', 'Экспорт для роутера')}
        <label class="chk right"><input type="checkbox" data-chg="snc" ${z.nochange ? 'checked' : ''}> Не изменять стратегию (#nochange)</label></div>`)}
    ${card('Порты перехвата', `
      <p class="hint">Какие порты WinDivert передаёт в winws (на роутере — NFQWS_PORTS_TCP/UDP). Профиль стратегии работает, только если его порты есть здесь.</p>
      <label class="chk"><input type="checkbox" data-chg="psync" ${p.sync ? 'checked' : ''} ${p.testing ? 'disabled' : ''}> Брать порты из стратегии</label>
      <p class="hint">${p.sync ? 'При каждом перезапуске winws панель сверяет порты со стратегией: добавляет порты её профилей и убирает те, что стратегии больше не нужны. Свои порты остаются всегда.' : 'Панель эти порты не меняет — следите, чтобы в них были порты стратегии.'}</p>
      ${p.testing ? `<p class="hint">Идёт тест стратегий — порты можно будет поменять, когда он закончится.</p>` : ''}
      ${!p.opt ? `<p class="hint">Стратегия не задана — сверять порты не с чем.</p>` : ''}
      ${p.sync ? `
      ${row('Из стратегии TCP', p.wild_tcp ? 'любые порты' : (p.s_tcp ? `<span class="mono">${esc(p.s_tcp)}</span>` : 'стратегия не использует'))}
      ${row('Из стратегии UDP', p.wild_udp ? 'любые порты' : (p.s_udp ? `<span class="mono">${esc(p.s_udp)}</span>` : 'стратегия не использует'))}
      ${field('Свои порты TCP', `<input type="text" id="potcp" class="mono" value="${esc(p.own_tcp)}">`)}
      ${field('Свои порты UDP', `<input type="text" id="poudp" class="mono" value="${esc(p.own_udp)}">`)}
      ${row('Сейчас в winws', `<span class="mono">TCP ${esc(p.tcp || '—')} · UDP ${esc(p.udp || '—')}</span>`)}
      ${p.pending ? `<p class="hint">Порты ещё не сверены со стратегией — сверятся при следующем перезапуске, а кнопка ниже сверит сразу.</p>` : `<p class="hint">✓ Все порты стратегии доходят до winws.</p>`}` : `
      ${field('TCP', `<input type="text" id="ptcp" class="mono" value="${esc(p.tcp)}">`)}
      ${field('UDP', `<input type="text" id="pudp" class="mono" value="${esc(p.udp)}">`)}
      ${(p.miss_tcp || p.miss_udp) ? `<p class="hint">Части стратегии не работают — в списке нет портов:${p.miss_tcp ? ` TCP <span class="mono">${esc(p.miss_tcp)}</span>` : ''}${p.miss_udp ? ` UDP <span class="mono">${esc(p.miss_udp)}</span>` : ''}</p>
      <div class="zm-actions">${btn('padd', 'Добавить недостающие')}</div>` : ''}
      ${(p.extra_tcp || p.extra_udp) ? `<p class="hint">Стратегия не использует:${p.extra_tcp ? ` TCP <span class="mono">${esc(p.extra_tcp)}</span>` : ''}${p.extra_udp ? ` UDP <span class="mono">${esc(p.extra_udp)}</span>` : ''} — winws перехватывает их зря, если они не нужны своим настройкам.</p>
      <div class="zm-actions">${btn('pdrop', 'Убрать лишние')}</div>` : ''}
      ${!p.miss_tcp && !p.miss_udp && !p.extra_tcp && !p.extra_udp && p.opt ? `<p class="hint">✓ Порты совпадают со стратегией.</p>` : ''}`}
      <div class="zm-actions">${btn('ports', 'Сохранить и применить', 'pri')}${btn('pdef', p.sync ? 'Свои — как в OpenWrt' : 'Как в OpenWrt по умолчанию')}</div>
      <hr class="zm-sep"><b>Командная строка winws</b>
      <pre class="log" style="max-height:260px">${esc(r.args)}</pre>`)}
    </div>`;
  },

  act: {
    tab(b) { ZM.selectSectionTab(b, () => { this.tab = b.dataset.tab; }); },
    sectionTop() {
      const b=document.querySelector('#page .tabs [data-tab="'+this.tab+'"]');
      if(b)ZM.revealSectionTab(b,true);
    },
    sectionNext() {
      const next=ZAPRET_SECTIONS[ZAPRET_SECTIONS.findIndex(s=>s[0]===this.tab)+1];
      const b=next&&document.querySelector('#page .tabs [data-tab="'+next[0]+'"]');
      if(b)b.click();
    },
    simpleZapretVariant(b) { if (!Number(b.value)) return; ZM.call('strategy_set', { kind: 'v', id: b.value }, { ok: 'Способ обхода изменён' }); },
    simpleFlowseal(b) { ZM.call('strategy_set', { kind: 'flowseal', id: b.value }, { ok: 'Готовый профиль применён' }); },
    async install() { if (await beforeZapret()) ZM.call('zapret_action', { action: 'install' }, { title: 'Установка Zapret', mode: 'auto' }); },
    defallow() { ZM.call('zapret_action', { action: 'defender_allow' }, { title: 'Исключение Защитника и установка Zapret', mode: 'auto' }); },
    async full() { if (!await beforeZapret()) return; if (await ZM.confirm('Переустановить и настроить?', 'Zapret будет удалён и поставлен заново, затем применятся v7, блоки hosts и игровая стратегия Gv1.')) ZM.call('zapret_action', { action: 'full' }, { title: 'Установка и настройка Zapret', mode: 'auto' }); },
    async remove() { if (await ZM.confirm('Удалить Zapret?', 'Будут удалены winws, стратегии, списки и результаты тестов.', 'Удалить', true)) ZM.call('zapret_action', { action: 'remove' }, { title: 'Удаление Zapret', mode: 'auto' }); },
    async start() { if (await beforeZapret()) ZM.call('zapret_action', { action: 'start' }, { ok: 'Zapret запущен' }); },
    stop() { ZM.call('zapret_action', { action: 'stop' }, { ok: 'Zapret остановлен' }); },
    async restart() { if (await beforeZapret()) ZM.call('zapret_action', { action: 'restart' }, { ok: 'Перезапущен' }); },
    log() { logViewer('winws'); },
    setv(b) { ZM.call('strategy_set', { kind: 'v', id: b.dataset.id }, { ok: 'Стратегия v' + b.dataset.id + ' применена' }); },
    setfs() { ZM.call('strategy_set', { kind: 'flowseal', id: val('fsSel') }, { ok: 'Применена ' + val('fsSel') }); },
    setyt() { ZM.call('strategy_set', { kind: 'youtube', id: val('ytSel') }, { ok: 'Готово' }); },
    fsload() { ZM.call('strategy_list', { kind: 'flowseal', refresh: true }, { title: 'Загрузка стратегий Flowseal', mode: 'auto' }); },
    ytload() { ZM.call('strategy_list', { kind: 'youtube', refresh: true }, { title: 'Загрузка YouTube-стратегий', mode: 'auto' }); },
    quic(b) { ZM.call('youtube_quic_set', { on: b.checked }, { ok: b.checked ? 'QUIC-блок добавлен' : 'QUIC-блок убран' }); },
    rkn(b) { ZM.call('opt_set', { what: 'rkn', val: b.checked ? 'on' : 'off' }, { ok: 'Готово' }); },
    wss(b) { ZM.call('opt_set', { what: 'wssize', val: b.checked ? 'on' : 'off' }, { ok: 'Готово' }); },
    ipv6() { ZM.call('ipv6_toggle', {}, { ok: 'Готово' }); },
    setdv() { ZM.call('discord_set', { num: val('dvSel') }, { ok: 'Готово' }); },
    dvfake() { ZM.call('discord_fake', { file: val('dvFake') }, { ok: 'Fake-файл сменён' }); },
    setgv(b) { ZM.call('game_set', { choice: b.dataset.id }, { ok: 'Готово' }); },
    gvfake() { ZM.call('game_fake', { file: val('gvFake') }, { ok: 'Fake-файл сменён' }); },
    xtreme() { ZM.call('game_xtreme', {}, { ok: 'Готово' }); },
    async ledit(b) {
      const id = b.dataset.id, box = document.getElementById('ed_' + id);
      if (box.innerHTML) { box.innerHTML = ''; return; }
      const r = await ZM.api('list_get', { id });
      box.innerHTML = `<textarea class="mono" id="lt_${id}" style="min-height:260px">${esc(r.content)}</textarea>
        <div class="zm-actions">${btn('lsave', 'Сохранить', 'pri', { id })}</div>`;
    },
    lsave(b) { ZM.call('list_set', { id: b.dataset.id, content: val('lt_' + b.dataset.id) }, { ok: 'Список сохранён, winws перезапущен' }); },
    async lrestore(b) { if (await ZM.confirm('Вернуть исходный список исключений?', 'Ваши правки в нём пропадут.')) ZM.call('list_restore', { id: b.dataset.id }, { ok: 'Список восстановлен' }); },
    xauto(b) { ZM.call('excl_auto', { v: b.value }, { ok: 'Сохранено' }); },
    lnc(b) { ZM.call('nochange_set', { id: b.dataset.id, on: b.checked }, { ok: 'Сохранено' }); },
    snc(b) { ZM.call('nochange_set', { id: 'strategy', on: b.checked }, { ok: b.checked ? 'Стратегия защищена от изменений' : 'Защита снята' }); },
    tmode(b) { this.tmode = b.dataset.id; ZM.refresh(); },
    tipid(b) { this.tipid = b.checked; ZM.refresh(); },
    tgv(b) { this.tgv = b.value; ZM.refresh(); },
    tbase(b) { this.tbase = b.value; ZM.refresh(); },
    tstart() {
      let extra = '-';
      if (this.tmode === 'youtube' || this.tmode === 'custom_yt') {
        const p = [];
        if (this.tipid) p.push('ipid');
        if (this.tgv === 'all') p.push('gvall');
        else if (this.tgv) p.push('gv' + this.tgv);
        extra = p.join(' ') || '-';
      } else if (this.tmode === 'gvonly' && this.tbase && this.tbase !== 'none') {
        extra = this.tbase + (this.tipid ? ' ipid' : '');
      }
      ZM.call('test_start', { mode: this.tmode, domains: val('tdoms'), extra }, { title: 'Тест стратегий', mode: 'auto' });
    },
    async tstop() {
      const r = await ZM.api('test_stop').catch(e => { ZM.toast(e.message || String(e), 'err'); return null; });
      if (!r) return;
      ZM.toast(r.ok ? 'Тест останавливается…' : 'Тест уже остановлен', 'ok');
      ZM.refresh();
    },
    tadd() { ZM.call('add_user_domains', { domains: val('tdoms') }, { ok: 'Домены добавлены в свой список' }); },
    tclear() { ZM.call('test_clear', { mode: this.tkey || this.tmode }, { ok: 'Очищено' }); },
    tapply(b) {
      const n = b.dataset.name, m = /^v(\d+)$/.exec(n);
      if (this.tmode === 'youtube' || this.tmode === 'custom_yt') ZM.call('test_apply', { key: this.tkey || this.tmode, name: n }, { ok: 'Применена ' + n });
      else if (m) ZM.call('strategy_set', { kind: 'v', id: m[1] }, { ok: 'Применена ' + n });
      else ZM.call('strategy_set', { kind: 'flowseal', id: n }, { ok: 'Применена ' + n });
    },
    abOn() { const days=Array.from(document.querySelectorAll('.abDay:checked')).map(x=>x.value);
      ZM.call('autobest_set', { times: val('abTimes'), interval_h: val('abInterval'), days: days.length===7?'':days.join(','), mode: val('abMode') }, { ok: 'Расписание автоподбора сохранено' }); },
    abOff() { ZM.call('autobest_set', { times: 'off', interval_h: '0', days: '', mode: val('abMode') }, { ok: 'Автоподбор выключен' }); },
    abRun() { ZM.call('autobest_run', {}, { title: 'Автоподбор стратегии', mode: 'auto' }); },
    async csave() { const r = await ZM.call('test_custom_set', { content: val('custom') }, { reload: false }); if (r) ZM.toast(`Сохранено стратегий: ${r.count}`, 'ok'); },
    osave() { ZM.call('nfqws_opt_set', { content: val('opt') }, { ok: 'Стратегия сохранена, winws перезапущен' }); },
    async export() { const r = await ZM.api('export_router'); ZM.modal(`<h3>Экспорт для роутера</h3><p class="hint">Вставьте в /etc/config/zapret вместо соответствующих опций.</p><pre class="log">${esc(r.text)}</pre><div class="zm-actions"><button class="btn" data-copy="${esc(r.text)}">Копировать</button><button class="btn pri" onclick="ZM.closeModal()">Закрыть</button></div>`); },
    psync(b) {
      const p = this.pinfo || {};
      if (b.checked) ZM.call('ports_set', { mode: 'sync', tcp: p.own_tcp || '', udp: p.own_udp || '' }, { ok: 'Порты берутся из стратегии' });
      else ZM.call('ports_set', { mode: 'manual', tcp: p.tcp || '', udp: p.udp || '' }, { ok: 'Порты заданы вручную' });
    },
    ports() {
      const p = this.pinfo || {};
      if (p.sync) ZM.call('ports_set', { mode: 'sync', tcp: val('potcp'), udp: val('poudp') }, { ok: 'Порты сохранены' });
      else ZM.call('ports_set', { mode: 'manual', tcp: val('ptcp'), udp: val('pudp') }, { ok: 'Порты сохранены' });
    },
    padd() {
      const p = this.pinfo || {};
      const add = (id, miss) => { if (!miss) return; const el = document.getElementById(id); const v = el.value.replace(/[\s,;]+$/, ''); el.value = (v ? v + ',' : '') + miss; };
      add('ptcp', p.miss_tcp); add('pudp', p.miss_udp);
    },
    pdrop() {
      const p = this.pinfo || {};
      const drop = (id, extra) => { if (!extra) return; const el = document.getElementById(id); el.value = pDiffPorts(el.value, extra); };
      drop('ptcp', p.extra_tcp); drop('pudp', p.extra_udp);
    },
    pdef() {
      const p = this.pinfo || {};
      if (p.sync) { document.getElementById('potcp').value = p.def_tcp; document.getElementById('poudp').value = p.def_udp; }
      else { document.getElementById('ptcp').value = p.def_tcp; document.getElementById('pudp').value = p.def_udp; }
    },
  },
});

// Port interval arithmetic for the ports card's fix buttons — the same
// parse/merge/diff the backend does (zp_norm/zp_diff), kept deliberately small.
function pParsePorts(s) {
  const rs = [];
  (s || '').split(',').forEach(tok => {
    const m = /^(\d+)(?:-(\d+))?$/.exec(tok.trim());
    if (!m) return;
    const a = +m[1], b = m[2] ? +m[2] : a;
    if (a < 1 || b > 65535 || a > b) return;
    rs.push([a, b]);
  });
  rs.sort((x, y) => x[0] - y[0]);
  const out = [];
  for (const r of rs) {
    const last = out[out.length - 1];
    if (last && r[0] <= last[1] + 1) { if (r[1] > last[1]) last[1] = r[1]; }
    else out.push(r.slice());
  }
  return out;
}
function pFmtPorts(rs) { return rs.map(r => r[0] === r[1] ? '' + r[0] : r[0] + '-' + r[1]).join(','); }
function pDiffPorts(a, b) {
  const bs = pParsePorts(b), out = [];
  for (const iv of pParsePorts(a)) {
    let c = iv[0];
    for (const bv of bs) {
      if (bv[1] < c) continue;
      if (bv[0] > iv[1]) break;
      if (bv[0] > c) out.push([c, bv[0] - 1]);
      c = bv[1] + 1;
      if (c > iv[1]) break;
    }
    if (c <= iv[1]) out.push([c, iv[1]]);
  }
  return pFmtPorts(out);
}

function canApply(mode, name) {
  if (mode === 'current' || mode === 'custom' || mode === 'gvonly') return false;
  if (mode === 'youtube') return /^Yv\d+$/.test(name);
  return true; // v, flowseal, v_flowseal, domain — strategy_set; custom_yt — test_apply
}

ZM.page('zapret2', {
  title: 'Zapret2',
  dot: d => d && d.zapret2.installed ? (d.zapret2.running ? 'ok' : 'bad') : '',
  async render() {
    const s = await ZM.api('z2_status');
    if (!s.installed) {
      const simple = ZM.uiMode === 'simple';
      const intro = simple
        ? 'Дополнительная защита на случай, если обычный Zapret не помог.'
        : '<b>winws2</b> — новое поколение Zapret со стратегиями на Lua (<span class="mono">--lua-desync</span>).';
      const conflict = s.zapret_installed && !s.expert
        ? notice('warn', '<b>Установленный Zapret конфликтует с Zapret2.</b><br>Удалите Zapret или включите Expert mode в «Системе».')
        : '';
      return `<div class="zapret2-onboarding">
        ${s.defender_blocked ? defBlock('defallow') : ''}
        ${card('Zapret2', `<p class="zapret2-onboarding-lead">${intro}</p>
          <p class="hint">Zapret и Zapret2 перехватывают один и тот же трафик. Они не предназначены для совместной работы.</p>
          ${conflict}
          <div class="zm-actions">${btn('install', 'Установить Zapret2', 'pri')}</div>`, badge('off', 'не установлен'), 'zapret2-onboarding-card')}
      </div>`;
    }
    const [opt, lst, bl, p, fs2] = await Promise.all([ZM.api('z2_opt_get'), ZM.api('z2_list_get'), ZM.api('z2_blob_get'), ZM.api('z2_ports_get'), ZM.api('strategy_list', { kind: 'flowseal2', peek: true })]);
    const fs2Items = fs2.items || [];
    const fs2Card = card('Flowseal 2.0.0', fs2Items.length
      ? `<p class="hint">Стратегии zapret-discord-youtube 2.0.0 для winws2 (контур Zapret2). Применение заменяет текущий список профилей выше.${s.flowseal2 ? ` Сейчас применена: <b>${esc(s.flowseal2)}</b>` : ''}</p>
         <div class="zm-row">${sel('fs2Sel', fs2Items, s.flowseal2)}${btn('fs2set', 'Применить', 'pri')}</div>`
      : `<p class="hint">Список ещё не загружен. Загрузка поставит стратегии, fake-файлы, списки и lua для Youtube WS с тега 2.0.0.</p>`, btn('fs2load', fs2Items.length ? 'Обновить' : 'Загрузить', 'sm'));
    const ywsCard = card('Youtube WS', `
      <p class="hint">Режим Flowseal 2.0.0: wssize-профиль для googlevideo поверх любой стратегии — чинит прогрузку видео YouTube ценой скорости. По умолчанию — ws-disorder, как в самом Flowseal.</p>
      <div class="zm-row">${sel('ywsSel', [['off', 'Выключен'], ['ws-disorder', 'ws-disorder'], ['ws-disorder2', 'ws-disorder2'], ['ws-fake', 'ws-fake']], s.youtube_ws)}${btn('ywsset', 'Применить', 'pri')}</div>`);
    this.p2info = p;
    if (!this.z2l) { this.z2l = (lst.items || []).map(x => ({ i: x.i, on: x.on, label: x.label, text: x.text })); this.z2lorig = JSON.stringify(this.z2l.map(x => [x.i, x.on])); }
    if (!this.z2b) { this.z2b = {}; (bl.items || []).forEach(x => { this.z2b[x.name] = x.on; }); this.z2borig = JSON.stringify(this.z2b); }
    const q = (this.z2q || '').toLowerCase();
    const vis = this.z2l.map((x, pos) => ({ x, pos })).filter(({ x }) => !q || (x.label + ' ' + x.text).toLowerCase().includes(q));
    const onCount = this.z2l.filter(x => x.on).length;
    const dirty = JSON.stringify(this.z2l.map(x => [x.i, x.on])) !== this.z2lorig;
    const listCard = card('Стратегии', `
      ${field('Поиск', `<input type="text" id="z2q" data-chg="z2q" value="${esc(this.z2q || '')}" placeholder="протокол, порт, текст профиля">`)}
      <p class="hint" id="z2cnt">Включено ${onCount} из ${this.z2l.length}</p>
      <div class="z2-scroll-results" role="region" aria-label="Список стратегий Zapret2" tabindex="0">
      ${vis.map(({ x, pos }) => `<div class="zm-row"><label class="chk"><input type="checkbox" data-chg="z2lon" data-pos="${pos}" ${x.on ? 'checked' : ''}> <b>${esc(x.label)}</b></label>
        <span class="right"><button class="btn" data-act="z2up" data-pos="${pos}">▲</button> <button class="btn" data-act="z2dn" data-pos="${pos}">▼</button></span></div>
        <p class="hint mono" style="white-space:pre-wrap">${esc(x.text)}</p>`).join('') || '<p class="hint">Ничего не найдено.</p>'}
      </div>
      ${dirty ? '<p class="hint">Есть несохранённые изменения порядка или включения.</p>' : ''}
      <div class="zm-actions">${btn('z2save', 'Сохранить и применить', 'pri')}${dirty ? btn('z2undo', 'Отменить изменения') : ''}<span class="right"></span>${btn('z2def', 'Стандартный набор')}${lst.backup ? btn('z2roll', 'Откатить конфиг') : ''}</div>`);
    const bq = (this.z2bq || '').toLowerCase();
    const groups = {};
    (bl.items || []).forEach(x => { (groups[x.group] = groups[x.group] || []).push(x); });
    const blobRow = x => {
      const on = this.z2b[x.name];
      if (bq && !(x.name + ' ' + x.file).toLowerCase().includes(bq)) return '';
      if (this.z2bonly && !on) return '';
      const marks = [x.used_on ? 'используется' : (x.used && x.used.length ? 'в выключенных' : ''), !x.have ? 'нет файла' : ''].filter(Boolean).join(' · ');
      return `<div class="zm-row"><label class="chk"><input type="checkbox" data-chg="z2bon" data-name="${esc(x.name)}" ${on ? 'checked' : ''}> <span class="mono">${esc(x.name)}</span></label>
        <span class="right hint">${esc(x.file)}${marks ? ' · ' + esc(marks) : ''}</span></div>`;
    };
    const bdirty = JSON.stringify(this.z2b) !== this.z2borig;
    const blobCard = card('Блобы', `
      <p class="hint">Блобы — именованные fake-пакеты, на которые ссылаются стратегии (<span class="mono">blob=…</span>). Включённый блоб с файлом подставляется в winws2 при запуске.</p>
      ${field('Поиск', `<input type="text" id="z2bq" data-chg="z2bq" value="${esc(this.z2bq || '')}" placeholder="имя или файл">`)}
      <label class="chk"><input type="checkbox" data-chg="z2bonly" ${this.z2bonly ? 'checked' : ''}> Только включённые</label>
      <p class="hint">Включено ${Object.values(this.z2b).filter(Boolean).length} из ${bl.total}</p>
      <div class="z2-scroll-results" role="region" aria-label="Список блобов Zapret2" tabindex="0">
      ${['TLS', 'QUIC', 'Прочее'].map(g => (groups[g] || []).length ? `<h4>${g} <span class="right"><button class="btn" data-act="z2ball" data-g="${g}">Все</button> <button class="btn" data-act="z2bnone" data-g="${g}">Нет</button></span></h4>${groups[g].map(blobRow).join('')}` : '').join('')}
      </div>
      ${bdirty ? '<p class="hint">Есть несохранённые изменения флагов.</p>' : ''}
      <div class="zm-actions">${btn('z2bsave', 'Сохранить и применить', 'pri')}${btn('z2bcheck', 'Проверить и докачать')}</div>`);
    const portsCard = card('Порты перехвата', `
      <p class="hint">Какие порты WinDivert передаёт в winws2 (на роутере — NFQWS_PORTS_TCP/UDP у Zapret2). Профиль стратегии работает, только если его порты есть здесь.</p>
      <label class="chk"><input type="checkbox" data-chg="z2psync" ${p.sync ? 'checked' : ''}> Брать порты из стратегии</label>
      ${!p.opt ? `<p class="hint">Стратегия не задана — сверять порты не с чем.</p>` : ''}
      ${p.sync ? `
      ${row('Из стратегии TCP', p.wild_tcp ? 'любые порты' : (p.s_tcp ? `<span class="mono">${esc(p.s_tcp)}</span>` : 'стратегия не использует'))}
      ${row('Из стратегии UDP', p.wild_udp ? 'любые порты' : (p.s_udp ? `<span class="mono">${esc(p.s_udp)}</span>` : 'стратегия не использует'))}
      ${field('Свои порты TCP', `<input type="text" id="z2potcp" class="mono" value="${esc(p.own_tcp)}">`)}
      ${field('Свои порты UDP', `<input type="text" id="z2poudp" class="mono" value="${esc(p.own_udp)}">`)}
      ${row('Сейчас в winws2', `<span class="mono">TCP ${esc(p.tcp || '—')} · UDP ${esc(p.udp || '—')}</span>`)}
      ${p.pending ? `<p class="hint">Порты ещё не сверены со стратегией — сверятся при следующем перезапуске, а кнопка ниже сверит сразу.</p>` : `<p class="hint">✓ Все порты стратегии доходят до winws2.</p>`}` : `
      ${field('TCP', `<input type="text" id="z2ptcp" class="mono" value="${esc(p.tcp)}">`)}
      ${field('UDP', `<input type="text" id="z2pudp" class="mono" value="${esc(p.udp)}">`)}
      ${(p.miss_tcp || p.miss_udp) ? `<p class="hint">Части стратегии не работают — в списке нет портов:${p.miss_tcp ? ` TCP <span class="mono">${esc(p.miss_tcp)}</span>` : ''}${p.miss_udp ? ` UDP <span class="mono">${esc(p.miss_udp)}</span>` : ''}</p>
      <div class="zm-actions">${btn('z2padd', 'Добавить недостающие')}</div>` : ''}
      ${(p.extra_tcp || p.extra_udp) ? `<p class="hint">Стратегия не использует:${p.extra_tcp ? ` TCP <span class="mono">${esc(p.extra_tcp)}</span>` : ''}${p.extra_udp ? ` UDP <span class="mono">${esc(p.extra_udp)}</span>` : ''}</p>
      <div class="zm-actions">${btn('z2pdrop', 'Убрать лишние')}</div>` : ''}
      ${!p.miss_tcp && !p.miss_udp && !p.extra_tcp && !p.extra_udp && p.opt ? `<p class="hint">✓ Порты совпадают со стратегией.</p>` : ''}`}
      <div class="zm-actions">${btn('z2ports', 'Сохранить и применить', 'pri')}</div>`);
    return `${s.defender_blocked ? defBlock('defallow') : ''}${card('Zapret2 ' + esc(s.version), `${row('Процесс', procInfo(s.proc) || '—')}
      <div class="zm-actions">${s.running ? btn('stop', 'Остановить') : btn('start', 'Запустить', 'pri') + (s.enabled ? btn('stop', 'Отключить автозапуск') : '')}${btn('install', 'Обновить')}${btn('log', 'Журнал')}<span class="right"></span>${btn('remove', 'Удалить', 'dng')}</div>`, stBadge(true, s.running))}
    <div class="z2-editor-workspace">
      <div class="z2-editor-layout">
        <div class="z2-editor-column" role="group" aria-label="Редактор и стратегии">
          ${card('Стратегия целиком (NFQWS2_OPT)', `<p class="hint">&lt;HOSTLIST&gt; заменяется на исключения из списков Zapret. lua-библиотеки подключаются автоматически. Выключенный профиль — его строки закомментированы (<span class="mono">#</span>).</p>
            <textarea class="mono" id="z2opt" aria-label="Стратегия Zapret2">${esc(opt.content)}</textarea><div class="zm-actions">${btn('save', 'Сохранить и перезапустить', 'pri')}</div>`)}
          ${listCard}
          ${fs2Card}
        </div>
        <div class="z2-editor-column" role="group" aria-label="Порты и дополнительные материалы">
          ${portsCard}
          ${blobCard}
          ${ywsCard}
        </div>
      </div>
    </div>`;
  },
  act: {
    install() { ZM.call('z2_action', { action: 'install' }, { title: 'Установка Zapret2', mode: 'auto' }); },
    defallow() { ZM.call('z2_action', { action: 'defender_allow' }, { title: 'Исключение Защитника и установка Zapret2', mode: 'auto' }); },
    async remove() { if (await ZM.confirm('Удалить Zapret2?', '', 'Удалить', true)) ZM.call('z2_action', { action: 'remove' }, { title: 'Удаление Zapret2', mode: 'auto' }); },
    start() { ZM.call('z2_action', { action: 'start' }, { ok: 'Запущен' }); },
    stop() { ZM.call('z2_action', { action: 'stop' }, { ok: 'Остановлен' }); },
    log() { logViewer('winws2'); },
    save() { this.z2l = null; ZM.call('z2_opt_set', { content: val('z2opt') }, { ok: 'Сохранено' }); },
    fs2set() { this.z2l = null; ZM.call('strategy_set', { kind: 'flowseal2', id: val('fs2Sel') }, { ok: 'Применена ' + val('fs2Sel') }); },
    fs2load() { ZM.call('strategy_list', { kind: 'flowseal2', refresh: true }, { title: 'Загрузка стратегий Flowseal 2.0', mode: 'auto' }); },
    ywsset() { ZM.call('z2_action', { action: 'youtube_ws', mode: val('ywsSel') }, { ok: 'Режим Youtube WS: ' + val('ywsSel') }); },
    // --- strategy list editor ---
    z2q(b) { this.z2q = b.value; ZM.refresh(); },
    z2lon(b) { const x = this.z2l[+b.dataset.pos]; if (x) { x.on = b.checked; const c = document.getElementById('z2cnt'); if (c) c.textContent = `Включено ${this.z2l.filter(y => y.on).length} из ${this.z2l.length}`; } },
    z2up(b) { this.z2move(+b.dataset.pos, -1); },
    z2dn(b) { this.z2move(+b.dataset.pos, 1); },
    z2move(pos, dir) {
      const q = (this.z2q || '').toLowerCase();
      const match = x => !q || (x.label + ' ' + x.text).toLowerCase().includes(q);
      let j = pos + dir;
      while (j >= 0 && j < this.z2l.length && !match(this.z2l[j])) j += dir;
      if (j < 0 || j >= this.z2l.length) return;
      [this.z2l[pos], this.z2l[j]] = [this.z2l[j], this.z2l[pos]];
      ZM.refresh();
    },
    async z2save() {
      try { await ZM.api('z2_list_set', { items: this.z2l }); this.z2l = null; ZM.toast('Стратегии сохранены, Zapret2 перезапущен', 'ok'); ZM.refresh(); }
      catch (e) { ZM.toast(e.message, 'err'); }
    },
    z2undo() { this.z2l = null; ZM.refresh(); },
    async z2def() { if (await ZM.confirm('Восстановить стандартный набор стратегий?', 'Текущий список будет заменён встроенным.', 'Восстановить')) { this.z2l = null; ZM.call('z2_list_default', {}, { ok: 'Стандартный набор применён' }); } },
    async z2roll() { if (await ZM.confirm('Откатить стратегию Zapret2?', 'Вернётся версия, сохранённая перед последней правкой.', 'Откатить')) { this.z2l = null; ZM.call('z2_config_rollback', {}, { ok: 'Откат применён' }); } },
    // --- blobs ---
    z2bq(b) { this.z2bq = b.value; ZM.refresh(); },
    z2bonly(b) { this.z2bonly = b.checked; ZM.refresh(); },
    z2bon(b) { this.z2b[b.dataset.name] = b.checked; },
    z2ball(b) { this.z2bGroup(b.dataset.g, true); },
    z2bnone(b) { this.z2bGroup(b.dataset.g, false); },
    z2bGroup(g, on) { Object.keys(this.z2b).forEach(n => { if (blobGroupOf(n) === g) this.z2b[n] = on; }); ZM.refresh(); },
    async z2bsave() {
      const items = Object.keys(this.z2b).map(name => ({ name, on: this.z2b[name] }));
      try { await ZM.api('z2_blob_set', { items }); this.z2b = null; ZM.toast('Блобы сохранены, Zapret2 перезапущен', 'ok'); ZM.refresh(); }
      catch (e) { ZM.toast(e.message, 'err'); }
    },
    z2bcheck() { ZM.call('z2_blob_check', {}, { title: 'Проверка блобов Zapret2', mode: 'auto' }); },
    // --- ports ---
    z2psync(b) {
      const p = this.p2info || {};
      if (b.checked) ZM.call('z2_ports_set', { mode: 'sync', tcp: p.own_tcp || '', udp: p.own_udp || '' }, { ok: 'Порты берутся из стратегии' });
      else ZM.call('z2_ports_set', { mode: 'manual', tcp: p.tcp || '', udp: p.udp || '' }, { ok: 'Порты заданы вручную' });
    },
    z2ports() {
      const p = this.p2info || {};
      if (p.sync) ZM.call('z2_ports_set', { mode: 'sync', tcp: val('z2potcp'), udp: val('z2poudp') }, { ok: 'Порты сохранены' });
      else ZM.call('z2_ports_set', { mode: 'manual', tcp: val('z2ptcp'), udp: val('z2pudp') }, { ok: 'Порты сохранены' });
    },
    z2padd() {
      const p = this.p2info || {};
      const add = (id, miss) => { if (!miss) return; const el = document.getElementById(id); const v = el.value.replace(/[\s,;]+$/, ''); el.value = (v ? v + ',' : '') + miss; };
      add('z2ptcp', p.miss_tcp); add('z2pudp', p.miss_udp);
    },
    z2pdrop() {
      const p = this.p2info || {};
      const drop = (id, extra) => { if (!extra) return; const el = document.getElementById(id); el.value = pDiffPorts(el.value, extra); };
      drop('z2ptcp', p.extra_tcp); drop('z2pudp', p.extra_udp);
    },
  },
});

// Blob group by name, mirroring the backend's file-prefix grouping closely
// enough for the card's Все/Нет buttons (names embed the file stem).
function blobGroupOf(name) {
  const stem = name.replace(/^blob_/, '');
  if (/^tls_/.test(stem)) return 'TLS';
  if (/^quic/.test(stem)) return 'QUIC';
  return 'Прочее';
}
