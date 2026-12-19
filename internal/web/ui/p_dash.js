'use strict';

ZM.page('dash', {
  title: 'Дашборд',
  async render() {
    const d = ZM.dash || await ZM.api('status');
    this.vpnStatus = await ZM.api('vpn_status').catch(() => null);
    ZM.eventsCache = (await ZM.api('events', { n: 12 }).catch(() => ({ items: [] }))).items || [];
    whatsNewCheck();
    return this.html(d);
  },
  live(d) {
    if (!document.querySelector('.zm-modal:not([hidden])')) {
      const page=document.getElementById('page'), shutdown=page.querySelector('#shutdownBox');
      const pending=shutdown?.querySelector('[data-act=shutdownYes]');
      const focused=document.activeElement, restore=pending && shutdown.contains(focused);
      const focusKey=!restore && focused && page.contains(focused) && focused.dataset?.act
        ? focused.dataset.act : null;
      const openDetails=[...page.querySelectorAll('details')].map(x=>x.open);
      page.innerHTML=this.html(d);
      [...page.querySelectorAll('details')].forEach((x,i)=>{ if(openDetails[i]) x.open=true; });
      if(focusKey) page.querySelector(`[data-act="${focusKey}"]`)?.focus({preventScroll:true});
      const replacement=page.querySelector('#shutdownBox');
      if(pending&&replacement){
        replacement.replaceWith(shutdown);
        if(restore)focused.focus({preventScroll:true});
      }
    }
    if (this.vpnPolling) return;
    const navigation = ZM.navigationEpoch;
    this.vpnPolling = true;
    ZM.api('vpn_status').then(st => {
      if (ZM.cur !== 'dash' || ZM.navigationEpoch !== navigation) return;
      const changed = JSON.stringify(this.vpnStatus) !== JSON.stringify(st);
      this.vpnStatus = st;
      const box = document.getElementById('dashboardTrafficMode');
      if (changed && box && !box.contains(document.activeElement)) box.innerHTML = vpnModeHTML(st);
    }).catch(() => {}).finally(() => { this.vpnPolling = false; });
  },
  html(d) {
    const s = d.sys, z = d.zapret;
    const mem = s.mem_total ? Math.round(s.mem_used * 100 / s.mem_total) : 0;
    const lvl = p => p > 85 ? 'hi' : p > 60 ? 'mid' : '';
    let warn = '';
    if (s.dev) warn += notice('info', 'Режим разработки: системные действия Windows имитируются.');
    warn += conflictsBlock(z.conflicts);
    if (z.installed && !z.ipv6 && false) warn += '';
    if (!d.internet) warn += notice('warn', 'Нет связи с интернетом (google.com:443 не отвечает).');

    const zr = z.installed
      ? `${row('Версия', esc(z.version || '—'))}
         ${row('Стратегия', `<b>${esc(z.strategy || '—')}</b>`)}
         ${z.flowseal ? row('Flowseal', esc(z.flowseal)) : ''}
         ${row('Процесс', procInfo(z.proc) || '—')}
         <div class="zm-actions">
           ${z.running ? btn('zstop', 'Остановить') : btn('zstart', 'Запустить', 'pri') + (z.enabled ? btn('zstop', 'Отключить автозапуск') : '')}
           ${btn('zrestart', 'Перезапустить')}
           <a class="btn" href="#zapret">Стратегии →</a>
         </div>`
      : `<p>Zapret (winws) ещё не установлен. Он обходит DPI-блокировки YouTube, Discord и сайтов — как на роутере.</p>
         <div class="zm-actions">${btn('zinstall', 'Установить Zapret', 'pri')}${btn('zfull', 'Установить и настроить (v7 + hosts + игры)')}</div>`;

    const t = (href, title, st, sub) => `<a class="tile" href="#${href}"><span class="tt"><span class="dot ${st}"></span>${title}</span><span class="ts">${sub}</span></a>`;
    const tgOn = (d.tg || []).filter(x => x.running);
    const awgOn = (d.awg || []).filter(x => x.running);
    const rt = d.routing;
    const fNames = (rt.foreign && rt.foreign.names) || [];
    if (fNames.length) warn += notice('info', `Обнаружен другой VPN: ${fNames.map(esc).join(', ')} — его трафик идёт напрямую и в наш туннель не попадает.`);
    if (rt.foreign && rt.foreign.foreign_tun && rt.mode === 'generated') warn += notice('warn', 'Другой VPN поднял свой туннель одновременно с нашим. Два туннеля могут мешать друг другу.');
    const rtSub = !rt.installed ? 'движок не установлен' : rt.mode === 'off' ? 'выключено' : (rt.running ? 'работает: ' : 'остановлено: ') + ({ generated: 'Steer / Forkozz', mixomo: 'Mixomo' }[rt.mode] || rt.mode);
    const tiles = [
      t('zapret2', 'Zapret2', d.zapret2.installed ? (d.zapret2.running ? 'ok' : 'bad') : 'off', d.zapret2.installed ? (d.zapret2.running ? 'работает' : 'остановлен') : 'не установлен'),
      t('doh', 'DNS over HTTPS', dohStatusView(d.doh)[0], d.doh.installed && d.doh.mode === 'windows' ? esc(dohStatusView(d.doh)[1]) : d.doh.installed ? esc(d.doh.current) + ' · свой прокси' : 'выключен'),
      t('hosts', 'hosts', d.hosts_blocks ? 'ok' : 'off', d.hosts_blocks ? `включено блоков: ${d.hosts_blocks}` : 'блоки не добавлены'),
      t('tgproxy', 'TG WS Proxy', tgOn.length ? 'ok' : (d.tg || []).some(x => x.config.installed) ? 'bad' : 'off', tgOn.length ? tgOn.map(x => x.title.replace('TG WS Proxy ', '')).join(', ') : 'не запущен'),
      t('awg', 'AmneziaWG', awgOn.length ? 'ok' : (d.awg || []).length ? 'bad' : 'off', awgOn.length ? 'туннели: ' + awgOn.map(x => x.name).join(', ') : (d.awg || []).length ? 'туннели остановлены' : 'туннелей нет'),
      t('bytetube', 'ByeTube', d.bytetube.installed ? (d.bytetube.running ? 'ok' : 'bad') : 'off', d.bytetube.installed ? (d.bytetube.running ? 'YouTube через ByeDPI' : 'остановлен') : 'не установлен'),
      t(rt.mode === 'mixomo' ? 'mixomo' : 'forkozz', 'Маршрутизация', rt.mode === 'off' || !rt.installed ? 'off' : rt.running ? 'ok' : 'bad', rtSub),
      t('system', 'QUIC в брандмауэре', d.quic_blocked ? 'warn' : 'off', d.quic_blocked ? 'UDP 443 заблокирован' : 'не блокируется'),
    ].join('');

    return `${selfBanner()}${warn ? `<div class="zm-notice-stack">${warn}</div>` : ''}${styleMeter(d)}
    <div class="dashboard-layout">
    ${card('Куда направлять трафик', `<p class="hint">Маршрут для трафика без отдельного правила.</p><div id="dashboardTrafficMode">${this.vpnStatus ? vpnModeHTML(this.vpnStatus) : '<p class="hint">Состояние VPN недоступно</p>'}</div>`, null, 'dashboard-traffic')}
    <div class="dashboard-flow"><div class="dashboard-stack dashboard-stack-status">
    ${card('Всё напрямую', `
      ${tog('dall', 'Весь трафик — напрямую', 'Останавливает Zapret, Zapret2, маршрутизацию, прокси и туннели и возвращает обычный DNS. Настройки не сбрасываются: выключение режима вернёт всё как было (туннели AmneziaWG запустите вручную)', d.direct, 'direct')}
      ${d.direct ? notice('warn', 'Режим включён: обход блокировок полностью выключен, интернет работает как без Zapret Manager.') : ''}`)}
      ${card('Zapret', zr, stBadge(z.installed, z.running))}
      ${card('Компьютер', `
        ${row('Система', esc(s.os || '—') + ' <span class="muted">' + esc(s.build) + '</span>')}
        ${row('Имя', esc(s.host || '—'))}
        ${row('Работает', dur(s.uptime))}
        ${row('IP', esc((s.ips || []).join(', ') || '—'))}
        ${row('Интернет', d.internet ? badge('ok', 'есть') : badge('bad', 'нет'))}
        ${typeof s.cpu === 'number' ? `<div class="zm-row" style="display:block"><span class="lbl">Процессор ${s.cpu}%</span><div class="bar ${lvl(s.cpu)}"><i style="width:${s.cpu}%"></i></div></div>` : row('Процессор', 'нет данных')}
        ${s.mem_total ? `<div class="zm-row" style="display:block"><span class="lbl">Память ${bytes(s.mem_used)} из ${bytes(s.mem_total)}</span><div class="bar ${lvl(mem)}"><i style="width:${mem}%"></i></div></div>` : row('Память', 'нет данных')}`)}
    </div><div class="dashboard-stack dashboard-stack-data">
    ${card('Компоненты', `<div class="tiles">${tiles}</div>`, null, 'dashboard-components')}
    ${card('События', eventsHtml(), null, 'dashboard-events-card')}
    ${card('Обновления', `<div id="vers">${ZM.versCache ? versTable(ZM.versCache) : '<p class="hint">Сравнить установленные версии с последними релизами на GitHub.</p>'}</div>`, btn('vers', 'Проверить', 'sm'))}
    ${(d.host === 'service' || d.host === 'console') ? card('Выключение', `<div id="shutdownBox">${shutdownBoxHTML()}</div>`) : ''}</div></div><div class="dashboard-extras">${ZMMini.actions({ title: 'Быстрые переходы', optional: true, links: [
      { href: '#zapret', label: 'Стратегии Zapret', sub: 'подбор и тест обхода' },
      { href: '#vpn', label: 'VPN и подписки', sub: 'серверы и маршруты сайтов' },
      { href: '#monitor', label: 'Пинг приложений', sub: 'задержка и маршруты программ' },
      { href: '#system', label: 'Система и журналы', sub: 'служба, копии, логи' },
    ] })}</div></div>`;
  },
  act: {
    vpnMode(b) { return ZM.pages.vpn.act.vpnMode(b); },
    direct(b) { ZM.call('direct_set', { on: b.checked }, { title: b.checked ? 'Включение режима «Всё напрямую»' : 'Выключение режима «Всё напрямую»', mode: 'quiet', busy: b }); },
    shutdownAsk() {
      const c = document.getElementById('shutdownBox');
      if (c) c.innerHTML = `<p>Выключить Zapret Manager полностью? Движки остановятся, панель закроется.</p>
        <div class="zm-actions"><button class="btn dng" data-act="shutdownYes">Да, выключить</button><button class="btn" data-act="shutdownNo">Отмена</button></div>`;
    },
    async shutdownYes() {
      try { await ZM.api('app_shutdown'); } catch (e) { /* the answer may race the stop — that is fine */ }
      document.getElementById('page').innerHTML = card('Zapret Manager', '<p><b>Выключено.</b> Чтобы включить — запустите программу (ярлык Zapret Manager).</p>');
    },
    shutdownNo() {
      const c = document.getElementById('shutdownBox');
      if (c) c.innerHTML = shutdownBoxHTML();
    },
    async zstart() { if (await beforeZapret()) ZM.call('zapret_action', { action: 'start' }, { ok: 'Zapret запущен' }); },
    zstop() { ZM.call('zapret_action', { action: 'stop' }, { ok: 'Zapret остановлен' }); },
    zrestart() { ZM.call('zapret_action', { action: 'restart' }, { ok: 'Zapret перезапущен' }); },
    async zinstall() { if (await beforeZapret()) ZM.call('zapret_action', { action: 'install' }, { title: 'Установка Zapret', mode: 'auto' }); },
    async zfull() {
      if (!await beforeZapret()) return;
      if (await ZM.confirm('Установить и настроить Zapret?', 'Поставим Zapret, применим стратегию v7, добавим популярные блоки в hosts и игровую стратегию Gv1 — как пункт «f» в меню на роутере.'))
        ZM.call('zapret_action', { action: 'full' }, { title: 'Установка и настройка Zapret', mode: 'auto' });
    },
    async vers(b) {
      b.disabled = true; b.innerHTML = '<span class="spin"></span>';
      try {
        const r = await ZM.api('versions', { refresh: true });
        ZM.versCache = r.items;
        document.getElementById('vers').innerHTML = versTable(r.items);
      } catch (e) { ZM.toast(e.message, 'err'); }
      b.disabled = false; b.textContent = 'Проверить';
    },
  },
});

