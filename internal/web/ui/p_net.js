'use strict';

// ---------------- hosts ----------------
ZM.page('hosts', {
  title: 'Hosts',
  async render() {
    const s = await ZM.api('hosts_status');
    if (ZM.uiMode === 'simple') {
      const items = s.items.map(i => tog('h_' + i.id, esc(i.title), `${i.count} адресов сайта`, i.enabled, 'htog', { id: i.id })).join('');
      return `<div class="zm-simple-feature-page">
        ${s.geohide ? notice('info', 'Используется дополнительный системный список адресов.') : ''}
        ${card(`${ZMRoutePresets.icon('shield')}Блокировки сайтов`, `<p class="hint">Включи набор, чтобы блокировать указанные в нём сайты на этом компьютере. Изменения применяются сразу.</p><div class="site-filter-grid">${items || '<p class="empty">Готовых наборов пока нет.</p>'}</div>`)}
        <details class="zm-simple-more" data-simple-advanced ${this.simpleAdvancedOpen ? 'open' : ''}>
          <summary>Дополнительные сетевые настройки</summary>
          <div class="zm-simple-more-body">
            ${card('Системный список адресов', `${row('Файл', `<span class="mono">${esc(s.path)}</span>`)}${row('Размер', `${bytes(s.size)} · строк: ${s.lines}`)}
              <div class="zm-actions">${btn('edit', 'Изменить список')}${btn('reset', 'Очистить и вернуть стандартный', 'dng')}</div><div id="hed"></div>`)}
            ${card('Дополнительный список сайтов', `<p class="hint">Заменяет системный список адресов готовым вариантом. Включённые выше блокировки сохраняются.</p>
              <div class="grid-btns">${btn('geo', 'Европа', '', { r: 'eu' })}${btn('geo', 'США', '', { r: 'us' })}${btn('geo', 'MALW', '', { r: 'malw' })}</div>
              ${tog('h_auto', 'Обновлять список раз в сутки', 'Сохраняет выбранные блокировки.', !!s.auto, 'hauto')}
              ${s.auto_err ? `<p class="hint" style="color:var(--bad)">Ошибка обновления: ${esc(s.auto_err)}</p>` : ''}`)}
          </div>
        </details>
      </div>`;
    }
    const items = s.items.map(i => tog('h_' + i.id, esc(i.title), `${i.count} записей`, i.enabled, 'htog', { id: i.id })).join('');
    return `${s.geohide ? notice('info', `hosts заменён списком ${s.geohide === 'malw' ? 'dns.malw.link' : 'GeoHide DNS (' + esc(s.geohide.toUpperCase()) + ')'} — блоки ниже могут не совпадать.`) : ''}
    <div class="zm-cards c2">
      ${card('Готовые блоки', `<p class="hint">Адреса сервисов, у которых по DNS приходит блокировка или заглушка. Каждый домен пишется отдельной строкой (Windows читает не больше 9 имён в строке).</p><div class="site-filter-grid">${items}</div>`)}
      <div style="display:flex;flex-direction:column;gap:14px">
      ${card('Файл hosts', `${row('Путь', `<span class="mono">${esc(s.path)}</span>`)}${row('Размер', `${bytes(s.size)}, строк: ${s.lines}`)}
        <div class="zm-actions">${btn('edit', 'Редактировать')}${btn('reset', 'Вернуть стандартный', 'dng')}</div>
        <div id="hed"></div>
        <p class="hint">Если антивирус блокирует запись hosts, добавьте исключение для папки Zapret Manager.</p>`)}
      ${card('GeoHide / MALW', `<p class="hint">Полностью заменит hosts готовым списком (сотни сервисов через прокси-адреса). Включённые блоки выше сохранятся поверх списка.</p>
        <div class="grid-btns">${btn('geo', 'Европа', '', { r: 'eu' })}${btn('geo', 'США', '', { r: 'us' })}${btn('geo', 'MALW', '', { r: 'malw' })}</div>
        <hr class="zm-sep">
        ${tog('h_auto', 'Обновлять раз в сутки', 'Ночью (~04:00) скачивается свежий список; блоки и ваши записи из редактора сохраняются', !!s.auto, 'hauto')}
        ${s.auto ? row('Список', `${s.auto === 'malw' ? 'dns.malw.link' : 'GeoHide ' + esc(s.auto.toUpperCase())} · обновлено: ${when(s.auto_last)}`) : ''}
        ${s.auto_err ? `<p class="hint" style="color:var(--bad)">Ошибка обновления: ${esc(s.auto_err)}</p>` : ''}`)}
      </div>
    </div>`;
  },
  mounted(el) {
    const more = el.querySelector('[data-simple-advanced]');
    if (more) more.addEventListener('toggle', () => { this.simpleAdvancedOpen = more.open; });
  },
  act: {
    htog(b) { ZM.call('hosts_toggle', { id: b.dataset.id }, { ok: b.checked ? 'Блок добавлен' : 'Блок убран' }); },
    async edit() {
      const box=document.getElementById('hed');if(!box)return;
      if(box.innerHTML&&box.editorState!=='error'){
        const request=box.editorRequest;box.editorRequest=null;request?.controller?.abort();
        delete box.editorState;box.innerHTML='';return;
      }
      const nav=ZM.navigationEpoch,render=ZM.renderEpoch;
      const request=box.editorRequest={controller:typeof AbortController==='function'?new AbortController():null};
      const current=()=>box.editorRequest===request&&document.getElementById('hed')===box&&ZM.cur==='hosts'&&ZM.navigationEpoch===nav&&ZM.renderEpoch===render;
      box.editorState='loading';
      box.innerHTML='<p class="hint" role="status"><span class="spin"></span> Загрузка файла…</p>';
      try{
        const r=await ZM.api('hosts_file_get',{}, {signal:request.controller?.signal});
        if(!current())return;
        box.editorState='open';
        box.innerHTML=`<textarea class="mono" id="htext" style="min-height:320px">${esc(r.content)}</textarea><div class="zm-actions">${btn('save','Сохранить','pri')}</div>`;
      }catch(e){
        if(!current())return;
        box.editorState='error';
        box.innerHTML=`<p class="notice warn" role="alert">${esc(e.message)}</p><div class="zm-actions">${btn('edit','Повторить')}</div>`;
      }finally{if(box.editorRequest===request)box.editorRequest=null;}
    },
    save() { ZM.call('hosts_file_set', { content: val('htext') }, { ok: 'hosts сохранён, кэш DNS сброшен' }); },
    async reset() { if (await ZM.confirm('Вернуть стандартный hosts?', 'Будут удалены все блоки, GeoHide и ваши записи.', 'Вернуть', true)) ZM.call('hosts_reset', {}, { ok: 'hosts восстановлен' }); },
    async geo(b) { if (await ZM.confirm('Заменить hosts готовым списком?', 'Файл будет заменён скачанным списком; включённые блоки сохранятся поверх него. Вернуть обычный можно кнопкой «Вернуть стандартный».', 'Заменить', true)) ZM.call('hosts_geohide', { region: b.dataset.r }, { ok: 'hosts заменён' }); },
    hauto(b) { ZM.call('hosts_auto', { mode: b.checked ? 'on' : 'off' }, { ok: b.checked ? 'Автообновление включено' : 'Автообновление выключено' }); },
  },
});

