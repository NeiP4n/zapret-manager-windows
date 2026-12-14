'use strict';

let simpleRouteState = null;
let simpleUndo = null;
let simpleApplying = false;
let simpleRemovedPresetDomains = new Set();
let simpleStatus = null;

const simpleLaneMeta = {
  zapret: { title: 'Zapret', desc: 'Обход блокировок без VPN', icon: 'shield' },
  vpn: { title: 'Через VPN', desc: 'Через выбранный VPN-сервер', icon: 'vpn' },
  direct: { title: 'Напрямую', desc: 'Без VPN и Zapret', icon: 'direct' },
};

function simpleRouteRows(bucket) {
  const entries = simpleRouteState && simpleRouteState[bucket] || [];
  if (!entries.length) return '<div class="zm-simple-empty">Перетащите сюда сайт или нажмите маршрут в карточке</div>';
  return entries.map((entry, i) => {
    const app = /\.exe$/i.test(entry.text);
    return `<article class="zm-simple-entry ${entry.on ? '' : 'is-off'}" draggable="true" data-route-entry="1" data-bucket="${bucket}" data-i="${i}">
      <span class="zm-simple-entry-icon">${ZMRoutePresets.icon(app ? 'app' : 'globe')}</span>
      <span class="zm-simple-entry-text"><b>${esc(entry.text)}</b><small>${app ? 'Приложение' : 'Сайт'}${entry.on ? '' : ' · выключено'}</small></span>
      <select aria-label="Маршрут для ${esc(entry.text)}" data-chg="simpleRouteChange" data-bucket="${bucket}" data-i="${i}" ${simpleApplying ? 'disabled' : ''}>
        ${['zapret', 'vpn', 'direct'].map(id => `<option value="${id}" ${id === bucket ? 'selected' : ''}>${simpleLaneMeta[id].title}</option>`).join('')}
      </select>
      <button class="btn sm dng" data-act="simpleRouteDelete" data-bucket="${bucket}" data-i="${i}" aria-label="Удалить ${esc(entry.text)}" ${simpleApplying ? 'disabled' : ''}>${ZMRoutePresets.icon('close')}</button>
    </article>`;
  }).join('');
}

function simpleMapHTML(st) {
  simpleStatus = st;
  if (!simpleRouteState) simpleRouteState = ZMRoutePresets.parseBuckets(st.buckets || {}, st.buckets_off || {});
  let warnings = st.bucket_warnings && st.bucket_warnings.length
    ? notice('warn', st.bucket_warnings.map(esc).join('<br>')) : '';
  if ((simpleRouteState.zapret || []).some(entry => /\.exe$/i.test(entry.text))) {
    warnings += notice('warn', 'Маршрут Zapret не гарантирует выборочную обработку отдельной программы по .exe. Для приложений используйте маршруты «Через VPN» или «Напрямую».');
  }
  const status = st.enabled
    ? `<span class="zm-simple-status is-on">${ZMRoutePresets.icon('check')} VPN включён${st.active_label ? ' · ' + esc(st.active_label) : ''}</span>`
    : '<span class="zm-simple-status">VPN выключен</span>';
  return `<section class="zm-simple-page">
    <div class="zm-simple-heading"><div><h2>Путь трафика</h2><p>Выберите, как сайты и приложения подключаются к интернету.</p></div>${status}</div>
    ${warnings}
    <div class="zm-simple-overview"><span>${ZMRoutePresets.icon('app')} Приложение или сайт</span><span class="zm-simple-arrow">${ZMRoutePresets.icon('arrow')}</span><span>Выбранный маршрут</span><span class="zm-simple-arrow">${ZMRoutePresets.icon('arrow')}</span><span>${ZMRoutePresets.icon('globe')} Интернет</span></div>
    <div class="zm-simple-lanes">${['zapret', 'vpn', 'direct'].map(bucket => {
      const meta = simpleLaneMeta[bucket];
      const count = (simpleRouteState[bucket] || []).length;
      const unavailable = bucket === 'vpn' && (!st.enabled || !(st.nodes || []).some(n => !n.bad));
      const availability = bucket === 'vpn' ? (unavailable ? 'VPN выключен или нет рабочего сервера' : 'VPN готов') : bucket === 'zapret' ? (st.zapret_on ? 'Zapret включён' : 'Если Zapret выключен, трафик пойдёт напрямую') : 'Без дополнительной обработки';
      return `<section class="zm-simple-lane" data-route-lane="${bucket}">
        <header><span class="zm-simple-lane-icon">${ZMRoutePresets.icon(meta.icon)}</span><div><h3>${meta.title}</h3><p>${meta.desc}</p><small class="zm-simple-availability ${unavailable ? 'is-warn' : ''}">${availability}</small></div><span class="zm-simple-count">${count}</span></header>
        <div class="zm-simple-lane-entries">${simpleRouteRows(bucket)}</div>
      </section>`;
    }).join('')}</div>
    <div class="zm-simple-add"><div><h3>Добавить сайты и приложения</h3><p>Выберите готовый набор или добавьте своё правило.</p></div>
      <div class="zm-simple-actions"><button class="btn" data-act="simplePresetOpen" ${simpleApplying ? 'disabled' : ''}>${ZMRoutePresets.icon('plus')} Готовый набор</button><button class="btn pri" data-act="simpleCustomOpen" ${simpleApplying ? 'disabled' : ''}>Добавить своё</button></div>
    </div>
    ${simpleUndo ? `<div class="zm-simple-undo">Изменение применено. <button class="btn sm" data-act="simpleUndo" ${simpleApplying ? 'disabled' : ''}>${ZMRoutePresets.icon('undo')} Отменить</button></div>` : ''}
    <p class="hint">Изменения применяются сразу. Можно перетащить карточку в другой маршрут или выбрать его в списке.</p>
  </section>`;
}

