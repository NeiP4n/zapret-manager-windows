'use strict';
const ZMFlagCodes = new Set(["ad", "ae", "af", "ag", "ai", "al", "am", "ao", "aq", "ar", "as", "at", "au", "aw", "ax", "az", "ba", "bb", "bd", "be", "bf", "bg", "bh", "bi", "bj", "bl", "bm", "bn", "bo", "bq", "br", "bs", "bt", "bv", "bw", "by", "bz", "ca", "cc", "cd", "cf", "cg", "ch", "ci", "ck", "cl", "cm", "cn", "co", "cp", "cr", "cu", "cv", "cw", "cx", "cy", "cz", "de", "dg", "dj", "dk", "dm", "do", "dz", "ec", "ee", "eg", "eh", "er", "es", "et", "eu", "fi", "fj", "fk", "fm", "fo", "fr", "ga", "gb", "gd", "ge", "gf", "gg", "gh", "gi", "gl", "gm", "gn", "gp", "gq", "gr", "gs", "gt", "gu", "gw", "gy", "hk", "hm", "hn", "hr", "ht", "hu", "ic", "id", "ie", "il", "im", "in", "io", "iq", "ir", "is", "it", "je", "jm", "jo", "jp", "ke", "kg", "kh", "ki", "km", "kn", "kp", "kr", "kw", "ky", "kz", "la", "lb", "lc", "li", "lk", "lr", "ls", "lt", "lu", "lv", "ly", "ma", "mc", "md", "me", "mf", "mg", "mh", "mk", "ml", "mm", "mn", "mo", "mp", "mq", "mr", "ms", "mt", "mu", "mv", "mw", "mx", "my", "mz", "na", "nc", "ne", "nf", "ng", "ni", "nl", "no", "np", "nr", "nu", "nz", "om", "pa", "pc", "pe", "pf", "pg", "ph", "pk", "pl", "pm", "pn", "pr", "ps", "pt", "pw", "py", "qa", "re", "ro", "rs", "ru", "rw", "sa", "sb", "sc", "sd", "se", "sg", "sh", "si", "sj", "sk", "sl", "sm", "sn", "so", "sr", "ss", "st", "sv", "sx", "sy", "sz", "tc", "td", "tf", "tg", "th", "tj", "tk", "tl", "tm", "tn", "to", "tr", "tt", "tv", "tw", "tz", "ua", "ug", "um", "un", "us", "uy", "uz", "va", "vc", "ve", "vg", "vi", "vn", "vu", "wf", "ws", "xk", "xx", "ye", "yt", "za", "zm", "zw"]);
function vpnCountryFlag(country) {
  const code=String(country?.code || '').toLowerCase();
  if (ZMFlagCodes.has(code)) return '<img class="country-flag" src="flags/'+code+'.svg" alt="" width="24" height="18">';
  return esc(country?.flag || '🌐');
}

// VPN page (1.3.0): subscriptions of any format, servers by country —
// country blocks since 1.3.1 — one-click choice, plain-words routing
// buckets. Everything technical hides under «Технические детали»; the
// first screen is meant to be understood without instructions.

function vpnMaskURL(u) {
  try { const x = new URL(u); return x.host + '/…'; } catch (e) { return 'ссылка'; }
}

function vpnSubInfo(s) {
  if (!s.total && !s.expire && !s.up && !s.down) return '';
  return fmtSubInfo({ upload: s.up || 0, download: s.down || 0, total: s.total || 0, expire: s.expire || 0 });
}

function vpnStatusLine(st) {
  if (st.traffic_mode === 'direct') return 'Режим напрямую — VPN не используется.';
  if (st.direct_all) return 'Включён режим «Всё напрямую» — VPN не запустится, пока он не снят.';
  if (st.mixomo_on) return 'Сейчас работает Mixomo со своей конфигурацией. Включение VPN его выключит.';
  if (!st.enabled) return 'VPN выключен — включите переключатель выше.';
  const good = (st.nodes || []).filter(n => !n.bad).length;
  if (!good) return 'Нет ни одного рабочего сервера — добавьте подписку ниже.';
  if (!st.running) return 'Движок не запущен — серверы применятся при запуске.';
  if (!st.ready) return 'Движок запущен, но контроллер пока не отвечает — подождите несколько секунд.';
  let s = st.active_label ? `Сейчас: ${esc(st.active_label)}` : 'Сейчас: автовыбор самого быстрого сервера';
  if (st.best_delay) s += ` · лучший пинг ${st.best_delay} мс`;
  else if (st.pinged_at) s += ' · пинг проверялся';
  if (st.selection_lost) s += '<br><span class="hint">Выбранный раньше сервер пропал из подписок — включён автовыбор.</span>';
  return s;
}

function vpnSummaryNotices(st) {
  if (!st) return '';
  let h = '';
  if (st.mixomo_on && !st.enabled && !st.direct_all && st.traffic_mode!=='direct') h += notice('warn', 'Сейчас работает Mixomo со своей конфигурацией. Включение VPN выключит Mixomo (его настройки и файл конфигурации останутся на месте).');
  if (st.direct_all) h += notice('warn', 'Включён режим «Всё напрямую»: VPN не запустится, пока режим не снят на странице Zapret.');
  if (st.running && !st.direct_all && st.traffic_mode!=='direct' && st.foreign?.foreign_tun && st.mode === 'generated') h += notice('warn', 'На компьютере работает другой VPN со своим туннелем, и наш туннель включён одновременно. Два туннеля могут мешать друг другу — если сеть ведёт себя странно, выключите один из них.');
  return h;
}
function vpnTopHTML(st) {
  if (!st.installed) return card('VPN', `
    <p>VPN работает на движке <b>mihomo</b> — он не установлен. Установите его, и здесь появятся подписки и серверы.</p>
    <div class="zm-actions">${btn('rtInstall', 'Установить Mihomo', 'pri')}</div>`);
  const notices=vpnSummaryNotices(st);
  let h = `<div data-vpn-status-notices ${notices?'':'hidden'}>${notices}</div>`;
  h += tog('vpnOn', 'VPN включён', 'При включении и изменениях движок перезапускается — это занимает несколько секунд', st.enabled, 'vpnOnOff');
  h += `<p data-vpn-status-copy style="margin:8px 0 0">${vpnStatusLine(st)}</p>`;
  return card('VPN', h, `<span data-vpn-status-badge>${vpnSummaryBadge(st)}</span>`);
}

