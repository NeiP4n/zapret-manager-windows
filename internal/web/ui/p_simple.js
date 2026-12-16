'use strict';

let simpleRouteState = null;
let simpleUndo = null;
let simpleApplying = false;
let simpleStatus = null;

const simpleLaneMeta = {
  zapret: { title: 'Zapret', desc: 'Обход блокировок без VPN', icon: 'shield' },
  vpn: { title: 'Через VPN', desc: 'Через выбранный VPN-сервер', icon: 'vpn' },
  direct: { title: 'Напрямую', desc: '', icon: 'direct' },
};

function routeAddActionsHTML() {
  return `<div class="zm-simple-add"><div><h3>Добавить сайты и приложения</h3><p>Выберите готовый набор или добавьте своё правило.</p></div>
    <div class="zm-simple-actions"><button class="btn" data-act="routeListsOpen">Свои списки</button><button class="btn" data-act="simplePresetOpen" ${simpleApplying ? 'disabled' : ''}>${ZMRoutePresets.icon('plus')} Готовый набор</button><button class="btn pri" data-act="simpleCustomOpen" ${simpleApplying ? 'disabled' : ''}>Добавить своё</button></div></div>`;
}

const SIMPLE_LIST_BATCH = 32;
const simpleRouteOpen = new Set();
const simpleRouteClosed = new Set();
const simpleRouteLimits = new Map();