function simpleBucketsMatch(actual, wanted) {
  if (!actual) return false;
  for (const bucket of ['vpn', 'direct', 'zapret']) {
    if (String(actual.buckets?.[bucket] || '') !== String(wanted.buckets?.[bucket] || '')) return false;
    if (String(actual.buckets_off?.[bucket] || '') !== String(wanted.off?.[bucket] || '')) return false;
  }
  return true;
}

function simplePresetDialog() {
  simpleRemovedPresetDomains = new Set();
  const groups = Object.entries(ZMRoutePresets.groups);
  const rows = groups.map(([id, group]) => `<section class="zm-preset-group"><h4>${esc(group.title)}</h4><div class="zm-preset-grid">${group.bundles.map(bundleID => {
    const b = ZMRoutePresets.bundles[bundleID];
    return `<div class="zm-preset-card"><label class="zm-preset-item"><input type="checkbox" data-preset="${b.id}" data-chg="simplePresetItemToggle"><span class="zm-preset-check">${ZMRoutePresets.icon('check')}</span><span><b>${esc(b.title)}</b><small>${b.domains.length} доменов</small></span><span class="zm-preset-info" aria-hidden="true">${ZMRoutePresets.icon('info')}</span></label>
      <details class="zm-preset-domains-list"><summary>Посмотреть и убрать домены</summary><div>${b.domains.map(domain => `<label><input type="checkbox" checked data-preset-domain="${esc(domain)}" data-preset-owner="${b.id}" data-chg="simplePresetDomain"> ${esc(domain)}</label>`).join('')}</div></details></div>`;
  }).join('')}</div></section>`).join('');
  const dialog = ZM.modal(`<h3>Готовые наборы сайтов</h3><p class="muted">Выберите сервисы — все нужные домены добавятся вместе.</p>
    <div class="zm-preset-bulk">${Object.entries(ZMRoutePresets.groups).map(([id, group]) => `<label><input type="checkbox" data-chg="simplePresetGroup" data-group="${esc(id)}"> Все: ${esc(group.title.toLowerCase())}</label>`).join('')}</div>
    <div class="zm-preset-list">${rows}</div>
    <div class="zm-preset-footer"><button class="btn" data-act="simpleCustomFromPreset">Своё правило…</button><label>Направить трафик <select id="simplePresetRoute">${['zapret','vpn','direct'].map(id => `<option value="${id}">${simpleLaneMeta[id].title}</option>`).join('')}</select></label>
      <button class="btn" data-x="no">Отмена</button><button class="btn pri" data-act="simplePresetApply">Добавить выбранные</button></div>`);
  dialog.addEventListener('click', e => { if (e.target.closest('[data-x="no"]')) ZM.closeModal(); });
  return dialog;
}

async function simpleRefresh() {
  const st = await ZM.api('vpn_status');
  simpleRouteState = ZMRoutePresets.parseBuckets(st.buckets || {}, st.buckets_off || {});
  const el = document.getElementById('page');
  if (ZM.cur === 'simple' && el) {
    el.innerHTML = simpleMapHTML(st);
    ZM.pages.simple.mounted(el);
  }
}