function vpnSubsHTML(st) {
  const rows = (st.subs || []).map(s => {
    const expired = s.expire && s.expire * 1000 < Date.now();
    return `<div class="tile" style="cursor:default">
      <span class="tt"><label class="chk" style="margin:0"><input type="checkbox" aria-label="Использовать подписку ${esc(s.name)}" data-chg="vpnSubTog" data-id="${esc(s.id)}" ${s.enabled ? 'checked' : ''}></label>
        <span class="sub-name" title="${esc(s.name)}">${esc(s.name)}</span>
        ${expired ? badge('bad', 'срок истёк') : ''}
        <span class="right">${btn('vpnSubShow', 'Серверы', 'sm', { id: s.id })}${s.url ? btn('vpnUpd', 'Обновить', 'sm', { id: s.id }) : ''}${btn('vpnEdit', 'Изменить', 'sm', { id: s.id })}${btn('vpnDel', '✕', 'sm dng', { id: s.id })}</span></span>
      <span class="ts">${s.url ? esc(vpnMaskURL(s.url)) : 'текстовая подписка'} · серверов: ${s.nodes}${s.skipped ? ` · с проблемами: ${s.skipped} ⚠` : ''}</span>
      <span class="ts">обновлено: ${when(s.updated_at)}${vpnSubInfo(s) ? ' · ' + esc(vpnSubInfo(s)) : ''}</span>
      ${s.last_error ? `<span class="ts" style="color:var(--bad,#c0392b)">⚠ ${esc(s.last_error)}</span>` : ''}
    </div>`;
  }).join('');
  return `<p class="hint">Подписка — список серверов от вашего провайдера. Можно несколько сразу.</p>
    <div style="display:flex;flex-direction:column;gap:8px">${rows || '<p class="empty">Подписок пока нет — добавьте первую выше</p>'}</div>
    <div class="row2" style="margin-top:10px">${field('Автообновление подписок', sel('vpnAuto', [['', 'выключено'], ['6h', 'каждые 6 часов'], ['12h', 'каждые 12 часов'], ['24h', 'раз в сутки']], st.auto_update || '', 'vpnAutoChg'))}</div>
    <p class="hint">Программа сама обновляет включённые подписки со ссылкой. Текстовые не обновляются — их меняют вручную.</p>`;
}

// Countries are blocks (1.3.1): tiles flow left to right and wrap; a
// click opens that country's servers in a panel under the row. sel:
// undefined = auto (the active server's country, else the first one),
// null = collapsed, a country code, or 'bad' for the problems block.
function vpnPlural(n, forms) { return forms[n % 10 === 1 && n % 100 !== 11 ? 0 : (n % 10 >= 2 && n % 10 <= 4 && (n % 100 < 10 || n % 100 >= 20) ? 1 : 2)]; }

// The selection vpnNodesHTML actually rendered (after auto-resolution),
// so a click on the auto-opened tile collapses it instead of re-picking it.
let vpnResolvedSel = null;
const VPN_NODE_BATCH = 60;
let vpnNodeLimit = VPN_NODE_BATCH, vpnSubscriptionFilter = '', vpnNodeQuery = '';

function vpnNodesHTML(st, sel) {
  const subs=st.subs||[];
  if(vpnSubscriptionFilter && !subs.some(s=>s.id===vpnSubscriptionFilter)) vpnSubscriptionFilter='';
  return `<div class="zm-vpn-filter"><label class="field"><span>Подписка</span>${selControlSubscription(subs)}</label><label class="field"><span>Поиск сервера</span><input type="search" id="vpnNodeSearch" data-live="vpn-node-search" value="${esc(vpnNodeQuery)}" placeholder="Название или страна"></label></div><p class="hint">Фильтр меняет только список серверов. Автовыбор использует все включённые подписки.</p>
    <div class="zm-row vpn-node-actions" style="margin-bottom:12px"><button class="btn sm ${!st.active_label ? 'on' : ''}" data-act="vpnAuto">Автовыбор${st.best_delay ? ` · ${st.best_delay} мс` : ''}</button>
    <span class="muted">${st.active_label ? 'Сейчас выбран сервер вручную' : 'Панель сама держит самый быстрый живой сервер'}</span>
    <button class="btn sm vpn-ping-action" data-act="vpnPing" ${ZM.pages.vpn?.pingRunning?'disabled':''}>${ZM.pages.vpn?.pingRunning?'Проверяю…':'Проверить задержку'}</button></div><div id="vpnNodeResults">${vpnNodesResults(st,sel)}</div>`;
}
function selControlSubscription(subs) {
  return sel('vpnSubscriptionFilter',[['','Все подписки'],...subs.map(s=>[s.id,s.name+(s.enabled?'':' · выключена')])],vpnSubscriptionFilter,'vpnSubscriptionFilter');
}
function vpnNodesResults(st, sel) {
  const q=vpnNodeQuery.trim().toLocaleLowerCase();
  const nodes=(st.nodes||[]).filter(n=>(!vpnSubscriptionFilter||n.sub_id===vpnSubscriptionFilter)&&(!q||[n.name,n.country?.name,n.sub].some(v=>String(v||'').toLocaleLowerCase().includes(q))));
  const good = nodes.filter(n => !n.bad), bad = nodes.filter(n => n.bad);
  if (!nodes.length) return '<p class="empty">Нет серверов по выбранным условиям</p>';
  const byCountry = Object.create(null);
  for (const n of good) {
    const country=n.country||{code:'',name:'Неизвестная страна',flag:''};
    const key = country.code || '';
    (byCountry[key] = byCountry[key] || { c: country, list: [] }).list.push(n);
  }
  const groups = Object.values(byCountry).sort((a, b) =>
    (a.c.code === '' ? 1 : 0) - (b.c.code === '' ? 1 : 0) || a.c.name.localeCompare(b.c.name, 'ru'));
  const cmp = (a, b) => {
    const da = a.pinged && a.delay > 0 ? a.delay : (a.pinged ? 1e9 : 1e8);
    const db = b.pinged && b.delay > 0 ? b.delay : (b.pinged ? 1e9 : 1e8);
    return da - db || a.name.localeCompare(b.name, 'ru');
  };
  for (const g of groups) g.list.sort(cmp);
  if (sel !== undefined && sel !== null && sel !== 'bad' && !groups.some(g=>g.c.code===sel)) sel=undefined;
  if(sel==='bad'&&!bad.length)sel=undefined;
  if (sel === undefined) {
    const act = groups.find(g => g.list.some(n => n.active));
    sel = act ? act.c.code : (groups.length ? groups[0].c.code : (bad.length ? 'bad' : null));
  }
  vpnResolvedSel = sel;
  let h = '';
  h += '<div class="vpn-tiles">';
  for (const g of groups) {
    const alive = g.list.filter(n => n.pinged && n.delay > 0);
    const best = alive.length ? Math.min(...alive.map(n => n.delay)) : 0;
    const anyPinged = g.list.some(n => n.pinged);
    let meta = `${g.list.length} ${vpnPlural(g.list.length, ['сервер', 'сервера', 'серверов'])}`;
    if (best) meta += ` · от ${best} мс`;
    else if (anyPinged) meta += ' · <span class="dead">не отвечает</span>';
    if (g.list.some(n => n.active)) meta += ' · <b>сейчас этот</b>';
    h += `<button class="vpn-tile ${sel === g.c.code ? 'on' : ''}" data-act="vpnCountry" data-cc="${esc(g.c.code)}">
      <span class="vt-flag">${vpnCountryFlag(g.c)}</span><span class="vt-name">${esc(g.c.name)}</span><span class="vt-meta">${meta}</span></button>`;
  }
  if (bad.length) {
    h += `<button class="vpn-tile ${sel === 'bad' ? 'on' : ''}" data-act="vpnCountry" data-cc="bad">
      <span class="vt-flag">⚠</span><span class="vt-name">С проблемами</span><span class="vt-meta">${bad.length} ${vpnPlural(bad.length, ['сервер', 'сервера', 'серверов'])} не ${vpnPlural(bad.length, ['работает', 'работают', 'работают'])}</span></button>`;
  }
  h += '</div>';
  const g = groups.find(x => x.c.code === sel);
  if (g) {
    h += `<div class="grid-btns" style="margin-top:10px">${g.list.slice(0,vpnNodeLimit).map(n => {
      let d = '';
      if (n.pinged) d = n.delay > 0 ? ` <span class="muted">${n.delay} мс</span>` : ' <span style="color:var(--bad,#c0392b)">не отвечает</span>';
      return `<button class="btn sm ${n.active ? 'on' : ''}" data-act="vpnPick" data-cfg="${esc(n.cfg)}" title="${esc(n.sub)}">${esc(n.name)}${d}</button>`;
    }).join('')}</div>` + vpnNodeMore(g.list.length);
  } else if (sel === 'bad' && bad.length) {
    h += `<div style="margin-top:10px">${bad.slice(0,vpnNodeLimit).map(n => `<div class="zm-row"><span>${vpnCountryFlag(n.country)} ${esc(n.name)} <span class="muted">(${esc(n.sub)})</span></span><span style="color:var(--bad,#c0392b)">${esc(n.bad)}</span></div>`).join('')}</div>` + vpnNodeMore(bad.length);
  }
  return h;
}
function vpnNodeMore(total) {
  return total>vpnNodeLimit?`<button class="btn sm zm-list-more" data-act="vpnNodeMore">Показать ещё ${Math.min(VPN_NODE_BATCH,total-vpnNodeLimit)} · осталось ${total-vpnNodeLimit}</button>`:'';
}
function vpnRefreshNodeResults(page) {
  const e=document.getElementById('vpnNodeResults');
  if(e&&page.st)e.innerHTML=vpnNodesResults(page.st,page.selCountry);
}