// ---------------- DNS over HTTPS ----------------
ZM.page('doh', {
  title: 'DNS over HTTPS',
  dot: d => d && d.doh.installed ? (d.doh.running ? 'ok' : 'bad') : '',
  async render() {
    const s = await ZM.api('doh_status', { adapters: true });
    const nameOf = ref => { const p = s.providers.find(x => x.id === ref); if (p) return p.title; const o = (s.own || []).find(x => x.url === ref); return o ? (o.name || o.url) : ref; };
    const provBtns = g => s.providers.filter(p => (p.group || 'plain') === g).map(p => `<button class="btn ${s.installed && s.current === p.id ? 'on' : ''}" data-act="prov" data-id="${p.id}">${esc(p.title)}</button>`).join('');
    const ownBtns = (s.own || []).map(o => `<span style="display:inline-flex;gap:2px"><button class="btn ${s.installed && s.current === o.url ? 'on' : ''}" data-act="ownSel" data-u="${esc(o.url)}">${esc(o.name || o.url)}</button><button class="btn" data-act="ownDel" data-u="${esc(o.url)}" title="Убрать из «Своих»">✕</button></span>`).join('');
    const fo = s.failover || { chain: [], events: [] };
    const chainChips = (fo.chain || []).map(ref => `<span style="display:inline-flex;gap:2px"><span class="btn on" style="pointer-events:none">${esc(nameOf(ref))}</span><button class="btn" data-act="chainDel" data-u="${esc(ref)}" title="Убрать из цепочки">✕</button></span>`).join('');
    const addOpts = [...s.providers.map(p => [p.id, p.title]), ...(s.own || []).map(o => [o.url, o.name || o.url])].filter(([v]) => v !== fo.pref && !(fo.chain || []).includes(v));
    const modeTxt = { normal: 'DNS идёт через основной сервер', backup: 'DNS идёт через запасной сервер', direct: 'временно без DoH — обычный DNS' }[fo.mode || 'normal'];
    const bc = s.boot_check || {};
    const bcRows = bc.need ? (bc.list || []).map(e => row(`<span class="mono">${esc(e.ip)}</span>`, e.ok ? badge('ok', 'отвечает') : badge('bad', 'молчит'))).join('') : '';
    const ad = (s.adapters || []).map(a => `<tr><td>${esc(a.name)}<div class="muted" style="font-size:12px">${esc(a.desc)}</div></td><td class="mono">${esc(a.current || '—')}</td><td class="muted">${a.static4 || a.static6 ? 'вручную' : 'DHCP'}</td></tr>`).join('');
    return `${s.error ? notice('bad', esc(s.error)) : ''}${s.hosts_extra ? notice('warn', 'В hosts есть свои записи — для этих доменов Windows не спрашивает DNS.') : ''}
    ${s.clock_bad ? notice('warn', `Часы компьютера расходятся с сетевым временем примерно на ${dur(Math.abs(s.clock_skew_sec || 0))} — с неверным временем DoH-серверы не проходят проверку сертификатов. Включите автоматическую синхронизацию времени Windows.`) : ''}
    ${s.force_dns && s.foreign_names && s.foreign_names.length ? notice('warn', `Включён режим «Принудительно», а на компьютере работает другой VPN (${s.foreign_names.map(esc).join(', ')}). Блокировка обычного DNS может сломать ему определение адресов своих серверов.`) : ''}
    <div class="zm-cards c2">
      ${card('DNS over HTTPS', `
        ${tog('dohOn', 'Шифровать DNS', 'Все запросы Windows идут к выбранному провайдеру по HTTPS — провайдер интернета их не видит и не подменяет', s.installed, 'enable')}
        <hr class="zm-sep"><b>Без подмены</b><div class="grid-btns" style="margin-top:8px">${provBtns('plain')}</div>
        <b>С обходом геоблокировок</b><div class="grid-btns" style="margin-top:8px">${provBtns('geo')}</div>
        <b>Свои</b><div style="display:flex;flex-wrap:wrap;gap:6px;margin-top:8px">${ownBtns}${btn('ownAdd', '＋ Свой сервер', 'sm')}</div>
        <p class="hint">Сейчас: <span class="mono">${esc(s.url)}</span></p>
        <div class="zm-row">${btn('test', 'Проверить')}<input type="text" id="tname" value="youtube.com" style="width:180px"><span id="tres" class="muted"></span></div>`,
        s.installed ? (s.running ? badge('ok', 'работает') : badge('bad', 'не работает')) : badge('off', 'выключен'))}
      <div style="display:flex;flex-direction:column;gap:14px">
      ${card('Режим', `
        <div class="grid-btns">${btn('mode', 'Свой DoH-прокси', s.mode === 'proxy' ? 'on' : '', { m: 'proxy' })}${btn('mode', 'Встроенный DoH Windows 11', s.mode === 'windows' ? 'on' : '', { m: 'windows' })}</div>
        <p class="hint">${s.mode === 'proxy' ? 'Zapret Manager слушает 127.0.0.1:53 и пересылает запросы по DoH (как https-dns-proxy на роутере). Работает на Windows 10 и 11, со всеми провайдерами. При остановке службы DNS адаптеров возвращаются.' : 'Windows 11 сама шифрует DNS (netsh dns add encryption). Без промежуточного прокси, но только для провайдеров с известным IP.'}</p>
        ${tog('force', 'Принудительно', 'Заблокировать обычный DNS (порт 53) в брандмауэре — программы с «зашитым» DNS тоже пойдут через DoH', s.force_dns, 'force')}
        <hr class="zm-sep">${field('Bootstrap DNS', `<input type="text" id="boot" value="${esc(s.bootstrap_custom)}" placeholder="${esc((s.bootstrap || []).join(', '))}">`)}
        <p class="hint">Обычный DNS, через который один раз узнаётся адрес самого DoH-сервера. Пусто — адреса провайдера. Если недоступен, используется DoH по IP (1.1.1.1, 8.8.8.8).</p>
        <div class="zm-actions">${btn('boot', 'Сохранить')}</div>`)}
      ${card('Bootstrap DNS', bc.need ? `
        ${row('Сервер', `<span class="mono">${esc(bc.host)}</span>`)}
        ${row('Список', { custom: 'ваш', provider: 'адреса провайдера', default: 'по умолчанию' }[bc.src] || bc.src)}
        ${bcRows}
        ${row('Отвечают', `${bc.ok} из ${bc.total}`)}
        <div class="zm-actions">${btn('bootcheck', 'Проверить заново')}</div>
        <p class="hint">Обычные DNS-серверы, через которые узнаётся адрес самого DoH-сервера. Если молчат все — DoH не сможет стартовать.</p>`
        : `<p class="hint">Адрес сервера задан IP-адресом (${esc(bc.host || '—')}) — Bootstrap DNS не нужен.</p>`)}
      </div>
    </div>
    ${card('Если сервер перестал отвечать', `
      <div class="zm-cards c2" style="gap:0 14px">
        <div>${tog('foOn', 'Переключаться на запасной', 'Раз в минуту проверяется основной сервер; перестал отвечать — DNS уходит на запасной из цепочки, вернулся — обратно', fo.fo, 'foSave')}</div>
        <div>${tog('foDirect', 'Если не отвечает ни один', 'Временно вернуть обычный DNS провайдера, чтобы сеть не осталась без DNS; как только сервер ответит — DoH вернётся', fo.direct, 'foSave')}</div>
      </div>
      ${row('Основной', esc(nameOf(fo.pref)))}${row('Сейчас', `${esc(nameOf(fo.active))} <span class="muted">(${modeTxt})</span>`)}
      <b>Цепочка запасных</b> <span class="muted">(до 3, по порядку)</span>
      <div style="display:flex;flex-wrap:wrap;gap:6px;margin:8px 0">${chainChips || '<span class="muted">пока пусто</span>'}</div>
      <input type="hidden" id="foChain" value="${esc((fo.chain || []).join(','))}">
      ${(fo.chain || []).length < 3 ? `<div class="zm-row">${sel('foAdd', addOpts, addOpts.length ? addOpts[0][0] : '')}${btn('chainAdd', 'Добавить в цепочку')}</div>` : ''}
      ${(fo.events || []).length ? `<hr class="zm-sep"><p class="hint">Журнал автопереключения</p>${(fo.events || []).slice().reverse().map(e => row(when(e.at), esc(e.text))).join('')}` : ''}`)}
    ${s.mode === 'proxy' && s.installed ? card('Статистика прокси', `<div class="kv"><span>Запросов</span><span>${s.stats.queries}</span><span>Из кэша</span><span>${s.stats.cache_hits}</span><span>Ошибок</span><span>${s.stats.errors}${s.stats.last_error ? ` <span class="muted">(${esc(s.stats.last_error)})</span>` : ''}</span><span>IP сервера</span><span class="mono">${esc(s.stats.server_ips || '—')}</span></div>`) : ''}
    ${card('Сетевые адаптеры', ad ? `<div class="scroll"><table class="zm"><tr><th>Адаптер</th><th>DNS сейчас</th><th>Исходно</th></tr>${ad}</table></div>` : '<p class="empty">Нет активных адаптеров</p>')}`;
  },
  act: {
    enable(b) { ZM.call('doh_enable', { on: b.checked }, { ok: b.checked ? 'DoH включён' : 'DoH выключен, DNS адаптеров возвращён' }); },
    prov(b) { ZM.call('doh_set', { provider: b.dataset.id }, { ok: 'Провайдер выбран' }); },
    ownSel(b) { ZM.call('doh_set', { provider: b.dataset.u }, { ok: 'Провайдер выбран' }); },
    async ownDel(b) { if (await ZM.confirm('Убрать сервер из «Своих»?', b.dataset.u, 'Убрать', true)) ZM.call('doh_own_set', { action: 'del', url: b.dataset.u }, { ok: 'Убран' }); },
    async ownAdd() {
      const u = await ZM.prompt('Свой DoH-сервер', 'Адрес вида https://сервер/dns-query', 'https://');
      if (!u) return;
      const n = await ZM.prompt('Название сервера', 'Как показывать в списке — можно пустым', '');
      if (n === null) return;
      const r = await ZM.api('doh_own_set', { action: 'add', url: u, name: n || '' }).catch(e => { ZM.toast(e.message, 'err'); return null; });
      if (r) ZM.call('doh_set', { provider: u }, { ok: 'Свой сервер добавлен и выбран' });
    },
    mode(b) { ZM.call('doh_mode', { mode: b.dataset.m }, { ok: 'Режим изменён' }); },
    force(b) { ZM.call('doh_force', { on: b.checked }, { ok: 'Сохранено' }); },
    boot() { ZM.call('doh_bootstrap', { value: val('boot') }, { ok: 'Сохранено' }); },
    bootcheck() { ZM.call('doh_boot_check', {}, { ok: 'Bootstrap DNS проверен' }); },
    foSave() { ZM.call('doh_failover_set', { fo: val('foOn'), direct: val('foDirect'), chain: val('foChain') }, { ok: 'Сохранено' }); },
    chainAdd() {
      const v = val('foAdd'); if (!v) return;
      const cur = (val('foChain') || '').split(',').filter(Boolean);
      if (!cur.includes(v) && cur.length < 3) cur.push(v);
      document.getElementById('foChain').value = cur.join(',');
      this.act.foSave();
    },
    chainDel(b) {
      const cur = (val('foChain') || '').split(',').filter(x => x && x !== b.dataset.u);
      document.getElementById('foChain').value = cur.join(',');
      this.act.foSave();
    },
    async test(b) {
      const out = document.getElementById('tres'); out.innerHTML = '<span class="spin"></span>';
      try { const r = await ZM.api('doh_test', { name: val('tname') }); out.innerHTML = `<span class="mono">${esc(r.ips.join(', '))}</span> · ${r.ms} мс`; }
      catch (e) { out.innerHTML = `<span style="color:var(--bad)">${esc(e.message)}</span>`; }
    },
  },
});