async function simpleCommit(nextState, title = 'Маршрут') {
  if (simpleApplying) return false;
  const previous = JSON.parse(JSON.stringify(simpleRouteState));
  if (JSON.stringify(previous) === JSON.stringify(nextState)) {
    ZM.closeModal();
    ZM.toast('Эти маршруты уже добавлены', 'ok');
    return true;
  }
  simpleApplying = true;
  simpleRouteState = nextState;
  const page = document.getElementById('page');
  if (page && ZM.cur === 'simple') page.innerHTML = simpleMapHTML(simpleStatus || {});
  const wanted = ZMRoutePresets.serializeBuckets(nextState);
  const result = await ZM.call('vpn_buckets', wanted, {
    title, mode: 'silent', reload: false,
    onFailure: async () => {
      // The rules are persisted before the fail-closed routing-policy apply.
      // Reflect a saved edit without leaving a scary failed-job window open.
      const current = await ZM.api('vpn_status').catch(() => null);
      if (!simpleBucketsMatch(current, wanted)) return false;
      simpleUndo = previous;
      simpleRouteState = ZMRoutePresets.parseBuckets(current.buckets || {}, current.buckets_off || {});
      ZM.toast('Маршрут сохранён, но применить его не удалось. Проверьте адрес VPN-сервера в подписке.', 'err');
      return true;
    },
  });
  simpleApplying = false;
  if (!result) {
    await simpleRefresh().catch(() => {});
    return false;
  }
  simpleUndo = previous;
  await simpleRefresh().catch(() => {});
  return true;
}