// Bucket editor (1.3.13): rows instead of raw textareas. Each entry
// carries an on/off switch — a switched-off entry stays in the list
// but gives no rule until switched back on, so nothing has to be
// deleted and retyped. Edits are local (vpnBkState) until «Сохранить
// и применить»; the app picker below saves immediately, as before.
let vpnBkState = null, vpnBkDirty = false;

function vpnBkInit(st) {
  const b = st.buckets || {}, o = st.buckets_off || {};
  vpnBkState = ZMRoutePresets.parseBuckets(b, o);
  vpnBkDirty = false;
}

const vpnBkPlaceholders = { vpn: 'youtube.com или openai.com', direct: 'sberbank.ru или gosuslugi.ru', zapret: 'rutracker.org или IP/CIDR' };

const VPN_RULE_BATCH = 32;
const vpnRuleLimits = new Map();
const vpnRuleOpen = new Map();
function vpnRuleRow(b,e,i) {
  return `<div class="zm-row"${e.on ? '' : ' style="opacity:.55"'}>
      <span class="mono" style="word-break:break-all">${esc(routeDisplayName(e.text))}</span>
      <span class="right" style="display:inline-flex;gap:6px;align-items:center">
        <label class="switch" title="${e.on ? 'Включено' : 'Выключено'}"><input type="checkbox" data-chg="vpnBkTog" data-bucket="${b}" data-i="${i}" ${e.on ? 'checked' : ''}><i></i></label>
        <button class="btn sm" data-act="routeAliasOpen" data-bucket="${b}" data-i="${i}" title="Изменить название">✎</button>${btn('vpnBkDel', '✕', 'sm dng', { bucket: b, i })}
      </span></div>`;
}
function vpnRuleBody(b,g,limit) {
  return g.entries.slice(0,limit).map(({entry,i})=>simpleRouteRow(b,entry,i,'vpn')).join('')+
    (g.entries.length>limit?`<button class="btn sm zm-list-more" data-act="vpnRuleMore" data-bucket="${esc(b)}" data-group="${esc(g.id)}">Показать ещё ${Math.min(VPN_RULE_BATCH,g.entries.length-limit)} · осталось ${g.entries.length-limit}</button>`:'');
}
function vpnRuleGroups(b) {
  const groups=orderedRouteCategories(b,routeCategoryGroups(vpnBkState[b]));
  return groups.map((g,i)=>{
    const key=b+':'+g.id, open=vpnRuleOpen.has(key)?vpnRuleOpen.get(key):i===0;
    return `<details class="zm-disclosure zm-route-category" data-route-category="${esc(g.id)}" data-vpn-rule-group="${esc(g.id)}" data-category-order-id="${esc(g.id)}" data-category-order-scope="${esc(b)}" data-bucket="${esc(b)}" ${open?'open':''}>${routeCategoryHeader(g.title,g.entries.length,b,g.id,i,groups.length)}<div class="zm-route-category-body">${vpnRuleBody(b,g,vpnRuleLimits.get(key)||VPN_RULE_BATCH)}</div></details>`;
  }).join('');
}
function vpnRememberRuleGroups() {
  document.querySelectorAll('#vpnBuckets [data-vpn-rule-group]').forEach(d=>vpnRuleOpen.set(d.dataset.bucket+':'+d.dataset.vpnRuleGroup,d.open));
}
function vpnBkEditor(b) {
  const rows=vpnRuleGroups(b);
  return `<header><span class="zm-simple-lane-icon">${ZMRoutePresets.icon(simpleLaneMeta[b].icon)}</span><div><h3>${simpleLaneMeta[b].title}</h3></div><span class="zm-simple-count">${vpnBkState[b].length}</span></header><div class="field">
    <div class="zm-simple-lane-entries">${rows || '<div class="zm-simple-empty">Пока пусто</div>'}</div>
    <div style="display:flex;gap:6px"><input type="text" id="bkAdd-${b}" placeholder="${vpnBkPlaceholders[b]}" style="flex:1">${btn('vpnBkAdd', 'Добавить', 'sm', { bucket: b })}</div>
    <div>${b==='zapret' ? '<p class="hint">Zapret не выбирает трафик по имени процесса.</p>' : btn('vpnPickApp', '＋ Программа…', 'sm', { bucket: b })}</div></div>`;
}

