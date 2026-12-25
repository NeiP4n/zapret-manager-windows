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
  let s = st.active_label && !st.selection_lost ? `Выбран сервер · ${esc(st.active_label)}` : 'Включён автовыбор сервера';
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
        <span class="right">${btn('vpnSubShow', 'Серверы', 'sm', { id: s.id })}${s.url ? btn('vpnUpd', 'Обновить', 'sm', { id: s.id }) : ''}${btn('vpnEdit', 'Изменить', 'sm', { id: s.id })}${uiIconButton('vpnDel', 'close', 'Удалить подписку', 'sm dng', { id: s.id })}</span></span>
      <span class="ts">${s.url ? esc(vpnMaskURL(s.url)) : 'текстовая подписка'} · серверов: ${s.nodes ?? 0}${s.skipped ? ` · с проблемами: ${s.skipped} ⚠` : ''}</span>
      <span class="ts">обновлено: ${when(s.updated_at)}${vpnSubInfo(s) ? ' · ' + esc(vpnSubInfo(s)) : ''}</span>
      ${s.last_error ? `<span class="ts" style="color:var(--bad,#c0392b)">⚠ ${esc(s.last_error)}</span>` : ''}
    </div>`;
  }).join('');
  return `<p class="hint">Подписка — список серверов от вашего провайдера. Можно несколько сразу.</p>
    <div style="display:flex;flex-direction:column;gap:8px">${rows || '<p class="empty">Подписок пока нет — воспользуйтесь формой «Добавить подписку»</p>'}</div>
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
let vpnNodeLimit = VPN_NODE_BATCH, vpnSubscriptionFilter = '', vpnNodeQuery = '', vpnNodeSort = 'country';