ZM.page('simple', {
  title: 'Главная', noAutoRefresh: true,
  async render() {
    simpleUndo = null;
    simpleRouteState = null;
    const st = await ZM.api('vpn_status');
    simpleRouteState = ZMRoutePresets.parseBuckets(st.buckets || {}, st.buckets_off || {});
    return simpleMapHTML(st);
  },
  mounted(el) {
    el.querySelectorAll('[data-route-entry]').forEach(card => {
      card.addEventListener('dragstart', e => {
        e.dataTransfer.setData('text/plain', JSON.stringify({ bucket: card.dataset.bucket, i: +card.dataset.i }));
        e.dataTransfer.effectAllowed = 'move';
      });
    });
    el.querySelectorAll('[data-route-lane]').forEach(lane => {
      lane.addEventListener('dragover', e => { e.preventDefault(); lane.classList.add('is-drop'); });
      lane.addEventListener('dragleave', e => { if (!lane.contains(e.relatedTarget)) lane.classList.remove('is-drop'); });
      lane.addEventListener('drop', e => {
        e.preventDefault(); lane.classList.remove('is-drop');
        try { const from = JSON.parse(e.dataTransfer.getData('text/plain')); this.moveEntry(from.bucket, from.i, lane.dataset.routeLane); } catch (_) {}
      });
    });
  },
  async moveEntry(fromBucket, index, toBucket) {
    if (!simpleRouteState || fromBucket === toBucket) return;
    const next = JSON.parse(JSON.stringify(simpleRouteState));
    const [entry] = next[fromBucket].splice(index, 1);
    if (entry) next[toBucket].push(entry);
    await simpleCommit(next, 'Перенос маршрута');
  },
  act: {
    async simpleRouteChange(el) { await this.moveEntry(el.dataset.bucket, +el.dataset.i, el.value); },
    simplePresetGroup(el) {
      document.querySelectorAll('#modal [data-preset]').forEach(box => {
        const bundle = ZMRoutePresets.bundles[box.dataset.preset];
        if (bundle && bundle.category === el.dataset.group) {
          box.checked = el.checked;
          document.querySelectorAll(`#modal [data-preset-owner="${CSS.escape(box.dataset.preset)}"]`).forEach(domainBox => { domainBox.disabled = !el.checked; });
        }
      });
    },
    simplePresetItemToggle(el) {
      document.querySelectorAll(`#modal [data-preset-owner="${CSS.escape(el.dataset.preset)}"]`).forEach(box => { box.disabled = !el.checked; });
    },
    simplePresetDomain(el) {
      const domain = ZMRoutePresets.normalizeDomain(el.dataset.presetDomain);
      if (el.checked) simpleRemovedPresetDomains.delete(domain); else simpleRemovedPresetDomains.add(domain);
    },
    simpleCustomFromPreset() { ZM.closeModal(); this.simpleCustomOpen(); },
    simplePresetOpen() { simplePresetDialog(); },
    simplePresetInfo(btn) {
      const b = ZMRoutePresets.bundles[btn.dataset.id];
      if (b) ZM.modal(`<h3>${esc(b.title)}</h3><p class="muted">Домены в наборе</p><pre class="zm-preset-domains">${esc(b.domains.join('\n'))}</pre><div class="zm-actions"><button class="btn" data-x="close">Закрыть</button></div>`).addEventListener('click', e => { if (e.target.dataset.x) ZM.closeModal(); });
    },
    async simplePresetApply() {
      const ids = Array.from(document.querySelectorAll('#modal [data-preset]:checked')).map(e => e.dataset.preset);
      if (!ids.length) { ZM.toast('Выберите хотя бы один набор', 'err'); return; }
      const target = val('simplePresetRoute');
      const removed = ids.flatMap(id => Array.from(document.querySelectorAll(`#modal [data-preset-owner="${CSS.escape(id)}"]:not(:checked)`)).map(box => box.dataset.presetDomain));
      const domains = ZMRoutePresets.collectDomains(ids, removed);
      const payload = ZMRoutePresets.findConflicts(domains, simpleRouteState, target);
      if (payload.length) {
        const exact = payload.filter(c => c.kind === 'exact').length;
        const parent = payload.length - exact;
        const accepted = await ZM.confirm('Есть пересечения маршрутов', `${exact ? `${exact} доменов уже указано в другом маршруте. ` : ''}${parent ? `${parent} доменов пересекаются с более широкими правилами. ` : ''}Продолжить и добавить выбранный набор?`, 'Продолжить');
        if (!accepted) return;
      }
      const next = JSON.parse(JSON.stringify(simpleRouteState));
      // Exact entries move to the requested route; disabled state is retained.
      for (const id of ['vpn', 'direct', 'zapret']) {
        if (id === target) continue;
        next[id] = next[id].filter(e => !domains.includes(ZMRoutePresets.normalizeDomain(e.text)));
      }
      next[target] = ZMRoutePresets.mergeEntries(next[target], domains);
      ZM.closeModal();
      await simpleCommit(next, 'Добавление готовых маршрутов');
    },
    async simpleCustomOpen() {
      const apps = await ZM.api('vpn_apps').catch(() => ({ running: [], installed: [] }));
      const appOptions = [...(apps.running || []), ...(apps.installed || [])].filter(a => a.exe).map(a => `<option value="${esc(a.exe)}">${esc(a.name || a.exe)}</option>`).join('');
      const d = ZM.modal(`<h3>Добавить сайт или приложение</h3><p class="muted">Можно добавить свой домен или программу.</p>
        <label class="field"><span>Адрес сайта или .exe</span><input id="simpleCustomValue" placeholder="например, example.com или app.exe"></label>
        ${appOptions ? `<label class="field"><span>Или выбрать программу</span><select id="simpleCustomApp"><option value="">Выберите установленную программу</option>${appOptions}</select></label>` : ''}
        <label class="field"><span>Маршрут</span><select id="simpleCustomRoute">${['zapret','vpn','direct'].map(id => `<option value="${id}">${simpleLaneMeta[id].title}</option>`).join('')}</select></label>
        <div class="zm-actions"><button class="btn" data-x="no">Отмена</button><button class="btn pri" data-act="simpleCustomApply">Добавить</button></div>`);
      d.classList.add('zm-simple-custom-dialog');
      d.addEventListener('click', e => { if (e.target.closest('[data-x="no"]')) ZM.closeModal(); });
      d.addEventListener('change', e => { if (e.target.id === 'simpleCustomApp') document.getElementById('simpleCustomValue').value = e.target.value; });
    },
    async simpleCustomApply() {
      const text = (val('simpleCustomValue') || '').trim();
      const target = val('simpleCustomRoute');
      if (!text) { ZM.toast('Введите адрес сайта или выберите программу', 'err'); return; }
      const next = JSON.parse(JSON.stringify(simpleRouteState));
      for (const id of ['vpn', 'direct', 'zapret']) {
        if (id !== target) next[id] = next[id].filter(e => e.text.toLowerCase() !== text.toLowerCase());
      }
      next[target] = ZMRoutePresets.mergeEntries(next[target], [text]);
      ZM.closeModal();
      await simpleCommit(next, 'Добавление маршрута');
    },
    async simpleRouteDelete(btn) {
      const next = JSON.parse(JSON.stringify(simpleRouteState));
      next[btn.dataset.bucket].splice(+btn.dataset.i, 1);
      await simpleCommit(next, 'Удаление маршрута');
    },
    async simpleUndo() {
      if (!simpleUndo || simpleApplying) return;
      const restore = simpleUndo;
      simpleUndo = null;
      await simpleCommit(restore, 'Отмена изменения');
    },
  },
});