function vpnBkPayload() {
  return ZMRoutePresets.serializeBuckets(vpnBkState);
}

function vpnBkSave(mode) {
  vpnBkDirty = false;
  ZM.call('vpn_buckets', vpnBkPayload(), { title: 'Маршрутизация', mode });
}

function vpnBkRerender(st) {
  const e = document.getElementById('vpnBuckets');
  if (e && vpnBkState) { vpnRememberRuleGroups(); e.innerHTML = vpnBucketsHTML(st); }
}

function vpnBucketsHTML(st) {
  if (!vpnBkState) vpnBkInit(st);
  let h = '';
  if (st.bucket_warnings && st.bucket_warnings.length) h += notice('warn', st.bucket_warnings.map(esc).join('<br>'));
  if ((vpnBkState.zapret || []).some(e => e.on && /\.exe$/i.test(e.text))) h += notice('warn', 'В списке Zapret есть старые правила .exe. Winws не умеет выбирать отдельную программу; перенесите правило в VPN или «Напрямую».');
  if ((vpnBkState.direct || []).some(e => e.on && /\.exe$/i.test(e.text))) h += notice('warn', 'Прямое правило процесса действует в управляемом Mihomo, но winws не может гарантировать исключение по имени. Защитная проверка Zapret остаётся включённой.');
  h += `<p class="hint">По одному сайту или программе в строке. Если сайт попал в два списка, работает верхний. Выключатель справа отключает строку, не удаляя её: выключенная не работает, пока не включите обратно. Всё, что не попало ни в один список, идёт по <b>режиму трафика</b> выше. При сохранении движок перезапустится на несколько секунд.</p>
    <div class="zm-simple-lanes">
      ${['zapret','vpn','direct'].map(b=>`<section class="zm-simple-lane" data-route-lane="${b}">${vpnBkEditor(b)}</section>`).join('')}
    </div>
    <div id="appPicker"></div>
    ${routeAddActionsHTML()}
    <div class="zm-actions">${btn('vpnBucketsSave', 'Сохранить и применить', 'pri')}</div>`;
  const fn = (st.foreign && st.foreign.names) || [];
  if (fn.length) h += `<p class="hint">Другие VPN на этом компьютере — всегда напрямую (автоматически): ${fn.map(esc).join(', ')}. Их трафик не попадает в наш туннель.</p>`;
  h += tog('vpnForeignOff', 'Не исключать другие VPN автоматически', 'Выключите, только если другой VPN должен ходить через наш туннель', st.foreign_off, 'vpnForeignOffChg');
  return h;
}

// ---- app picker (1.3.6): one shared panel under the buckets ---------
// A click toggles the program's exe entry in the target bucket's
// editor state and saves through the same vpn_buckets call as the
// «Сохранить и применить» button.

const vpnBucketNames = { vpn: 'Через VPN', direct: 'Напрямую', zapret: 'Через Zapret' };
let vpnAppsCache = null, vpnPickerBucket = null;

function appPickerHTML() {
  if (!vpnPickerBucket || !vpnAppsCache || !vpnBkState) return '';
  const target = vpnPickerBucket;
  const rowHTML = (exe, title, sub, running) => {
    const key = ZMRoutePresets.normalizeDomain(exe);
    const member = b => key && vpnBkState[b].find(e=>ZMRoutePresets.normalizeDomain(e.text) === key);
    const here = member(target);
    const other = Object.keys(vpnBucketNames).filter(b=>b!==target && member(b));
    return `<div class="zm-row app-row" data-search="${esc((title + ' ' + exe).toLowerCase())}">
      <span>${running ? '🟢 ' : ''}<b>${esc(title)}</b> <span class="muted mono">${esc(exe)}</span>${sub ? `<div class="muted" style="font-size:12px">${esc(sub)}</div>` : ''}</span>
      <span class="right">${other.length ? `<span class="muted">уже в списке ${other.map(b=>'«'+vpnBucketNames[b]+'»').join(', ')}</span>` : ''} ${exe
        ? btn('vpnAppToggle', here ? (here.on ? '✓ В списке' : 'В списке · выключено') : 'Добавить', here ? 'sm on' : 'sm', { exe, bucket: target })
        : '<span class="muted">путь не найден</span>'}</span></div>`;
  };
  const run = (vpnAppsCache.running || []).map(a => rowHTML(a.exe, a.exe, a.path || '', true)).join('');
  const inst = (vpnAppsCache.installed || []).map(a => rowHTML(a.exe || '', a.name, '', false)).join('');
  return `<div class="card" style="margin-top:10px"><div class="zm-row"><b>Программа → «${vpnBucketNames[target]}»</b><span class="right">${btn('vpnPickClose', 'Закрыть', 'sm')}</span></div>
    <input type="text" id="appSearch" placeholder="Поиск программы…" style="width:100%;margin:8px 0">
    <b>Сейчас запущены</b><div>${run || '<p class="empty">Ничего не найдено</p>'}</div>
    <b>Установленные</b><div>${inst || '<p class="empty">Ничего не найдено</p>'}</div>
    <p class="hint">Правило работает по имени программы (telegram.exe), без пути. Все файлы с одинаковым именем считаются одним процессом; реальный трафик здесь не проверяется.</p></div>`;
}

function vpnTechHTML(st) {
  const rows = (st.subs || []).map(s => row(esc(s.name),
    `${s.url ? 'по ссылке · ' + esc(vpnMaskURL(s.url)) : 'текст'} · формат: ${esc(s.kind || '—')} · серверов: ${s.nodes}, с проблемами: ${s.skipped}`)).join('');
  return `<details><summary style="cursor:pointer"><b>Показать технические детали</b></summary>
    <div style="margin-top:8px">${rows || '<p class="empty">Подписок нет</p>'}
    <p class="hint">Серверы подписок встроены в общий конфиг mihomo группами «VPN» и «VPN · авто». Сырой конфиг и журнал движка — на странице Mixomo и в «Серверы и группы» ниже.</p></div></details>`;
}