function vpnNodesHTML(st, sel) {
  const subs=st.subs||[];
  if(vpnSubscriptionFilter && !subs.some(s=>s.id===vpnSubscriptionFilter)) vpnSubscriptionFilter='';
  return `<div class="zm-vpn-filter"><label class="field"><span>Подписка</span>${selControlSubscription(subs)}</label><label class="field"><span>Поиск сервера</span><input type="search" id="vpnNodeSearch" data-live="vpn-node-search" value="${esc(vpnNodeQuery)}" placeholder="Название или страна"></label><label class="field"><span>Сортировка</span>${selControlVpnSort()}</label></div><p class="hint">Фильтр меняет только список серверов. Автовыбор использует все включённые подписки.</p>
    <div class="zm-row vpn-node-actions" style="margin-bottom:12px"><button class="btn sm ${!st.active_label ? 'on' : ''}" data-act="vpnAuto">Автовыбор${st.best_delay ? ` · ${st.best_delay} мс` : ''}</button>
    <button class="btn sm" data-act="vpnAutoExclude">Исключения${(st.auto_exclude||[]).length ? ` · ${st.auto_exclude.length}` : ''}</button>
    <span class="muted">${st.active_label ? 'Сейчас выбран сервер вручную' : 'Панель сама держит самый быстрый живой сервер'}${vpnAutoExcludeHint(st)}</span>
    <button class="btn sm vpn-ping-action" data-act="vpnPing" ${ZM.pages.vpn?.pingRunning?'disabled':''}>${ZM.pages.vpn?.pingRunning?'Проверяю…':'Проверить задержку'}</button></div><div class="vpn-ping-legend" aria-label="Шкала пинга"><span><i data-latency="fast" aria-hidden="true"></i>До 100 мс</span><span><i data-latency="medium" aria-hidden="true"></i>101–200 мс</span><span><i data-latency="slow" aria-hidden="true"></i>Выше 200 мс</span></div><div id="vpnNodeResults">${vpnNodesResults(st,sel)}</div>`;
}
function vpnAutoExcludeCountries(st) {
  const excluded=new Set((st?.auto_exclude||[]).map(x=>String(x).toUpperCase()));
  const seen=new Set(), out=[];
  for(const n of st?.nodes||[]){
    if(n.bad)continue;
    const c=n.country||{}; const code=String(c.code||'').toUpperCase();
    if(!code || !excluded.has(code) || seen.has(code))continue;
    seen.add(code); out.push(c.name||code);
  }
  return out;
}
function vpnAutoExcludeHint(st) {
  const names=vpnAutoExcludeCountries(st);
  return names.length ? ' · не участвуют в автовыборе: '+esc(names.join(', ')) : '';
}
function vpnAutoExcludeDialog() {
  const st=ZM.pages.vpn?.st; if(!st)return;
  const excluded=new Set((st.auto_exclude||[]).map(x=>String(x).toUpperCase()));
  const countries=new Map();
  for(const n of st.nodes||[]){
    if(n.bad)continue;
    const c=n.country||{}; const code=String(c.code||'').toUpperCase();
    if(!code)continue;
    if(!countries.has(code))countries.set(code,{c,count:0});
    countries.get(code).count++;
  }
  const rows=[...countries.entries()].sort((a,b)=>String(a[1].c.name||a[0]).localeCompare(String(b[1].c.name||b[0]),'ru'));
  if(!rows.length){ZM.toast('Нет серверов, которые можно исключить','info');return;}
  const d=ZM.modal(`<h3>Исключения автовыбора</h3><p class="hint">Отмеченные страны не участвуют в автовыборе сервера. Ручной выбор сервера остаётся доступен.</p>
    <div style="display:grid;grid-template-columns:repeat(auto-fill,minmax(230px,1fr));gap:6px;max-height:52vh;overflow:auto;margin:10px 0">${rows.map(([code,item])=>`<label class="zm-check-row"><input type="checkbox" data-auto-exclude="${esc(code)}" ${excluded.has(code)?'checked':''}><span>${vpnCountryFlag(item.c)} ${esc(item.c.name||code)} <small class="muted">${item.count} ${vpnPlural(item.count,['сервер','сервера','серверов'])}</small></span></label>`).join('')}</div>
    <div class="zm-actions"><button class="btn" data-x="no">Отмена</button><button class="btn pri" data-x="yes">Сохранить и применить</button></div>`);
  d.classList.add('vpn-exclude-dialog');
  d.addEventListener('click',e=>{
    const x=e.target.closest('[data-x]')?.dataset.x; if(!x)return;
    if(x==='no'){ZM.closeModal();return;}
    const codes=[...d.querySelectorAll('[data-auto-exclude]:checked')].map(i=>i.dataset.autoExclude);
    if(codes.length>=rows.length){ZM.toast('Оставьте хотя бы одну страну для автовыбора','err');return;}
    ZM.closeModal();
    ZM.pages.vpn.act.vpnAutoExcludeSave.call(ZM.pages.vpn,codes);
  });
}
function selControlSubscription(subs) {
  return sel('vpnSubscriptionFilter',[['','Все подписки'],...subs.map(s=>[s.id,s.name+(s.enabled?'':' · выключена')])],vpnSubscriptionFilter,'vpnSubscriptionFilter');
}
function selControlVpnSort() {
  return sel('vpnNodeSort',[['country','По стране'],['ping','По пингу: сначала быстрые'],['ping-desc','По пингу: сначала медленные']],vpnNodeSort,'vpnNodeSort');
}
function vpnNodeDelay(n) {
  const ms=Number(n.delay);
  return n.pinged && Number.isFinite(ms) && ms>0 ? ms : 0;
}
function vpnCompareDelay(a,b) {
  const rank=(x)=>x.ms>0 ? 0 : x.checked ? 2 : 1;
  return rank(a)-rank(b) || (a.ms-b.ms)*(vpnNodeSort==='ping-desc'?-1:1);
}
function vpnLatencyBadge(delay, checked, bestOfMany = false) {
  const ms = Number(delay);
  if (checked && Number.isFinite(ms) && ms > 0) {
    const tier=ms<=100?'fast':ms<=200?'medium':'slow';
    const quality=tier==='fast'?'Отличный пинг (до 100 мс)':tier==='medium'?'Средний пинг (101–200 мс)':'Высокий пинг (выше 200 мс)';
    return '<span class="vpn-latency is-measured" data-latency="'+tier+'" title="'+quality+'">'+(bestOfMany?'<span class="vpn-latency-prefix">от </span>':'')+'<b>'+ms+'</b>&nbsp;мс</span>';
  }
  return checked
    ? '<span class="vpn-latency is-unreachable">Нет ответа</span>'
    : '<span class="vpn-latency is-pending">Нет замера</span>';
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
  const groups = Object.values(byCountry);
  for (const g of groups) {
    // Rank a country by its fastest responding server under the current filters.
    g.ms = g.list.reduce((best,n)=>{const ms=vpnNodeDelay(n);return ms && (!best || ms<best) ? ms : best;},0);
    g.checked = g.list.every(n=>n.pinged);
    g.list.sort((a,b)=>vpnCompareDelay({ms:vpnNodeDelay(a),checked:a.pinged},{ms:vpnNodeDelay(b),checked:b.pinged}) || a.name.localeCompare(b.name,'ru'));
  }
  groups.sort((a,b)=>(vpnNodeSort==='country'?0:vpnCompareDelay(a,b)) ||
    (a.c.code === '' ? 1 : 0) - (b.c.code === '' ? 1 : 0) || a.c.name.localeCompare(b.c.name,'ru'));
  if (sel !== undefined && sel !== null && sel !== 'bad' && !groups.some(g=>g.c.code===sel)) sel=undefined;
  if(sel==='bad'&&!bad.length)sel=undefined;
  if (sel === undefined) {
    const act = groups.find(g => g.list.some(n => n.active));
    sel = act ? act.c.code : (groups.length ? groups[0].c.code : (bad.length ? 'bad' : null));
  }
  vpnResolvedSel = sel;
  const excludedCodes=new Set((st.auto_exclude||[]).map(x=>String(x).toUpperCase()));
  let h = '';
  h += '<div class="vpn-tiles">';
  for (const g of groups) {
    const best = g.ms, checked = g.checked;
    const active = g.list.some(n => n.active);
    const count = g.list.length;
    const meta = count+' '+vpnPlural(count, ['сервер', 'сервера', 'серверов']);
    const excluded = excludedCodes.has(String(g.c.code||'').toUpperCase());
    h += `<button class="vpn-tile ${sel === g.c.code ? 'on' : ''}${excluded ? ' is-excluded' : ''}" data-act="vpnCountry" data-cc="${esc(g.c.code)}" aria-expanded="${sel === g.c.code}" title="${excluded ? 'Страна исключена из автовыбора; ручной выбор доступен' : ''}">
      <span class="vt-top"><span class="vt-flag">${vpnCountryFlag(g.c)}</span>${vpnLatencyBadge(best, best > 0 || checked, count > 1)}</span>
      <span class="vt-name">${esc(g.c.name)}${excluded?'<span class="vpn-exclude-badge">Исключён</span>':''}</span><span class="vt-meta">${meta}${excluded?' · <span class="vpn-exclude-text">не в автовыборе</span>':''}${active?' · <b>Активный</b>':''}</span></button>`;
  }
  if (bad.length) {
    h += `<button class="vpn-tile ${sel === 'bad' ? 'on' : ''}" data-act="vpnCountry" data-cc="bad">
      <span class="vt-flag"><svg class="vpn-problem-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 4 22 20H2L12 4Zm0 6v4m0 3h.01"/></svg></span><span class="vt-name">С проблемами</span><span class="vt-meta">${bad.length} ${vpnPlural(bad.length, ['сервер', 'сервера', 'серверов'])} не ${vpnPlural(bad.length, ['работает', 'работают', 'работают'])}</span></button>`;
  }
  h += '</div>';
  const g = groups.find(x => x.c.code === sel);
  if (g) {
    if(excludedCodes.has(String(g.c.code||'').toUpperCase()))h += '<p class="hint vpn-exclude-note">Серверы этой страны не участвуют в автовыборе. Ручной выбор работает.</p>';
    h += `<div class="vpn-server-list">${g.list.slice(0,vpnNodeLimit).map(n =>
      `<button class="btn sm ${n.active ? 'on' : ''}" data-act="vpnPick" data-cfg="${esc(n.cfg)}" aria-pressed="${!!n.active}" title="${esc(n.sub||'')}">
        <span class="vpn-server-name">${esc(n.name)}</span>${vpnLatencyBadge(n.delay,n.pinged)}</button>`
    ).join('')}</div>` + vpnNodeMore(g.list.length);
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
let vpnSharedAddOpen = false, vpnRouteOptionsOpen = false;
function vpnRuleRow(b,e,i) {
  return `<div class="zm-row"${e.on ? '' : ' style="opacity:.55"'}>
      <span class="mono" style="word-break:break-all">${esc(routeDisplayName(e.text))}</span>
      <span class="right" style="display:inline-flex;gap:6px;align-items:center">
        <label class="switch" title="${e.on ? 'Включено' : 'Выключено'}"><input type="checkbox" data-chg="vpnBkTog" data-bucket="${b}" data-i="${i}" ${e.on ? 'checked' : ''}><i></i></label>
        ${uiIconButton('routeAliasOpen', 'edit', 'Изменить название', 'sm', { bucket: b, i })}${uiIconButton('vpnBkDel', 'close', 'Удалить правило', 'sm dng', { bucket: b, i })}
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
  const shared = document.querySelector('#vpnBuckets .vpn-route-shared'), options = document.querySelector('#vpnBuckets .vpn-route-options');
  if (shared) vpnSharedAddOpen = shared.open;
  if (options) vpnRouteOptionsOpen = options.open;
  document.querySelectorAll('#vpnBuckets [data-vpn-rule-group]').forEach(d=>vpnRuleOpen.set(d.dataset.bucket+':'+d.dataset.vpnRuleGroup,d.open));
}
function vpnBkEditor(b, simple = false) {
  const rows=vpnRuleGroups(b);
  return `<header><span class="zm-simple-lane-icon">${ZMRoutePresets.icon(simpleLaneMeta[b].icon)}</span><div><h3>${simpleLaneMeta[b].title}</h3></div><span class="zm-simple-count">${vpnBkState[b].length}</span></header><div class="field">
    <div class="zm-simple-lane-entries">${rows || (simple ? '' : '<div class="zm-simple-empty">Пока пусто</div>')}</div>
    <div class="${simple ? 'vpn-route-add-row' : ''}" style="display:flex;gap:6px"><input type="text" id="bkAdd-${b}" placeholder="${simple && b === 'zapret' ? 'rutracker.org или 203.0.113.1' : vpnBkPlaceholders[b]}" aria-label="Добавить в маршрут: ${esc(simpleLaneMeta[b].title)}" style="flex:1">${btn('vpnBkAdd', 'Добавить', 'sm', { bucket: b })}</div>
    ${b==='zapret' ? '<p class="hint">Для Zapret укажите домен или IP.</p>' : `<div>${btn('vpnPickApp', '＋ Программа…', 'sm', { bucket: b })}</div>`}</div>`;

}

function vpnBkPayload() {
  return ZMRoutePresets.serializeBuckets(vpnBkState);
}

function vpnBucketsKey(data) {
  return JSON.stringify(['vpn','direct','zapret'].flatMap(k=>[data.buckets[k]||'',data.off[k]||'']));
}
function vpnBucketsStatusKey(st) {
  const present=v=>!!v&&typeof v==='object'&&!Array.isArray(v);
  if (!present(st.buckets) || !present(st.buckets_off)) return null;
  if (['vpn','direct','zapret'].some(k=>[st.buckets[k],st.buckets_off[k]].some(v=>v!=null&&typeof v!=='string'))) return null;
  return vpnBucketsKey({buckets:st.buckets,off:st.buckets_off});
}
async function vpnBkSave(mode, button) {
  const page=ZM.pages.vpn, nav=ZM.navigationEpoch, data=vpnBkPayload(), key=vpnBucketsKey(data);
  if(page.bucketWrite)return;
  const prior=vpnBucketsStatusKey(page.st || {});
  const write={};page.bucketWrite=write;page.pendingBuckets=null;
  // The write is sent exactly once; a later status read may confirm storage only.
  let result;
  try { result=await ZM.call('vpn_buckets',data,{title:'Маршрутизация',mode,busy:button,reload:false}); }
  finally { if(page.bucketWrite===write)page.bucketWrite=null; }
  if (ZM.cur!=='vpn' || ZM.navigationEpoch!==nav) return;
  // A no-op needs no pending receipt; never announce a no-op as late success.
  if (prior!==key) page.pendingBuckets={nav,key,until:Date.now()+180000,uncertain:!result};
  else if (result&&vpnBkState&&vpnBucketsKey(vpnBkPayload())===key) vpnBkDirty=false;
  await page.update();
}

function vpnBkRerender(st) {
  const e = document.getElementById('vpnBuckets');
  if (e && vpnBkState) { vpnRememberRuleGroups(); e.innerHTML = vpnBucketsHTML(st); }
}


function vpnSimpleBucketsHTML(st) {
  const lanes = ['zapret', 'vpn', 'direct'];
  const populated = lanes.filter(b => vpnBkState[b].length > 0);
  const single = populated.length === 1;
  const order = single ? [...lanes.filter(b => b !== populated[0]), populated[0]] : lanes;
  const warnings = st.bucket_warnings?.length ? notice('warn', st.bucket_warnings.map(esc).join('<br>')) : '';
  const foreign = st.foreign?.names || [];
  const foreignHint = foreign.length && !st.foreign_off
    ? `<p class="hint">Другие VPN на этом компьютере автоматически идут напрямую: ${foreign.map(esc).join(', ')}.</p>` : '';
  return `<div class="vpn-route-editor-simple">
    ${warnings}
    <p class="hint vpn-route-brief">Сайты и программы в списках идут по указанному маршруту. Для остальных действует общий режим трафика.</p>
    <div class="zm-simple-lanes vpn-route-lanes${single ? ' is-single-lane' : ''}">
      ${order.map(b => `<section class="zm-simple-lane" data-route-lane="${b}" data-route-empty="${vpnBkState[b].length === 0}">${vpnBkEditor(b, true)}</section>`).join('')}
    </div>
    <div id="appPicker"></div>
    <div class="vpn-route-save-row">
      <p class="hint">${vpnBkDirty ? 'Есть несохранённые изменения.' : 'Правки в этих списках применяются после сохранения.'} Движок перезапустится на несколько секунд.</p>
      ${btn('vpnBucketsSave', 'Сохранить и применить', 'pri')}
    </div>
    <details class="zm-disclosure vpn-route-shared" ${vpnSharedAddOpen ? 'open' : ''}>
      <summary>Наборы, свои списки и быстрое добавление</summary>
      <div class="vpn-route-shared-body">
        <p class="hint">Эти действия применяют правила отдельно от редактора выше. Если есть несохранённые правки, сначала сохраните их.</p>
        ${routeAddActionsHTML()}
      </div>
    </details>
    <details class="zm-disclosure vpn-route-options" ${vpnRouteOptionsOpen ? 'open' : ''}>
      <summary>Другие VPN на этом компьютере</summary>
      <div class="vpn-route-shared-body">
        ${foreignHint}
        ${tog('vpnForeignOff', 'Отключить автоматическое исключение других VPN', 'Если выключено, обнаруженные другие VPN идут напрямую.', st.foreign_off, 'vpnForeignOffChg')}
      </div>
    </details>
  </div>`;
}
function vpnBucketsHTML(st) {
  if (!vpnBkState) vpnBkInit(st);
  if (ZM.uiMode === 'simple') return vpnSimpleBucketsHTML(st);
  let h = '';
  if (st.bucket_warnings && st.bucket_warnings.length) h += notice('warn', st.bucket_warnings.map(esc).join('<br>'));
  if ((vpnBkState.zapret || []).some(e => e.on && ZMRoutePresets.isProcess(e.text))) h += notice('warn', 'В списке Zapret есть старые правила .exe. Winws не умеет выбирать отдельную программу; перенесите правило в VPN или «Напрямую».');
  if ((vpnBkState.direct || []).some(e => e.on && ZMRoutePresets.isProcess(e.text))) h += notice('warn', 'Прямое правило процесса действует в управляемом Mihomo, но winws не может гарантировать исключение по имени. Защитная проверка Zapret остаётся включённой.');
  h += `<p class="hint">По одному сайту или программе в строке. Если сайт попал в два списка, работает верхний. Выключатель справа отключает строку, не удаляя её: выключенная не работает, пока не включите обратно. Всё, что не попало ни в один список, идёт по <b>режиму трафика</b> выше. При сохранении движок перезапустится на несколько секунд.</p>
    <div class="zm-simple-lanes">
      ${['zapret','vpn','direct'].map(b=>`<section class="zm-simple-lane" data-route-lane="${b}">${vpnBkEditor(b)}</section>`).join('')}
    </div>
    <div id="appPicker"></div>
    <div class="vpn-route-save-row">
      <p class="hint">${vpnBkDirty ? 'Есть несохранённые изменения.' : 'Сохранение применит правки из трёх списков выше.'}</p>
      ${btn('vpnBucketsSave', 'Сохранить и применить', 'pri')}
    </div>
    <div class="vpn-route-add-section">${routeAddActionsHTML()}</div>`;
  const fn = (st.foreign && st.foreign.names) || [];
  if (fn.length && !st.foreign_off) h += `<p class="hint">Другие VPN на этом компьютере — всегда напрямую (автоматически): ${fn.map(esc).join(', ')}. Их трафик не попадает в наш туннель.</p>`;
  h += tog('vpnForeignOff', 'Отключить автоматическое исключение других VPN', 'Если выключено, обнаруженные другие VPN идут напрямую.', st.foreign_off, 'vpnForeignOffChg');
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
    `${s.url ? 'по ссылке · ' + esc(vpnMaskURL(s.url)) : 'текст'} · формат: ${esc(s.kind || '—')} · серверов: ${s.nodes ?? 0}, с проблемами: ${s.skipped ?? 0}`)).join('');
  return `<details><summary style="cursor:pointer"><b>Показать технические детали</b></summary>
    <div style="margin-top:8px">${rows || '<p class="empty">Подписок нет</p>'}
    <p class="hint">Серверы подписок встроены в общий конфиг mihomo группами «VPN» и «VPN · авто». Сырой конфиг и журнал движка — на странице Mixomo.</p></div></details>`;
}

// Traffic mode (1.3.9): one three-way switch for everything the
// bucket lists below do not claim. The tiles say in plain words what
// each mode does to Zapret, because the switch moves it too.
function vpnModeHTML(st) {
  if (st.traffic_mode === 'astra') return notice('warn',st.astra_quic_vpn ? 'ASTRA направляет UDP 443 через VPN. Zapret приостановлен. Изменить режим можно в разделе «Система → ASTRA для Windows».' : 'Включена ASTRA без VPN и Zapret. Для возврата откройте «Система → ASTRA для Windows».');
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
  if (st.traffic_mode === 'astra') return notice('warn',st.astra_quic_vpn ? 'ASTRA направляет UDP 443 через VPN. Zapret приостановлен. Изменить режим можно в разделе «Система → ASTRA для Windows».' : 'Включена ASTRA без VPN и Zapret. Для возврата откройте «Система → ASTRA для Windows».');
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
  if (!(st.nodes || []).some(n => !n.bad)) return 'Нет рабочего сервера. Откройте список ниже и обновите подписку.';
  if (st.reconnecting) return 'Соединение прервано. Восстанавливаем VPN…';
  if (!st.running) return 'VPN остановлен. Нажмите «Переподключить».';
  if (!st.ready) return 'VPN подключается. Подождите несколько секунд.';
  if (st.selection_lost) return 'Выбранный раньше сервер недоступен. Включён автовыбор.';
  return st.active_label ? `Подключён сервер: ${esc(st.active_label)}.` : 'VPN подключён. Сервер выбирается автоматически.';
}

function vpnServerName(st) {
  if (!st.enabled) return 'VPN выключен';
  if (st.direct_all || st.traffic_mode==='direct') return 'VPN не используется';
  if (!(st.nodes || []).some(n=>!n.bad)) return 'Нет доступных серверов';
  return st.selection_lost || !st.active_label ? 'Автовыбор сервера' : esc(st.active_label);
}
function vpnReconnect(st) {
  return st?.enabled && !st.direct_all && !st.mixomo_on && st.traffic_mode!=='direct' &&
    !st.reconnecting && (!st.running || !st.ready) && st.nodes?.some(n=>!n.bad)
    ? btn('rtRestart','Переподключить','sm') : '';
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
  set('[data-vpn-server-name]',st ? vpnServerName(st) : 'Состояние недоступно');
  set('[data-vpn-reconnect]',vpnReconnect(st));
  set('[data-vpn-server-hint]',st ? (st.best_delay ? `Лучший отклик: ${st.best_delay} мс.` : 'Список серверов и выбор страны находятся ниже.') : 'Дождитесь обновления состояния.');
  const toggle = document.getElementById('vpnOn');
  if (st && toggle && !toggle.disabled) toggle.checked=!!st.enabled;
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
    h += '<div class="vpn-workspace">';
    h += card('Добавить подписку', `
      <p class="hint">Вставьте ссылку на подписку или её текст целиком — панель сама поймёт формат (Clash, base64 или список ссылок vless / vmess / trojan / ss / hysteria2 / tuic).</p>
      <textarea class="mono" id="vpnNew" aria-label="Ссылка или текст подписки" style="min-height:64px" placeholder="https://… или текст подписки"></textarea>
      <div class="zm-actions">${btn('vpnAdd', 'Добавить', 'pri')}</div>`);
    h += card('Мои подписки', `<div id="vpnSubs">${vpnSubsHTML(st)}</div>`);
    h += card('Серверы', `<div id="vpnNodes">${vpnNodesHTML(st, this.selCountry)}</div>`);
    h += card('Куда что идёт', `<div id="vpnRouteFlow">${routeFlowOverview(st)}</div><div id="vpnBuckets">${vpnBucketsHTML(st)}</div>`);
    h += '</div>';
    const bucketRules = Object.values(st.buckets || {}).join('\n').split('\n').filter(x => x.trim()).length;
    h += '<div class="vpn-diagnostics"><div class="zm-mini-grid">';
    h += ZMMini.status({ title: 'Подписки', value: String((st.subs || []).length), sub: (st.subs || []).length ? 'обновляются по расписанию' : 'добавьте первую подписку выше', state: (st.subs || []).length ? 'ok' : 'off' });
    h += ZMMini.metric({ title: 'Серверов доступно', value: String((st.nodes || []).length), sub: st.active_label ? 'текущий: ' + st.active_label : 'сервер не выбран' });
    h += ZMMini.metric({ title: 'Правил маршрутов', value: String(bucketRules), sub: 'сайтов и программ в трёх lanes' });
    h += '</div><div class="vpn-diagnostics-grid"><div class="vpn-diagnostics-stack">';
    h += explainCard() + card('Технические детали', vpnTechHTML(st)) + '</div></div></div>';
    return h;
  },
  renderSimple(st) {
    if (!st.installed) return card('VPN', `<p>VPN помогает подключаться к интернету через выбранный сервер.</p>${btn('rtInstall', 'Подготовить VPN', 'pri')}`);
    const more = `<details class="zm-simple-more" data-simple-advanced ${this.simpleAdvancedOpen ? 'open' : ''}>
      <summary>Подписки, серверы и сведения о VPN</summary>
      <div class="zm-simple-more-body">
        <div class="card-pair">${card('Добавить подписку', `<p class="hint">Вставьте ссылку, которую выдал ваш VPN-провайдер.</p><textarea class="mono" id="vpnNew" aria-label="Ссылка или текст подписки" style="min-height:64px" placeholder="Ссылка от VPN-провайдера"></textarea><div class="zm-actions">${btn('vpnAdd', 'Добавить подписку', 'pri')}</div>`)}
        ${card('Мои подписки', `<div id="vpnSubs">${vpnSubsHTML(st)}</div>`)}</div>
        ${card('Выбор сервера', `<div id="vpnNodes">${vpnNodesHTML(st, this.selCountry)}</div>`)}
        <div class="vpn-diagnostics"><div class="vpn-diagnostics-grid"><div class="vpn-diagnostics-stack">${card('Сведения о подключении', vpnTechHTML(st))}</div></div></div>
      </div>
    </details>`;
    return `<div class="zm-simple-feature-page vpn-simple-workspace">
      <div class="vpn-summary-stack">
      ${card(`${ZMRoutePresets.icon('vpn')}Подключение VPN`, `${tog('vpnOn', 'Использовать VPN', 'Включает подключение через выбранный сервер.', st.enabled, 'vpnOnOff')}
        <p class="zm-simple-status-copy" data-vpn-status-copy>${vpnSimpleStatusLine(st)}</p><div data-vpn-reconnect>${vpnReconnect(st)}</div>`, `<span data-vpn-status-badge>${vpnSummaryBadge(st)}</span>`)}
      ${card(`${ZMRoutePresets.icon('vpn')}Текущий сервер`, `<p class="zm-simple-server-name" data-vpn-server-name>${vpnServerName(st)}</p>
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
    if(to==='zapret'&&ZMRoutePresets.isProcess(vpnBkState[from][index].text)){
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
  unmounted() { this.cancelStatusReads(); this.pendingBuckets=null; },
  live() {
    if (this.renderRetry) return ZM.render();
    if (this.statusRetry || (ZM.uiMode==='simple' && !this.st?.installed)) return this.update();
    const box = document.getElementById('vpnRouteFlow');
    if (!box || this.flowRequest || this.updateRequest) return;
    const nav=ZM.navigationEpoch, render=ZM.renderEpoch;
    const request=this.flowRequest={controller:typeof AbortController==='function' ? new AbortController() : null};
    const current=()=>this.flowRequest===request && ZM.cur==='vpn' && ZM.navigationEpoch===nav && ZM.renderEpoch===render && document.getElementById('vpnRouteFlow')===box;
    return ZM.api('vpn_status',{}, {signal:request.controller?.signal}).then(st=>{
      if(!current())return;
      if (st.installed !== this.st?.installed) return ZM.render();
      this.paintStatus(st);
    }).catch(()=>{
      if(!current())return;
      vpnRefreshSummary(null);
      box.innerHTML=routeFlowOverview(null);
    }).finally(()=>{if(this.flowRequest===request)this.flowRequest=null;});
  },
  async update() {
    if (ZM.cur!=='vpn') return;
    if (this.renderRetry) { await ZM.render(); return; }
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
    if (st.installed !== this.st.installed) return ZM.render();
    this.paintStatus(st, true);
  },
  paintStatus(st, force=false) {
    const before=this.st, statusChanged=vpnSummaryBadge(before)!==vpnSummaryBadge(st);
    const savedKey=vpnBucketsStatusKey(st), pending=this.pendingBuckets;
    let reconciled=false;
    if (pending && (pending.nav!==ZM.navigationEpoch || Date.now()>pending.until)) this.pendingBuckets=null;
    else if (pending && savedKey===pending.key) {
      this.pendingBuckets=null;
      if (vpnBkState && vpnBucketsKey(vpnBkPayload())===pending.key) {
        vpnBkDirty=false; reconciled=true;
        if (pending.uncertain) ZM.toast('Правила найдены в сохранённых настройках. Применение сети не подтверждено; запрос не повторялся.','info');
      }
    }
    this.st=st;
    vpnRefreshSummary(st);
    if(statusChanged) ZM.markActionFeedback(document.querySelector('#page [data-vpn-status-badge]'),routeFlowStates(st).vpn.kind);
    const set=(id, html, respectFocus=false)=>{
      const e=document.getElementById(id);
      if(e && (!respectFocus || !e.contains(document.activeElement)) && e.innerHTML!==html) e.innerHTML=html;
    };
    set('vpnMode',vpnModeHTML(st),true);
    set('vpnRouteFlow',routeFlowOverview(st));
    const subsChanged=force||JSON.stringify(before?.subs)!==JSON.stringify(st.subs)||before?.auto_update!==st.auto_update;
    if (subsChanged) set('vpnSubs',vpnSubsHTML(st),true);
    if (force||subsChanged||JSON.stringify(before?.nodes)!==JSON.stringify(st.nodes)||before?.active_label!==st.active_label||JSON.stringify(before?.auto_exclude)!==JSON.stringify(st.auto_exclude)) {
      const nodesBox=document.getElementById('vpnNodes');
      if(nodesBox?.contains(document.activeElement)) {
        if(!document.getElementById('vpnNodeResults')?.contains(document.activeElement)) vpnRefreshNodeResults(this);
      } else set('vpnNodes',vpnNodesHTML(st,this.selCountry));
    }
    const bw=document.getElementById('vpnBuckets');
    const active=document.activeElement, editing=bw?.contains(active)&&active.matches('input:not([type=button]):not([type=checkbox]),textarea,select,[contenteditable=true]');
    if(bw && savedKey!==null && !vpnBkDirty && !vpnPickerBucket && !editing &&
      (reconciled || !vpnBkState || vpnBucketsKey(vpnBkPayload())!==savedKey)) {
      const refocus=bw.contains(active);
      vpnRememberRuleGroups(); vpnBkState=null; bw.innerHTML=vpnBucketsHTML(st);
      if(refocus) bw.querySelector('[data-act=vpnBucketsSave]')?.focus({preventScroll:true});
    }
  },
  act: Object.assign({}, rtActs, {
    ...Object.fromEntries(['simplePresetOpen','simpleCustomFromPreset','simpleCustomOpen','simpleCustomApply','simplePresetApply','simplePresetGroup','simplePresetItemToggle','simplePresetDomain','simplePresetRouteChange','simplePresetMore','simplePresetDomainMore','simplePresetInfo'].map(name=>[name,(...args)=>ZM.pages.simple.act[name].apply(ZM.pages.simple,args)])),
    simpleVpnOpenDetails() { this.simpleAdvancedOpen = true; const d = document.querySelector('#page [data-simple-advanced]'); if (d) { d.open = true; d.scrollIntoView({ behavior: typeof matchMedia==='function' && matchMedia('(prefers-reduced-motion: reduce)').matches?'auto':'smooth', block: 'center' }); } },
    vpnOnOff(b) {
      const on = b.checked;
      const opts = ZM.uiMode === 'simple' ? {
        title: 'VPN', mode: 'silent', busy: b,
        onFailure: async terminal => {
          const current = await ZM.api('vpn_status').catch(() => null);
          if (!current || current.enabled !== on) return false;
          ZM.toast('Настройка VPN сохранена. ' + (terminal.error || 'Подключение не подтверждено.'), 'err');
          return true;
        },
      } : { title: 'VPN', mode: 'quiet', busy: b };
      return ZM.call('vpn_enable', { on }, opts).then(result => {
        if (!result) b.checked = !on;
        if (!result || result.recovered) return this.update();
      });
    },
    vpnMode(b) {
      const mode = b.dataset.mode;
      const opts = ZM.uiMode === 'simple' ? {
        title: 'Маршрут трафика', mode: 'silent',
        onFailure: async terminal => {
          const current = await ZM.api('vpn_status').catch(() => null);
          if (!current || current.traffic_mode !== mode) return false;
          ZM.toast('Режим сохранён. ' + (terminal.error || 'Применение не подтверждено.'), 'err');
          return true;
        },
      } : { title: 'Режим трафика', mode: 'auto' };
      return ZM.call('vpn_traffic_mode', { mode }, {...opts,busy:b});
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
    async vpnSubTog(b) {
      const on=b.checked;
      b.disabled=true;
      try { await ZM.api('vpn_sub_toggle', { id: b.dataset.id, on }); }
      catch(e) { b.checked=!on; ZM.toast(e.message, 'err'); }
      finally { b.disabled=false; await this.update(); }
    },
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
    vpnNodeSort(b) {
      vpnNodeSort=['ping','ping-desc'].includes(b.value)?b.value:'country';
      if(this.selCountry===undefined) this.selCountry=vpnResolvedSel;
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
      if (!s.url) {
        const nav = ZM.navigationEpoch;
        const r = await ZM.api('vpn_source', { id: s.id }).catch(() => null);
        if (ZM.cur!=='vpn' || ZM.navigationEpoch!==nav) return;
        if (!r) return ZM.toast('Не удалось загрузить текст подписки. Попробуйте ещё раз.', 'err');
        src = r.content || '';
      }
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
      const nav=ZM.navigationEpoch, progress=ZM.beginActionProgress('Проверяем задержку…');
      const current=()=>ZM.cur==='vpn' && ZM.navigationEpoch===nav;
      let statusRead=false, lastRead=0;
      const syncResults=(force=false)=>{
        if (!current() || statusRead || (!force && Date.now()-lastRead<1500)) return;
        lastRead=Date.now(); statusRead=true;
        void ZM.api('vpn_status').then(st=>{
          if(current() && st){this.st=st;vpnRefreshNodeResults(this);}
        }).catch(()=>{}).finally(()=>{statusRead=false;});
      };
      b.disabled=true; b.innerHTML='<span class="spin"></span> Проверяю…';
      try {
        const {job}=await ZM.api('vpn_ping_start');
        if(!job)throw Error('Не удалось получить номер задачи проверки.');
        const terminal=await ZM.watchJobStatus(job,{
          onStatus:()=>syncResults(),
          onBackground:()=>progress.end()
        });
        if(terminal.failed||terminal.unconfirmed)throw Error(terminal.error || 'Проверка не завершена.');
        syncResults(true);
      } catch(e) { if(current()) ZM.toast(e.message,'err'); }
      finally {
        progress.end();
        this.pingRunning=false;
        const button=document.querySelector('#page[data-page="vpn"] .vpn-ping-action');
        if(button){button.disabled=false;button.textContent='Проверить задержку';}
      }
    },
    async vpnPick(b) {
      await this.act.vpnSelectWithFeedback.call(this,b.dataset.cfg,
        b.querySelector('.vpn-server-name')?.textContent.trim() || b.textContent.trim());
    },
    async vpnAuto() { await this.act.vpnSelectWithFeedback.call(this,'',''); },
    vpnAutoExclude() { vpnAutoExcludeDialog(); },
    async vpnAutoExcludeSave(codes) {
      const nav=ZM.navigationEpoch;
      const result=await ZM.call('vpn_auto_exclude',{codes},{title:'Исключения автовыбора VPN',mode:'quiet',ok:'Исключения автовыбора сохранены'});
      if(result&&ZM.cur==='vpn'&&ZM.navigationEpoch===nav)await this.update();
    },
    async vpnSelectWithFeedback(cfg,name) {
      if(this.serverSelectionPending)return;
      this.serverSelectionPending=true;
      const progress=ZM.beginActionProgress(cfg?'Выбираем VPN-сервер…':'Включаем автовыбор сервера…');
      const nav=ZM.navigationEpoch;
      try {
        try {
          await ZM.api('vpn_select',{cfg});
          ZM.toast(cfg?'Выбран сервер: '+name:'Включён автовыбор','ok');
        } catch(e) { ZM.toast(e.message,'err'); }
        if(ZM.cur==='vpn'&&ZM.navigationEpoch===nav)await this.update();
      } finally { this.serverSelectionPending=false;progress.end(); }
    },
    vpnRuleMore(el) {
      const b=el.dataset.bucket,id=el.dataset.group,key=b+':'+id;
      const group=routeCategoryGroups(vpnBkState[b]).find(g=>g.id===id);
      if(!group)return;
      const limit=(vpnRuleLimits.get(key)||VPN_RULE_BATCH)+VPN_RULE_BATCH;
      vpnRuleLimits.set(key,limit);el.parentElement.innerHTML=vpnRuleBody(b,group,limit);
    },
    vpnBucketsSave(b) { return vpnBkSave('silent',b); },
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
    async vpnBkDel(b) {
      if (!vpnBkState) return;
      const bucket=b.dataset.bucket, i=+b.dataset.i, entry=vpnBkState[bucket]?.[i];
      if(!entry)return;
      if(sharedRoutesSaving||ZM.pages.vpn.bucketWrite)return ZM.toast('Сначала дождитесь окончания сохранения.','info');
      const next=JSON.parse(JSON.stringify(vpnBkState));
      next[bucket].splice(i, 1);
      if(await saveSharedRouteState(next,'Удаление правила')) ZM.toast('Правило удалено: '+routeDisplayName(entry.text),'ok');
    },
    vpnBkAdd(b) {
      const inp = document.getElementById('bkAdd-' + b.dataset.bucket);
      const v = ZMRoutePresets.normalizeDomain(inp?.value);
      if (!v) { ZM.toast('Впишите сайт или программу', 'err'); return; }
      if (b.dataset.bucket==='zapret' && ZMRoutePresets.isProcess(v)) return ZM.toast('Для Zapret укажите домен или IP приложения.', 'err');
      vpnBkState = ZMRoutePresets.moveDomains(vpnBkState,b.dataset.bucket,[v]);

      vpnBkDirty = true;
      vpnBkRerender(this.st);
      ZM.toast('Правило добавлено в список. Нажмите «Сохранить и применить».','info');
    },
    async vpnPickApp(b) {
      if (b.dataset.bucket==='zapret') { ZM.toast('Для приложения выберите VPN или прямой маршрут','err'); return; }
      vpnPickerBucket = b.dataset.bucket;
      const nav=ZM.navigationEpoch;
      const apps=await ZM.api('vpn_apps').catch(() => null);
      if (ZM.cur!=='vpn'||ZM.navigationEpoch!==nav||vpnPickerBucket!==b.dataset.bucket) return;
      if (!apps) { vpnPickerBucket=null; return ZM.toast('Не удалось загрузить программы. Введите имя .exe вручную.', 'err'); }
      vpnAppsCache=apps;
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
      if (!list || !ZMRoutePresets.isProcess(exe)) return;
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