// ---------------- AmneziaWG ----------------
ZM.page('awg', {
  title: 'AmneziaWG',
  dot: d => d && (d.awg || []).some(t => t.running) ? 'ok' : '',
  async render() {
    const s = await ZM.api('awg_status');
    const fx = s.fix || { mode: 'off', max: 4, skip: [], dead: [], log: [] };
    const fixSkip = fx.skip || [];
    const tun = (s.tunnels || []).map(t => `<article class="awg-tunnel" data-awg-name="${esc(t.name)}" data-awg-running="${!!t.running}" data-awg-full="${!!t.full_route}">
      <header class="awg-tunnel-heading"><b>${esc(t.name)}</b>${t.warp ? badge('off', 'WARP') : ''} ${t.obfs ? badge('off', 'маскировка') : ''}
        <span data-awg-status>${t.running ? badge('ok', t.handshake ? 'связь есть' : 'поднят') : badge('off', 'выключен')}</span></header>
      <div class="awg-address"><span>Сервер</span><code>${esc(t.endpoint || '—')}</code><span>Адрес</span><code>${esc(t.address || '—')}</code></div>
      ${(t.warp || t.warp_peer) ? `<label class="chk"><input type="checkbox" data-chg="fixtun" data-n="${esc(t.name)}" ${fixSkip.includes(t.name) ? '' : 'checked'}> Автопочинка</label>` : ''}
      <div class="zm-actions" data-awg-actions>${this.tunnelActions(t)}</div>
      </article>`).join('');
    return `${!s.client ? notice('warn', 'Клиент AmneziaWG для Windows не установлен — туннели не поднимутся. Установите его кнопкой ниже.') : ''}
    ${card('Туннели', tun ? `<div class="awg-tunnels">${tun}</div>
      <p class="hint">«Весь трафик» — AllowedIPs 0.0.0.0/0: весь интернет компьютера пойдёт в туннель. Чтобы через туннель шли только выбранные сайты, оставьте «Только подсеть» и выберите туннель как интерфейс в Forkozz.</p>` : '<p class="empty">Туннелей пока нет — добавьте свой .conf или создайте WARP</p>',
      `${btn('add', '+ Добавить', 'sm pri')}${s.client ? btn('client', 'Удалить клиент', 'sm dng', { a: 'remove' }) : btn('client', 'Установить клиент', 'sm pri', { a: 'install' })}`)}
    ${card('Автопочинка WARP', `
      ${field('Проверять туннели каждые', sel('fixMode', [['off', 'Не проверять'], ['5', '5 минут'], ['15', '15 минут'], ['30', '30 минут']], fx.mode))}
      <div class="zm-actions">${btn('fixset', 'Сохранить', 'pri')}</div>
      ${fx.fixing ? `<p class="hint">Сейчас чинится туннель <b>${esc(fx.fixing)}</b>…</p>` : ''}
      ${(fx.dead || []).map(d => `<div class="zm-row"><span class="lbl">${esc(d.name)}</span><span>не работает с ${when(d.since)} · попыток ${d.tries} из ${fx.max}</span></div>`).join('')}
      ${(fx.dead || []).length ? `<div class="zm-actions">${btn('fixreset', 'Попробовать снова', 'sm')}</div>` : ''}
      ${(fx.log || []).length ? `<hr class="zm-sep"><p class="hint" style="margin-bottom:4px">Журнал автопочинки</p>${(fx.log || []).map(e => `<div class="zm-row"><span class="lbl">${when(e.t)}</span><span>${esc(e.text)}</span></div>`).join('')}` : ''}
      <p class="hint">Если туннель WARP перестал отвечать (нет рукопожатий), панель сама подберёт ему другую точку входа, с третьей попытки — ещё и новые ключи. Не вышло — вернётся прежняя настройка. После ${fx.max} попыток починка туннеля останавливается до кнопки «Попробовать снова». Тумблер у каждого туннеля WARP — в таблице выше.</p>`)}
    ${card('Бесплатный WARP с маскировкой', `
      <p class="hint">Ключи Cloudflare WARP + обфускация AmneziaWG (Jc/Jmin/Jmax и сигнатурный пакет I1), как на роутере. Туннель «warp» используется Steer и Mixomo.</p>
      <div class="row2">
        ${field('Точка входа', sel('wEp', [['auto', 'Подобрать автоматически'], ...s.endpoints], 'auto'))}
        ${field('Маскировка I1', sel('wI1', s.i1_kinds.map(k => [k, { quic: 'QUIC (по умолчанию)', quic2: 'QUIC 2', dns: 'DNS-запрос', stun: 'STUN', icloud: 'iCloud DNS', sip: 'SIP', none: 'без I1' }[k] || k]), 'quic'))}
      </div>
      <label class="chk"><input type="checkbox" id="wFull" checked> Весь трафик через WARP</label>
      <label class="chk" style="margin-left:16px"><input type="checkbox" id="wNew"> Получить новые ключи</label>
      <div class="zm-actions">${btn('warp', s.warp ? 'Пересоздать WARP' : 'Создать WARP', 'pri')}</div>
      <p class="hint">Автоподбор по очереди поднимает туннель на каждой точке входа и ждёт рукопожатия.</p>`)}`;
  },
  tunnelActions(t) {
    return `${t.running ? btn('tun', 'Стоп', 'sm', { n: t.name, a: 'stop' }) : btn('tun', 'Старт', 'sm pri', { n: t.name, a: 'start' })}
      ${btn('edit', 'Изменить', 'sm', { n: t.name })} ${btn('tun', t.full_route ? 'Только подсеть' : 'Весь трафик', 'sm', { n: t.name, a: t.full_route ? 'full_off' : 'full_on' })} ${btn('del', 'Удалить', 'sm dng', { n: t.name })}`;
  },
  live(d) {
    const tunnels = new Map((d.awg || []).map(t => [t.name, t]));
    document.querySelectorAll('.awg-tunnel[data-awg-name]').forEach(card => {
      const t = tunnels.get(card.dataset.awgName);
      if (!t) return;
      const state = t.running ? (t.handshake ? 'связь есть' : 'поднят') : 'выключен';
      const status = card.querySelector('[data-awg-status]');
      if (status && status.dataset.state !== state) {
        status.innerHTML = badge(t.running ? 'ok' : 'off', state);
        status.dataset.state = state;
      }
      if (card.dataset.awgRunning !== String(!!t.running) || card.dataset.awgFull !== String(!!t.full_route)) {
        const actions = card.querySelector('[data-awg-actions]');
        if (actions && !actions.contains(document.activeElement)) {
          actions.innerHTML = this.tunnelActions(t);
          card.dataset.awgRunning = String(!!t.running);
          card.dataset.awgFull = String(!!t.full_route);
        }
      }
    });
  },
  act: {
    client(b) { ZM.call('awg_client', { action: b.dataset.a }, { title: 'AmneziaWG', mode: 'auto' }); },
    tun(b) { ZM.call('awg_tunnel', { name: b.dataset.n, action: b.dataset.a }, { title: b.dataset.a === 'start' ? 'Запуск AmneziaWG' : b.dataset.a === 'stop' ? 'Остановка AmneziaWG' : 'Изменение маршрута AmneziaWG', mode: 'auto', busy: b }); },
    fixset() { ZM.call('awg_fix_set', { mode: val('fixMode') }, { ok: 'Сохранено' }); },
    fixreset() { ZM.call('awg_fix_reset', {}, { ok: 'Попытки сброшены — проверка запущена' }); },
    fixtun(b) { ZM.call('awg_fix_skip', { name: b.dataset.n, off: !b.checked }, { ok: b.checked ? 'Автопочинка туннеля включена' : 'Автопочинка туннеля выключена' }); },
    async del(b) { if (await ZM.confirm('Удалить туннель ' + b.dataset.n + '?', 'Конфигурация будет удалена.', 'Удалить', true)) ZM.call('awg_tunnel', { name: b.dataset.n, action: 'delete' }, { title: 'Удаление туннеля AmneziaWG', mode: 'auto', busy: b }); },
    async edit(b) {
      const nav=ZM.navigationEpoch,render=ZM.renderEpoch,name=b.dataset.n;
      const request=this.configRequest={};
      const current=()=>this.configRequest===request&&ZM.cur==='awg'&&ZM.navigationEpoch===nav&&ZM.renderEpoch===render;
      b.disabled=true;
      try{const r=await ZM.api('awg_conf_get',{name});if(current())this.dlg(name,r.content);}
      catch(e){if(current())ZM.toast(e.message,'err');}
      finally{b.disabled=false;if(this.configRequest===request)this.configRequest=null;}
    },
    add() { this.dlg('', ''); },
    warp() { ZM.call('warp_generate', { opts: { endpoint: val('wEp'), i1: val('wI1'), full: val('wFull'), new_keys: val('wNew') } }, { title: 'WARP', mode: 'auto' }); },
  },
  dlg(name, conf) {
    const d = ZM.modal(`<h3>${name ? 'Туннель ' + esc(name) : 'Новый туннель'}</h3>
      ${field('Имя (латиница, без пробелов)', `<input type="text" id="tn" value="${esc(name)}" ${name ? 'readonly' : ''}>`)}
      ${field('Конфигурация (.conf AmneziaWG или WireGuard)', `<textarea class="mono" id="tc" style="min-height:300px" placeholder="[Interface]\nPrivateKey = …\nAddress = …\n\n[Peer]\nPublicKey = …\nEndpoint = …">${esc(conf)}</textarea>`)}
      <p class="hint">В нём закрытый ключ — никому не показывайте.</p>
      <div class="zm-actions"><button class="btn" data-x="no">Отмена</button><button class="btn pri" data-x="yes">Сохранить</button></div>`);
    d.addEventListener('click', async e => {
      const x = e.target.dataset.x; if (!x) return;
      if (x === 'no') return ZM.closeModal();
      const n = d.querySelector('#tn').value.trim(), c = d.querySelector('#tc').value;
      ZM.closeModal();
      await ZM.call('awg_conf_set', { name: n, content: c }, { title: 'Сохранение туннеля AmneziaWG', mode: 'auto' });
    });
  },
});