// Traffic mode (1.3.9): one three-way switch for everything the
// bucket lists below do not claim. The tiles say in plain words what
// each mode does to Zapret, because the switch moves it too.
function vpnModeHTML(st) {
  const modes = [
    ['vpn', 'Только VPN', 'Остальной трафик идёт через выбранный сервер VPN. В управляемой конфигурации fake-IP активные домены и IP списка «Через Zapret» идут напрямую; «Напрямую» исключает их из обработки.'],
    ['direct', 'Напрямую', 'Весь трафик идёт напрямую. Списки VPN и Zapret сохраняются и временно не применяются.'],
    ['zapret', 'Только Zapret', 'Всё, что не в списках ниже, идёт напрямую с Zapret. В управляемой конфигурации fake-IP явные домены и IP «Через Zapret» имеют приоритет над VPN, а «Напрямую» исключает обработку.'],
  ];
  const cur = st.traffic_mode || '';
  let h = '<div class="vpn-tiles">';
  for (const [id, name, desc] of modes) {
    h += `<button class="vpn-tile ${cur === id ? 'on' : ''}" data-act="vpnMode" data-mode="${id}"><span class="vt-name">${name}</span><span class="vt-meta">${desc}</span></button>`;
  }
  h += '</div>';
  if (!cur) h += '<p class="hint">Режим ещё не выбран: сейчас всё, что не в списках ниже, идёт напрямую, а Zapret — как включён на его странице.</p>';
  else if (cur === 'vpn' && !st.enabled) h += notice('warn', 'Режим «Только VPN» выбран, но VPN сейчас выключен — управляемые VPN-маршруты могут блокироваться (REJECT).');
  else if (cur === 'vpn' && !(st.nodes || []).some(n => !n.bad)) h += notice('warn', 'Режим «Только VPN» выбран, но рабочих серверов нет — управляемые VPN-маршруты блокируются (REJECT).');
  else if (cur === 'zapret' && !st.zapret_on) h += notice('warn', 'Режим «Только Zapret» выбран, но Zapret сейчас не работает — проверьте страницу Zapret.');
  return h;
}

function vpnSimpleModeHTML(st) {
  const modes = [
    ['vpn', 'Через VPN', 'Остальной трафик пойдёт через сервер.'],
    ['zapret', 'Через Zapret', 'Остальной трафик пойдёт напрямую с защитой сайтов.'],
    ['direct', 'Напрямую', 'Без VPN и защиты Zapret.'],
  ];
  const current = st.traffic_mode || '';
  const invalidServer = (st.nodes || []).some(n => n.bad === 'неверный адрес сервера');
  return `<div class="zm-simple-mode-choices">${modes.map(([id, title, desc]) => `<button class="zm-simple-mode-choice ${current === id ? 'on' : ''}" data-act="vpnMode" data-mode="${id}"><b>${title}</b><span>${desc}</span></button>`).join('')}</div>
    ${invalidServer ? notice('warn', 'В подписке найден сервер с неправильным адресом. Он пропущен; обновите подписку или исправьте её в дополнительных настройках.') : ''}
    ${current === 'vpn' && (!st.enabled || !(st.nodes || []).some(n => !n.bad)) ? notice('warn', 'VPN сейчас выключен или в подписках нет рабочего сервера. Управляемые VPN-маршруты могут блокироваться (REJECT).') : ''}`;
}

function vpnSimpleStatusLine(st) {
  if (st.traffic_mode === 'direct') return 'Режим напрямую — VPN не используется.';
  if (st.direct_all) return 'Включён режим «Всё напрямую», поэтому VPN не работает.';
  if (st.mixomo_on) return 'Сейчас используется другое VPN-подключение.';
  if (!st.enabled) return 'VPN выключен. Включите переключатель выше.';
  if (st.selection_lost) return 'Выбранный раньше сервер недоступен. Панель переключилась на автовыбор.';
  if (!(st.nodes || []).some(n => !n.bad)) return 'Нет рабочего сервера. Откройте список ниже и обновите подписку.';
  if (!st.running || !st.ready) return 'VPN подключается. Подождите несколько секунд.';
  return st.active_label ? `Подключён сервер: ${esc(st.active_label)}.` : 'VPN подключён. Сервер выбирается автоматически.';
}

