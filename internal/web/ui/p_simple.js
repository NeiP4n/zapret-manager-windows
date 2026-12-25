'use strict';

let simpleRouteState = null;
let simpleUndo = null;
let simpleRuleTxn = null;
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
    const app = ZMRoutePresets.isProcess(entry.text);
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



let simpleFilterQuery='', simpleFilterRoute='', simpleFlatLimit=40, simpleLookupQuery='';
const simpleDestinations={vpn:'Через VPN',direct:'Напрямую',zapret:'Через Zapret'};

function simpleModeOptions(value, app=false) {
  return ['vpn','zapret','direct'].map(k=>'<option value="'+k+'" '+(value===k?'selected ':'')+(app&&k==='zapret'&&k!==value?'disabled':'')+'>'+simpleDestinations[k]+'</option>').join('');
}
function simpleGlobalMode(st) {
  if (st.traffic_mode === 'astra' && st.astra_quic_vpn) return '<b>ASTRA + VPN для UDP 443</b><p class="hint">TCP напрямую, Zapret приостановлен. Изменить режим можно в разделе «Система».</p>';
  if (st.traffic_mode === 'astra') return '<b>Только ASTRA</b><p class="hint">VPN и Zapret приостановлены. Вернуть прежний режим можно в разделе «Система».</p>';
  const value=Object.hasOwn(simpleDestinations,st.traffic_mode)?st.traffic_mode:'';
  const warning=st.direct_all ? 'Включено «Всё напрямую». Исключения сейчас не применяются.' :
    value==='direct' ? 'В этом режиме все исключения временно не применяются.' :
    value==='vpn' && (!st.enabled || !(st.nodes||[]).some(n=>!n.bad)) ? 'VPN не готов: трафик через VPN может не пройти.' : '';
  return '<select id="simpleGlobalRoute" aria-label="Основной режим" data-chg="simpleGlobalChange" '+(simpleApplying?'disabled':'')+'>'+
    (!value?'<option value="" selected disabled>Автоматически</option>':'')+simpleModeOptions(value)+'</select>'+
    '<small class="hint">'+(warning||'Для сайта или приложения можно проверить отдельное правило ниже.')+'</small>';
}
let simplePackRuleIndex;
function simpleRulePack(text) {
  if (!simplePackRuleIndex) {
    simplePackRuleIndex = new Map();
    for (const [category, group] of Object.entries(ZMRoutePresets.groups)) {
      for (const id of group.bundles || []) {
        const bundle = ZMRoutePresets.bundles[id];
        if (!bundle) continue;
        for (const [i, raw] of [...bundle.domains, ...(bundle.apps || [])].entries()) {
          const target = ZMRoutePresets.normalizeDomain(raw);
          if (!target) continue;
          const current = simplePackRuleIndex.get(target);
          if (!current || (i === 0 && !current.primary)) {
            simplePackRuleIndex.set(target, { category, categoryTitle: group.title, id, title: bundle.title, primary: i === 0 });
          }
        }
      }
    }
  }
  const exact = simplePackRuleIndex.get(ZMRoutePresets.normalizeDomain(text));
  if (exact) return exact;
  // Match the existing boundary-aware catalog classifier only when there
  // is no exact entry. Preserve exact catalog precedence for shared hosts.
  const fallback = ZMRoutePresets.classifyTarget(text);
  return fallback ? {category:fallback.id,categoryTitle:fallback.title,id:fallback.bundle,title:fallback.bundleTitle,primary:false} : undefined;
}
const simpleFlatClosed = new Set();
const simpleFlatHasFilter = () => !!(simpleFilterQuery.trim() || simpleFilterRoute);
// A flat category spans all destinations, so its presentation order is
// independent of the advanced per-bucket order and the preset picker.
const SIMPLE_FLAT_ORDER_KEY = 'zm.simple-flat-order.v1';
function simpleFlatOrderCatalog(scope) {
  if(scope==='categories')return [...Object.keys(ZMRoutePresets.groups),'custom'];
  if(typeof scope!=='string'||!scope.startsWith('bundle:'))return [];
  const category=scope.slice(7);
  if(!Object.hasOwn(ZMRoutePresets.groups,category))return [];
  return [...new Set(ZMRoutePresets.groups[category].bundles||[])].filter(id=>Object.hasOwn(ZMRoutePresets.bundles,id));
}
function normalizeSimpleFlatOrder(scope,saved) {
  const catalog=simpleFlatOrderCatalog(scope),valid=new Set(catalog);
  const order=[...new Set((Array.isArray(saved)?saved:[]).filter(id=>typeof id==='string'&&valid.has(id)))];
  return [...order,...catalog.filter(id=>!order.includes(id))];
}
function readSimpleFlatOrder(saved) {
  const result={};
  if(!saved||typeof saved!=='object'||Array.isArray(saved))return result;
  for(const scope of ['categories',...Object.keys(ZMRoutePresets.groups).map(id=>'bundle:'+id)])
    if(Object.hasOwn(saved,scope)&&Array.isArray(saved[scope]))result[scope]=normalizeSimpleFlatOrder(scope,saved[scope]);
  return result;
}
let simpleFlatOrder={};
try { simpleFlatOrder=readSimpleFlatOrder(JSON.parse(localStorage.getItem(SIMPLE_FLAT_ORDER_KEY)||'{}')); }
catch (_) { /* storage unavailable: retain visual order in memory */ }
function simpleFlatOrderFor(scope) { return normalizeSimpleFlatOrder(scope,simpleFlatOrder[scope]); }
function simpleFlatSwappedOrder(scope,id,otherId) {
  const order=simpleFlatOrderFor(scope),i=order.indexOf(id),j=order.indexOf(otherId);
  if(i<0||j<0||i===j)return null;
  [order[i],order[j]]=[order[j],order[i]];
  return order;
}
function moveSimpleFlatGroup(button) {
  if(simpleApplying||simpleFlatHasFilter()||ZM.cur!=='simple'||button.disabled||!button.isConnected)return;
  const details=button.closest('details[data-flat-order-scope]'),rows=document.getElementById('simple-exceptions-rows');
  if(!details||!rows?.contains(details)||!details.querySelector(':scope > summary')?.contains(button))return;
  const scope=details.dataset.flatOrderScope,id=details.dataset.flatOrderId,parent=details.parentElement;
  const category=parent.closest('details[data-flat-category]');
  if(scope==='categories' ? parent!==rows||details.dataset.flatCategory!==id
      : parent!==category?.querySelector(':scope > .zm-flat-group-body')||scope!=='bundle:'+category?.dataset.flatCategory||details.dataset.flatBundle!==id)return;
  const direction=Number(button.dataset.direction);
  if(direction!==-1&&direction!==1)return;
  const items=Array.from(parent.children).filter(el=>el.dataset.flatOrderScope===scope);
  const from=items.indexOf(details),to=from+direction;
  if(from<0||to<0||to>=items.length)return;
  const other=items[to],next=simpleFlatSwappedOrder(scope,id,other.dataset.flatOrderId);
  if(!next)return;
  simpleFlatOrder[scope]=next;
  try { localStorage.setItem(SIMPLE_FLAT_ORDER_KEY,JSON.stringify(simpleFlatOrder)); }
  catch (_) { ZM.toast('Порядок изменён, но браузер не разрешил сохранить его','err'); }
  // Existing node movement preserves expansion, selectors, raw indices
  // and focus. Hidden categories keep their catalog slots in storage.
  if(direction<0)parent.insertBefore(details,other);else parent.insertBefore(details,other.nextSibling);
  const reordered=Array.from(parent.children).filter(el=>el.dataset.flatOrderScope===scope);
  reordered.forEach((el,k)=>{
    el.querySelector(':scope > summary [data-act="simpleFlatMove"][data-direction="-1"]').disabled=k===0;
    el.querySelector(':scope > summary [data-act="simpleFlatMove"][data-direction="1"]').disabled=k===reordered.length-1;
  });
  (button.disabled?details.querySelector(':scope > summary [data-act="simpleFlatMove"]:not(:disabled)'):button)?.focus({preventScroll:true});
}