// Part C (1.3.6): the panel's own off switch — inline confirmation in
// the same card, no second windows.
function shutdownBoxHTML() {
  return `<p class="hint">Останавливает движки и саму программу. Обратно — просто запустите Zapret Manager.</p>
    <div class="zm-actions">${btn('shutdownAsk', 'Выключить Zapret Manager', 'dng')}</div>`;
}

// Events card (П11): the last actions of the panel from the events journal.
function eventsHtml() {
  const ev = ZM.eventsCache || [];
  if (!ev.length) return '<p class="hint">Пока пусто. Здесь будут последние действия панели: установки, обновления, запуски и остановки компонентов.</p>';
  return `<div class="dashboard-events">${ev.map(e => `<div class="dashboard-event"><span class="dashboard-event-time">${when(e.ts)}</span><span class="dashboard-event-text">${esc(e.text)}</span></div>`).join('')}</div>`;
}

// «Что нового» (П11): once after a self-update, show the release notes.
function whatsNewCheck() {
  if (ZM.wnChecked) return;
  ZM.wnChecked = true;
  ZM.api('whatsnew').then(w => {
    if (!w || !w.show) return;
    const d = ZM.modal(`<h3>Что нового — Zapret Manager ${esc(w.to)}</h3>
      <p class="muted">Обновлено с версии ${esc(w.from || '—')}.</p>
      ${w.notes ? `<pre class="log" style="white-space:pre-wrap;max-height:320px;overflow:auto">${esc(w.notes)}</pre>` : `<p>Заметки о выпуске подгрузить не удалось — <a href="${esc(w.url)}" target="_blank">открыть страницу релиза на GitHub</a>.</p>`}
      <div class="zm-actions"><button class="btn pri" data-x="ok">Понятно</button></div>`);
    d.addEventListener('click', e => {
      if (e.target.dataset.x === 'ok') { ZM.api('whatsnew_ack').catch(() => {}); ZM.closeModal(); }
    });
  }).catch(() => {});
}