function simpleRouteGroups(bucket) { return routeCategoryGroups(simpleRouteState?.[bucket] || []); }
function simpleRouteRow(bucket, entry, i, editor='simple') {
    const app = /\.exe$/i.test(entry.text);
    return `<article class="zm-simple-entry ${entry.on ? '' : 'is-off'}" data-route-entry="1" data-bucket="${bucket}" data-i="${i}" data-route-key="${esc(entry.text)}">
      <button type="button" class="route-drag-handle" data-route-handle title="Перетащите правило или используйте стрелки влево и вправо" aria-label="Переместить ${esc(entry.text)}: стрелки влево и вправо">${ZMRoutePresets.icon('grip')}</button>
      <button type="button" class="zm-simple-entry-icon route-state-toggle" data-act="${editor==='vpn'?'vpnRouteToggle':'simpleRouteToggle'}" data-bucket="${bucket}" data-i="${i}" aria-pressed="${!!entry.on}" title="${entry.on?'Отключить правило':'Включить правило'}">${ZMRoutePresets.icon(app ? 'app' : 'globe')}</button>
      <span class="zm-simple-entry-text"><b>${esc(routeDisplayName(entry.text))}</b><small>${app ? 'Приложение' : 'Сайт'}${entry.on ? '' : ' · выключено'}</small></span>
      <button class="btn sm route-rename" data-act="routeAliasOpen" data-bucket="${bucket}" data-i="${i}" title="Изменить название" aria-label="Изменить название ${esc(entry.text)}">${ZMRoutePresets.icon('edit')}</button>
      <button class="btn sm dng" data-act="${editor==='vpn'?'vpnRouteDelete':'simpleRouteDelete'}" data-bucket="${bucket}" data-i="${i}" aria-label="Удалить ${esc(entry.text)}" ${simpleApplying ? 'disabled' : ''}>${ZMRoutePresets.icon('close')}</button>
    </article>`;
}
function simpleRouteGroupBody(bucket, group, limit) {
  return group.entries.slice(0,limit).map(({entry,i})=>simpleRouteRow(bucket,entry,i)).join('') +
    (group.entries.length>limit ? `<button class="btn sm zm-list-more" data-act="simpleRouteMore" data-bucket="${esc(bucket)}" data-group="${esc(group.id)}">Показать ещё ${Math.min(SIMPLE_LIST_BATCH,group.entries.length-limit)} · осталось ${group.entries.length-limit}</button>` : '');
}
function simpleRouteRows(bucket) {
  const groups = orderedRouteCategories(bucket,simpleRouteGroups(bucket));
  if (!groups.length) return '<div class="zm-simple-empty">Перетащите сюда сайт или приложение</div>';
  return groups.map((group,i)=>{
    const key=bucket+':'+group.id, open=simpleRouteOpen.has(key)||(!simpleRouteClosed.has(key)&&i===0);
    const limit=simpleRouteLimits.get(key)||SIMPLE_LIST_BATCH;
    return `<details class="zm-route-category zm-disclosure" data-route-category="${esc(group.id)}" data-category-order-id="${esc(group.id)}" data-category-order-scope="${bucket}" data-bucket="${bucket}" ${open?'open':''}>${routeCategoryHeader(group.title,group.entries.length,bucket,group.id,i,groups.length)}<div class="zm-route-category-body">${open?simpleRouteGroupBody(bucket,group,limit):''}</div></details>`;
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
  const states = routeFlowStates(st);
  const vpn = states.vpn;
  const status = `<span class="zm-simple-status ${vpn.kind === 'ok' ? 'is-on' : vpn.kind === 'warn' ? 'is-warn' : ''}">${ZMRoutePresets.icon('vpn')} ${esc(vpn.label)}${vpn.kind === 'ok' && st.active_label ? ' · ' + esc(st.active_label) : ''}</span>`;
  return `<section class="zm-simple-page">
    <div class="zm-simple-heading"><div><h2>Путь трафика</h2><p>Выберите, как сайты и приложения подключаются к интернету.</p></div><div id="simpleRouteStatus">${status}</div></div>
    ${warnings}
    ${card('Куда направлять трафик', `<p class="hint">Маршрут для трафика без отдельного правила.</p><div id="dashboardTrafficMode">${vpnSimpleModeHTML(st)}</div>`, null, 'dashboard-traffic')}
    <div id="simpleRouteFlow">${routeFlowOverview(st, simpleRouteState)}</div>
    <div class="zm-simple-lanes">${['zapret', 'vpn', 'direct'].map(bucket => {
      const meta = simpleLaneMeta[bucket];
      const count = (simpleRouteState[bucket] || []).length;
      const state = states[bucket];
      return `<section class="zm-simple-lane" data-route-lane="${bucket}">
        <header><span class="zm-simple-lane-icon">${ZMRoutePresets.icon(meta.icon)}</span><div><h3>${meta.title}</h3>${meta.desc ? `<p>${meta.desc}</p>` : ''}<small class="zm-simple-availability is-${state.kind}" data-route-status="${bucket}">${esc(state.label)}</small></div><span class="zm-simple-count">${count}</span></header>
        <div class="zm-simple-lane-entries">${simpleRouteRows(bucket)}</div>
      </section>`;
    }).join('')}</div>
    ${routeAddActionsHTML()}
    ${simpleUndo ? `<div class="zm-simple-undo">Изменение применено. <button class="btn sm" data-act="simpleUndo" ${simpleApplying ? 'disabled' : ''}>${ZMRoutePresets.icon('undo')} Отменить</button></div>` : ''}
    <p class="hint">Изменения правил применяются сразу. Перетащите правило в другой маршрут. С клавиатуры используйте стрелки влево и вправо на значке перемещения.</p>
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

const PRESET_BATCH = 24, DOMAIN_BATCH = 40;
let presetChoice = new Set(), presetExcluded = new Map(), presetLimits = new Map(), presetTarget = 'zapret';
function presetGroupIDs(id) {
  return (ZMRoutePresets.groups[id]?.bundles || []).filter(key=>ZMRoutePresets.bundles[key]);
}
function presetEntries(id) {
  const b=ZMRoutePresets.bundles[id];
  return [...(b.domains||[]).map(text=>({text,app:false})),...(b.apps||[]).map(text=>({text,app:true}))];
}
function presetEntryAllowed(entry) { return !entry.app || presetTarget !== 'zapret'; }
function presetCountText(id) {
  const entries=presetEntries(id), allowed=entries.filter(presetEntryAllowed), excluded=presetExcluded.get(id)||new Set();
  return allowed.filter(e=>!excluded.has(ZMRoutePresets.normalizeDomain(e.text))).length+' / '+allowed.length+' правил'+
    (presetTarget==='zapret'&&entries.some(e=>e.app)?' · .exe только VPN/напрямую':'');
}
function presetDomainBody(id, limit = DOMAIN_BATCH) {
  const entries=presetEntries(id), excluded=presetExcluded.get(id)||new Set();
  const visible=entries.slice(0,limit);
  const section=(items,app)=>{
    if(!items.length)return '';
    return `<section class="zm-preset-target-section" data-target-type="${app?'app':'domain'}"><h5>${app?'Программы (.exe)':'Домены'}</h5>${app&&presetTarget==='zapret'?'<p class="hint">Zapret не поддерживает выбор трафика по имени процесса. Для этих правил выберите VPN или «Напрямую».</p>':''}${items.map(entry=>`<label class="zm-check-row"><input type="checkbox" ${presetEntryAllowed(entry)&&!excluded.has(ZMRoutePresets.normalizeDomain(entry.text))?'checked':''} data-preset-domain="${esc(entry.text)}" data-preset-owner="${esc(id)}" data-preset-app="${entry.app?'1':'0'}" data-chg="simplePresetDomain" ${presetChoice.has(id)&&presetEntryAllowed(entry)?'':'disabled'}><span>${esc(entry.text)}</span></label>`).join('')}</section>`;
  };
  return section(visible.filter(e=>!e.app),false)+section(visible.filter(e=>e.app),true)+
    (entries.length>limit?`<button class="btn sm zm-list-more" data-act="simplePresetDomainMore" data-id="${esc(id)}" data-limit="${limit}">Показать ещё ${Math.min(DOMAIN_BATCH,entries.length-limit)} · осталось ${entries.length-limit}</button>`:'');
}
function presetCard(id) {
  const b=ZMRoutePresets.bundles[id];
  return `<div class="zm-preset-card"><label class="zm-preset-item"><input type="checkbox" data-preset="${esc(id)}" data-chg="simplePresetItemToggle" ${presetChoice.has(id)?'checked':''}><span><b>${esc(b.title)}</b><small data-preset-count="${esc(id)}">${esc(presetCountText(id))}</small></span></label><details class="zm-preset-domains-list zm-disclosure" data-preset-detail="${esc(id)}"><summary>Домены и программы</summary><div class="zm-preset-domain-body"></div></details></div>`;
}
function presetGroupBody(id, limit) {
  const ids=presetGroupIDs(id);
  return `<label class="zm-check-row zm-preset-select-all"><input type="checkbox" data-chg="simplePresetGroup" data-group="${esc(id)}"><span>Выбрать всю категорию</span></label><div class="zm-preset-grid">${ids.slice(0,limit).map(presetCard).join('')}</div>`+
    (ids.length>limit?`<button class="btn sm zm-list-more" data-act="simplePresetMore" data-group="${esc(id)}">Показать ещё ${Math.min(PRESET_BATCH,ids.length-limit)} · осталось ${ids.length-limit}</button>`:'');
}
function syncPresetSelection(dialog) {
  dialog.querySelectorAll('[data-preset]').forEach(box=>{box.checked=presetChoice.has(box.dataset.preset);});
  dialog.querySelectorAll('[data-preset-owner]').forEach(box=>{
    const id=box.dataset.presetOwner;
    const allowed=presetEntryAllowed({app:box.dataset.presetApp==='1'});
    box.checked=allowed&&!(presetExcluded.get(id)||new Set()).has(ZMRoutePresets.normalizeDomain(box.dataset.presetDomain));
    box.disabled=!presetChoice.has(id)||!allowed;
  });
  dialog.querySelectorAll('[data-preset-count]').forEach(label=>{label.textContent=presetCountText(label.dataset.presetCount);});
  for (const group of dialog.querySelectorAll('[data-preset-group]')) {
    const ids=presetGroupIDs(group.dataset.presetGroup), count=ids.filter(id=>presetChoice.has(id)).length;
    group.querySelector('.zm-category-count').textContent=count+' / '+ids.length;
    const all=group.querySelector('[data-group]');
    if(all){all.checked=!!ids.length&&count===ids.length;all.indeterminate=count>0&&count<ids.length;}
  }
  const count=dialog.querySelector('#simplePresetCount');
  if(count)count.textContent='Выбрано наборов: '+presetChoice.size;
}
function simplePresetDialog() {
  presetChoice=new Set();presetExcluded=new Map();presetLimits=new Map();presetTarget='zapret';
  const groups=orderedRouteCategories('presets',Object.entries(ZMRoutePresets.groups).filter(([id])=>presetGroupIDs(id).length),item=>item[0]);
  const rows=groups.map(([id,group],i)=>`<details class="zm-preset-group zm-disclosure" data-preset-group="${esc(id)}" data-category-order-id="${esc(id)}" data-category-order-scope="presets" ${i===0?'open':''}>${routeCategoryHeader(group.title,'0 / '+presetGroupIDs(id).length,'presets',id,i,groups.length)}<div class="zm-preset-group-body">${i===0?presetGroupBody(id,PRESET_BATCH):''}</div></details>`).join('');
  const dialog=ZM.modal(`<h3>Готовые наборы сайтов и игр</h3><p class="muted">Раскройте категорию, выберите нужные сервисы и назначьте им маршрут.</p><div class="zm-preset-list">${rows}</div>
    <div class="zm-preset-footer"><span id="simplePresetCount" role="status">Выбрано наборов: 0</span><button class="btn" data-act="simpleCustomFromPreset">Своё правило…</button><label>Маршрут <select id="simplePresetRoute" data-chg="simplePresetRouteChange">${['zapret','vpn','direct'].map(id=>`<option value="${id}">${simpleLaneMeta[id].title}</option>`).join('')}</select></label><button class="btn" data-x="no">Отмена</button><button class="btn pri" data-act="simplePresetApply">Добавить выбранные</button></div>`);
  dialog.classList.add('zm-preset-dialog');
  dialog.addEventListener('click',e=>{if(e.target.closest('[data-x="no"]'))ZM.closeModal();});
  dialog.addEventListener('toggle',e=>{
    const d=e.target;
    if(!d.open)return;
    if(d.matches('[data-preset-group]')){
      const body=d.querySelector('.zm-preset-group-body');
      if(!body.children.length)body.innerHTML=presetGroupBody(d.dataset.presetGroup,presetLimits.get(d.dataset.presetGroup)||PRESET_BATCH);
    }else if(d.matches('[data-preset-detail]')){
      const body=d.querySelector('.zm-preset-domain-body');
      if(!body.children.length)body.innerHTML=presetDomainBody(d.dataset.presetDetail);
    }else return;
    syncPresetSelection(dialog);
  },true);
  syncPresetSelection(dialog);
  return dialog;
}

async function simpleRefresh(navigation = ZM.navigationEpoch) {
  if(ZM.cur!=='simple'||ZM.navigationEpoch!==navigation)return;
  const render=ZM.renderEpoch;
  const st = await ZM.api('vpn_status');
  if(ZM.cur!=='simple'||ZM.navigationEpoch!==navigation||ZM.renderEpoch!==render)return;
  simpleRouteState = ZMRoutePresets.parseBuckets(st.buckets || {}, st.buckets_off || {});
  const el = document.getElementById('page');
  if (ZM.cur === 'simple' && el) {
    el.innerHTML = simpleMapHTML(st);
    ZM.pages.simple.mounted(el);
  }
}

async function simpleCommit(nextState, title = 'Маршрут') {
  if (simpleApplying || ZM.cur!=='simple') return false;
  const navigation=ZM.navigationEpoch;
  const current=()=>ZM.cur==='simple'&&ZM.navigationEpoch===navigation;
  const previous = JSON.parse(JSON.stringify(simpleRouteState));
  if (JSON.stringify(previous) === JSON.stringify(nextState)) {
    ZM.closeModal();
    ZM.toast('Эти маршруты уже добавлены', 'ok');
    return true;
  }
  simpleApplying = true;
  simpleRouteState = nextState;
  const page = document.getElementById('page');
  if (page && current()) { page.innerHTML = simpleMapHTML(simpleStatus || {}); ZM.pages.simple.mounted(page); }
  const wanted = ZMRoutePresets.serializeBuckets(nextState);
  const result = await ZM.call('vpn_buckets', wanted, {
    title, mode: 'silent', reload: false,
    onFailure: async () => {
      // The rules are persisted before the fail-closed routing-policy apply.
      // Reflect a saved edit without leaving a scary failed-job window open.
      const current = await ZM.api('vpn_status').catch(() => null);
      if (!simpleBucketsMatch(current, wanted)) return false;
      if(ZM.cur==='simple'&&ZM.navigationEpoch===navigation){
        simpleUndo = previous;
        simpleRouteState = ZMRoutePresets.parseBuckets(current.buckets || {}, current.buckets_off || {});
      }
      ZM.toast('Маршрут сохранён, но применить его не удалось. Проверьте адрес VPN-сервера в подписке.', 'err');
      return true;
    },
  });
  simpleApplying = false;
  if (!current()) {
    // If the user returned while the write was pending, re-read that visit.
    if(ZM.cur==='simple') await simpleRefresh().catch(()=>{});
    return !!result;
  }
  if (!result) {
    await simpleRefresh(navigation).catch(() => {});
    return false;
  }
  simpleUndo = previous;
  await simpleRefresh(navigation).catch(() => {});
  return true;
}

ZM.page('simple', {
  title: 'Главная', noAutoRefresh: true,
  cancelStatusRead() {
    const request=this.statusRequest;this.statusRequest=null;request?.controller?.abort();
  },
  unmounted() { this.cancelStatusRead(); },
  async render() {
    this.cancelStatusRead();
    const navigation=ZM.navigationEpoch,render=ZM.renderEpoch;
    const st = await ZM.api('vpn_status');
    if(ZM.cur!=='simple'||ZM.navigationEpoch!==navigation||ZM.renderEpoch!==render)return;
    simpleUndo = null;
    simpleRouteState = ZMRoutePresets.parseBuckets(st.buckets || {}, st.buckets_off || {});
    return simpleMapHTML(st);
  },
  live() {
    if (simpleApplying || this.statusRequest) return;
    const navigation = ZM.navigationEpoch, render=ZM.renderEpoch;
    const request=this.statusRequest={controller:typeof AbortController==='function' ? new AbortController() : null};
    const current=()=>this.statusRequest===request && ZM.cur==='simple' && ZM.navigationEpoch===navigation && ZM.renderEpoch===render && !simpleApplying;
    return ZM.api('vpn_status',{}, {signal:request.controller?.signal}).then(st => {
      if (!current()) return;
      simpleStatus = st;
      const mode = document.getElementById('dashboardTrafficMode');
      if (mode && !mode.contains(document.activeElement) && mode.dataset.mode !== st.traffic_mode) {
        mode.innerHTML = vpnSimpleModeHTML(st); mode.dataset.mode = st.traffic_mode || '';
      }
      const states = routeFlowStates(st), vpn = states.vpn;
      const flow = document.getElementById('simpleRouteFlow');
      const status = document.getElementById('simpleRouteStatus');
      if (flow) flow.innerHTML = routeFlowOverview(st, simpleRouteState);
      if (status) status.innerHTML = `<span class="zm-simple-status ${vpn.kind === 'ok' ? 'is-on' : vpn.kind === 'warn' ? 'is-warn' : ''}">${ZMRoutePresets.icon('vpn')} ${esc(vpn.label)}${vpn.kind === 'ok' && st.active_label ? ' · ' + esc(st.active_label) : ''}</span>`;
      document.querySelectorAll('[data-route-status]').forEach(el => {const state=states[el.dataset.routeStatus]; if(state){el.className='zm-simple-availability is-'+state.kind;el.textContent=state.label;}});
    }).catch(() => {
      if (!current()) return;
      const status = document.getElementById('simpleRouteStatus');
      if (status) status.textContent = 'Состояние недоступно';
      const flow = document.getElementById('simpleRouteFlow');
      if (flow) flow.innerHTML = routeFlowOverview(null, simpleRouteState);
      document.querySelectorAll('[data-route-status]').forEach(el => {el.className='zm-simple-availability is-warn';el.textContent='Состояние недоступно';});
    }).finally(() => {if(this.statusRequest===request)this.statusRequest=null;});
  },
  mounted(el) {
    if (!el.simpleRouteListeners) {
      el.simpleRouteListeners = true;
      bindRouteDrag(el,this);
      el.addEventListener('toggle',e=>{
        const d=e.target;
        if(!d.matches('[data-route-category]'))return;
        const bucket=d.dataset.bucket,id=d.dataset.routeCategory,key=bucket+':'+id;
        if(!d.open){simpleRouteOpen.delete(key);simpleRouteClosed.add(key);return;}
        simpleRouteOpen.add(key);simpleRouteClosed.delete(key);
        const body=d.querySelector('.zm-route-category-body');
        if(!body.children.length){
          const group=simpleRouteGroups(bucket).find(g=>g.id===id);
          if(group)body.innerHTML=simpleRouteGroupBody(bucket,group,simpleRouteLimits.get(key)||SIMPLE_LIST_BATCH);
        }
      },true);
    }

  },
  focusEntry(bucket,text) {
    const index=simpleRouteState?.[bucket]?.findIndex(e=>routeKey(e.text)===routeKey(text));
    if(index==null||index<0)return false;
    const group=simpleRouteGroups(bucket).find(g=>g.entries.some(e=>e.i===index));
    const details=group && Array.from(document.querySelectorAll('#page [data-route-category]')).find(d=>d.dataset.bucket===bucket&&d.dataset.routeCategory===group.id);
    if(!details)return false;
    const key=bucket+':'+group.id,body=details.querySelector('.zm-route-category-body');
    const limit=Math.max(simpleRouteLimits.get(key)||SIMPLE_LIST_BATCH,group.entries.findIndex(e=>e.i===index)+1);
    simpleRouteLimits.set(key,limit);simpleRouteOpen.add(key);simpleRouteClosed.delete(key);details.open=true;
    return focusRouteHandle(body,index,()=>simpleRouteGroupBody(bucket,group,limit));
  },
  async placeEntry(fromBucket,index,toBucket,at,after=false) {
    if(!simpleRouteState || simpleApplying || !Object.hasOwn(simpleLaneMeta,fromBucket) || !Object.hasOwn(simpleLaneMeta,toBucket))return;
    if(toBucket==='zapret' && /\.exe$/i.test(simpleRouteState[fromBucket][index]?.text || '')) {
      ZM.toast('Для приложения выберите VPN или прямой маршрут','err');return;
    }
    if(at===null && fromBucket!==toBucket)return this.moveEntry(fromBucket,index,toBucket);
    if(!Number.isInteger(at) || at===index && fromBucket===toBucket)return;
    const next=JSON.parse(JSON.stringify(simpleRouteState));
    if(!next[fromBucket][index] || !next[toBucket][at])return;
    const anchor=next[toBucket][at];
    const [entry]=next[fromBucket].splice(index,1);
    const position=next[toBucket].indexOf(anchor)+(after?1:0);
    next[toBucket].splice(position,0,entry);
    if(simpleBucketsMatch({buckets:ZMRoutePresets.serializeBuckets(simpleRouteState).buckets,
      buckets_off:ZMRoutePresets.serializeBuckets(simpleRouteState).off},ZMRoutePresets.serializeBuckets(next)))return;
    await simpleCommit(next,fromBucket===toBucket?'Изменение порядка':'Перенос маршрута');
  },
  async moveEntry(fromBucket, index, toBucket) {
    if (!simpleRouteState || simpleApplying || fromBucket === toBucket || !Object.hasOwn(simpleLaneMeta,fromBucket) || !Object.hasOwn(simpleLaneMeta,toBucket) || !Number.isInteger(index) || index<0 || index>=simpleRouteState[fromBucket].length) return;
    const next = JSON.parse(JSON.stringify(simpleRouteState));
    const [entry] = next[fromBucket].splice(index, 1);
    if (entry) next[toBucket].push(entry);
    if(await simpleCommit(next, 'Перенос маршрута') && ZM.cur==='simple'){
      const i=simpleRouteState[toBucket].findIndex(x=>routeKey(x.text)===routeKey(entry.text));
      const group=simpleRouteGroups(toBucket).find(g=>g.entries.some(e=>e.i===i));
      if(group){
        const lane=document.querySelector('[data-route-lane="'+toBucket+'"]');
        const details=Array.from(lane?.querySelectorAll('[data-route-category]')||[]).find(d=>d.dataset.routeCategory===group.id);
        if(details){details.open=true;simpleRouteOpen.add(toBucket+':'+group.id);simpleRouteClosed.delete(toBucket+':'+group.id);
          const body=details.querySelector('.zm-route-category-body');
          if(!body.children.length)body.innerHTML=simpleRouteGroupBody(toBucket,group,Math.max(SIMPLE_LIST_BATCH,group.entries.findIndex(e=>e.i===i)+1));
          const row=body.querySelector('[data-i="'+i+'"]');if(row){row.classList.add('route-arrived');row.scrollIntoView({block:'nearest',behavior:'smooth'});setTimeout(()=>row.classList.remove('route-arrived'),2200);}
        }
      }
      ZM.toast('Перемещено: '+simpleLaneMeta[toBucket].title,'ok');
    }
  },
  act: {
    vpnMode(b) { return ZM.pages.vpn.act.vpnMode(b); },
    async simpleRouteToggle(b) {
      const next=JSON.parse(JSON.stringify(simpleRouteState)),entry=next[b.dataset.bucket]?.[+b.dataset.i];
      if(entry){entry.on=!entry.on;await simpleCommit(next,'Изменение правила');}
    },
    async simpleRouteChange(el) { await this.moveEntry(el.dataset.bucket, +el.dataset.i, el.value); },
    simpleRouteMore(el) {
      const bucket=el.dataset.bucket,id=el.dataset.group,key=bucket+':'+id;
      const group=simpleRouteGroups(bucket).find(g=>g.id===id);
      if(!group)return;
      const body=el.parentElement, limit=(simpleRouteLimits.get(key)||SIMPLE_LIST_BATCH)+SIMPLE_LIST_BATCH;
      simpleRouteLimits.set(key,limit);
      const old=body.querySelectorAll('[data-route-entry]').length;
      el.remove();
      body.insertAdjacentHTML('beforeend',group.entries.slice(old,limit).map(({entry,i})=>simpleRouteRow(bucket,entry,i)).join('')+
        (group.entries.length>limit?`<button class="btn sm zm-list-more" data-act="simpleRouteMore" data-bucket="${esc(bucket)}" data-group="${esc(id)}">Показать ещё ${Math.min(SIMPLE_LIST_BATCH,group.entries.length-limit)} · осталось ${group.entries.length-limit}</button>`:''));
    },
    simplePresetGroup(el) {
      for(const id of presetGroupIDs(el.dataset.group)) el.checked?presetChoice.add(id):presetChoice.delete(id);
      syncPresetSelection(el.closest('.zm-preset-dialog'));
    },
    simplePresetItemToggle(el) {
      const id=el.dataset.preset;
      el.checked?presetChoice.add(id):presetChoice.delete(id);
      syncPresetSelection(el.closest('.zm-preset-dialog'));
    },
    simplePresetDomain(el) {
      const id=el.dataset.presetOwner, domain=ZMRoutePresets.normalizeDomain(el.dataset.presetDomain);
      if(!presetExcluded.has(id))presetExcluded.set(id,new Set());
      const set=presetExcluded.get(id);
      el.checked?set.delete(domain):set.add(domain);
      const label=el.closest('.zm-preset-card')?.querySelector('[data-preset-count]');
      if(label)label.textContent=presetCountText(id);
    },
    simplePresetRouteChange(el) {
      presetTarget=el.value;
      const dialog=el.closest('.zm-preset-dialog');
      // Keep the materialized batch and selection; update the explanatory text.
      dialog.querySelectorAll('[data-preset-detail]').forEach(d=>{
        const body=d.querySelector('.zm-preset-domain-body');
        if(!body.children.length)return;
        const limit=Number(body.querySelector('[data-act=simplePresetDomainMore]')?.dataset.limit)||Math.max(DOMAIN_BATCH,body.querySelectorAll('[data-preset-owner]').length);
        body.innerHTML=presetDomainBody(d.dataset.presetDetail,limit);
      });
      syncPresetSelection(dialog);
    },
    simplePresetMore(el) {
      const id=el.dataset.group, limit=(presetLimits.get(id)||PRESET_BATCH)+PRESET_BATCH;
      presetLimits.set(id,limit);
      const body=el.parentElement,grid=body.querySelector('.zm-preset-grid'),ids=presetGroupIDs(id);
      grid.insertAdjacentHTML('beforeend',ids.slice(grid.children.length,limit).map(presetCard).join(''));
      el.remove();
      if(ids.length>limit)body.insertAdjacentHTML('beforeend',`<button class="btn sm zm-list-more" data-act="simplePresetMore" data-group="${esc(id)}">Показать ещё ${Math.min(PRESET_BATCH,ids.length-limit)} · осталось ${ids.length-limit}</button>`);
      syncPresetSelection(body.closest('.zm-preset-dialog'));
    },
    simplePresetDomainMore(el) {
      const id=el.dataset.id,body=el.parentElement,limit=Number(el.dataset.limit)+DOMAIN_BATCH;
      body.innerHTML=presetDomainBody(id,limit);
      syncPresetSelection(body.closest('.zm-preset-dialog'));
    },
    simpleCustomFromPreset() { return this.act.simpleCustomOpen.call(this); },
    simplePresetOpen() { simplePresetDialog(); },
    simplePresetInfo(btn) {
      const b = ZMRoutePresets.bundles[btn.dataset.id];
      if (b) ZM.modal(`<h3>${esc(b.title)}</h3><p class="muted">Домены в наборе</p><pre class="zm-preset-domains">${esc(b.domains.join('\n'))}</pre><div class="zm-actions"><button class="btn" data-x="close">Закрыть</button></div>`).addEventListener('click', e => { if (e.target.dataset.x) ZM.closeModal(); });
    },
    async simplePresetApply() {
      const navigation=ZM.navigationEpoch;
      const ids = Array.from(presetChoice);
      if (!ids.length) { ZM.toast('Выберите хотя бы один набор', 'err'); return; }
      const target = val('simplePresetRoute');
      const removed = ids.flatMap(id=>Array.from(presetExcluded.get(id)||[]));
      const domains = ZMRoutePresets.collectTargets(ids, removed, target);
      if (!domains.length) { ZM.toast('Нет подходящих правил для выбранного маршрута', 'err'); return; }
      const source = routeListSource();
      if (!source) return;
      const payload = ZMRoutePresets.findConflicts(domains, source, target);
      if (payload.length) {
        const exact = payload.filter(c => c.kind === 'exact').length;
        const parent = payload.length - exact;
        const accepted = await ZM.confirm('Есть пересечения маршрутов', `${exact ? `${exact} правил уже указано в другом маршруте. ` : ''}${parent ? `${parent} доменов пересекаются с более широкими правилами. ` : ''}Продолжить и добавить выбранный набор?`, 'Продолжить');
        if (!accepted || !['simple','vpn'].includes(ZM.cur)||ZM.navigationEpoch!==navigation) return;
      }
      // Exact entries move to the requested route without changing their enabled state.
      const next = ZMRoutePresets.moveDomains(source, target, domains);
      ZM.closeModal();
      await saveSharedRouteState(next, 'Добавление готовых маршрутов');
    },
    async simpleCustomOpen() {
      const d = ZM.modal(`<h3>Добавить сайт или приложение</h3><p class="muted">Введите домен или имя программы. Список приложений загрузится отдельно.</p>
        <label class="field"><span>Адрес сайта или .exe</span><input type="text" id="simpleCustomValue" placeholder="например, example.com или app.exe" autocomplete="off"></label>
        <label class="field"><span>Или выбрать программу</span><select id="simpleCustomApp" disabled><option value="">Загрузка списка…</option></select></label>
        <p id="simpleCustomAppStatus" class="hint" role="status"></p>
        <label class="field"><span>Маршрут</span><select id="simpleCustomRoute">${['zapret','vpn','direct'].map(id => `<option value="${id}">${simpleLaneMeta[id].title}</option>`).join('')}</select></label>
        <div class="zm-actions"><button class="btn" data-x="no">Отмена</button><button class="btn pri" data-act="simpleCustomApply">Добавить</button></div>`);
      d.classList.add('zm-simple-custom-dialog');
      d.addEventListener('click', e => { if (e.target.closest('[data-x="no"]')) ZM.closeModal(); });
      d.addEventListener('change', e => { if (e.target.id === 'simpleCustomApp' && e.target.value) d.querySelector('#simpleCustomValue').value = e.target.value; });
      d.querySelector('#simpleCustomValue').focus();
      const apps = await ZM.api('vpn_apps').catch(() => null);
      if (!d.isConnected) return;
      const picker = d.querySelector('#simpleCustomApp');
      const status = d.querySelector('#simpleCustomAppStatus');
      const unique = new Map();
      for (const app of [...(apps?.running || []), ...(apps?.installed || [])]) {
        if (app.exe && !unique.has(app.exe.toLowerCase())) unique.set(app.exe.toLowerCase(), app);
      }
      picker.innerHTML = '<option value="">Выберите программу</option>' + Array.from(unique.values(), app => `<option value="${esc(app.exe)}">${esc(app.name || app.exe)}</option>`).join('');
      picker.disabled = !unique.size;
      if (!unique.size) status.textContent = apps ? 'Программы не найдены. Можно ввести имя вручную.' : 'Список недоступен. Можно ввести имя вручную.';
    },
    async simpleCustomApply() {
      const text = (val('simpleCustomValue') || '').trim();
      const target = val('simpleCustomRoute');
      if (!text) { ZM.toast('Введите адрес сайта или выберите программу', 'err'); return; }
      const source = routeListSource();
      if (!source) return;
      if (target === 'zapret' && /\.exe$/i.test(text)) { ZM.toast('Для приложения выберите VPN или прямой маршрут', 'err'); return; }
      const next = ZMRoutePresets.moveDomains(source, target, [text]);
      ZM.closeModal();
      await saveSharedRouteState(next, 'Добавление маршрута');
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
