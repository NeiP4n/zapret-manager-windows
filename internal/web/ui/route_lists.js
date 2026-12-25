'use strict';

const ROUTE_LIST_KEY='zm.route-lists.v1';
let routeLists={lists:[],aliases:{}};
try {
  const saved=JSON.parse(localStorage.getItem(ROUTE_LIST_KEY)||'null');
  if(saved&&Array.isArray(saved.lists))routeLists={lists:saved.lists.filter(g=>g&&typeof g.id==='string'&&typeof g.name==='string'&&Array.isArray(g.entries)),aliases:saved.aliases||{}};
} catch(_){}
const routeKey=s=>ZMRoutePresets.normalizeDomain(String(s||'')).toLowerCase();
function saveRouteLists(){
  try{localStorage.setItem(ROUTE_LIST_KEY,JSON.stringify(routeLists));return true;}
  catch(_){ZM.toast('Браузер не разрешил сохранить названия списков','err');return false;}
}
function customRouteMeta(text){
  const key=routeKey(text),g=routeLists.lists.find(g=>g.entries.includes(key));
  return g?{id:'user-'+g.id,title:g.name}:null;
}
function routeDisplayName(text){return routeLists.aliases[routeKey(text)]||text;}
function routeListSource(){return ZM.cur==='simple'?simpleRouteState:ZM.cur==='vpn'?vpnBkState:null;}
function advancedVPNDraft(){return ZM.cur==='vpn' && ZM.uiMode!=='simple';}
function stageVPNRouteGroup(next){vpnBkState=next;vpnBkDirty=true;}
async function repaintRouteLabels(){
  if(ZM.cur==='vpn'){
    if(vpnBkState&&typeof vpnBkRerender==='function'){vpnBkRerender(ZM.pages.vpn.st);return;}
  }
  await ZM.refresh();
}
function openRouteLists(id='',draft=null){
  const source=routeListSource();if(!source){ZM.toast('Сначала откройте маршруты','err');return;}
  const existing=routeLists.lists.find(g=>g.id===id);
  const initial={name:existing?.name||'',items:(existing?.entries||[]).join('\n'),route:'vpn'};
  const values=draft||initial;
  const items=Object.entries(source).flatMap(([bucket,rows])=>rows.map(r=>({text:r.text,bucket})));
  const d=ZM.modal('<h3>Свои списки</h3><p class="hint">Списки группируют правила для удобства. Маршрут каждого правила сохраняется.</p>'+
    '<label class="field"><span>Список</span><select id="rl-list"><option value="">Новый список</option>'+routeLists.lists.map(g=>'<option value="'+esc(g.id)+'" '+(g.id===id?'selected':'')+'>'+esc(g.name)+'</option>').join('')+'</select></label>'+
    '<label class="field"><span>Название списка</span><input id="rl-name" maxlength="60" value="'+esc(values.name)+'"></label>'+
    '<label class="field"><span>Участники, по одному адресу или .exe в строке</span><textarea id="rl-items" rows="6">'+esc(values.items)+'</textarea></label>'+
    '<div class="rl-picker"><label class="field"><span>Добавить существующее правило</span><select id="rl-existing"><option value="">Выберите правило</option>'+items.map(r=>'<option value="'+esc(r.text)+'">'+esc(r.text)+' · '+esc(r.bucket)+'</option>').join('')+'</select></label>'+
    '<label class="field"><span>Добавить приложение</span><select id="rl-app"><option value="">Загрузка…</option></select></label></div>'+
    '<label class="field"><span>Маршрут для новых правил</span><select id="rl-route">'+[['vpn','Через VPN'],['direct','Напрямую'],['zapret','Zapret']].map(([value,label])=>'<option value="'+value+'" '+(values.route===value?'selected':'')+'>'+label+'</option>').join('')+'</select></label>'+
    '<p class="hint">'+(advancedVPNDraft()?'Новые правила попадут в черновик. Для применения нажмите «Сохранить и применить» под маршрутами.':'Новые записи будут добавлены в выбранный маршрут.')+' Для отдельного приложения используйте VPN или прямой маршрут.</p>'+
    '<div class="zm-actions"><button class="btn" data-x="no">Отмена</button><button class="btn" data-act="routeListDelete" '+(existing?'':'hidden')+'>Удалить список</button><button class="btn pri" data-act="routeListSave">'+(advancedVPNDraft()?'Сохранить список':'Применить')+'</button></div>');
  d.classList.add('route-list-dialog');
  d.querySelector('#rl-list').addEventListener('change',async e=>{
    const next=e.target.value;if(next===id)return;
    const draft={name:d.querySelector('#rl-name').value,items:d.querySelector('#rl-items').value,route:d.querySelector('#rl-route').value};
    const dirty=Object.keys(initial).some(key=>draft[key]!==initial[key]);
    if(!dirty){openRouteLists(next);return;}
    const nav=ZM.navigationEpoch;
    const discard=await ZM.confirm('Несохранённые изменения','Переключение списка отбросит введённые изменения. Продолжить?','Переключить',true);
    if(ZM.navigationEpoch!==nav||!document.getElementById('modal').hidden)return;
    openRouteLists(discard?next:id,discard?null:draft);
  });
  for(const picker of ['rl-existing','rl-app'])d.querySelector('#'+picker).addEventListener('change',e=>{
    if(!e.target.value)return;
    const field=d.querySelector('#rl-items'),lines=field.value.split(/\r?\n/).map(x=>x.trim()).filter(Boolean);
    if(!lines.some(x=>routeKey(x)===routeKey(e.target.value)))lines.push(e.target.value);
    field.value=lines.join('\n');e.target.value='';
  });
  ZM.api('vpn_apps').then(apps=>{
    if(!d.isConnected)return;
    const unique=new Map();for(const a of [...(apps.running||[]),...(apps.installed||[])])if(a.exe)unique.set(a.exe.toLowerCase(),a);
    d.querySelector('#rl-app').innerHTML='<option value="">Выберите приложение</option>'+Array.from(unique.values(),a=>'<option value="'+esc(a.exe)+'">'+esc(a.name||a.exe)+'</option>').join('');
  }).catch(()=>{if(d.isConnected)d.querySelector('#rl-app').innerHTML='<option value="">Список недоступен</option>';});
}
async function commitRouteList(){
  const d=document.querySelector('.route-list-dialog'),source=routeListSource();if(!d||!source)return;
  const id=d.querySelector('#rl-list').value,name=d.querySelector('#rl-name').value.trim(),route=d.querySelector('#rl-route').value;
  const entries=[...new Set(d.querySelector('#rl-items').value.split(/\r?\n/).map(x=>x.trim()).filter(Boolean).map(routeKey).filter(Boolean))];
  if(!name||!entries.length){ZM.toast('Укажите название и хотя бы одно правило','err');return;}
  if(entries.some(x=>/\s/.test(x))){ZM.toast('Каждое правило должно быть отдельным адресом или именем .exe','err');return;}
  const known=new Set(Object.values(source).flat().map(r=>routeKey(r.text)));
  const added=entries.filter(x=>!known.has(x));
  if(route==='zapret'&&added.some(x=>ZMRoutePresets.isProcess(x))){ZM.toast('Для приложений выберите VPN или прямой маршрут','err');return;}
  const next=added.length?ZMRoutePresets.moveDomains(source,route,added):source;
  if(added.length){
    if(ZM.cur==='simple'){if(!await simpleCommit(next,'Добавление правил списка'))return;}
    else if(advancedVPNDraft())stageVPNRouteGroup(next);
    else if(!await saveSharedRouteState(next,'Добавление правил списка'))return;
  }
  const listID=id||('list-'+Date.now()+'-'+Math.random().toString(36).slice(2,8));
  // A rule belongs to at most one custom group.
  for(const g of routeLists.lists)if(g.id!==listID)g.entries=g.entries.filter(x=>!entries.includes(x));
  const group={id:listID,name,entries},index=routeLists.lists.findIndex(g=>g.id===listID);
  if(index<0)routeLists.lists.push(group);else routeLists.lists[index]=group;
  saveRouteLists();ZM.closeModal();await repaintRouteLabels();
  if(added.length&&advancedVPNDraft())ZM.toast('Правила добавлены в черновик. Для применения сохраните маршруты.','ok');
}
async function deleteRouteList(){
  const d=document.querySelector('.route-list-dialog'),id=d?.querySelector('#rl-list').value;
  if(!id)return;
  const group=routeLists.lists.find(g=>g.id===id);if(!group)return;
  if(!await ZM.confirm('Удалить список?',`Список «${esc(group.name)}» будет удалён из группировки. Его правила и маршруты сохранятся.`, 'Удалить список',true)){
    openRouteLists(id);return;
  }
  routeLists.lists=routeLists.lists.filter(g=>g.id!==id);saveRouteLists();ZM.closeModal();await repaintRouteLabels();
  ZM.toast('Список удалён из группировки. Правила остались в маршрутах.','ok');
  if(ZM.cur==='simple')await simpleRefresh().catch(()=>{});
}
// Both route screens use the same group definitions and the same persisted
// buckets. Deleting a displayed group removes its rules from that route only.
let sharedRoutesSaving=false;
async function saveSharedRouteState(next,title){
  if(ZM.cur==='simple')return await simpleCommit(next,title);
  const page=ZM.pages.vpn;
  if(ZM.cur!=='vpn'||sharedRoutesSaving||page.bucketWrite)return false;
  const navigation=ZM.navigationEpoch;
  const samePage=()=>ZM.cur==='vpn'&&ZM.navigationEpoch===navigation;
  const draftKey=()=>vpnBkState?vpnBucketsKey(ZMRoutePresets.serializeBuckets(vpnBkState)):null;
  const initialDraft=draftKey();
  const data=ZMRoutePresets.serializeBuckets(next), wanted=vpnBucketsKey(data);
  const fullStatusKey=st=>{
    if(!st||['vpn','direct','zapret'].some(k=>typeof st.buckets?.[k]!=='string'||typeof st.buckets_off?.[k]!=='string'))return null;
    return vpnBucketsStatusKey(st);
  };
  const prior=fullStatusKey(page.st);
  sharedRoutesSaving=true;
  const write={};page.bucketWrite=write;page.pendingBuckets=null;
  const progress=ZM.beginActionProgress(title);
  let checked=false;
  async function checkStored(terminal){
    if(checked||!samePage()||prior===null||prior===wanted)return false;
    checked=true;
    progress.set('Проверяем, сохранились ли правила…');
    const actual=await ZM.api('vpn_status').catch(()=>null);
    if(!samePage()||fullStatusKey(actual)!==wanted)return false;
    // Keep an edit made after dispatch. Only the exact saved snapshot, not
    // the engine job result, is used to update the visible route state.
    if(draftKey()===initialDraft)vpnBkDirty=false;
    for(const k of ['updateRequest','flowRequest']){
      const pending=page[k];page[k]=null;pending?.controller?.abort();
    }
    page.paintStatus(actual);
    const reason=typeof terminal?.error==='string'&&terminal.error.trim()?terminal.error:'Применение не подтверждено.';
    ZM.toast('Правила сохранены. '+(terminal?'Применить не удалось: ':'')+reason,terminal?'err':'info');
    return true;
  }
  try {
    const result=await ZM.call('vpn_buckets',data,{title,mode:'silent',reload:false,feedback:false,onFailure:checkStored});
    if(!result){await checkStored(null);return false;}
    if(result.recovered)return false; // Saved does not mean applied.
    if(!samePage())return true;
    if(draftKey()!==initialDraft){await page.update?.();return true;}
    progress.set('Обновляем список маршрутов…');
    vpnBkState=next;vpnBkDirty=false;
    if(typeof vpnBkRerender==='function'){
      vpnBkRerender(page.st);
      if(typeof document!=='undefined'){
        const flow=document.getElementById('vpnRouteFlow');
        if(flow&&page.st)flow.innerHTML=routeFlowOverview(page.st);
      }
    }else await ZM.refresh();
    return true;
  } finally {
    if(page.bucketWrite===write)page.bucketWrite=null;
    sharedRoutesSaving=false;progress.end();
  }
}
async function deleteRouteGroup(button){
  const source=routeListSource(),bucket=button.dataset.bucket,id=button.dataset.group;
  if(!source?.[bucket])return;
  const group=routeCategoryGroups(source[bucket]).find(g=>g.id===id);if(!group)return;
  const count=group.entries.length, draft=advancedVPNDraft(), nav=ZM.navigationEpoch;
  if(!await ZM.confirm('Удалить группу?',`Из маршрута будет удалено правил: ${count}. ${ZM.cur==='vpn'&&vpnBkDirty?'Несохранённые изменения списков также будут применены.':''}`, 'Удалить и применить',true))return;
  if(ZM.cur==='vpn'&&ZM.navigationEpoch!==nav)return;
  const next=JSON.parse(JSON.stringify(source)),indices=new Set(group.entries.map(e=>e.i));
  next[bucket]=next[bucket].filter((_,i)=>!indices.has(i));
  if(await saveSharedRouteState(next,'Удаление группы маршрутов'))ZM.toast('Группа удалена','ok');
}
// A button inside a summary should never also toggle its disclosure.
document.addEventListener('click',e=>{if(e.target.closest('.route-group-delete'))e.preventDefault();},true);
function editRouteAlias(bucket,index){
  const source=routeListSource(),entry=source?.[bucket]?.[index];if(!entry)return;
  const d=ZM.modal('<h3>Название правила</h3><p class="hint">Название отображается в панели. Адрес и маршрут остаются прежними.</p><label class="field"><span>Адрес</span><input readonly value="'+esc(entry.text)+'"></label><label class="field"><span>Название</span><input id="rl-alias" maxlength="60" value="'+esc(routeDisplayName(entry.text))+'"></label><div class="zm-actions"><button class="btn" data-x="no">Отмена</button><button class="btn pri" data-act="routeAliasSave" data-value="'+esc(entry.text)+'">Применить</button></div>');
  d.classList.add('route-alias-dialog');
}
async function saveRouteAlias(button){
  const key=routeKey(button.dataset.value),value=document.getElementById('rl-alias')?.value.trim();
  if(!key)return;
  if(!value||value===button.dataset.value)delete routeLists.aliases[key];else routeLists.aliases[key]=value;
  saveRouteLists();ZM.closeModal();await repaintRouteLabels();
}
for(const page of ['simple','vpn'])Object.assign(ZM.pages[page].act,{
  routeListsOpen(){openRouteLists();},routeListSave:commitRouteList,routeListDelete:deleteRouteList,
  routeGroupDelete:deleteRouteGroup,
  routeAliasSave:saveRouteAlias,routeAliasOpen(b){editRouteAlias(b.dataset.bucket,Number(b.dataset.i));}
});
