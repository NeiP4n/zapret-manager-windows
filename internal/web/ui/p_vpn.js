'use strict';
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
  if (!st.enabled) return 'VPN выключен — включите переключатель выше.';
  if (st.mixomo_on) return 'Сейчас работает Mixomo со своей конфигурацией. Включение VPN его выключит.';
  if (st.direct_all) return 'Включён режим «Всё напрямую» — VPN не запустится, пока он не снят.';
  const good = (st.nodes || []).filter(n => !n.bad).length;
  if (!good) return 'Нет ни одного рабочего сервера — добавьте подписку ниже.';
  if (!st.running) return 'Движок не запущен — серверы применятся при запуске.';
  let s = st.active_label ? `Сейчас: ${esc(st.active_label)}` : 'Сейчас: автовыбор самого быстрого сервера';
  if (st.best_delay) s += ` · лучший пинг ${st.best_delay} мс`;
  else if (st.pinged_at) s += ' · пинг проверялся';
  if (st.selection_lost) s += '<br><span class="hint">Выбранный раньше сервер пропал из подписок — включён автовыбор.</span>';
  return s;
}

function vpnTopHTML(st) {
  if (!st.installed) return card('VPN', `
    <p>VPN работает на движке <b>mihomo</b> — он не установлен. Установите его, и здесь появятся подписки и серверы.</p>
    <div class="zm-actions">${btn('rtInstall', 'Установить Mihomo', 'pri')}</div>`);
  let h = '';
  if (st.mixomo_on && !st.enabled) h += notice('warn', 'Сейчас работает Mixomo со своей конфигурацией. Включение VPN выключит Mixomo (его настройки и файл конфигурации останутся на месте).');
  if (st.direct_all) h += notice('warn', 'Включён режим «Всё напрямую»: VPN не запустится, пока режим не снят на странице Zapret.');
  h += tog('vpnOn', 'VPN включён', 'При включении и изменениях движок перезапускается — это занимает несколько секунд', st.enabled, 'vpnOnOff');
  h += `<p style="margin:8px 0 0">${vpnStatusLine(st)}</p>`;
  return card('VPN', h, st.enabled ? stBadge(true, st.running) : badge('off', 'выключено'));
}

