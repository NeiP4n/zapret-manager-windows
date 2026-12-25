'use strict';
const noticeKey='zm.network-notices.v1';
let networkNotices=[],lastNetworkFacts=null,connectionLost=false,countryProbeAt=0,countryProbeBusy=false;
try{
 const saved=JSON.parse(localStorage.getItem(noticeKey)||'[]');
 if(Array.isArray(saved))networkNotices=saved.filter(n=>typeof n?.text==='string'&&Number.isFinite(n.time)).slice(0,100);
}catch(_){}
function desktopNoticeEnabled(){try{return localStorage.getItem('zm.desktop-notices')==='true';}catch{return false;}}
function addNetworkNotice(text,kind='info'){
 if(desktopNoticeEnabled()&&typeof Notification!=='undefined'&&Notification.permission==='granted'){
  try{new Notification('Zapret Manager',{body:text,tag:'zm-network'});}catch(_){}
 }
 networkNotices.unshift({text,kind,time:Date.now()});networkNotices=networkNotices.slice(0,100);
 try{localStorage.setItem(noticeKey,JSON.stringify(networkNotices));}catch(_){}
 if(ZM.cur==='notifications')renderNetworkNotices();
}
function observeNetwork(d){
 if(!d)return;
 const facts={internet:d.internet,zapret:d.zapret?.running,vpn:d.routing?.running};
 if(lastNetworkFacts)for(const [key,val] of Object.entries(facts)){
  if(typeof val!=='boolean'||typeof lastNetworkFacts[key]!=='boolean'||val===lastNetworkFacts[key])continue;
  const label={internet:'Интернет',zapret:'Zapret',vpn:'Mihomo'}[key];
  addNetworkNotice(label+(val?' снова доступен':' перестал отвечать или остановлен'),val?'ok':'warn');
 }
 lastNetworkFacts=facts;
 if(d.routing?.config?.vpn?.enabled&&Date.now()-countryProbeAt>30000&&!countryProbeBusy){
  countryProbeAt=Date.now();countryProbeBusy=true;
  ZM.api('vpn_status').then(s=>{
   const node=(s.nodes||[]).find(n=>n.active),country=node?.country?.code;
   if(country){if(observeNetwork.country&&observeNetwork.country!==country)addNetworkNotice('Страна VPN изменилась на '+(node.country.name||country),'info');observeNetwork.country=country;}
  }).catch(()=>{}).finally(()=>{countryProbeBusy=false;});
 }
}
function renderNetworkNotices(){
 const box=document.getElementById('network-notices');if(!box)return;
 box.innerHTML=networkNotices.length?networkNotices.map(n=>'<article class="network-notice"><span class="badge '+(n.kind==='warn'?'warn':n.kind==='ok'?'ok':'')+'">'+esc(n.kind==='warn'?'Внимание':n.kind==='ok'?'Восстановлено':'Событие')+'</span><div>'+esc(n.text)+'<small>'+esc(new Date(n.time).toLocaleString('ru-RU'))+'</small></div></article>').join(''):'<p class="hint">Событий пока нет. Изменения появятся во время работы панели.</p>';
}
ZM.page('notifications',{
 title:'Уведомления',noAutoRefresh:true,
 render(){return '<section class="zm-card"><div class="notice-tools"><h2>События сети</h2><button class="btn" data-act="clearNotices">Очистить</button></div><label class="desktop-notice-toggle"><input type="checkbox" id="desktop-notices" > Показывать системные уведомления Windows</label><p class="hint" id="desktop-notice-status">Разрешение выдаёт браузер. Панель должна оставаться открытой.</p><div id="network-notices"></div></section>';},
 mounted(){renderNetworkNotices();const el=document.getElementById('desktop-notices');el.checked=desktopNoticeEnabled();
  el.addEventListener('change',async()=>{let enabled=false;
   el.disabled=true;
   if(el.checked&&typeof Notification!=='undefined'){try{enabled=(await Notification.requestPermission())==='granted';}catch(_){}}
   el.disabled=false;el.checked=enabled;try{localStorage.setItem('zm.desktop-notices',String(enabled));}catch(_){}
   if(!el.isConnected)return;
   document.getElementById('desktop-notice-status').textContent=enabled?'Системные уведомления разрешены.':'Системные уведомления выключены. Проверьте разрешения браузера и Windows.';
  });
 },
 act:{async clearNotices(){if(!await ZM.confirm('Очистить уведомления?','История этой панели будет удалена.','Очистить',true))return;networkNotices=[];try{localStorage.removeItem(noticeKey);}catch(_){}renderNetworkNotices();}}
});
const originalPollDash=ZM.pollDash.bind(ZM);
ZM.pollDash=async function(){await originalPollDash();observeNetwork(this.dash);};
const originalAPI=ZM.api.bind(ZM);
ZM.api=async function(cmd,args,options){
 try{
  const result=await originalAPI(cmd,args,options);
  if(cmd==='status'&&connectionLost){connectionLost=false;document.getElementById('connection-warning')?.remove();addNetworkNotice('Связь с панелью восстановлена','ok');}
  return result;
 }catch(e){
  if(cmd==='status'&&!connectionLost){connectionLost=true;addNetworkNotice('Панель временно не отвечает','warn');
   const warning=document.createElement('div');warning.id='connection-warning';warning.setAttribute('role','status');
   warning.textContent='Связь со службой потеряна. Показанные данные могут быть устаревшими.';document.body.append(warning);}
  throw e;
 }
};
const originalNav=ZM.nav.bind(ZM);
ZM.nav=function(){
 originalNav();
 for(const [id,page] of [['noticeLink','notifications']]){
  const el=document.getElementById(id);if(!el)continue;
  el.classList.toggle('on',this.cur===page);
  if(this.cur===page)el.setAttribute('aria-current','page');else el.removeAttribute('aria-current');
 }
};
async function getDataPath(){return (await ZM.api('data_folder')).path;}
document.getElementById('open-data-folder').addEventListener('click',async()=>{try{await ZM.api('open_data_folder');}catch(e){ZM.toast(e.message,'err');}});
document.getElementById('copy-data-folder').addEventListener('click',async()=>{try{await navigator.clipboard.writeText(await getDataPath());ZM.toast('Путь скопирован','ok');}catch(e){ZM.toast('Не удалось скопировать путь: '+e.message,'err');}});