// Delete only the semantic group displayed by this flat editor. Counts
// and deletion use the whole exact server snapshot, not the visible batch
// or the coalesced process projection. Unrelated aliases and their off
// state must remain byte-for-byte unchanged.
let simpleFlatGroupDraft = null;
function simpleFlatGroupLabel(type,id) {
  if(type==='category')return id==='custom'?'Свои правила':Object.hasOwn(ZMRoutePresets.groups,id)?ZMRoutePresets.groups[id].title:null;
  if(type==='bundle'&&Object.hasOwn(ZMRoutePresets.bundles,id))return ZMRoutePresets.bundles[id].title;
  return null;
}
function simpleFlatGroupMatches(type,id,row) {
  const text=String(row||'').trim();
  if(!text||text.startsWith('#'))return false;
  const pack=simpleRulePack(text);
  return type==='category'?(pack?.category||'custom')===id:type==='bundle'&&pack?.id===id;
}
function simpleFlatGroupPlan(type,id,snapshot,scope='all') {
  const label=simpleFlatGroupLabel(type,id);
  if(!label||!snapshot||!(scope==='all'||Object.hasOwn(simpleDestinations,scope)))return null;
  const buckets={},off={},counts={},preview=[];
  let removed=0;
  const key=line=>String(line).trim().toLowerCase();
  for(const bucket of ['vpn','direct','zapret']){
    const rows=snapshot.buckets[bucket].split('\n'),offRows=snapshot.off[bucket].split('\n');
    const disabled=new Set(offRows.map(key).filter(Boolean));
    const matched=rows.filter(row=>simpleFlatGroupMatches(type,id,row));
    const inactive=matched.filter(row=>disabled.has(key(row))).length;
    counts[bucket]={active:matched.length-inactive,off:inactive,total:matched.length};
    if(scope==='all'||scope===bucket){
      for(const raw of matched)preview.push({bucket,raw,on:!disabled.has(key(raw))});
      const removedKeys=new Set(matched.map(key));
      buckets[bucket]=rows.filter(row=>!simpleFlatGroupMatches(type,id,row)).join('\n');
      off[bucket]=offRows.filter(row=>!removedKeys.has(key(row))).join('\n');
      removed+=matched.length;
    }else{
      buckets[bucket]=snapshot.buckets[bucket];
      off[bucket]=snapshot.off[bucket];
    }
  }
  return {label,counts,removed,rows:preview,target:{buckets,off}};
}
function simpleFlatGroupCountText(plan,scope) {
  return ['vpn','direct','zapret'].filter(k=>scope==='all'||scope===k).map(k=>{
    const c=plan.counts[k];return simpleDestinations[k]+': '+c.active+' активных, '+c.off+' выключенных';
  }).join('; ');
}

function simpleFlatGroupPreviewHTML(plan,scope) {
  const summary=esc(simpleFlatGroupCountText(plan,scope)+'. Всего '+plan.removed+' правил, включая скрытые строки. Другие группы сохранятся.');
  const rows=plan.rows.map(({bucket,raw,on})=>
    '<span class="zm-flat-delete-row" data-delete-preview-row data-route="'+esc(bucket)+'" data-state="'+(on?'active':'off')+'"><span>'+esc(simpleDestinations[bucket]+' · '+(on?'активно':'выключено'))+'</span><code>'+esc(raw)+'</code></span>').join('');
  return summary+'<span class="zm-flat-delete-preview" role="region" aria-label="Полный список удаляемых правил" tabindex="0">'+rows+'</span>';
}

function simpleFlatDisclosure(type, id, label, count, body, scope, index, length) {
  const key = type+':'+id;
  const open = simpleFlatHasFilter() || !simpleFlatClosed.has(key);
  const blocked=simpleApplying||simpleFlatHasFilter();
  const move=(direction,title,icon,disabled)=>'<button type="button" class="zm-category-move zm-flat-order-move" data-act="simpleFlatMove" data-direction="'+direction+'" aria-label="'+esc(title+' '+label)+'" title="'+esc(title)+'" '+(blocked||disabled?'disabled':'')+'>'+ZMRoutePresets.icon(icon)+'</button>';
  return '<details class="zm-flat-'+type+'" data-flat-'+type+'="'+esc(id)+'" data-flat-disclosure="'+esc(key)+'" data-flat-order-scope="'+esc(scope)+'" data-flat-order-id="'+esc(id)+'"'+(open?' open':'')+'>'+
    '<summary><span class="zm-flat-heading">'+esc(label)+'</span><span class="zm-flat-group-count" aria-hidden="true">'+count+'</span>'+
    '<span class="zm-flat-order-controls">'+move(-1,'Переместить выше','routeUp',index===0)+move(1,'Переместить ниже','routeDown',index===length-1)+
    '<button type="button" class="btn sm dng zm-flat-group-delete" data-act="simpleFlatGroupDeleteOpen" data-group-type="'+esc(type)+'" data-group-id="'+esc(id)+'" title="'+(simpleFlatHasFilter()?'Снимите фильтр для удаления группы':'Удалить правила группы')+'" aria-label="Удалить группу '+esc(label)+'" '+(blocked?'disabled':'')+'>'+ZMRoutePresets.icon('close')+'</button></span></summary>'+
    '<div class="zm-flat-group-body">'+body+'</div></details>';
}

function simpleGroupedRuleHTML(rows) {
  const byCategory = new Map();
  for (const { entry, html } of rows) {
    const match = simpleRulePack(entry.text);
    const key = match?.category || 'custom';
    if (!byCategory.has(key)) byCategory.set(key, { title: match?.categoryTitle || 'Свои правила', bundles: new Map() });
    const { bundles } = byCategory.get(key), id = match?.id || '';
    if (!bundles.has(id)) bundles.set(id, { title: match?.title, rows: [] });
    bundles.get(id).rows.push(html);
  }
  // Sort displayed groups only. Rows retain the original bucket/index,
  // and the batch is still selected before any presentation ordering.
  const categoryIDs=simpleFlatOrderFor('categories').filter(key=>byCategory.has(key));
  return categoryIDs.map((key,index) => {
    const group=byCategory.get(key),scope='bundle:'+key;
    const bundleIDs=(key==='custom'?['']:simpleFlatOrderFor(scope)).filter(id=>group.bundles.has(id));
    const body=bundleIDs.map((id,i)=>{
      const bundle=group.bundles.get(id);
      return id?simpleFlatDisclosure('bundle',id,bundle.title,bundle.rows.length,bundle.rows.join(''),scope,i,bundleIDs.length):bundle.rows.join('');
    }).join('');
    const count=Array.from(group.bundles.values()).reduce((sum,bundle)=>sum+bundle.rows.length,0);
    return simpleFlatDisclosure('category',key,group.title,count,body,'categories',index,categoryIDs.length);
  }).join('');
}