function vpnSubsHTML(st) {
  const rows = (st.subs || []).map(s => {
    const expired = s.expire && s.expire * 1000 < Date.now();
    return `<div class="tile" style="cursor:default">
      <span class="tt"><label class="chk" style="margin:0"><input type="checkbox" data-chg="vpnSubTog" data-id="${esc(s.id)}" ${s.enabled ? 'checked' : ''}></label>
        <span class="sub-name" title="${esc(s.name)}">${esc(s.name)}</span>
        ${expired ? badge('bad', 'срок истёк') : ''}
        <span class="right">${s.url ? btn('vpnUpd', 'Обновить', 'sm', { id: s.id }) : ''}${btn('vpnEdit', 'Изменить', 'sm', { id: s.id })}${btn('vpnDel', '✕', 'sm dng', { id: s.id })}</span></span>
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

function vpnNodesHTML(st, sel) {
  const nodes = st.nodes || [];
  const good = nodes.filter(n => !n.bad), bad = nodes.filter(n => n.bad);
  if (!nodes.length) return '<p class="empty">Серверов пока нет</p>';
  const byCountry = {};
  for (const n of good) {
    const key = n.country.code || '';
    (byCountry[key] = byCountry[key] || { c: n.country, list: [] }).list.push(n);
  }
  const groups = Object.values(byCountry).sort((a, b) =>
    (a.c.code === '' ? 1 : 0) - (b.c.code === '' ? 1 : 0) || a.c.name.localeCompare(b.c.name, 'ru'));
  const cmp = (a, b) => {
    const da = a.pinged && a.delay > 0 ? a.delay : (a.pinged ? 1e9 : 1e8);
    const db = b.pinged && b.delay > 0 ? b.delay : (b.pinged ? 1e9 : 1e8);
    return da - db || a.name.localeCompare(b.name, 'ru');
  };
  for (const g of groups) g.list.sort(cmp);
  if (sel === undefined) {
    const act = groups.find(g => g.list.some(n => n.active));
    sel = act ? act.c.code : (groups.length ? groups[0].c.code : (bad.length ? 'bad' : null));
  }
  vpnResolvedSel = sel;
  let h = `<div class="zm-row" style="margin-bottom:8px"><button class="btn sm ${!st.active_label ? 'on' : ''}" data-act="vpnAuto">Автовыбор${st.best_delay ? ` · ${st.best_delay} мс` : ''}</button>
    <span class="muted">${st.active_label ? 'Сейчас выбран сервер вручную' : 'Панель сама держит самый быстрый живой сервер'}</span></div>`;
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
      <span class="vt-flag">${g.c.flag}</span><span class="vt-name">${esc(g.c.name)}</span><span class="vt-meta">${meta}</span></button>`;
  }
  if (bad.length) {
    h += `<button class="vpn-tile ${sel === 'bad' ? 'on' : ''}" data-act="vpnCountry" data-cc="bad">
      <span class="vt-flag">⚠</span><span class="vt-name">С проблемами</span><span class="vt-meta">${bad.length} ${vpnPlural(bad.length, ['сервер', 'сервера', 'серверов'])} не ${vpnPlural(bad.length, ['работает', 'работают', 'работают'])}</span></button>`;
  }
  h += '</div>';
  const g = groups.find(x => x.c.code === sel);
  if (g) {
    h += `<div class="grid-btns" style="margin-top:10px">${g.list.map(n => {
      let d = '';
      if (n.pinged) d = n.delay > 0 ? ` <span class="muted">${n.delay} мс</span>` : ' <span style="color:var(--bad,#c0392b)">не отвечает</span>';
      return `<button class="btn sm ${n.active ? 'on' : ''}" data-act="vpnPick" data-cfg="${esc(n.cfg)}" title="${esc(n.sub)}">${esc(n.name)}${d}</button>`;
    }).join('')}</div>`;
  } else if (sel === 'bad' && bad.length) {
    h += `<div style="margin-top:10px">${bad.map(n => `<div class="zm-row"><span>${esc(n.country.flag)} ${esc(n.name)} <span class="muted">(${esc(n.sub)})</span></span><span style="color:var(--bad,#c0392b)">${esc(n.bad)}</span></div>`).join('')}</div>`;
  }
  return h;
}

function vpnBucketsHTML(st) {
  let h = '';
  if (st.bucket_warnings && st.bucket_warnings.length) h += notice('warn', st.bucket_warnings.map(esc).join('<br>'));
  h += `<p class="hint">По одному сайту или программе в строке. Если сайт попал в два списка, работает верхний. Всё, что не попало ни в один список, идёт <b>напрямую</b>. При сохранении движок перезапустится на несколько секунд.</p>
    <div class="zm-cards c3" style="display:grid;gap:10px">
      ${field('Через VPN', `<textarea class="mono" id="bkV" style="min-height:110px" placeholder="youtube.com&#10;openai.com">${esc(st.buckets.vpn)}</textarea>`)}
      ${field('Напрямую', `<textarea class="mono" id="bkD" style="min-height:110px" placeholder="sberbank.ru&#10;gosuslugi.ru">${esc(st.buckets.direct)}</textarea>`)}
      ${field('Через Zapret', `<textarea class="mono" id="bkZ" style="min-height:110px" placeholder="rutracker.org&#10;spotify.exe">${esc(st.buckets.zapret)}</textarea>`)}
    </div>
    <div class="zm-actions">${btn('vpnBucketsSave', 'Сохранить и применить', 'pri')}</div>`;
  return h;
}

function vpnTechHTML(st) {
  const rows = (st.subs || []).map(s => row(esc(s.name),
    `${s.url ? 'по ссылке · ' + esc(vpnMaskURL(s.url)) : 'текст'} · формат: ${esc(s.kind || '—')} · серверов: ${s.nodes}, с проблемами: ${s.skipped}`)).join('');
  return `<details><summary style="cursor:pointer"><b>Показать технические детали</b></summary>
    <div style="margin-top:8px">${rows || '<p class="empty">Подписок нет</p>'}
    <p class="hint">Серверы подписок встроены в общий конфиг mihomo группами «VPN» и «VPN · авто». Сырой конфиг и журнал движка — на странице Mixomo и в «Серверы и группы» ниже.</p></div></details>`;
}

ZM.page('vpn', {
  title: 'VPN',
  noAutoRefresh: true,
  dot: d => d && d.routing && d.routing.config && d.routing.config.vpn && d.routing.config.vpn.enabled
    ? (d.routing.running ? 'ok' : 'bad') : '',
  async render() {
    const st = this.st = await ZM.api('vpn_status');
    this.selCountry = undefined;
    let h = `<div id="vpnTop">${vpnTopHTML(st)}</div>`;
    h += card('Добавить подписку', `
      <p class="hint">Вставьте ссылку на подписку или её текст целиком — панель сама поймёт формат (Clash, base64 или список ссылок vless / vmess / trojan / ss / hysteria2 / tuic).</p>
      <textarea class="mono" id="vpnNew" style="min-height:64px" placeholder="https://… или текст подписки"></textarea>
      <div class="zm-actions">${btn('vpnAdd', 'Добавить', 'pri')}</div>`);
    h += card('Мои подписки', `<div id="vpnSubs">${vpnSubsHTML(st)}</div>`);
    h += card('Серверы', `<div id="vpnNodes">${vpnNodesHTML(st, this.selCountry)}</div>`,
      btn('vpnPing', 'Проверить задержку', 'sm'));
    h += card('Куда что идёт', `<div id="vpnBuckets">${vpnBucketsHTML(st)}</div>`);
    h += explainCard();
    h += card('Технические детали', vpnTechHTML(st));
    h += serversCard();
    return h;
  },
  async update() {
    if (!this.st) return;
    const st = this.st = await ZM.api('vpn_status').catch(() => null);
    if (!st) return;
    const set = (id, html) => { const e = document.getElementById(id); if (e) e.innerHTML = html; };
    set('vpnTop', vpnTopHTML(st));
    set('vpnSubs', vpnSubsHTML(st));
    set('vpnNodes', vpnNodesHTML(st, this.selCountry));
    const bw = document.getElementById('vpnBuckets');
    if (bw && !bw.contains(document.activeElement)) bw.innerHTML = vpnBucketsHTML(st);
  },
  act: Object.assign({}, rtActs, {
    vpnOnOff(b) { ZM.call('vpn_enable', { on: b.checked }, { title: 'VPN', mode: 'quiet', busy: b }); },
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
    vpnCountry(b) {
      const cc = b.dataset.cc;
      const cur = this.selCountry === undefined ? vpnResolvedSel : this.selCountry;
      this.selCountry = cur === cc ? null : cc;
      const e = document.getElementById('vpnNodes');
      if (e && this.st) e.innerHTML = vpnNodesHTML(this.st, this.selCountry);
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
      const old = b.innerHTML;
      b.innerHTML = '<span class="spin"></span>';
      try { await ZM.api('vpn_ping'); } catch (e) { ZM.toast(e.message, 'err'); }
      b.innerHTML = old; // the button lives outside the re-rendered containers
      await this.update();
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
    vpnBucketsSave() {
      ZM.call('vpn_buckets', { buckets: { vpn: val('bkV'), direct: val('bkD'), zapret: val('bkZ') } }, { title: 'Маршрутизация', mode: 'auto' });
    },
  }),
});

// The picked country block lives in the page's selCountry (see vpnCountry),
// so partial refreshes keep the user's place without any DOM tracking.