// ---------------- TG WS Proxy ----------------
ZM.page('tgproxy', {
  title: 'TG WS Proxy',
  dot: d => d && (d.tg || []).some(t => t.running) ? 'ok' : (d && (d.tg || []).some(t => t.config.installed) ? 'bad' : ''),
  async render() {
    const s = await ZM.api('tg_status');
    return `<p class="zm-lead">Прокси для Telegram, которые ходят к серверам через WebSocket — работает, когда прямые подключения Telegram заблокированы. Ссылку можно открыть на этом компьютере или (с доступом из сети) на телефоне.</p>
      <div class="zm-cards c2 tg-proxy-grid">${s.items.map(t => this.item(t, s.lan_ip)).join('')}</div>`;
  },
  item(t, lan) {
    const c = t.config;
    if (!c.installed) return card(esc(t.title), `<p class="hint">${t.id === 'go' ? 'Go-версия: SOCKS5 (по умолчанию порт 1080) или MTProto.' : 'Rust-версия: MTProto с маскировкой FakeTLS (порт 1443), с версии 2.6.0 — ещё и SOCKS5.'}</p>
      <div class="zm-actions">${btn('install', 'Установить', 'pri', { id: t.id })}</div>`, badge('off', 'не установлен'), 'tg-proxy-card');
    const linkRow = (label, link) => link ? `${row(label, `<a href="${esc(link)}" class="mono" style="font-size:12px">${esc(link.replace(/secret=([0-9a-f]{6})[0-9a-f]+/i, 'secret=$1…'))}</a>`)}
      <div class="zm-actions">${btn('copy', 'Копировать', 'sm', { l: link })}<a class="btn sm" href="${esc(link)}">Открыть в Telegram</a></div>` : '';
    const socks = t.id === 'rs' ? `
      <hr class="zm-sep">
      <label class="chk"><input type="checkbox" id="sc_${t.id}" ${c.socks_on ? 'checked' : ''} ${t.socks_ok ? '' : 'disabled'}> SOCKS5 в этом прокси</label>
      ${t.socks_ok ? `<div class="row2">
        ${field('Порт SOCKS5', `<input type="number" id="sp_${t.id}" value="${c.socks_port || 1080}">`)}
        <label class="chk" style="align-self:end"><input type="checkbox" id="sl_${t.id}" ${c.socks_lan ? 'checked' : ''}> Для устройств дома (адрес ${esc(lan)})</label>
      </div>
      ${linkRow('Ссылка SOCKS5', t.socks_link)}` : '<p class="hint">SOCKS5 есть в Rust с версии 2.6.0 — обновите прокси, чтобы включить.</p>'}` : '';
    const ext = (t.id === 'rs' || c.mode === 'mtproto') ? `
      <hr class="zm-sep">
      <label class="chk"><input type="checkbox" id="xo_${t.id}" ${c.ext_open ? 'checked' : ''}> Доступ из интернета</label>
      ${field('Домен или внешний IP', `<input type="text" id="xh_${t.id}" value="${esc(c.ext_host)}" placeholder="например, myhome.ddns.net">`)}
      ${linkRow('Ссылка из интернета', t.ext_link)}
      <div class="zm-actions">${btn('extcheck', 'Проверить доступ', 'sm', { id: t.id })}</div>
      <div id="xc_${t.id}"></div>` : '';
    return card(esc(t.title) + ` <span class="muted" style="font:400 12px var(--font)">${esc(c.version)}</span>`, `
      ${t.conflict ? notice('warn', esc(t.conflict)) : ''}
      ${t.newer ? notice('info', `Доступна версия ${esc(t.latest)}`) : ''}
      ${linkRow('Ссылка', t.link)}
      ${row('Процесс', procInfo(t.proc) || '—')}
      <hr class="zm-sep">
      <div class="row2">
        ${field('Порт', `<input type="number" id="p_${t.id}" value="${c.port}">`)}
        ${t.id === 'go' ? field('Режим', sel('m_' + t.id, [['socks5', 'SOCKS5'], ['mtproto', 'MTProto']], c.mode)) : field('Домен FakeTLS', `<input type="text" id="f_${t.id}" value="${esc(c.faketls)}" placeholder="например, www.google.com">`)}
      </div>
      ${field('Secret', `<div class="zm-row" style="margin:0"><span class="mono secret" style="font-size:12px">${esc(c.secret)}</span>${btn('act', 'Новый', 'sm', { id: t.id, a: 'regen' })}</div>`)}
      ${t.id === 'go' ? `<div class="row2">${field('Логин SOCKS5', `<input type="text" id="u_${t.id}" value="${esc(c.user)}">`)}${field('Пароль', `<input type="password" id="pw_${t.id}" placeholder="без изменений">`)}</div>` : ''}
      <label class="chk"><input type="checkbox" id="l_${t.id}" ${c.lan ? 'checked' : ''}> Доступ из локальной сети (${esc(lan)})</label>
      ${field('Параметры запуска', `<input type="text" id="e_${t.id}" value="${esc(c.extra)}" placeholder="${esc(t.args_def)}">`)}
      <p class="hint">Добавляются к запуску после порта и ключа (резерв через Cloudflare и прочее). По умолчанию: ${esc(t.args_def)}</p>
      ${field('Перезапускать каждые (мин, 0 — нет)', `<input type="number" id="a_${t.id}" value="${c.auto_min}" min="0" style="width:120px">`)}
      ${socks}
      ${ext}
      <div class="zm-actions">${btn('save', 'Сохранить', 'pri', { id: t.id })}
        ${t.running ? btn('act', 'Остановить', '', { id: t.id, a: 'stop' }) + btn('act', 'Перезапустить', '', { id: t.id, a: 'restart' }) : btn('act', 'Запустить', '', { id: t.id, a: 'start' })}
        ${btn('log', 'Журнал', '', { id: t.id })}${t.newer ? btn('install', 'Обновить', '', { id: t.id }) : ''}<span class="right"></span>${btn('remove', 'Удалить', 'dng', { id: t.id })}</div>`,
      stBadge(true, t.running), 'tg-proxy-card');
  },
  act: {
    install(b) { ZM.call('tg_install', { id: b.dataset.id }, { title: 'TG WS Proxy', mode: 'auto' }); },
    async remove(b) { if (await ZM.confirm('Удалить прокси?', '', 'Удалить', true)) ZM.call('tg_remove', { id: b.dataset.id }, { title: 'TG WS Proxy', mode: 'auto' }); },
    act(b) { ZM.call('tg_action', { id: b.dataset.id, action: b.dataset.a }, { ok: 'Готово' }); },
    copy(b) { copy(b.dataset.l); },
    log(b) { logViewer('tg-' + b.dataset.id); },
    save(b) {
      const id = b.dataset.id;
      ZM.call('tg_config', { id, config: { port: +val('p_' + id), mode: val('m_' + id) || '', faketls: val('f_' + id) || '', user: val('u_' + id) || '', pass: val('pw_' + id) || '', lan: val('l_' + id), auto_min: +val('a_' + id) || 0, extra: val('e_' + id) || '', extra_init: true, socks_on: !!val('sc_' + id), socks_lan: !!val('sl_' + id), socks_port: +val('sp_' + id) || 0, ext_open: !!val('xo_' + id), ext_host: val('xh_' + id) || '' } }, { ok: 'Сохранено, прокси перезапущен' });
    },
    async extcheck(b) {
      const id = b.dataset.id, box = document.getElementById('xc_' + id);
      if (!box) return;
      box.innerHTML = '<p class="hint">Проверяем…</p>';
      try {
        const r = await ZM.api('tg_ext_check', { id, host: val('xh_' + id) || '' });
        const out = [];
        if (r.grey) out.push(notice('warn', `Внешний адрес серый (${esc(r.wan)}) — из интернета к нему не подключиться: нужен белый IP от провайдера или проброс порта на модеме выше.`));
        else if (!r.wan) out.push(notice('warn', 'Не удалось узнать внешний адрес компьютера.'));
        else if (r.host && r.match) out.push(notice('info', `✓ Адрес указывает на этот компьютер (${esc(r.wan)}).`));
        else if (r.host && !(r.ips || []).length) out.push(notice('warn', '✕ Домен не найден в DNS.'));
        else if (r.host) out.push(notice('warn', `✕ Адрес указывает на ${esc((r.ips || []).join(', '))}, а у компьютера сейчас ${esc(r.wan)}.`));
        if (r.nat && !r.grey) out.push(notice('info', `Компьютер за роутером: для доступа из интернета нужен проброс порта ${r.port} на роутере на этот компьютер.`));
        if (r.open && r.fw_live) out.push(notice('info', `✓ Порт ${r.port} открыт в межсетевом экране (правило «ZM TG Proxy ${esc(id)}»).`));
        if (r.open && !r.fw_live) out.push(notice('warn', 'Правило межсетевого экрана не найдено — нажмите «Сохранить», прокси перезапустится и поставит его.'));
        if (!r.listen) out.push(notice('warn', '⚠ Прокси сейчас не запущен.'));
        box.innerHTML = out.join('') || notice('info', 'Проверено.');
      } catch (e) {
        box.innerHTML = notice('warn', esc(e.message || 'Не удалось проверить'));
      }
    },
  },
});