function simpleFlatRules() {
  const key=simpleFilterQuery.trim().toLowerCase();
  const items=Object.keys(simpleDestinations).flatMap(bucket=>(simpleRouteState?.[bucket]||[]).map((entry,i)=>({entry,i,bucket})));
  const visible=items.filter(({entry,bucket})=>(!simpleFilterRoute||bucket===simpleFilterRoute)&&
    (!key||[entry.text,routeDisplayName(entry.text),simpleRulePack(entry.text)?.title,simpleRulePack(entry.text)?.categoryTitle].some(x=>x!=null&&String(x).toLowerCase().includes(key))));
  const rows=visible.slice(0,simpleFlatLimit).map(({entry,bucket,i})=>{
    const app=ZMRoutePresets.isProcess(entry.text), alias=routeDisplayName(entry.text);
    const html = '<article class="zm-flat-rule'+(entry.on?'':' is-off')+'" data-flat-route="'+bucket+'" data-flat-key="'+esc(entry.text)+'">'+
      '<button type="button" class="zm-flat-icon route-state-toggle" data-act="simpleRouteToggle" data-bucket="'+bucket+'" data-i="'+i+'" aria-pressed="'+!!entry.on+'" aria-label="'+(entry.on?'Выключить ':'Включить ')+esc(entry.text)+'" title="'+(entry.on?'Выключить правило':'Включить правило')+'" '+(simpleApplying?'disabled':'')+'>'+ZMRoutePresets.icon(app?'app':'globe')+'</button>'+
      '<span class="zm-flat-label"><b>'+esc(alias)+'</b><small>'+esc(alias===entry.text?(app?'Приложение':'Сайт или адрес'):entry.text)+(entry.on?'':' · Выключено')+'</small></span>'+
      '<select aria-label="Маршрут для '+esc(entry.text)+'" data-chg="simpleFlatChange" data-bucket="'+bucket+'" data-i="'+i+'" '+(simpleApplying?'disabled':'')+'>'+simpleModeOptions(bucket,app)+'</select>'+
      '<span class="zm-flat-tools"><button type="button" class="btn sm route-rename" data-act="routeAliasOpen" data-bucket="'+bucket+'" data-i="'+i+'" aria-label="Переименовать '+esc(entry.text)+'" title="Переименовать" '+(simpleApplying?'disabled':'')+'>'+ZMRoutePresets.icon('edit')+'</button>'+
      '<button type="button" class="btn sm dng" data-act="simpleRouteDelete" data-bucket="'+bucket+'" data-i="'+i+'" aria-label="Удалить '+esc(entry.text)+'" title="Удалить" '+(simpleApplying?'disabled':'')+'>'+ZMRoutePresets.icon('close')+'</button></span></article>';
    return {entry,html};
  });
  return '<p class="zm-flat-count" role="status">'+visible.length+' из '+items.length+' правил</p>'+
    (simpleGroupedRuleHTML(rows)||(items.length?'<p class="zm-flat-empty">Ничего не найдено</p>':'<p class="zm-flat-empty">Исключений пока нет</p>'))+
    (visible.length>simpleFlatLimit?'<button type="button" class="btn sm" data-act="simpleFlatMore">Показать ещё '+Math.min(40,visible.length-simpleFlatLimit)+'</button>':'');
}
function simpleFlatHTML() {
  return '<section id="simple-exceptions" class="zm-card zm-flat-list"><header><div><h3>Исключения</h3><p class="hint">Меняйте маршрут прямо в строке. Перед сохранением покажем разницу.</p></div>'+
    '<div class="zm-flat-header-actions"><button type="button" class="btn" data-act="simplePresetOpen" '+(simpleApplying?'disabled':'')+'>'+ZMRoutePresets.icon('search')+' Найти готовый набор</button><button type="button" class="btn pri" data-act="simpleCustomOpen" '+(simpleApplying?'disabled':'')+'>'+ZMRoutePresets.icon('plus')+' Добавить исключение</button></div></header>'+
    '<div class="zm-flat-filter"><label class="field"><span>Поиск по списку</span><input id="simple-exceptions-search" type="search" value="'+esc(simpleFilterQuery)+'" placeholder="Например, example.com"></label>'+
    '<label class="field"><span>Фильтр по маршруту</span><select id="simple-exceptions-filter" data-chg="simpleFlatFilter"><option value="">Все маршруты</option>'+simpleModeOptions(simpleFilterRoute)+'</select></label></div>'+
    '<div id="simple-exceptions-rows">'+simpleFlatRules()+'</div><div class="zm-actions"><button class="btn" data-act="routeListsOpen">Свои списки</button></div></section>';
}
function simplePaintFlat() {
  const el=document.getElementById('simple-exceptions-rows');
  if(el)el.innerHTML=simpleFlatRules();
}
function simpleRouteLabel(r) {
  if(!r)return 'Не определён';
  const text=String(r.route||'').trim();
  return ({vpn:'Через VPN',zapret:'Через Zapret','напрямую':'Напрямую',block:'Заблокирован',reject:'Заблокирован'})[text.toLowerCase()]||text||'Не определён';
}

function simpleRouteInspectorHTML() {
  return '<section id="simple-route-inspector" class="zm-flat-inspector">'+
    '<form class="zm-inspector-form" data-inspector-form><label class="field"><span>Куда пойдёт сайт или приложение?</span><input id="simple-inspect-target" type="text" maxlength="160" placeholder="example.com или app.exe" value="'+esc(simpleLookupQuery)+'" autocomplete="off"></label>'+
    '<button type="button" class="btn pri" data-act="simpleRouteInspect">Проверить маршрут</button></form>'+
    '<div id="simple-inspect-result" role="status" aria-live="polite"></div>'+
    '<details class="zm-flat-disclosure"><summary>Попробовать другой маршрут без сохранения</summary><label class="field"><span>Пробное правило</span><select id="simple-inspect-draft" data-chg="simpleLookupDraft"><option value="">Не добавлять</option>'+simpleModeOptions('')+'</select></label></details></section>';
}