const sysPage=ZM.pages.system,sysMounted=sysPage.mounted;
sysPage.mounted=function(...args){
 sysMounted?.apply(this,args);
 const box=document.getElementById('security-info');if(!box)return;
 let loaded=false;
 box.closest('details').addEventListener('toggle',async e=>{
  if(!e.target.open||loaded)return;loaded=true;
  try{
   const s=await ZM.api('security_status');
   if(!box.isConnected)return;
   box.innerHTML='<div class="security-status"><span class="badge '+(s.admin?'ok':'warn')+'">Права менеджера · '+(s.admin?'администратор':'обычные')+'</span>'+
    (s.error?'<span class="badge bad">'+esc(s.error)+'</span>':(s.products?.length?s.products.map(p=>'<span class="badge ok">Обнаружен: '+esc(p)+'</span>').join(''):'<span class="badge warn">Антивирусы не зарегистрированы</span>'))+'</div><p class="hint">Список получен из Центра безопасности Windows. Обнаружение продукта не подтверждает результат проверки файла.</p>';
  }catch(e){loaded=false;box.textContent=e.message;}
 });
};

function iconGradient(ctx,colors,x1,y1,x2,y2){
 const g=ctx.createLinearGradient(x1,y1,x2,y2);colors.forEach((c,i)=>g.addColorStop(colors.length===1?0:i/(colors.length-1),c));return g;
}
function mountIconDesigner(){
 const host=document.getElementById('icon-designer');if(!host)return;
 const canvas=host.querySelector('[data-icon-render]'),ctx=canvas.getContext('2d');
 let bg=['#49362e','#26211f'],ink=['#efa383'],letter='Z';
 let baseImage=null, revision=0;
 const lists=host.querySelector('.icon-stops');
 const letterInput=host.querySelector('#icon-letter');
 const stateLabel=host.querySelector('.icon-source-status');


 let slotDesigns=[null,null,null], selectedSlot=0, savingSlot=false;
 const starterDesigns=[
  {background:['#49362e','#26211f'],ink:['#efa383'],letter:'Z'},
  {background:['#1b4062','#172734'],ink:['#85d5ff'],letter:'Z'},
  {background:['#285047','#19332d'],ink:['#a4edd0'],letter:'Z'},
 ];

 const slotButtons=[...host.querySelectorAll('[data-icon-slot]')];
 const slotMsg=host.querySelector('.icon-slot-status');
 const saveSlot=host.querySelector('#save-icon-slot');
 const validColors=a=>Array.isArray(a)&&a.length>=1&&a.length<=5&&a.every(c=>/^#[0-9a-f]{6}$/i.test(c));
 const validDraft=d=>d&&validColors(d.background)&&validColors(d.ink)&&typeof d.letter==='string'&&Array.from(d.letter).length>=1&&Array.from(d.letter).length<=2;
 const design=()=>({background:[...bg],ink:[...ink],letter});
 function syncSlots() {
  for(const b of slotButtons){
   const n=Number(b.dataset.iconSlot);

   const item=slotDesigns[n-1]||starterDesigns[n-1];
   const status=slotDesigns[n-1]?'сохранённый':'исходный';
   const label='Вариант '+n+' · '+status;
   b.setAttribute('aria-pressed',String(n===selectedSlot));
   b.setAttribute('aria-label',label);
   b.title=label;
   paintIconDraft(b.querySelector('canvas').getContext('2d'),item.background,item.ink,item.letter);

  }
  saveSlot.disabled=savingSlot||!selectedSlot; paint();
 }
 function selectSlot(n){
  selectedSlot=n;
  syncSlots();

  const slot=slotDesigns[n-1]||starterDesigns[n-1];
  edited();
  bg=[...slot.background];ink=[...slot.ink];letter=slot.letter;
  letterInput.value=letter;
  stateLabel.textContent=slotDesigns[n-1]?'Сохранённый вариант':'Исходный вариант';
  slotMsg.textContent='Измени значок и сохрани вариант. Значок в трее не меняется.';
  renderStops();

 }
 async function startSlots(){
  saveSlot.disabled=true;
  slotButtons.forEach(b=>b.disabled=true);
  try{
   const r=await ZM.api('app_icon_slot_list');
   if(!host.isConnected)return;
   if(!Array.isArray(r.slots)||r.slots.length!==3)throw new Error('В ответе нет трёх слотов');
   slotDesigns=r.slots.map(d=>validDraft(d)?d:null);
   slotButtons.forEach(b=>b.disabled=false);
   selectSlot(1);
   slotMsg.textContent='Нажми на значок, чтобы открыть его в редакторе.';
  }catch(err){
   if(host.isConnected)slotMsg.textContent='Не удалось загрузить слоты: '+err.message;
  }
 }

 function edited(){revision++;baseImage=null;if(stateLabel)stateLabel.textContent='Редактируется копия значка';}
 function renderStops(){
  lists.innerHTML=['bg','ink'].map((key)=>{
   const values=key==='bg'?bg:ink;
   return '<div class="icon-stop-group"><b>'+(key==='bg'?'Фон':'Буква')+'</b>'+
    values.map((c,i)=>'<label><input type="color" data-stop="'+key+'" data-index="'+i+'" value="'+c+'"><button type="button" class="btn sm zm-action-icon" data-remove-stop="'+key+'" data-index="'+i+'" '+(values.length===1?'disabled':'')+' aria-label="Удалить цвет">'+ZMRoutePresets.icon('close')+'</button></label>').join('')+
    '<button type="button" class="btn sm" data-add-stop="'+key+'" '+(values.length>=5?'disabled':'')+'>＋ Цвет</button></div>';
  }).join('');paint();
 }
 function paint(){
  paintIconDraft(ctx,bg,ink,letter,baseImage);
  const target=slotButtons[selectedSlot-1]?.querySelector('canvas')?.getContext('2d');
  if(target){target.clearRect(0,0,256,256);target.drawImage(canvas,0,0);}
 }
 function paintIconDraft(ctx,bg,ink,letter,baseImage=null){
  ctx.clearRect(0,0,256,256);ctx.save();
  if(baseImage){ctx.drawImage(baseImage,0,0,256,256);ctx.restore();return;}
  ctx.beginPath();ctx.roundRect(16,16,224,224,56);ctx.fillStyle=iconGradient(ctx,bg,0,0,256,256);ctx.fill();
  ctx.fillStyle=iconGradient(ctx,ink,55,50,201,206);ctx.textAlign='center';ctx.textBaseline='middle';
  if(letter==='Z'){
   const points=[[.29,.265],[.71,.265],[.71,.355],[.43,.645],[.71,.645],[.71,.735],[.29,.735],[.29,.645],[.57,.355],[.29,.355]];
   ctx.beginPath();points.forEach(([x,y],i)=>i?ctx.lineTo(x*256,y*256):ctx.moveTo(x*256,y*256));ctx.closePath();ctx.fill();
  }else{
   ctx.font='700 146px "Segoe UI", Arial, sans-serif';ctx.fillText(letter,128,135,180);
  }
  ctx.restore();
 }
 async function loadApplied(){
  const token=++revision, id=ZMAppIcon.current();
  if(stateLabel)stateLabel.textContent='Загружаем применённый значок…';
  const image=new Image();
  const loaded=new Promise(resolve=>{image.onload=()=>resolve(true);image.onerror=()=>resolve(false);});
  image.src=ZMAppIcon.previewURL();
  const [ok, saved]=await Promise.all([loaded,ZM.api('app_icon_get').catch(()=>null)]);
  if(!host.isConnected||token!==revision||id!==ZMAppIcon.current())return;
  const design=saved?.app_icon===id?saved.design:null;
  const validColors=a=>Array.isArray(a)&&a.length>=1&&a.length<=5&&a.every(c=>/^#[0-9a-f]{6}$/i.test(c));
  bg=['#49362e','#26211f'];ink=['#efa383'];letter='Z';
  if(design&&validColors(design.background)&&validColors(design.ink)&&typeof design.letter==='string'){
   bg=[...design.background];ink=[...design.ink];letter=design.letter.slice(0,2)||'Z';
  } else if(ok) {
   // Older icons and built-in presets have no editable source. Seed their
   // controls from the visible artwork and retain the original until edited.
   const sample=document.createElement('canvas');sample.width=sample.height=256;
   const sc=sample.getContext('2d');sc.drawImage(image,0,0,256,256);
   const colorAt=(x,y,fallback)=>{
    const p=sc.getImageData(x,y,1,1).data;
    return p[3]>200?'#'+[p[0],p[1],p[2]].map(n=>n.toString(16).padStart(2,'0')).join(''):fallback;
   };
   bg=[colorAt(55,55,bg[0]),colorAt(200,200,bg[1])];
   ink=[colorAt(128,128,ink[0])];
  }
  baseImage=ok?image:null;
  letterInput.value=letter;
  if(stateLabel)stateLabel.textContent=ok?'Основа — применённый значок':'Не удалось загрузить изображение значка';
  renderStops();
 }
 host.refreshIconDesign=loadApplied;
 host.addEventListener('input',e=>{
  const t=e.target;if(t.dataset.stop){edited();(t.dataset.stop==='bg'?bg:ink)[+t.dataset.index]=t.value;paint();}
  if(t.id==='icon-letter'){edited();letter=t.value.slice(0,2)||'Z';paint();}
 });
 host.addEventListener('click',async e=>{
  const b=e.target.closest('button');if(!b)return;

  if(b.dataset.iconSlot){selectSlot(Number(b.dataset.iconSlot));return;}
  if(b.id==='save-icon-slot'){
   if(savingSlot||!selectedSlot)return;
   const slot=selectedSlot,draft=design();
   savingSlot=true;syncSlots();
   try{
    await ZM.api('app_icon_slot_save',{slot:String(slot),design:JSON.stringify(draft)});
    if(!host.isConnected)return;
    slotDesigns[slot-1]=draft;
    slotMsg.textContent='Вариант сохранён.';
   }catch(err){if(host.isConnected)slotMsg.textContent='Не удалось сохранить слот: '+err.message;}
   finally{savingSlot=false;if(host.isConnected)syncSlots();}
   return;
  }

  if(b.id==='reload-custom-icon'){await loadApplied();return;}
  if(b.dataset.addStop){edited();const a=b.dataset.addStop==='bg'?bg:ink;a.push(a[a.length-1]);renderStops();}
  if(b.dataset.removeStop){edited();const a=b.dataset.removeStop==='bg'?bg:ink;if(a.length>1)a.splice(+b.dataset.index,1);renderStops();}
  if(b.id==='apply-custom-icon'){
   b.disabled=true;
   try{const r=await ZM.call('app_icon_custom_set',{png:canvas.toDataURL('image/png'),design:JSON.stringify({background:bg,ink,letter})},{title:'Обновление значка',mode:'quiet',reload:false});
    if(r){const saved=await ZM.api('app_icon_get');ZMAppIcon.apply(saved.app_icon);ZM.toast('Значок обновлён','ok');}
   }catch(err){ZM.toast(err.message,'err');}finally{b.disabled=false;}
  }
 });
 renderStops();loadApplied();startSlots();
}
document.addEventListener('zm-app-icon-change',()=>document.getElementById('icon-designer')?.refreshIconDesign?.());
const appearancePage=ZM.pages.appearance;
const appearanceRender=appearancePage.render.bind(appearancePage),appearanceMounted=appearancePage.mounted;
appearancePage.render=async function(...args){
 let html=await appearanceRender(...args);
 const extra=
  '<section class="zm-card" id="appearance-extras"><h3>Фон</h3>'+
  '<label class="field"><span>Масштаб фонового фото или видео</span><input id="custom-bg-scale" type="range" min="50" max="200" step="5" value="'+(appearanceDraft.background_scale||100)+'"><output id="custom-bg-value">'+(appearanceDraft.background_scale||100)+'%</output></label>'+
  '</section>' +
  '<section class="zm-card" id="icon-designer"><h3>Свой значок</h3><p class="hint icon-slot-status" role="status">Загружаем варианты…</p><div class="icon-design-layout"><div class="icon-slot-toolbar"><div class="icon-slots" role="group" aria-label="Варианты значка">'+[1,2,3].map(n=>'<button type="button" class="btn icon-slot" data-icon-slot="'+n+'" aria-label="Вариант '+n+'" aria-pressed="false" disabled><canvas class="icon-slot-preview" width="256" height="256" aria-hidden="true"></canvas></button>').join('')+'</div><button id="save-icon-slot" type="button" class="btn" disabled>Сохранить вариант</button></div><div class="icon-design-controls"><canvas data-icon-render width="256" height="256" hidden aria-hidden="true"></canvas><p class="hint icon-source-status" role="status">Загружаем значок…</p><button id="reload-custom-icon" type="button" class="btn">Взять текущий значок</button><label class="field"><span>Буква</span><input id="icon-letter" maxlength="2" value="Z"></label><div class="icon-stops"></div><button id="apply-custom-icon" type="button" class="btn pri">Применить к трею и ярлыкам</button></div></div></section>';
 const fontControls='<div class="appearance-setting" id="font-controls"><b>Параметры шрифта</b>'+
  '<label class="field"><span>Название установленного шрифта</span><input id="custom-font-name" maxlength="80" placeholder="Например, Segoe UI" value="'+esc((appearanceDraft.custom_font||'').startsWith('file:')?'':appearanceDraft.custom_font||'')+'"></label>'+
  '<label class="btn">Загрузить шрифт<input id="custom-font-file" type="file" accept=".ttf,.otf,.woff,.woff2" hidden></label>'+
  [['font_size','Размер текста',10,24,14,'px'],['line_height','Межстрочный интервал',110,200,150,'%'],['letter_spacing','Интервал букв',-2,5,0,'px']].map(([key,label,min,max,def,unit])=>
   '<label class="field"><span>'+label+' <output>'+Number(appearanceDraft[key]??def)+unit+'</output></span><input type="range" min="'+min+'" max="'+max+'" value="'+Number(appearanceDraft[key]??def)+'" data-font-setting="'+key+'" data-unit="'+unit+'"></label>').join('')+'</div>';
 const layout='<div class="appearance-setting"><b>Отображение блоков</b><label class="field"><select id="block-layout">'+
 [['adaptive','Адаптивное'],['compact','Компактное'],['stretch','Растянутое']].map(([v,t])=>'<option value="'+v+'" '+((appearanceDraft.block_layout||'adaptive')===v?'selected':'')+'>'+t+'</option>').join('')+'</select></label></div>';
 html=html.replace(/(<div class="appearance-setting"><b>(?:Шрифт|Семейство)<\/b>.*?<\/div>)/,m=>m+fontControls).replace('<div class="appearance-setting"><b>Положение левой панели',layout+'<div class="appearance-setting"><b>Положение левой панели');
 // Keep the background and icon cards in the same responsive grid as the
 // other appearance cards so they can occupy the space below shorter cards.
 return html.replace(/<\/div>\s*<div class="zm-actions appearance-save-actions">/,m=>extra+m);
};
const syncAppearanceControls=appearancePage.syncControls;
appearancePage.syncControls=function(){
 syncAppearanceControls.call(this);
 const layout=document.getElementById('block-layout');
 if(layout && layout.value!==(appearanceDraft.block_layout||'adaptive')){
  layout.value=appearanceDraft.block_layout||'adaptive';
  ZMSelect.scan(layout);
 }
 const font=document.getElementById('custom-font-name');
 const custom=appearanceDraft.custom_font||'';
 if(font && font!==document.activeElement){
  font.value=custom.startsWith('file:')?'':custom;
  font.placeholder=custom.startsWith('file:') && appearanceDraft.font==='custom'?'Загруженный шрифт':'Например, Segoe UI';
 }
 const defaults={font_size:14,line_height:150,letter_spacing:0};
 for(const slider of document.querySelectorAll('[data-font-setting]')){
  const key=slider.dataset.fontSetting;
  slider.value=appearanceDraft[key]??defaults[key];
  slider.parentElement.querySelector('output').textContent=slider.value+slider.dataset.unit;
 }
 const scale=document.getElementById('custom-bg-scale');
 if(scale){
  scale.value=appearanceDraft.background_scale||100;
  document.getElementById('custom-bg-value').textContent=scale.value+'%';
 }
};
appearancePage.mounted=function(...args){
 appearanceMounted?.apply(this,args);mountIconDesigner();
 const scale=document.getElementById('custom-bg-scale'),font=document.getElementById('custom-font-name');
 document.querySelectorAll('[data-font-setting]').forEach(el=>el.addEventListener('input',()=>{
  appearanceDraft[el.dataset.fontSetting]=Number(el.value);el.parentElement.querySelector('output').textContent=el.value+el.dataset.unit;this.preview(true);
 }));
 document.getElementById('block-layout')?.addEventListener('change',e=>{
  const mode=e.target.value;
  if (!['adaptive','compact','stretch'].includes(mode)) return;
  const apply=()=>{appearanceDraft.block_layout=mode;this.preview(true);};
  if(window.ZMAnimateBlockLayout && document.documentElement.dataset.blockLayout!==mode) window.ZMAnimateBlockLayout(apply);
  else apply();
 });
 document.getElementById('custom-font-file')?.addEventListener('change',async e=>{
  const file=e.target.files[0],nav=ZM.navigationEpoch;if(!file)return;
  try{
   if(file.size>4*1024*1024)throw Error('Шрифт больше 4 МБ');
   const data=await new Promise((ok,fail)=>{const reader=new FileReader();reader.onload=()=>ok(reader.result);reader.onerror=fail;reader.readAsDataURL(file);});
   const result=await ZM.api('ui_font_set',{data});if(ZM.cur!=='appearance'||ZM.navigationEpoch!==nav)return;appearanceDraft.custom_font='file:'+result.id;appearanceDraft.font='custom';this.syncControls();this.preview(true);
  }catch(err){ZM.toast(err.message||'Не удалось загрузить шрифт','err');}finally{e.target.value='';}
 });
 scale?.addEventListener('input',()=>{appearanceDraft.background_scale=+scale.value;document.getElementById('custom-bg-value').textContent=scale.value+'%';this.preview(true);});
 font?.addEventListener('input',()=>{
  appearanceDraft.custom_font=font.value.trim();if(appearanceDraft.custom_font)appearanceDraft.font='custom';else if(appearanceDraft.font==='custom')appearanceDraft.font='system';this.syncControls();this.preview(true);
 });
};
const uploadedFonts=new Map();
const originalPalette=ZM.applyPalette.bind(ZM);
ZM.applyPalette=function(p){
 originalPalette(p);
 const root=document.documentElement;
 const scale=Math.max(50,Math.min(200,Number(p?.background_scale||100)));
 root.style.setProperty('--background-scale',scale+'%');
 root.style.setProperty('--font-size',Math.max(10,Math.min(24,Number(p?.font_size||14)))+'px');
 root.style.setProperty('--line-height',Math.max(110,Math.min(200,Number(p?.line_height||150)))/100);
 root.style.setProperty('--letter-spacing',Math.max(-2,Math.min(5,Number(p?.letter_spacing||0)))+'px');
 if(p?.font==='custom')root.style.setProperty('--serif','var(--font)');
 else root.style.removeProperty('--serif');
 root.dataset.blockLayout=['adaptive','compact','stretch'].includes(p?.block_layout)?p.block_layout:'adaptive';
 const fontID=p?.font==='custom'&&/^file:[0-9a-f]{64}\.(ttf|otf|woff|woff2)$/.test(p.custom_font||'')?p.custom_font.slice(5):'';
 root.dataset.uploadedFont=fontID;
 if(fontID){
  if(!uploadedFonts.has(fontID)){
   const family='ZMFont'+fontID.slice(0,16),face=new FontFace(family,'url(/appearance-font/'+fontID+')');
   uploadedFonts.set(fontID,face.load().then(f=>{document.fonts.add(f);return family;}));
  }
  uploadedFonts.get(fontID).then(family=>{if(root.dataset.uploadedFont===fontID)root.style.setProperty('--font','"'+family+'", "Segoe UI", sans-serif');}).catch(()=>{});
  return;
 }
 if(p?.font==='custom'&&typeof p.custom_font==='string'&&p.custom_font.length<=80&&p.custom_font.trim()){
  root.style.setProperty('--font',JSON.stringify(p.custom_font.trim())+', "Segoe UI", sans-serif');
 }
};
ZM.pages.simple.reorderEntry=async function(bucket,from,to){
 if(from===to||!simpleRouteState?.[bucket])return;
 const next=JSON.parse(JSON.stringify(simpleRouteState)),rows=next[bucket];
 if(from<0||to<0||from>=rows.length||to>=rows.length)return;
 rows.splice(to,0,rows.splice(from,1)[0]);await simpleCommit(next,'Порядок правил');
};

// Reveal the workspace only after the first status response and page render.
// The short opening animation is skipped for reduced-motion users.
const ZMStartup = (() => {
 let started=false, opening=false, timer;
 const screen=()=>document.getElementById('startup-screen');
 const message=text=>{const el=document.getElementById('startup-message');if(el)el.textContent=text;};
 const wait=ms=>new Promise(resolve=>setTimeout(resolve,ms));
 function start() {
  if(started)return;
  started=true;
  document.getElementById('startup-retry')?.addEventListener('click',()=>location.reload());
  timer=setTimeout(()=>{
   message('Панель отвечает дольше обычного. Проверьте службу менеджера.');
   const retry=document.getElementById('startup-retry');if(retry)retry.hidden=false;
  },Math.max(0,10000-performance.now()));
 }
 async function ready(manager) {
  if(!started||opening||!manager.dash||!screen())return;
  opening=true;
  const retry=document.getElementById('startup-retry');
  // A status response is not a completed navigation. Keep the watchdog
  // (and an already visible reload button) until the workspace is open.
  message('Открываем панель…');
  try {
   const onboard=manager.dash.onboarding_pending;
   if(!onboard)await manager.go(location.hash.slice(1)||'dash');
   const reduced=matchMedia('(prefers-reduced-motion: reduce)').matches;
   if(!reduced)await wait(Math.max(0,1100-performance.now()));
   const el=screen();if(!el){clearTimeout(timer);return;}
   if(onboard)UIModeOnboarding.open();
   el.classList.add('done');
   clearTimeout(timer);
   if(retry)retry.hidden=true;
   if(reduced)el.remove();else setTimeout(()=>el.remove(),750);
  } catch {
   // A later poll can try again after a rejected render. Do not start a
   // concurrent render while the first one is pending; the watchdog
   // exposes the existing explicit reload action if it never settles.
   opening=false;
   clearTimeout(timer);
   message('Не удалось открыть панель. Повторите попытку.');
   if(retry)retry.hidden=false;
  }
 }
 return {start,ready};
})();
const startupPoll=ZM.pollDash.bind(ZM);
ZM.pollDash=async function(){
 await startupPoll();
 await ZMStartup.ready(this);
};