// ---------------- ByeTube ----------------
function btAutoText(e) {
  switch (e.result) {
    case 'applied': return 'применена новая стратегия' + (e.total ? ` — открылось ${e.best_ok}/${e.total}` : '');
    case 'kept': return 'оставлена текущая' + (e.total ? ` (лучшая дала ${e.best_ok}/${e.total})` : '');
    case 'none': return 'стратегию определить не удалось — оставлена текущая';
    case 'error': return 'ошибка запуска';
    default: return e.result || '';
  }
}

ZM.page('bytetube', {
  title: 'ByeTube',
  dot: d => d && d.bytetube.installed ? (d.bytetube.running ? 'ok' : 'bad') : '',
  async render() {
    const s = await ZM.api('bt_status');
    if (!s.installed) return card('ByeTube', `<p>YouTube через <b>ByeDPI</b> (ciadpi.exe): локальный SOCKS5-прокси, через который по PAC-файлу идут только домены YouTube. Остальной трафик не трогается.</p>
      <p class="hint">Если YouTube уже работает через Zapret, ByeTube не нужен. Если нет — попробуйте его: другой способ обхода иногда срабатывает там, где winws не справляется.</p>
      <div class="zm-actions">${btn('install', 'Установить ByeTube', 'pri')}</div>`, badge('off', 'не установлен'));
    const c = s.config, res = await ZM.api('bt_results');
    const au = s.auto || {};
    const preset = (s.presets.find(p => p.Opts === c.opts) || {}).ID || 'custom';
    const rows = (res.rows || []).slice(0, 15).map((r, i) => `<tr class="${i === 0 && r.ok ? 'best' : ''}"><td class="mono" style="font-size:12px">${esc(r.opts)}</td><td class="nowrap"><b>${r.ok}</b>/${r.total}</td><td>${btn('use', 'Применить', 'sm', { o: r.opts })}</td></tr>`).join('');
    return `<div class="zm-cards c2">
      ${card('ByeTube ' + esc(c.version), `${row('Прокси', `<span class="mono">127.0.0.1:${c.port}</span>`)}${row('Доменов', s.domains)}${row('PAC', `<a class="mono" href="${esc(s.pac_url)}" target="_blank">${esc(s.pac_url)}</a>`)}${row('Процесс', procInfo(s.proc) || '—')}
        <div class="zm-actions">${s.running ? btn('stop', 'Остановить') : btn('start', 'Запустить', 'pri')}${btn('log', 'Журнал')}${btn('install', 'Обновить')}<span class="right"></span>${btn('remove', 'Удалить', 'dng')}</div>`, stBadge(true, s.running))}
      ${card('Стратегия ByeDPI', `
        ${field('Готовая стратегия', `<select id="bPreset" data-chg="preset">${s.presets.map(p=>`<option value="${esc(p.ID)}" data-opts="${esc(p.Opts)}" ${preset===p.ID?'selected':''}>${esc(p.Label+' · '+p.Name)}</option>`).join('')}<option value="custom" ${preset==='custom'?'selected':''}>Своя</option></select>`)}
        ${field('Параметры ciadpi', `<input type="text" id="bOpts" class="mono" style="width:100%" value="${esc(c.opts)}">`)}
        ${field('Порт', `<input type="number" id="bPort" value="${c.port}" style="width:120px">`)}
        <label class="chk"><input type="checkbox" id="bPac" ${c.pac ? 'checked' : ''}> Направлять YouTube через ByeDPI (системный PAC)</label>`)}
    </div>
    <div class="zm-cards c2">
      ${card('Домены', `<label class="chk"><input type="checkbox" id="bDef" ${c.default_domains ? 'checked' : ''}> Встроенный список (${s.default_list.length} доменов YouTube и Google)</label>
        ${field('Свои домены (по одному в строке, можно ссылки)', `<textarea class="mono" id="bCustom" style="min-height:120px">${esc(c.custom_domains)}</textarea>`)}
        <div class="zm-actions">${btn('save', 'Сохранить', 'pri')}</div>`)}
      ${card('Подбор стратегии', `<p class="hint">Каждая стратегия запускается во временном экземпляре ByeDPI на отдельном порту — основной не затрагивается — и проверяются адреса YouTube.</p>
        ${field('Дополнительные стратегии (по одной в строке)', `<textarea class="mono" id="bExtra" style="min-height:70px"></textarea>`)}
        <div class="zm-actions">${btn('test', 'Запустить подбор', 'pri')}</div>
        ${rows ? `<div class="scroll"><table class="zm"><tr><th>Параметры</th><th>Открылось</th><th></th></tr>${rows}</table></div>` : ''}`)}
    </div>
    ${card('Ежедневный автоподбор', `
      <p class="hint">Раз в сутки, около 04:00, панель сама прогоняет подбор стратегий ByeDPI и применяет лучшую — только если она заметно лучше текущей (не меньше 2 адресов или 5%). Кандидаты проверяются во временных экземплярах, основной прокси не трогается.</p>
      ${row('Сейчас', au.on ? badge('ok', 'каждый день около ' + esc(au.at || '')) : badge('off', 'выключен'))}
      ${au.last ? row('Последний запуск', when(au.last) + (au.err ? ' — ошибка: ' + esc(au.err) : '')) : ''}
      <div class="zm-actions">${au.on ? btn('autooff', 'Выключить') : btn('autoon', 'Включить', 'pri')}</div>
      ${(au.log || []).length ? `<hr class="zm-sep"><p class="hint">Журнал автоподбора (последние 5)</p>${(au.log || []).map(e => row(when(e.at), btAutoText(e))).join('')}` : ''}`)}`;
  },
  cfg(opts) { return { port: +val('bPort'), opts: opts || val('bOpts'), default_domains: val('bDef'), custom_domains: val('bCustom'), pac: val('bPac') }; },
  act: {
    install() { ZM.call('bt_action', { action: 'install' }, { title: 'ByeTube', mode: 'auto' }); },
    async remove() { if (await ZM.confirm('Удалить ByeTube?', 'Системный прокси (PAC) будет возвращён.', 'Удалить', true)) ZM.call('bt_action', { action: 'remove' }, { title: 'ByeTube', mode: 'auto' }); },
    start() { ZM.call('bt_action', { action: 'start' }, { ok: 'Запущен' }); },
    stop() { ZM.call('bt_action', { action: 'stop' }, { ok: 'Остановлен' }); },
    log() { logViewer('byedpi'); },
    preset(b) {
      if(b.value==='custom')return;
      const option=b.selectedOptions[0],input=document.getElementById('bOpts');
      if(input&&b.isConnected&&option?.dataset.opts!==undefined)input.value=option.dataset.opts;
    },
    save() { ZM.call('bt_config', { config: this.cfg() }, { ok: 'Сохранено' }); },
    use(b) { ZM.call('bt_config', { config: this.cfg(b.dataset.o) }, { ok: 'Стратегия применена' }); },
    test() { ZM.call('bt_test', { extra: val('bExtra') }, { title: 'Подбор стратегии ByeDPI', mode: 'auto' }); },
    autoon() { ZM.call('bt_auto', { on: true }, { ok: 'Ежедневный автоподбор включён' }); },
    autooff() { ZM.call('bt_auto', { on: false }, { ok: 'Ежедневный автоподбор выключен' }); },
  },
});