function versTable(items) {
  return `<div class="scroll"><table class="zm"><tr><th>Компонент</th><th>Установлен</th><th>Последний</th><th></th></tr>${items.map(i =>
    `<tr><td>${esc(i.name)}</td><td>${esc(i.installed || '—')}</td><td>${esc(i.latest || '—')}</td><td>${i.newer ? `<button class="btn sm pri" data-upd="${esc(i.id)}">Обновить</button>` : i.installed ? badge('ok', 'актуально') : ''}</td></tr>`).join('')}</table></div>`;
}

// STYLE meter for the ULTRAKILL skin: the more of the arsenal is running, the higher the rank.
const UK_RANKS = [['D', 'Destructive'], ['C', 'Chaotic'], ['B', 'Brutal'], ['A', 'Anarchic'], ['S', 'Supreme'], ['SS', 'SSadistic'], ['SSS', 'SSShitstorm'], ['ULTRAKILL', '']];
function styleMeter(d) {
  const feed = [];
  if (d.zapret.running) feed.push('Zapret online');
  if (d.zapret.running && /v\d|general|Custom/.test(d.zapret.strategy || '')) feed.push('Strategy ' + (d.zapret.strategy || '').split(' ')[0]);
  if (d.zapret.quic_yt) feed.push('QUIC breaker');
  if (d.zapret2.running) feed.push('Zapret2');
  if (d.doh.installed && d.doh.running) feed.push('DNS encrypted');
  if (d.hosts_blocks) feed.push('Hosts x' + d.hosts_blocks);
  if ((d.tg || []).some(t => t.running)) feed.push('Telegram freed');
  if ((d.awg || []).some(t => t.running)) feed.push('Tunnel up');
  if (d.bytetube.running) feed.push('ByeTube');
  if (d.routing.running) feed.push('Routing ' + ({ generated: 'steer', mixomo: 'mixomo' }[d.routing.mode] || ''));
  if (d.internet) feed.push('Uplink');
  const score = feed.length;
  const idx = Math.min(UK_RANKS.length - 1, Math.max(0, score - 1));
  const [rk, name] = UK_RANKS[idx];
  const pct = Math.min(100, Math.round(score * 100 / 9));
  return `<div class="zm-card uk-only uk-style"><h3>Style</h3>
    <div class="uk-meter"><div class="uk-rank uk-${rk}">${rk}</div>
      <div style="flex:1;min-width:0"><div class="uk-rank-name uk-${rk}">${name ? `<span style="font-size:1.25em">${rk.charAt(0)}</span>${esc(name.slice(1))}` : 'Ultrakill'}</div>
      <div class="uk-meter-bar uk-${rk}"><i style="width:${pct}%"></i></div>
      <div class="uk-feed">${feed.map(f => `<span>${esc(f)}</span>`).join('') || '<span>No style. Get moving.</span>'}</div></div></div></div>`;
}