function vpnSummaryBadge(st) {
  const state = routeFlowStates(st).vpn;
  return badge(state.kind,state.label);
}
function vpnRefreshSummary(st) {
  const set = (selector,html) => {
    const el = document.querySelector(selector);
    if (el && el.innerHTML !== html) el.innerHTML = html;
    return el;
  };
  const notices=vpnSummaryNotices(st);
  const noticesEl=set('[data-vpn-status-notices]',notices);
  if(noticesEl)noticesEl.hidden=!notices;
  set('[data-vpn-status-badge]',vpnSummaryBadge(st));
  set('[data-vpn-status-copy]',st ? (ZM.uiMode==='simple' ? vpnSimpleStatusLine(st) : vpnStatusLine(st)) : 'Состояние недоступно');
  set('[data-vpn-server-name]',st ? esc(st.active_label || (st.enabled ? 'Автовыбор сервера' : 'VPN выключен')) : 'Состояние недоступно');
  set('[data-vpn-server-hint]',st ? (st.best_delay ? `Лучший отклик: ${st.best_delay} мс.` : 'Список серверов и выбор страны находятся ниже.') : 'Дождитесь обновления состояния.');
  const toggle = document.getElementById('vpnOn');
  if (st && toggle && !toggle.disabled && document.activeElement!==toggle) toggle.checked=!!st.enabled;
}
ZM.page('vpn', {
  title: 'VPN',
  noAutoRefresh: true,
  dot: d => d && d.routing && d.routing.config && d.routing.config.vpn && d.routing.config.vpn.enabled
    ? (d.routing.ready ? 'ok' : d.routing.running ? 'warn' : 'bad') : '',
  async render() {
    // A failed full render leaves no controls for a partial update to repair.
    this.cancelStatusReads();
    const request = this.renderRequest = {controller:typeof AbortController==='function' ? new AbortController() : null};
    this.renderRetry = false;
    this.statusRetry = false;
    let st;
    try {
      st = await ZM.api('vpn_status',{}, {signal:request.controller?.signal});
    } catch (e) {
      if (ZM.cur !== 'vpn' || this.renderRequest !== request) return;
      this.renderRetry = true;
      throw e;
    }
    if (ZM.cur !== 'vpn' || this.renderRequest !== request) return;
    this.st = st;
    vpnBkState = null; vpnPickerBucket = null; vpnRuleLimits.clear(); vpnRuleOpen.clear(); // fresh editor state per visit
    this.selCountry = undefined; vpnNodeLimit = VPN_NODE_BATCH;
    if (ZM.uiMode === 'simple') return this.renderSimple(st);
    let h = `<div id="vpnTop">${vpnTopHTML(st)}</div>`;
    h += card('Добавить подписку', `
      <p class="hint">Вставьте ссылку на подписку или её текст целиком — панель сама поймёт формат (Clash, base64 или список ссылок vless / vmess / trojan / ss / hysteria2 / tuic).</p>
      <textarea class="mono" id="vpnNew" style="min-height:64px" placeholder="https://… или текст подписки"></textarea>
      <div class="zm-actions">${btn('vpnAdd', 'Добавить', 'pri')}</div>`);
    h += card('Мои подписки', `<div id="vpnSubs">${vpnSubsHTML(st)}</div>`);
    h += card('Серверы', `<div id="vpnNodes">${vpnNodesHTML(st, this.selCountry)}</div>`);
    h += card('Куда что идёт', `<div id="vpnRouteFlow">${routeFlowOverview(st)}</div><div id="vpnBuckets">${vpnBucketsHTML(st)}</div>`);
    h += explainCard();
    h += card('Технические детали', vpnTechHTML(st));
    h += serversCard();
    return h;
  },
  renderSimple(st) {
    if (!st.installed) return card('VPN', `<p>VPN помогает подключаться к интернету через выбранный сервер.</p>${btn('rtInstall', 'Подготовить VPN', 'pri')}`);
    const more = `<details class="zm-simple-more" data-simple-advanced ${this.simpleAdvancedOpen ? 'open' : ''}>
      <summary>Подписки, серверы и точные правила</summary>
      <div class="zm-simple-more-body">
        ${card('Добавить подписку', `<p class="hint">Вставьте ссылку, которую выдал ваш VPN-провайдер.</p><textarea class="mono" id="vpnNew" style="min-height:64px" placeholder="Ссылка от VPN-провайдера"></textarea><div class="zm-actions">${btn('vpnAdd', 'Добавить подписку', 'pri')}</div>`)}
        ${card('Мои подписки', `<div id="vpnSubs">${vpnSubsHTML(st)}</div>`)}
        ${card('Выбор сервера', `<div id="vpnNodes">${vpnNodesHTML(st, this.selCountry)}</div>`)}
        ${card('Сведения о подключении', vpnTechHTML(st))}${serversCard()}
      </div>
    </details>`;
    return `<div class="zm-simple-feature-page">
      <div class="vpn-summary-stack">
      ${card(`${ZMRoutePresets.icon('vpn')}Подключение VPN`, `${tog('vpnOn', 'Использовать VPN', 'Включает подключение через выбранный сервер.', st.enabled, 'vpnOnOff')}
        <p class="zm-simple-status-copy" data-vpn-status-copy>${vpnSimpleStatusLine(st)}</p>`, `<span data-vpn-status-badge>${vpnSummaryBadge(st)}</span>`)}
      ${card(`${ZMRoutePresets.icon('vpn')}Текущий сервер`, `<p class="zm-simple-server-name" data-vpn-server-name>${esc(st.active_label || (st.enabled ? 'Автовыбор сервера' : 'VPN выключен'))}</p>
        <p class="hint" data-vpn-server-hint>${st.best_delay ? `Лучший отклик: ${st.best_delay} мс.` : 'Список серверов и выбор страны находятся ниже.'}</p>
        <button class="btn" data-act="simpleVpnOpenDetails">${ZMRoutePresets.icon('vpn')} Выбрать сервер</button>`)}
      </div>
      <section class="vpn-flow-card">${card('Схема маршрутов', `<div id="vpnRouteFlow">${routeFlowOverview(st)}</div>`)}</section>
      ${card('Маршруты сайтов и программ', `<div id="vpnBuckets">${vpnBucketsHTML(st)}</div>`)}
      ${more}
    </div>`;
  },
  placeEntry(from,index,to,at,after=false) {
    if(!vpnBkState?.[from]?.[index]||!Object.hasOwn(simpleLaneMeta,to))return;
    if(to==='zapret'&&/\.exe$/i.test(vpnBkState[from][index].text)){
      ZM.toast('Для приложения выберите VPN или прямой маршрут','err');return;
    }
    if(from===to && (at===null||at===index))return;
    const next=ZMRoutePresets.placeEntry(vpnBkState,from,index,to,at,after);
    if(!next)return;
    vpnBkState=next;vpnBkDirty=true;vpnBkRerender(this.st);
  },
  focusEntry(bucket,text) {
    const index=vpnBkState?.[bucket]?.findIndex(e=>routeKey(e.text)===routeKey(text));
    if(index==null||index<0)return false;
    const group=routeCategoryGroups(vpnBkState[bucket]).find(g=>g.entries.some(e=>e.i===index));
    const details=group && Array.from(document.querySelectorAll('#vpnBuckets [data-vpn-rule-group]')).find(d=>d.dataset.bucket===bucket&&d.dataset.vpnRuleGroup===group.id);
    if(!details)return false;
    const key=bucket+':'+group.id, body=details.querySelector('.zm-route-category-body');
    const limit=Math.max(vpnRuleLimits.get(key)||VPN_RULE_BATCH,group.entries.findIndex(e=>e.i===index)+1);
    vpnRuleLimits.set(key,limit);vpnRuleOpen.set(key,true);details.open=true;
    return focusRouteHandle(body,index,()=>vpnRuleBody(bucket,group,limit));
  },
  mounted(el) {
    const buckets=el.querySelector('#vpnBuckets');
    if(buckets&&!buckets.dataset.dragBound){bindRouteDrag(buckets,this);buckets.dataset.dragBound='1';}
    const more = el.querySelector('[data-simple-advanced]');
    if (more) more.addEventListener('toggle', () => { this.simpleAdvancedOpen = more.open; });
  },
  cancelStatusReads() {
    for (const key of ['flowRequest','updateRequest','renderRequest']) {
      const request=this[key]; this[key]=null; request?.controller?.abort();
    }
  },
  unmounted() { this.cancelStatusReads(); },
  live() {
    if (this.renderRetry) return ZM.render();
    if (this.statusRetry && ZM.uiMode !== 'simple') return this.update();
    const box = document.getElementById('vpnRouteFlow');
    if (!box || this.flowRequest || this.updateRequest) return;
    const nav=ZM.navigationEpoch, render=ZM.renderEpoch;
    const request=this.flowRequest={controller:typeof AbortController==='function' ? new AbortController() : null};
    const current=()=>this.flowRequest===request && ZM.cur==='vpn' && ZM.navigationEpoch===nav && ZM.renderEpoch===render && document.getElementById('vpnRouteFlow')===box;
    return ZM.api('vpn_status',{}, {signal:request.controller?.signal}).then(st=>{
      if(!current())return;
      this.st=st;
      vpnRefreshSummary(st);
      box.innerHTML=routeFlowOverview(st);
    }).catch(()=>{
      if(!current())return;
      vpnRefreshSummary(null);
      box.innerHTML=routeFlowOverview(null);
    }).finally(()=>{if(this.flowRequest===request)this.flowRequest=null;});
  },
  async update() {
    if (this.renderRetry || ZM.uiMode === 'simple') { await ZM.render(); return; }
    if (!this.st) return;
    this.statusRetry = false;
    const oldFlow=this.flowRequest;this.flowRequest=null;oldFlow?.controller?.abort();
    this.updateRequest?.controller?.abort();
    const nav=ZM.navigationEpoch,render=ZM.renderEpoch,request=this.updateRequest={controller:typeof AbortController==='function' ? new AbortController() : null};
    const st = await ZM.api('vpn_status',{}, {signal:request.controller?.signal}).catch(() => null);
    if(this.updateRequest!==request)return;
    this.updateRequest=null;
    if(ZM.cur!=='vpn'||ZM.navigationEpoch!==nav||ZM.renderEpoch!==render)return;
    if (!st) { this.statusRetry = true; return; }
    this.st = st;
    const set = (id, html) => { const e = document.getElementById(id); if (e) e.innerHTML = html; };
    set('vpnTop', vpnTopHTML(st));
    set('vpnMode', vpnModeHTML(st));
    set('vpnRouteFlow', routeFlowOverview(st));
    set('vpnSubs', vpnSubsHTML(st));
    const nodesBox=document.getElementById('vpnNodes');
    if(nodesBox?.contains(document.activeElement)) vpnRefreshNodeResults(this);
    else set('vpnNodes', vpnNodesHTML(st, this.selCountry));
    const bw = document.getElementById('vpnBuckets');
    if (bw && !vpnBkDirty && !vpnPickerBucket && !bw.contains(document.activeElement)) { vpnRememberRuleGroups(); vpnBkState = null; bw.innerHTML = vpnBucketsHTML(st); }
  },
  act: Object.assign({}, rtActs, {
    ...Object.fromEntries(['simplePresetOpen','simpleCustomFromPreset','simpleCustomOpen','simpleCustomApply','simplePresetApply','simplePresetGroup','simplePresetItemToggle','simplePresetDomain','simplePresetRouteChange','simplePresetMore','simplePresetDomainMore','simplePresetInfo'].map(name=>[name,(...args)=>ZM.pages.simple.act[name].apply(ZM.pages.simple,args)])),
    simpleVpnOpenDetails() { this.simpleAdvancedOpen = true; const d = document.querySelector('#page [data-simple-advanced]'); if (d) { d.open = true; d.scrollIntoView({ behavior: typeof matchMedia==='function' && matchMedia('(prefers-reduced-motion: reduce)').matches?'auto':'smooth', block: 'center' }); } },
    vpnOnOff(b) {
      const on = b.checked;
      const opts = ZM.uiMode === 'simple' ? {
        title: 'VPN', mode: 'silent', busy: b,
        onFailure: async () => {
          const current = await ZM.api('vpn_status').catch(() => null);
          if (!current || current.enabled !== on) return false;
          ZM.toast('Настройка сохранена, но VPN не смог примениться. Проверьте адрес сервера в подписке.', 'err');
          return true;
        },
      } : { title: 'VPN', mode: 'quiet', busy: b };
      ZM.call('vpn_enable', { on }, opts);
    },
    vpnMode(b) {
      const mode = b.dataset.mode;
      const opts = ZM.uiMode === 'simple' ? {
        title: 'Маршрут трафика', mode: 'silent',
        onFailure: async () => {
          const current = await ZM.api('vpn_status').catch(() => null);
          if (!current || current.traffic_mode !== mode) return false;
          ZM.toast('Режим сохранён, но сеть не смогла его применить. Проверьте адрес VPN-сервера в подписке.', 'err');
          return true;
        },
      } : { title: 'Режим трафика', mode: 'auto' };
      ZM.call('vpn_traffic_mode', { mode }, opts);
    },
    vpnAdd() {
      const v = val('vpnNew');
      if (!v.trim()) { ZM.toast('Вставьте ссылку или текст подписки', 'err'); return; }
      ZM.call('vpn_add', { content: v }, { title: 'Добавление подписки', mode: 'auto' });
    },
    vpnUpd(b) { ZM.call('vpn_update', { id: b.dataset.id }, { title: 'Обновление подписки', mode: 'auto' }); },
    async vpnDel(b) {
      const s = (this.st.subs || []).find(x => x.id === b.dataset.id);
      if (await ZM.confirm('Удалить подписку?', '«' + (s ? s.name : '') + '» и её серверы будут удалены.', 'Удалить', true))
        ZM.call('vpn_delete', { id: b.dataset.id }, { ok: 'Подписка удалена' });
    },
    vpnSubTog(b) { ZM.api('vpn_sub_toggle', { id: b.dataset.id, on: b.checked }).then(() => this.update()).catch(e => ZM.toast(e.message, 'err')); },
    vpnAutoChg(b) { ZM.api('vpn_auto', { value: b.value }).then(() => ZM.toast('Автообновление: ' + (b.value ? 'включено' : 'выключено'), 'ok')).catch(e => ZM.toast(e.message, 'err')); },
    vpnSubShow(b) {
      const select=document.getElementById('vpnSubscriptionFilter');
      if(!select)return;
      select.value=b.dataset.id;select.dispatchEvent(new Event('change',{bubbles:true}));
      const box=document.getElementById('vpnNodes');
      box?.scrollIntoView({block:'start',behavior:typeof matchMedia==='function'&&matchMedia('(prefers-reduced-motion: reduce)').matches?'auto':'smooth'});
    },
    vpnSubscriptionFilter(b) {
      vpnSubscriptionFilter=b.value;
      vpnNodeLimit=VPN_NODE_BATCH;this.selCountry=undefined;
      vpnRefreshNodeResults(this);
    },
    vpnNodeSearch(b) {
      vpnNodeQuery=b.value;
      vpnNodeLimit=VPN_NODE_BATCH;this.selCountry=undefined;
      vpnRefreshNodeResults(this);
    },
    vpnCountry(b) {
      const cc=b.dataset.cc,cur=this.selCountry===undefined?vpnResolvedSel:this.selCountry;
      this.selCountry=cur===cc?null:cc;vpnNodeLimit=VPN_NODE_BATCH;
      vpnRefreshNodeResults(this);
    },
    vpnNodeMore() {
      vpnNodeLimit+=VPN_NODE_BATCH;vpnRefreshNodeResults(this);
    },
    async vpnEdit(b) {
      const s = (this.st.subs || []).find(x => x.id === b.dataset.id);
      if (!s) return;
      let src = '';
      if (!s.url) { const r = await ZM.api('vpn_source', { id: s.id }).catch(() => ({ content: '' })); src = r.content || ''; }
      const d = ZM.modal(`<h3>Подписка «${esc(s.name)}»</h3>
        ${field('Название', `<input type="text" id="eName" value="${esc(s.name)}">`)}
        ${s.url
          ? field('Ссылка на подписку', `<input type="text" id="eUrl" class="mono" value="${esc(s.url)}">`)
          : field('Текст подписки', `<textarea class="mono" id="eSrc" style="min-height:160px">${esc(src)}</textarea>`)}
        <div class="zm-actions"><button class="btn" data-x="no">Отмена</button><button class="btn pri" data-x="yes">Сохранить</button></div>`);
      d.addEventListener('click', e => {
        const a = e.target.dataset.x; if (!a) return;
        if (a === 'no') return ZM.closeModal();
        const args = { id: s.id, name: val('eName'), url: s.url ? val('eUrl') : '', content: s.url ? '' : val('eSrc') };
        ZM.closeModal();
        ZM.call('vpn_edit', args, { title: 'Изменение подписки', mode: 'auto' });
      });
    },
    async vpnPing(b) {
      if (this.pingRunning) return;
      this.pingRunning = true;
      const old = b.innerHTML, nav = ZM.navigationEpoch;
      b.disabled = true; b.innerHTML = '<span class="spin"></span> Проверяю…';
      try {
        const {job} = await ZM.api('vpn_ping_start');
        for (;;) {
          const [jobState, st] = await Promise.all([
            ZM.api('job_status', {job}),
            ZM.api('vpn_status').catch(() => null)
          ]);
          if (ZM.cur === 'vpn' && ZM.navigationEpoch === nav && st) {
            this.st = st;
            vpnRefreshNodeResults(this);
          }
          if (!jobState.running) {
            if (jobState.failed) throw Error(jobState.error || 'Проверка не завершена');
            break;
          }
          if (ZM.cur !== 'vpn' || ZM.navigationEpoch !== nav) break;
          await new Promise(resolve => setTimeout(resolve, 750));
        }
      } catch (e) { ZM.toast(e.message, 'err'); }
      finally {
        this.pingRunning = false;
        const current = document.querySelector('.vpn-ping-action');
        if (current) { current.disabled = false; current.textContent = 'Проверить задержку'; }
      }
    },
    async vpnPick(b) {
      try { await ZM.api('vpn_select', { cfg: b.dataset.cfg }); ZM.toast('Выбран сервер: ' + b.textContent.trim(), 'ok'); }
      catch (e) { ZM.toast(e.message, 'err'); }
      await this.update();
    },
    async vpnAuto() {
      try { await ZM.api('vpn_select', { cfg: '' }); ZM.toast('Включён автовыбор', 'ok'); }
      catch (e) { ZM.toast(e.message, 'err'); }
      await this.update();
    },
    vpnRuleMore(el) {
      const b=el.dataset.bucket,id=el.dataset.group,key=b+':'+id;
      const group=routeCategoryGroups(vpnBkState[b]).find(g=>g.id===id);
      if(!group)return;
      const limit=(vpnRuleLimits.get(key)||VPN_RULE_BATCH)+VPN_RULE_BATCH;
      vpnRuleLimits.set(key,limit);el.parentElement.innerHTML=vpnRuleBody(b,group,limit);
    },
    vpnBucketsSave() { vpnBkSave('auto'); },
    vpnRouteToggle(b) {
      const entry=vpnBkState?.[b.dataset.bucket]?.[+b.dataset.i];
      if(entry){entry.on=!entry.on;vpnBkDirty=true;vpnBkRerender(this.st);}
    },
    vpnRouteDelete(b) { this.act.vpnBkDel.call(this,b); },
    vpnRouteChange(b) { this.placeEntry(b.dataset.bucket,+b.dataset.i,b.value,null); },
    vpnBkTog(b) {
      const e = vpnBkState && vpnBkState[b.dataset.bucket][+b.dataset.i];
      if (e) { e.on = b.checked; vpnBkDirty = true; vpnBkRerender(this.st); }
    },
    vpnBkDel(b) {
      if (!vpnBkState) return;
      vpnBkState[b.dataset.bucket].splice(+b.dataset.i, 1);
      vpnBkDirty = true;
      vpnBkRerender(this.st);
    },
    vpnBkAdd(b) {
      const inp = document.getElementById('bkAdd-' + b.dataset.bucket);
      const v = inp ? inp.value.trim() : '';
      if (!v) { ZM.toast('Впишите сайт или программу', 'err'); return; }
      if (/\.exe$/i.test(v)) {
        if (b.dataset.bucket==='zapret') { ZM.toast('Для приложения выберите VPN или прямой маршрут','err'); return; }
        vpnBkState=ZMRoutePresets.moveDomains(vpnBkState,b.dataset.bucket,[v]);
      } else vpnBkState[b.dataset.bucket].push({ text: v, on: true });
      vpnBkDirty = true;
      vpnBkRerender(this.st);
    },
    async vpnPickApp(b) {
      if (b.dataset.bucket==='zapret') { ZM.toast('Для приложения выберите VPN или прямой маршрут','err'); return; }
      vpnPickerBucket = b.dataset.bucket;
      if (!vpnAppsCache) {
        vpnAppsCache = await ZM.api('vpn_apps').catch(() => ({ running: [], installed: [] }));
      }
      const e = document.getElementById('appPicker');
      if (e) {
        e.innerHTML = appPickerHTML();
        const s = document.getElementById('appSearch');
        if (s) s.addEventListener('input', () => {
          const q = s.value.trim().toLowerCase();
          e.querySelectorAll('.app-row').forEach(r => { r.style.display = !q || r.dataset.search.includes(q) ? '' : 'none'; });
        });
      }
    },
    vpnPickClose() {
      vpnPickerBucket = null;
      const e = document.getElementById('appPicker');
      if (e) e.innerHTML = '';
    },
    vpnAppToggle(b) {
      if (!vpnBkState) return;
      const bucket = b.dataset.bucket, list = vpnBkState[bucket];
      const exe = b.dataset.exe;
      if (!list || !/\.exe$/i.test(exe)) return;
      if (bucket==='zapret') { ZM.toast('Для приложения выберите VPN или прямой маршрут','err'); return; }
      const key = ZMRoutePresets.normalizeDomain(exe);
      const matches = e => ZMRoutePresets.normalizeDomain(e.text) === key;
      if (list.some(matches)) vpnBkState[bucket] = list.filter(e => !matches(e));
      else vpnBkState = ZMRoutePresets.moveDomains(vpnBkState, bucket, [exe]);
      vpnBkDirty = true;
      vpnBkRerender(this.st);
      const e = document.getElementById('appPicker');
      if (e) e.innerHTML = appPickerHTML();
    },
    vpnForeignOffChg(b) {
      ZM.api('vpn_foreign_off', { off: b.checked }).then(() => this.update()).catch(e => ZM.toast(e.message, 'err'));
    },
  }),
});

// The picked country block lives in the page's selCountry (see vpnCountry),
// so partial refreshes keep the user's place without any DOM tracking.