function simpleInspectorIdentity(raw) {
  const x = raw.trim();
  if (!x || x.length > 160 || /[\s,#?@]/.test(x) && !/^https?:\/\//i.test(x)) return null;
  if (/^[\p{L}\p{N}_.()-]+\.exe$/iu.test(x)) return {target:'',program:x.toLowerCase(),entry:x.toLowerCase()};
  let host=x;
  try {
    if (/^https?:\/\//i.test(x)) {
      const url=new URL(x);
      if(url.username||url.password)return null;
      host=url.hostname;
    } else if (x.includes(':')) {
      host=new URL('http://'+(x.startsWith('[')?x:'['+x+']')).hostname;
    } else {
      if (/[/\\]/.test(x) || !x.includes('.')) return null;
      host=new URL('http://'+x).hostname;
    }
  } catch { return null; }
  host=host.replace(/^\[|\]$/g,'').replace(/\.$/,'').toLowerCase();
  if(!host || (!host.includes('.')&&!host.includes(':')))return null;
  return {target:host,program:'',entry:host};
}

async function simpleRouteInspect() {
  const d=document.getElementById('simple-route-inspector'), out=document.getElementById('simple-inspect-result');
  if (!d || !out) return;
  const token=Symbol();out.inspectToken=token;
  const current=()=>out.isConnected&&out.inspectToken===token;
  const input=d.querySelector('#simple-inspect-target'), select=d.querySelector('#simple-inspect-draft');
  const raw=input.value, bucket=select.value; simpleLookupQuery=raw;
  const q = simpleInspectorIdentity(raw);
  if (!q) {out.textContent='Введите сайт, IP или имя приложения .exe.';input.focus();return;}
  if (bucket==='zapret' && q.program) {out.textContent='Для .exe выберите VPN или «Напрямую». ';return;}
  if (bucket && !Object.hasOwn(simpleLaneMeta,bucket)) return;
  out.textContent='Сверяем правила…';
  let draft;
  if (bucket) {
    const saved=simpleRulesSnapshot(simpleStatus);
    if (!saved || simpleApplying) {out.textContent='Сначала дождитесь сохранения текущих правил.';return;}
    const source=ZMRoutePresets.parseBuckets(saved.buckets,saved.off);
    draft=ZMRoutePresets.serializeBuckets(ZMRoutePresets.moveDomains(source,bucket,[q.entry]));
  }
  try {
    const response=await ZM.api('rt_explain_preview',{target:q.target,program:q.program,...(draft?{draft}:{})});
    if(!current()||input.value!==raw||select.value!==bucket)return;
    const one=(r, kind, title)=>{
      if(!r)return '';
      const shadow=(r.matches||[]).filter(k=>k!==r.winner&&Object.hasOwn(simpleLaneMeta,k)).map(k=>simpleLaneMeta[k].title);
      return `<section class="zm-inspector-result" data-inspect-${kind}><h4>${title}</h4><strong>${esc(simpleRouteLabel(r))}</strong>${Object.hasOwn(simpleDestinations,r.winner)?`<small>По списку «${esc(simpleDestinations[r.winner])}»</small>`:''}<details><summary>Почему выбран этот маршрут?</summary><p>${esc(r.reason||'')}</p></details>${shadow.length?`<small>Совпали, но не были выбраны: ${esc(shadow.join(', '))}.</small>`:''}</section>`;
    };
    if(!response?.current)throw Error('Не удалось получить расчёт.');
    out.innerHTML=`<div class="zm-inspector-results">${one(response.current,'current','По текущим настройкам')}${one(response.preview,'draft','С пробным правилом')}</div><small class="hint">Предпросмотр ничего не сохраняет и не проверяет подключение.</small>`;
  }catch(e){if(current()&&input.value===raw&&select.value===bucket)out.textContent=e.message||'Не удалось рассчитать маршрут.';}
}


function simpleMapHTML(st) {
  simpleStatus = st;
  if (!simpleRouteState) simpleRouteState = ZMRoutePresets.parseBuckets(st.buckets || {}, st.buckets_off || {});
  let warnings = st.bucket_warnings && st.bucket_warnings.length
    ? notice('warn', st.bucket_warnings.map(esc).join('<br>')) : '';
  if ((simpleRouteState.zapret || []).some(entry => ZMRoutePresets.isProcess(entry.text))) {
    warnings += notice('warn', 'Маршрут Zapret не гарантирует выборочную обработку отдельной программы по .exe. Для приложений используйте маршруты «Через VPN» или «Напрямую».');
  }
  const states = routeFlowStates(st);
  const vpn = states.vpn;
  const status = `<span class="zm-simple-status ${vpn.kind === 'ok' ? 'is-on' : vpn.kind === 'warn' ? 'is-warn' : ''}">${ZMRoutePresets.icon('vpn')} ${esc(vpn.label)}${vpn.kind === 'ok' && st.active_label ? ' · ' + esc(st.active_label) : ''}</span>`;
  return '<section class="zm-simple-page zm-simple-flat"><div class="zm-simple-heading"><div><h2>Куда идёт трафик</h2><p>Проверьте конкретный адрес или измените правило в списке.</p></div><div id="simpleRouteStatus">'+status+'</div></div>'+
    simpleRulesStatusHTML()+warnings+
    '<section class="zm-card zm-flat-overview"><div class="zm-flat-default"><div><h3>Основной режим</h3><p class="hint">Что происходит без отдельного правила</p></div><div id="dashboardTrafficMode" data-mode="'+esc(st.traffic_mode||'')+'">'+simpleGlobalMode(st)+'</div></div>'+
    simpleRouteInspectorHTML()+'</section>'+
    simpleFlatHTML()+
    '<details class="zm-flat-disclosure zm-flat-scheme"><summary>Как устроена маршрутизация</summary><div id="simpleRouteFlow">'+routeFlowOverview(st,simpleRouteState)+'</div></details></section>';

}

function simpleBucketsMatch(actual, wanted) {
  if (!actual) return false;
  for (const bucket of ['vpn', 'direct', 'zapret']) {
    if (String(actual.buckets?.[bucket] || '') !== String(wanted.buckets?.[bucket] || '')) return false;
    if (String(actual.buckets_off?.[bucket] || '') !== String(wanted.off?.[bucket] || '')) return false;
  }
  return true;
}

const PRESET_BATCH = 40, DOMAIN_BATCH = 40;
let presetChoice = new Set(), presetExcluded = new Map(), presetLimits = new Map(), presetTarget = 'zapret';
function presetGroupIDs(id) {
  return (ZMRoutePresets.groups[id]?.bundles || []).filter(key=>ZMRoutePresets.bundles[key]);
}
function presetEntries(id) {
  const b=ZMRoutePresets.bundles[id];
  return [...(b.domains||[]).map(text=>({text,app:false})),...(b.apps||[]).map(text=>({text,app:true}))];
}
function presetEntryAllowed(entry) { return !entry.app || presetTarget !== 'zapret'; }
function presetRuleWord(n) {
  const d=n%10,h=n%100;
  return h>=11&&h<=14?'правил':d===1?'правило':d>=2&&d<=4?'правила':'правил';
}
function presetCountText(id) {
  const entries=presetEntries(id), allowed=entries.filter(presetEntryAllowed), excluded=presetExcluded.get(id)||new Set();
  const chosen=allowed.filter(e=>!excluded.has(ZMRoutePresets.normalizeDomain(e.text))).length;
  return (presetChoice.has(id)?chosen+' из '+allowed.length:allowed.length)+' '+presetRuleWord(allowed.length)+
    (presetTarget==='zapret'&&entries.some(e=>e.app)?' · .exe только VPN/напрямую':'');
}

const presetTargetsCache = new Map();
function presetTargetsFor(id, route) {
  const key=id+'\n'+route;
  let targets=presetTargetsCache.get(key);
  if(!targets){targets=ZMRoutePresets.collectPresetTargets([id],null,route);presetTargetsCache.set(key,targets);}
  return targets;
}
function presetInstalled(id, membership) {
  const routes=[presetTarget,...Object.keys(simpleDestinations).filter(route=>route!==presetTarget)];
  const matches=routes.map(route=>{
    const targets=presetTargetsFor(id,route);
    let have=0, disabled=0, shared=0;
    for(const target of targets){
      const rule=membership.get(target);
      if(rule?.active.has(route)){if(rule.active.size===1)have++;else shared++;}
      else if(rule?.disabled.has(route))disabled++;
    }
    return {route,have,disabled,shared,total:targets.length};
  });
  const full=matches.find(m=>m.total&&m.have===m.total);
  if(full){
    const kind=full.route==='zapret'&&(ZMRoutePresets.bundles[id].apps||[]).length?' (домены)':'';
    return {kind:'full',label:'Добавлен · '+simpleDestinations[full.route]+kind};
  }
  const active=matches.filter(m=>m.have);
  if(active.length) {
    const summary=active.map(m=>simpleDestinations[m.route]+' '+m.have+'/'+m.total).join(', ');
    return {kind:'partial',label:'Добавлен частично · '+summary+(matches.some(m=>m.disabled)?' · есть выключенные':'')};
  }
  const shared=matches.filter(m=>m.shared);
  if(shared.length)return {kind:'partial',label:'Правила в нескольких маршрутах · '+shared.map(m=>simpleDestinations[m.route]).join(', ')};
  const disabled=matches.filter(m=>m.disabled);
  return disabled.length?{kind:'disabled',label:'Правила выключены · '+disabled.map(m=>simpleDestinations[m.route]).join(', ')}:null;
}
function presetRuleMembership() {
  const membership=new Map();
  // Match the lists the user sees right now, including unsaved edits in the
  // route editor. Otherwise a deleted rule still shows as installed.
  let raw=null;
  const source=routeListSource();
  if(source){
    const packed=ZMRoutePresets.serializeBuckets(source);
    raw={buckets:packed.buckets,off:packed.off};
  }else{
    const st=ZM.cur==='vpn'?ZM.pages.vpn?.st:ZM.cur==='simple'?simpleStatus:null;
    raw=simpleRulesSnapshot(st);
  }
  if(!raw)return null;
  const buckets=ZMRoutePresets.parseBuckets(raw.buckets,raw.off);
  for(const route of Object.keys(simpleDestinations)){
    for(const rule of buckets[route]){
      const target=ZMRoutePresets.normalizeDomain(rule.text);
      if(!target||(route==='zapret'&&ZMRoutePresets.isProcess(target)))continue;
      if(!membership.has(target))membership.set(target,{active:new Set(),disabled:new Set()});
      membership.get(target)[rule.on?'active':'disabled'].add(route);
    }
  }
  return membership;
}

function presetBrand(id) {
  const title=ZMRoutePresets.bundles[id].title;
  if(ZMRoutePresets.brandLogoIDs.has(id))
    return '<img class="zm-brand-svg" src="preset-brands/'+esc(id)+'.svg" alt="" width="24" height="24" decoding="async">';
  const mark=title.split(/\s+/).length>1?title.trim().split(/\s+/).slice(0,2).map(x=>x[0]).join(''):title.slice(0,2);
  return '<svg class="zm-brand-svg zm-brand-fallback" width="24" height="24" viewBox="0 0 24 24" aria-hidden="true"><text x="12" y="12" dy=".34em" text-anchor="middle" fill="currentColor">'+esc(mark.toUpperCase())+'</text></svg>';
}

function presetDomainBody(id, limit = DOMAIN_BATCH) {
  const groups=ZMRoutePresets.bundleSections(id), excluded=presetExcluded.get(id)||new Set();
  const total=groups.reduce((n,g)=>n+g.entries.length,0);
  const review=ZMRoutePresets.review[id]||[];
  const source=ZMRoutePresets.trustedSources[id];
  const links=ZMRoutePresets.bundleLinks(id);
  const linkByHost=new Map(links.addresses.map(x=>[x.host,x.url]));
  const domainNames=groups.flatMap(g=>g.entries.filter(e=>!e.app).map(e=>e.text));
  const nested=domainNames.some(host=>domainNames.some(parent=>host.endsWith('.'+parent)));
  let remaining=limit;
  const section=g=>{
    const items=g.entries.slice(0,remaining);remaining-=items.length;
    if(!items.length)return '';
    return '<section class="zm-preset-target-section" data-target-type="'+esc(g.id)+'"><h5>'+esc(g.title)+'</h5>'+
      (g.id==='apps'&&presetTarget==='zapret'?'<p class="hint">Для .exe выберите «Через VPN» или «Напрямую».</p>':'')+
      items.map(entry=>{
        const url=linkByHost.get(entry.text);
        return '<div class="zm-pack-domain-line"><label class="zm-check-row"><input type="checkbox" '+
          (presetEntryAllowed(entry)&&!excluded.has(ZMRoutePresets.normalizeDomain(entry.text))?'checked ':'')+
          'data-preset-domain="'+esc(entry.text)+'" data-preset-owner="'+esc(id)+'" data-preset-app="'+(entry.app?'1':'0')+'" data-chg="simplePresetDomain" '+
          (presetChoice.has(id)&&presetEntryAllowed(entry)?'':'disabled')+'><span><b>'+esc(entry.text)+'</b>'+
          (entry.role?'<small>'+esc(entry.role)+'</small>':'')+'</span></label>'+
          (url?'<a class="zm-pack-address" data-preset-address href="'+esc(url)+'" target="_blank" rel="noopener noreferrer" aria-label="Открыть '+esc(entry.text)+'" title="Открыть адрес">↗</a>':'')+'</div>';
      }).join('')+'</section>';
  };
  return '<div class="zm-pack-links">'+
    (links.home?'<a class="btn sm zm-pack-official" href="'+esc(links.home)+'" target="_blank" rel="noopener noreferrer">Открыть сайт ↗</a>':'')+
    (links.addresses.length?'<button type="button" class="btn sm" data-act="presetCopyAddresses" data-id="'+esc(id)+'">Скопировать все адреса</button>':'')+
    '</div>'+groups.map(section).join('')+
    (nested?'<p class="hint">Выбранный основной домен включает его поддомены. Чтобы исключить поддомен, сначала снимите галочку с основного домена.</p>':'')+
    (review.length?'<p class="hint zm-preset-unverified"><b>Не включены:</b> '+review.map(esc).join(', ')+'. Не нашли подтверждения, что это адреса сервиса.</p>':'')+
    (source?'<a class="zm-pack-source" href="'+esc(source)+'" target="_blank" rel="noopener noreferrer">Документация сервиса ↗</a>':'')+
    (total>limit?'<button class="btn sm zm-list-more" data-act="simplePresetDomainMore" data-id="'+esc(id)+'" data-limit="'+limit+'">Показать ещё '+Math.min(DOMAIN_BATCH,total-limit)+' · осталось '+(total-limit)+'</button>':'');
}


function presetCard(id,matchedDomain=null) {
  const b=ZMRoutePresets.bundles[id];
  return '<div class="zm-preset-card"><label class="zm-preset-item"><input type="checkbox" data-preset="'+esc(id)+'" data-chg="simplePresetItemToggle" '+(presetChoice.has(id)?'checked':'')+'>'+
    '<span class="zm-preset-brand">'+presetBrand(id)+'</span><span class="zm-preset-name"><b>'+esc(b.title)+'</b><small>'+esc(b.domains[0])+'</small>'+(matchedDomain&&matchedDomain!==b.domains[0]?'<small class="zm-pack-matched">В наборе: '+esc(matchedDomain)+'</small>':'')+'</span><small class="zm-preset-qty" data-preset-count="'+esc(id)+'">'+esc(presetCountText(id))+'</small></label>'+
    '<small class="zm-preset-membership" data-preset-membership="'+esc(id)+'" hidden></small>'+
    '<details class="zm-preset-domains-list zm-disclosure" data-preset-detail="'+esc(id)+'"><summary>Что входит в набор</summary><div class="zm-preset-domain-body"></div></details></div>';
}



function presetCardGrid(cards) {
  const columns = [[], []];
  cards.forEach((card, index) => columns[index % 2].push(card));
  return '<div class="zm-preset-grid">' + columns.map(items =>
    '<div class="zm-preset-column">' + items.join('') + '</div>').join('') + '</div>';
}

function presetGroupBody(id, limit) {
  const ids=presetGroupIDs(id);
  return `<label class="zm-check-row zm-preset-select-all"><input type="checkbox" data-chg="simplePresetGroup" data-group="${esc(id)}"><span>Выбрать всю категорию</span></label>${presetCardGrid(ids.slice(0,limit).map(key=>presetCard(key)))}`+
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
    group.querySelector('.zm-category-count').textContent='Выбрано '+count+'/'+ids.length;
    const all=group.querySelector('[data-group]');
    if(all){all.checked=!!ids.length&&count===ids.length;all.indeterminate=count>0&&count<ids.length;}
  }
  const membership=presetRuleMembership();
  const unavailable=dialog.querySelector('[data-preset-membership-unavailable]');
  if(unavailable)unavailable.hidden=membership!==null;
  dialog.querySelectorAll('[data-preset-membership]').forEach(label => {
    const state=membership&&presetInstalled(label.dataset.presetMembership,membership);
    label.hidden = !state;
    label.dataset.state = state?.kind || '';
    label.textContent = state?.label || '';
    label.title = state?.label || '';
  });
  const count=dialog.querySelector('#simplePresetCount');
  const total=ZMRoutePresets.collectPresetTargets([...presetChoice],presetExcluded,presetTarget).length;
  if(count){
    const labels=[...presetChoice].slice(0,3).map(id=>ZMRoutePresets.bundles[id].title);
    count.textContent='Выбрано наборов: '+presetChoice.size+' · правил к добавлению: '+total+
      (labels.length?' · '+labels.join(', ')+(presetChoice.size>labels.length?'…':''):'');
  }
  const apply=dialog.querySelector('[data-act=simplePresetApply]');
  if(apply)apply.disabled=!total;
}


const presetFilters = [['all','Все'],['ai','ИИ'],['games','Игры'],['gaming','Лаунчеры'],['music','Музыка'],['video','Видео'],['archives','Архивы'],['mods','Моды'],['tools','Инструменты']];
function presetCatalogHTML(query,scope='all') {
  if(query.trim()||scope!=='all'){
    const hits=ZMRoutePresets.searchBundles(query,scope);
    return '<p class="zm-pack-results" role="status">'+(hits.length?'Найдено: '+hits.length:'Ничего не найдено')+'</p>'+
      presetCardGrid(hits.map(({id,matchedDomain})=>presetCard(id,matchedDomain)));
  }
  const groups=orderedRouteCategories('presets',Object.entries(ZMRoutePresets.groups).filter(([id])=>presetGroupIDs(id).length),item=>item[0]);
  return groups.map(([id,group],i)=>'<details class="zm-preset-group zm-disclosure" data-preset-group="'+esc(id)+'" data-category-order-id="'+esc(id)+'" data-category-order-scope="presets" '+(i===0?'open':'')+'>'+
    routeCategoryHeader(group.title,'Выбрано 0/'+presetGroupIDs(id).length,'presets',id,i,groups.length)+
    '<div class="zm-preset-group-body">'+(i===0?presetGroupBody(id,PRESET_BATCH):'')+'</div></details>').join('');
}


function simplePresetDialog(keep=false,query='',scope='all') {
  if(!keep){presetChoice=new Set();presetExcluded=new Map();presetLimits=new Map();presetTarget='zapret';}
  const dialog=ZM.modal('<h3>Готовые наборы</h3><p class="hint">Наборы объединяют адреса сервиса. Отметки показывают правила в текущем списке, а не проверку подключения. Флажки выбирают, что добавить.</p>'+
    '<p class="hint" data-preset-membership-unavailable hidden>Состояние сохранённых правил недоступно.</p>'+

    '<label class="field zm-pack-search"><span>Найти сервис, домен или .exe</span><span class="zm-pack-input"><input id="simplePresetSearch" type="search" autocomplete="off" value="'+esc(query)+'" placeholder="Например, Рутрекер или Apple Music"><button type="button" class="btn sm" data-act="presetSearchClear" aria-label="Очистить поиск" '+(query?'':'hidden')+'>'+ZMRoutePresets.icon('close')+'</button></span></label>'+
    '<div class="zm-pack-filters" aria-label="Категории наборов">'+presetFilters.map(([id,title])=>'<button type="button" class="btn sm" data-preset-filter="'+id+'" aria-pressed="'+(id===scope)+'">'+title+'</button>').join('')+'</div>'+
    '<div class="zm-preset-list">'+presetCatalogHTML(query,scope)+'</div>'+

    '<div class="zm-preset-footer"><span id="simplePresetCount" role="status"></span><button class="btn" data-act="simpleCustomFromPreset">Своё правило…</button>'+
    '<label for="simplePresetRoute">Маршрут <select id="simplePresetRoute" data-chg="simplePresetRouteChange">'+['zapret','vpn','direct'].map(id=>'<option value="'+id+'" '+(id===presetTarget?'selected':'')+'>'+simpleDestinations[id]+'</option>').join('')+'</select></label>'+
    '<button class="btn" data-x="no">Отмена</button><button class="btn pri" data-act="simplePresetApply">Проверить и добавить</button></div>');
  dialog.classList.add('zm-preset-dialog','zm-pack-dialog');

  dialog.dataset.presetScope=scope;
  const search=dialog.querySelector('#simplePresetSearch'), clear=dialog.querySelector('[data-act=presetSearchClear]'), list=dialog.querySelector('.zm-preset-list');
  const paint=()=>{
    clear.hidden=!search.value;
    list.innerHTML=presetCatalogHTML(search.value,dialog.dataset.presetScope);
    list.scrollTop=0;
    syncPresetSelection(dialog);
  };
  dialog.addEventListener('click',e=>{
    if(e.target.closest('[data-x="no"]')){ZM.closeModal();return;}
    const copyButton=e.target.closest('[data-act=presetCopyAddresses]');
    if(copyButton){
      const urls=ZMRoutePresets.bundleLinks(copyButton.dataset.id).addresses.map(x=>x.url);
      if(urls.length)copy(urls.join('\n'));
      return;
    }
    if(e.target.closest('[data-act=presetSearchClear]')){
      search.value='';paint();search.focus();return;
    }
    const filter=e.target.closest('[data-preset-filter]');
    if(!filter)return;
    dialog.dataset.presetScope=filter.dataset.presetFilter;
    dialog.querySelectorAll('[data-preset-filter]').forEach(x=>x.setAttribute('aria-pressed',String(x===filter)));
    paint();
  });
  search.addEventListener('input',paint);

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
  const active=()=>ZM.cur==='simple'&&ZM.navigationEpoch===navigation&&ZM.renderEpoch===render;
  const simplePage=ZM.pages.simple;
  const st=await ZM.api('vpn_status').catch(()=>null);
  if(!active())return;
  if(!st){simplePage.retryMap=true;return;}
  simplePage.retryMap=false;
  simpleStatus = st;
  simpleRouteState = ZMRoutePresets.parseBuckets(st.buckets || {}, st.buckets_off || {});
  const el = document.getElementById('page');
  if (ZM.cur === 'simple' && el) {
    el.innerHTML = simpleMapHTML(st);
    ZM.pages.simple.mounted(el);
  }
}


function simpleRulesSnapshot(status) {
  const bucketObject = value => value !== null && typeof value === 'object' && !Array.isArray(value);
  if (!status || !bucketObject(status.buckets) || !bucketObject(status.buckets_off)) return null;
  const keys=['vpn','direct','zapret'];
  if (keys.some(k => (status.buckets[k] != null && typeof status.buckets[k] !== 'string') ||
    (status.buckets_off[k] != null && typeof status.buckets_off[k] !== 'string'))) return null;
  const take=source=>Object.fromEntries(keys.map(k=>[k,source[k]||'']));
  return {buckets:take(status.buckets),off:take(status.buckets_off)};
}
function simpleRulesStatusHTML() {
  const x=simpleRuleTxn;
  if (!x) return '';
  const storage={'pending':'Сохраняем правила…','not-written':'Изменение не отправлено','confirmed':'Правила сохранены','different':'Сохранённые правила отличаются','unknown':'Сохранение не подтверждено'}[x.storage];
  const runtime={'pending':'Ожидаем применения','failed':'Применение не удалось','applied':'Применение подтверждено','unknown':'Применение не подтверждено','not-run':'Применение не запускалось'}[x.runtime];
  return `<div class="zm-simple-undo" data-rule-txn role="status" aria-live="polite">
    <strong data-rule-storage="${x.storage}">${storage}</strong>
    <span data-rule-runtime="${x.runtime}">${runtime}</span>
    <small data-rule-check="${x.check}">${x.check==='saved-only'?'Сохранённый список сверили; трафик не проверялся.':'Работа трафика не проверялась.'}</small>
    ${x.error?`<small>${esc(x.error)}</small>`:''}
    ${simpleUndo ? `<button class="btn sm" data-act="simpleUndo" ${simpleApplying ? 'disabled' : ''}>${ZMRoutePresets.icon('undo')} Вернуть прошлые правила</button>` : ''}
  </div>`;
}

async function simpleCommit(nextState, title = 'Маршрут', restoring = false, groupEdit = null) {
  if (simpleApplying || ZM.cur!=='simple' || !simpleRouteState) return false;
  const navigation=ZM.navigationEpoch;
  const current=()=>ZM.cur==='simple'&&ZM.navigationEpoch===navigation;
  const routeWanted=groupEdit?.target||ZMRoutePresets.serializeBuckets(nextState);
  const known=simpleRulesSnapshot(simpleStatus);
  const priorUndo=simpleUndo;
  const paint=()=>{
    if(!current())return;
    const page=document.getElementById('page');
    if(page){page.innerHTML=simpleMapHTML(simpleStatus||{});ZM.pages.simple.mounted(page);}
  };
  if (!restoring && known && simpleBucketsMatch({buckets:known.buckets,buckets_off:known.off},routeWanted)) {
    ZM.closeModal();
    ZM.toast('Эти маршруты уже добавлены','ok');
    return true;
  }
  const progress=ZM.beginActionProgress('Сверяем сохранённые маршруты…');
  simpleApplying=true;
  const report=(storage,runtime,check='none',error='')=>{simpleRuleTxn={storage,runtime,check,error};};
  let dispatched=false, changedKeys=null;
  try {
    ZM.pages.simple.cancelStatusRead();
    report('pending','pending');
    paint();
    const status=await ZM.api('vpn_status');
    const before=simpleRulesSnapshot(status);
    if(!before || !known)throw Error('Не удалось сверить текущие правила. Обновите страницу.');
    const baseline=restoring?priorUndo?.expected:known;
    if(!baseline || !simpleBucketsMatch(status,baseline)){
      simpleStatus=status;
      simpleRouteState=ZMRoutePresets.parseBuckets(before.buckets,before.off);
      throw Error('Правила изменились в другом окне. Изменение не отправлено.');
    }
    if(!groupEdit) {
      progress.set('Создаём резервную копию маршрутов…');
      const saved=await ZM.api('backup_create',{scope:'simple-rules'});
      if(!saved || (!saved.ok&&!saved.file))throw Error('Резервная копия не подтверждена.');
    } // Group jobs create and verify one bound backup server-side before write.
    if(!current())throw Error('Страница была переключена. Изменение не отправлено.');
    let failure='';
    progress.set('Применяем правила маршрутов…');
    dispatched=true;
    const result=await ZM.call('vpn_buckets',{...routeWanted,expected:before,...(groupEdit?{group_edit:{kind:groupEdit.kind,receipt:groupEdit.receipt}}:{})},{
      title,mode:'silent',reload:false,feedback:false,
      onFailure:async terminal=>{failure=String(terminal.error||'Ошибка применения правил.');return true;},
    });
    progress.set('Проверяем сохранённые правила…');
    const after=await ZM.api('vpn_status').catch(()=>null);
    const actual=simpleRulesSnapshot(after);
    const matched=!!actual&&simpleBucketsMatch(after,routeWanted);
    if(actual){
      simpleStatus=after;
      simpleRouteState=ZMRoutePresets.parseBuckets(actual.buckets,actual.off);
    }
    if(groupEdit){
      // A receipt exists only for a successful, read-back-confirmed delete.
      // Never restore through the ordinary alias-normalizing save path.
      if(matched&&result?.job&&!result.recovered){
        simpleUndo=restoring?null:{previous:before,expected:actual,groupReceipt:result.job};
      }else if(!restoring&&dispatched){
        simpleUndo=null;
      }else if(restoring&&matched){
        simpleUndo=null;
      }
    }else if(matched){
      if(restoring){
        simpleUndo=result&&!result.recovered?null:{previous:priorUndo.previous,expected:actual};
      }else simpleUndo={previous:before,expected:actual};
    }
    if(!actual) report('unknown',failure?'failed':'unknown','none',failure||'Служба не вернула список после операции.');
    else if(!matched) report('different',failure?'failed':'unknown','none',failure||'Служба вернула другой список.');
    else report('confirmed',failure?'failed':result?.job&&!result.recovered?'applied':'unknown','saved-only',failure);
    if(matched&&result&&!result.recovered){
      const fingerprint = snap => {
        const map=new Map();
        for(const [bucket,entries] of Object.entries(ZMRoutePresets.parseBuckets(snap.buckets,snap.off)))
          for(const row of entries) map.set(routeKey(row.text),bucket+':'+Number(row.on));
        return map;
      };
      const prior=fingerprint(before);
      const confirmed=fingerprint(actual);
      changedKeys=new Set([...confirmed].filter(([key,value])=>prior.get(key)!==value).map(([key])=>key));
    }
    return matched&&!!result&&!result.recovered;
  }catch(e){
    report(dispatched?'unknown':'not-written',dispatched?'unknown':'not-run','none',e.message||'Не удалось изменить правила.');
    return false;
  }finally{
    progress.end();
    simpleApplying=false;
    paint();
    if(current()&&changedKeys){
      ZM.markActionFeedback(document.querySelector('[data-rule-txn]'));
      let count=0;
      for(const row of document.querySelectorAll('#page [data-flat-key],#page [data-route-key]')){
        if(changedKeys.has(routeKey(row.dataset.flatKey||row.dataset.routeKey))){
          ZM.markActionFeedback(row);
          if(++count>=6)break;
        }
      }
    }
    if(!current()&&ZM.cur==='simple')await simpleRefresh().catch(()=>{});
  }
}

ZM.page('simple', {
  title: 'Главная', noAutoRefresh: true,
  cancelStatusRead() {
    const request=this.statusRequest;this.statusRequest=null;request?.controller?.abort();
  },
  unmounted() { this.cancelStatusRead(); simpleFlatGroupDraft=null; },
  async render() {
    this.cancelStatusRead();
    const navigation=ZM.navigationEpoch,render=ZM.renderEpoch;
    const active=()=>ZM.cur==='simple'&&ZM.navigationEpoch===navigation&&ZM.renderEpoch===render;
    const st=await ZM.api('vpn_status').catch(error=>{
      if(active())this.retryMap=true;
      throw error;
    });
    if(!active())return;
    this.retryMap=false;
    simpleStatus = st;
    simpleRouteState = ZMRoutePresets.parseBuckets(st.buckets || {}, st.buckets_off || {});
    return simpleMapHTML(st);
  },
  update() { this.cancelStatusRead(); return this.live(); },
  live() {
    if (simpleApplying || this.statusRequest) return;
    const navigation = ZM.navigationEpoch, render=ZM.renderEpoch;
    const request=this.statusRequest={controller:typeof AbortController==='function' ? new AbortController() : null};
    const current=()=>this.statusRequest===request && ZM.cur==='simple' && ZM.navigationEpoch===navigation && ZM.renderEpoch===render && !simpleApplying;
    return ZM.api('vpn_status',{}, {signal:request.controller?.signal}).then(st => {
      if (!current()) return;
      simpleStatus = st;
      const actual=simpleRulesSnapshot(st);
      if(actual&&(this.retryMap||!simpleRouteState||
        !simpleBucketsMatch(st,ZMRoutePresets.serializeBuckets(simpleRouteState)))){
        const page=document.getElementById('page');
        // Retry on a subsequent poll instead of interrupting keyboard input or dragging.
        if(page&&!page.contains(document.activeElement)&&!page.querySelector(':is(.is-dragging,[aria-grabbed="true"])')){
          this.retryMap=false;
          simpleRouteState=ZMRoutePresets.parseBuckets(actual.buckets,actual.off);
          page.innerHTML=simpleMapHTML(st);
          this.mounted(page);
          return;
        }
      }
      const mode = document.getElementById('dashboardTrafficMode');
      if (mode && !mode.contains(document.activeElement) && mode.dataset.mode !== st.traffic_mode) {
        mode.innerHTML = simpleGlobalMode(st); mode.dataset.mode = st.traffic_mode || '';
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
      el.addEventListener('input',e=>{
        if(e.target.id==='simple-exceptions-search'){
          simpleFilterQuery=e.target.value;simpleFlatLimit=40;simplePaintFlat();
        }else if(e.target.id==='simple-inspect-target'){
          simpleLookupQuery=e.target.value;
          const out=document.getElementById('simple-inspect-result');
          if(out){out.inspectToken=null;out.textContent='';}
        }
      });
      bindRouteDrag(el,this);
      el.addEventListener('submit',e=>{ if(e.target.matches('[data-inspector-form]')){e.preventDefault();simpleRouteInspect();} });
      el.addEventListener('toggle',e=>{
        const d=e.target;
        if(d.matches('[data-flat-disclosure]')){
          if(d.isConnected && !simpleFlatHasFilter()){
            const key=d.dataset.flatDisclosure;
            if(d.open)simpleFlatClosed.delete(key);else simpleFlatClosed.add(key);
          }
          return;
        }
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
    const row=()=>[...document.querySelectorAll('#simple-exceptions [data-flat-route]')].find(e=>e.dataset.flatRoute===bucket&&routeKey(e.dataset.flatKey)===routeKey(text));
    if(!row()){
      const search=document.getElementById('simple-exceptions-search'), filter=document.getElementById('simple-exceptions-filter');
      if(!search||!filter)return false;
      simpleFilterQuery=search.value=text;
      simpleFilterRoute=filter.value=bucket;
      filter.dispatchEvent(new Event('input',{bubbles:true}));
      simplePaintFlat();
    }
    const el=row();if(!el)return false;
    for(let d=el.parentElement;d&&d.id!=='simple-exceptions';d=d.parentElement){
      if(d.matches('details[data-flat-disclosure]'))d.open=true;
    }
    el.scrollIntoView({block:'nearest'});
    requestAnimationFrame(()=>(el.querySelector('.zm-select-control') || el.querySelector('select'))?.focus({preventScroll:true}));
    return true;
  },
  async placeEntry(fromBucket,index,toBucket,at,after=false) {
    if(!simpleRouteState || simpleApplying || !Object.hasOwn(simpleLaneMeta,fromBucket) || !Object.hasOwn(simpleLaneMeta,toBucket))return;
    if(toBucket==='zapret' && ZMRoutePresets.isProcess(simpleRouteState[fromBucket][index]?.text || '')) {
      ZM.toast('Для приложения выберите VPN или прямой маршрут','err');return;
    }
    if(at===null && fromBucket!==toBucket)return this.moveEntry(fromBucket,index,toBucket);
    if(!Number.isInteger(at) || at===index && fromBucket===toBucket)return;
    const next=ZMRoutePresets.placeEntry(simpleRouteState,fromBucket,index,toBucket,at,after);
    if(!next)return;
    if(simpleBucketsMatch({buckets:ZMRoutePresets.serializeBuckets(simpleRouteState).buckets,
      buckets_off:ZMRoutePresets.serializeBuckets(simpleRouteState).off},ZMRoutePresets.serializeBuckets(next)))return;
    await simpleCommit(next,fromBucket===toBucket?'Изменение порядка':'Перенос маршрута');
  },
  async moveEntry(fromBucket, index, toBucket) {
    if (!simpleRouteState || simpleApplying || fromBucket === toBucket || !Object.hasOwn(simpleLaneMeta,fromBucket) || !Object.hasOwn(simpleLaneMeta,toBucket) || !Number.isInteger(index) || index<0 || index>=simpleRouteState[fromBucket].length) return;
    const entry=simpleRouteState[fromBucket][index];
    if(toBucket==='zapret' && ZMRoutePresets.isProcess(entry.text)) {
      ZM.toast('Для приложения выберите VPN или прямой маршрут','err');return;
    }
    const next=ZMRoutePresets.placeEntry(simpleRouteState,fromBucket,index,toBucket);
    if(!next)return;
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
    simpleLookupDraft() { return simpleRouteInspect(); },
    simpleFlatFilter(el) { simpleFilterRoute=el.value;simpleFlatLimit=40;simplePaintFlat(); },
    simpleFlatMore() { simpleFlatLimit+=40;simplePaintFlat(); },
    simpleFlatMove(button) { moveSimpleFlatGroup(button); },
    async simpleGlobalChange(el) {
      const current=Object.hasOwn(simpleDestinations,simpleStatus?.traffic_mode)?simpleStatus.traffic_mode:'';
      const next=el.value;
      el.value=current;el.dispatchEvent(new Event('input',{bubbles:true}));
      if(simpleApplying||next===current||!Object.hasOwn(simpleDestinations,next))return;
      const nav=ZM.navigationEpoch;
      const note=next==='direct'?' В этом режиме все исключения временно не применяются.':'';
      const yes=await ZM.confirm('Изменить основной режим?',esc((simpleDestinations[current]||'Автоматически')+' → '+simpleDestinations[next]+'.'+note),'Применить режим');
      if(!yes||ZM.cur!=='simple'||ZM.navigationEpoch!==nav||simpleApplying||(simpleStatus?.traffic_mode||'')!==current)return;
      return this.act.vpnMode.call(this,{dataset:{mode:next}});
    },
    simpleFlatGroupDeleteOpen(btn) {
      if(simpleApplying||simpleFlatHasFilter()||ZM.cur!=='simple'||btn.disabled)return;
      const type=btn.dataset.groupType,id=btn.dataset.groupId,baseline=simpleRulesSnapshot(simpleStatus);
      const plan=simpleFlatGroupPlan(type,id,baseline);
      if(!plan?.removed)return;
      simpleFlatGroupDraft={type,id,source:simpleRouteState,baseline,nav:ZM.navigationEpoch};
      // Explicit per-route choice; no destructive default. A separate button
      // chooses all routes only when the user explicitly wants that.
      const options=['vpn','direct','zapret'].filter(k=>plan.counts[k].total).map(k=>
        '<button type="button" class="btn" data-act="simpleFlatGroupDeleteApply" data-scope="'+k+'">'+esc(simpleFlatGroupCountText(plan,k))+'</button>').join('');
      simpleFlatGroupDraft.dialog=ZM.modal('<h3>Удалить группу '+esc(plan.label)+'?</h3><p>Выберите маршрут. Всего '+plan.removed+' правил, включая выключенные и скрытые за «Показать ещё».</p>'+
        '<div class="zm-actions">'+options+'</div><p class="hint">'+esc(simpleFlatGroupCountText(plan,'all'))+'</p>'+
        '<div class="zm-actions"><button type="button" class="btn" data-x="no">Отмена</button><button type="button" class="btn dng" data-act="simpleFlatGroupDeleteApply" data-scope="all">Все маршруты · '+plan.removed+'</button></div>');
    },
    async simpleFlatGroupDeleteApply(btn) {
      const draft=simpleFlatGroupDraft,scope=btn.dataset.scope;
      const current=()=>draft&&simpleFlatGroupDraft===draft&&!simpleApplying&&!simpleFlatHasFilter()&&ZM.cur==='simple'&&ZM.navigationEpoch===draft.nav&&
        simpleRouteState===draft.source&&simpleBucketsMatch(simpleStatus,draft.baseline);
      const modal=draft?.dialog?.closest('#modal');
      if(!current()||btn.disabled||!draft.dialog?.isConnected||!draft.dialog.contains(btn)||modal?.hidden||modal?.inert)return;
      const plan=simpleFlatGroupPlan(draft.type,draft.id,draft.baseline,scope);
      if(!plan?.removed)return;
      const yes=await ZM.confirm('Удалить группу '+plan.label+'?',simpleFlatGroupPreviewHTML(plan,scope),'Удалить и применить',true);
      if(!yes||!current()){if(simpleFlatGroupDraft===draft)simpleFlatGroupDraft=null;return;}
      simpleFlatGroupDraft=null;
      await simpleCommit(null,'Удаление группы маршрутов',false,{kind:'delete',receipt:'',target:plan.target});
    },
    async simpleFlatChange(el) {
      const from=el.dataset.bucket, index=Number(el.dataset.i), to=el.value;
      el.value=from;el.dispatchEvent(new Event('input',{bubbles:true}));
      if(simpleApplying||!Object.hasOwn(simpleDestinations,from)||!Object.hasOwn(simpleDestinations,to)||from===to||!Number.isInteger(index))return;
      const source=simpleRouteState, entry=source?.[from]?.[index], baseline=simpleRulesSnapshot(simpleStatus);
      if(!entry||!baseline||(to==='zapret'&&ZMRoutePresets.isProcess(entry.text)))return;
      const packed=ZMRoutePresets.serializeBuckets(source);
      // The visible list coalesces same-process aliases. Compare against
      // the same projection, but preserve the exact server snapshot for
      // simpleCommit's optimistic compare-and-swap and undo backup.
      const projection=ZMRoutePresets.serializeBuckets(ZMRoutePresets.parseBuckets(baseline.buckets,baseline.off));
      if(!simpleBucketsMatch({buckets:projection.buckets,buckets_off:projection.off},packed)) {
        ZM.toast('Правила изменились. Обновляю список.','err');await simpleRefresh().catch(()=>{});return;
      }
      const nav=ZM.navigationEpoch;
      const delta=entry.text+': '+simpleDestinations[from]+' → '+simpleDestinations[to]+'.';
      const alias=ZMRoutePresets.isProcess(entry.text);
      const duplicateAlias=alias&&Object.values(source).some(rows=>rows.some(row=>row!==entry&&routeKey(row.text)===routeKey(entry.text)));
      const note=(!entry.on?' Правило останется выключенным.':simpleStatus.traffic_mode==='direct'||simpleStatus.direct_all?' В режиме «Напрямую» исключение не заработает, пока режим не изменится.':'')+(duplicateAlias?' Остальные записи этого же приложения будут удалены.':'');
      const yes=await ZM.confirm('Изменить маршрут?',esc(delta+note),'Сохранить маршрут');
      if(!yes||ZM.cur!=='simple'||ZM.navigationEpoch!==nav||simpleApplying||simpleRouteState!==source||!simpleBucketsMatch(simpleStatus,baseline))return;
      // Domains retain the old duplicate guard. Equivalent executable paths
      // represent one selector; explicitly moving the selected row must remove
      // its stale aliases and preserve that row's on/off state.
      if(!alias&&source[to].some(x=>routeKey(x.text)===routeKey(entry.text))){
        ZM.toast('Такое правило уже есть в этом маршруте. Ничего не изменилось.','err');return;
      }
      const next=ZMRoutePresets.placeEntry(source,from,index,to);
      if(!next)return;
      if(await simpleCommit(next,'Изменение маршрута') && ZM.cur==='simple')this.focusEntry(to,entry.text);
    },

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
      syncPresetSelection(el.closest('.zm-preset-dialog'));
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
      const loaded=grid.querySelectorAll('.zm-preset-card').length;
      ids.slice(loaded,limit).forEach((key, index) => {
        grid.children[(loaded+index)%2].insertAdjacentHTML('beforeend',presetCard(key));
      });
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
    simpleRouteInspect,
    simplePresetOpen() { simplePresetDialog(); },
    simplePresetInfo(btn) {
      const b = ZMRoutePresets.bundles[btn.dataset.id];
      if (b) ZM.modal(`<h3>${esc(b.title)}</h3><p class="muted">Домены в наборе</p><pre class="zm-preset-domains">${esc(b.domains.join('\n'))}</pre><div class="zm-actions"><button class="btn" data-x="close">Закрыть</button></div>`).addEventListener('click', e => { if (e.target.dataset.x) ZM.closeModal(); });
    },
    async simplePresetApply() {
      const navigation=ZM.navigationEpoch, origin=ZM.cur, query=val('simplePresetSearch'), scope=document.querySelector('.zm-pack-dialog')?.dataset.presetScope||'all';
      const ids=Array.from(presetChoice), target=val('simplePresetRoute');
      const entries=ZMRoutePresets.collectPresetTargets(ids,presetExcluded,target);
      if(!entries.length){ZM.toast('Выберите подходящие правила для этого маршрута','err');return;}
      const source=routeListSource();
      if(!source)return;
      const signature=JSON.stringify(ZMRoutePresets.serializeBuckets(source));
      const conflicts=ZMRoutePresets.findConflicts(entries,source,target);
      const exact=conflicts.filter(c=>c.kind==='exact').length;
      const nested=conflicts.length-exact;
      const changed=entries.length+' уникальных правил → '+simpleDestinations[target]+'.';
      const warn=(exact?' Совпадений с другим маршрутом: '+exact+'.':'')+
        (nested?' Пересечений с более широкими правилами: '+nested+'.':'');
      const accepted=await ZM.confirm('Добавить выбранные наборы?',esc(changed+warn),'Сохранить правила');
      if(ZM.cur!==origin||ZM.navigationEpoch!==navigation)return;
      if(!accepted){simplePresetDialog(true,query,scope);return;}
      const current=routeListSource();
      if(!current||JSON.stringify(ZMRoutePresets.serializeBuckets(current))!==signature){
        ZM.toast('Правила изменились. Откройте каталог заново.','err');return;
      }
      const next=ZMRoutePresets.moveDomains(current,target,entries);
      if(await saveSharedRouteState(next,'Добавление готовых маршрутов'))ZM.toast('Набор правил сохранён','ok');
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
      const text = ZMRoutePresets.normalizeDomain(val('simpleCustomValue'));
      const target = val('simpleCustomRoute');
      if (!text) { ZM.toast('Введите адрес сайта или выберите программу', 'err'); return; }
      const source = routeListSource();
      if (!source) return;
      if (target === 'zapret' && ZMRoutePresets.isProcess(text)) { ZM.toast('Для приложения выберите VPN или прямой маршрут', 'err'); return; }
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
      const {previous}=simpleUndo;
      if(simpleUndo.groupReceipt) {
        const receipt=simpleUndo.groupReceipt;
        await simpleCommit(null,'Возврат группы маршрутов',true,{kind:'restore',receipt,target:previous});
      }else await simpleCommit(ZMRoutePresets.parseBuckets(previous.buckets,previous.off), 'Возврат прошлых правил', true);
    },
  },
});
