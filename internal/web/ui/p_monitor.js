'use strict';

let monitorTimer=null, monitorSnapshot=null, monitorResize=null, monitorRequest=null;
let monitorSort={key:'name',dir:1}, monitorSelected='', overlayTimer=null, overlayProbeTimer=null;
let monitorPingHistory=[];
let overlayQueue=Promise.resolve(), overlayRevision=0, overlayLast='', overlayProbeRequest=0, overlayPreviewMs=null;
const vpnShield='<svg class="ping-vpn-icon" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 2l9 4v6c0 5-4 8-9 10-5-2-9-5-9-10V6z"/><path d="m8 12 3 3 5-6"/></svg>';

function monitorUpdateMini(root, markup) {
  const tpl = document.createElement('template');
  tpl.innerHTML = markup;
  const next = tpl.content.firstElementChild;
  const grid = root.firstElementChild;
  const compatible = grid?.matches('.zm-mini-grid') && next?.matches('.zm-mini-grid') &&
    grid.children.length === next.children.length &&
    Array.from(grid.children).every((card, i) => {
      const updated = next.children[i];
      return card.className === updated.className && card.dataset.miniOptional === updated.dataset.miniOptional &&
        card.querySelector('.zm-mini-title')?.textContent === updated.querySelector('.zm-mini-title')?.textContent;
    });
  if (!compatible) { root.replaceChildren(tpl.content); return; }
  // Keep the grid and the card elements mounted during polling and drag
  // settlement. Only their measured values/graphs need updating.
  Array.from(grid.children).forEach((card, i) => {
    const updated = next.children[i];
    if (card.innerHTML !== updated.innerHTML) card.replaceChildren(...updated.childNodes);
  });
}


const monitorPingStates={
 local:['Локально','Соединение внутри устройства или локального канала; это не задержка до сервиса.'],
 fake_ip:['Виртуальный IP','Подставной адрес VPN или DNS. Задержка до реального сервера неизвестна.'],
 udp_no_peer:['UDP без адреса','Windows не показывает удалённый адрес этого UDP-сокета.'],
 no_reply:['Нет ответа','У наблюдаемого адреса нет пригодного TCP замера и нет ответа по ICMP.'],
 not_sampled:['Не измерено','Адрес не попал в текущий ограниченный цикл измерения.'],
 unknown:['Нет адреса','Нет наблюдаемого адреса для замера.']
};
function monitorPingValue(ms){return ms===0?'<1 мс':ms+' мс';}
function monitorPingView(row){
  if(Number.isFinite(row.ping_ms)&&row.ping_ms>=0){
    const method=row.ping_state==='tcp'?'TCP':row.ping_state==='icmp'?'ICMP':'';
    const title=method==='TCP'?'RTT существующего TCP-соединения Windows':
      method==='ICMP'?'Ответ узла на ICMP. Не гарантирует путь или задержку приложения.':'Метод измерения не указан.';
    return {value:monitorPingValue(row.ping_ms),method,title};
  }
  const [value,title]=monitorPingStates[row.ping_state]||monitorPingStates.unknown;
  return {value,method:'',title};
}
function monitorPingHTML(row){
  const v=monitorPingView(row);
  return '<span class="monitor-ms monitor-latency'+(v.method?'':' is-unmeasured')+'" title="'+esc(v.title)+'"><b>'+esc(v.value)+'</b>'+(v.method?'<small>'+esc(v.method)+'</small>':'')+'</span>';
}
function monitorOverlayReading(row){
  const v=monitorPingView(row);
  return row.name+' · '+v.value+(v.method?' '+v.method:'');
}


function monitorRows() {
  const box=document.getElementById('monitor-rows');
  if(!box||!monitorSnapshot)return;
  const query=(document.getElementById('monitor-search')?.value||'').toLowerCase();
  const rows=(monitorSnapshot.rows||[]).filter(r=>(r.name+' '+r.route+' '+r.address).toLowerCase().includes(query));
  const routeName=r=>r==='напрямую'?'Напрямую':r==='BLOCK'?'Блокировка':r||'Неизвестно';
  rows.sort((a,b)=>{
    if(monitorSort.key==='ping') {
      if(a.ping_ms==null&&b.ping_ms!=null)return 1;
      if(b.ping_ms==null&&a.ping_ms!=null)return -1;
      return ((a.ping_ms??0)-(b.ping_ms??0))*monitorSort.dir || a.name.localeCompare(b.name);
    }
    const key=monitorSort.key;
    return String(a[key]||'').localeCompare(String(b[key]||''),'ru')*monitorSort.dir || a.name.localeCompare(b.name);
  });
  const status=document.getElementById('monitor-status');
  if(status)status.textContent=monitorSnapshot.loading?'Обновляем измерения…':'Приложений: '+rows.length;
  const focused=box.contains(document.activeElement)?document.activeElement.dataset.monitorPath:null;
  const html=rows.length?rows.map(r=>
    '<div class="monitor-row '+(monitorSelected===r.path?'selected':'')+'"><div class="monitor-name"><button type="button" class="monitor-pick" data-monitor-path="'+esc(r.path)+'" title="Показать в предпросмотре">'+esc(r.name)+'</button><small>'+esc(r.address||(r.udp?'UDP · адрес не виден':'Адрес неизвестен'))+(r.addresses>1?' · адресов: '+r.addresses:'')+'</small></div>'+
    '<span class="monitor-route">'+esc(routeName(r.route))+'</span>'+monitorPingHTML(r)+'</div>'
  ).join(''):'<p class="hint">'+(monitorSnapshot.loading?'Собираем соединения…':'Подходящих приложений пока нет.')+'</p>';
  if(box._rowsHTML!==html){
    box._rowsHTML=html;
    box.innerHTML=html;
    if(focused)Array.from(box.querySelectorAll('[data-monitor-path]')).find(b=>b.dataset.monitorPath===focused)?.focus({preventScroll:true});
  }
  const mini=document.getElementById('monitor-mini');
  if(mini&&monitorSnapshot){
    const all=monitorSnapshot.rows||[], pings=all.filter(r=>r.ping_state==='tcp').map(r=>r.ping_ms).filter(Number.isFinite);
    const routes={}; all.forEach(r=>{const k=routeName(r.route);routes[k]=(routes[k]||0)+1;});
    monitorUpdateMini(mini,ZMMini.grid([
      ZMMini.metric({title:'Сетевых приложений',value:String(all.length),sub:monitorSnapshot.loading?'измерения обновляются':'по последнему снимку соединений'}),
      ZMMini.metric({title:'Лучший TCP RTT',value:pings.length?monitorPingValue(Math.min(...pings)):'нет данных',sub:pings.length?'измерено приложений: '+pings.length:'Windows не вернула TCP RTT'}),
      ZMMini.sparkline({title:'Средний TCP RTT, история',values:monitorPingHistory,unit:' мс',optional:true}),
      ZMMini.health({title:'Маршруты приложений',optional:true,items:Object.entries(routes).map(([label,n])=>({label,state:label==='Блокировка'?'bad':label==='Напрямую'?'off':'ok',sub:'приложений: '+n}))}),
    ]));
  }
  document.querySelectorAll('[data-monitor-sort]').forEach(b=>{
    const active=b.dataset.monitorSort===monitorSort.key;
    b.setAttribute('aria-pressed',String(active));
    b.querySelector('.monitor-sort-icon').innerHTML=ZMRoutePresets.icon(active?(monitorSort.dir===1?'routeUp':'routeDown'):'routeSort');
    b.setAttribute('aria-label',b.firstChild.textContent.trim()+(active?(monitorSort.dir===1?', по возрастанию':', по убыванию'):', сортировать'));
  });
}

async function monitorRefresh() {
  const box=document.getElementById('monitor-rows');
  if(!box||ZM.cur!=='monitor'||monitorRequest?.box===box)return;
  const req={box,nav:ZM.navigationEpoch};monitorRequest=req;
  try {
    const snap=await ZM.api('monitor_snapshot');
    if(monitorRequest===req&&ZM.cur==='monitor'&&ZM.navigationEpoch===req.nav&&box.isConnected){monitorSnapshot=snap;const ps=(snap.rows||[]).filter(r=>r.ping_state==='tcp').map(r=>r.ping_ms).filter(Number.isFinite);if(ps.length){monitorPingHistory.push(Math.round(ps.reduce((a,b)=>a+b,0)/ps.length));if(monitorPingHistory.length>30)monitorPingHistory.shift();}monitorRows();overlayPreview();}
  }catch(e){if(box.isConnected)document.getElementById('monitor-status').textContent=e.message;}
  finally{if(monitorRequest===req)monitorRequest=null;}
}
function overlayValues() {
  const el=id=>document.getElementById('ping-'+id);
  if(!el('enabled'))return null;
  return {screen:el('display')?.value||'active',enabled:el('enabled').checked,target:el('target').value.trim(),font:el('font').value,
    size:Number(el('size').value),x:Number(el('x').value),y:Number(el('y').value),
    opacity:Number(el('opacity')?.value||100),
    mode:el('mode').value,transparent:el('transparent').checked,vpn_panel:el('vpn-panel').checked};
}

let overlayVpn=null, overlayVpnRequest=null;
async function overlayRefreshVPN(){
  const screen=document.getElementById('ping-screen');
  if(!screen||!overlayValues()?.vpn_panel||overlayVpnRequest?.screen===screen)return;
  const req={screen};overlayVpnRequest=req;
  try{
    const status=await ZM.api('vpn_status');
    if(overlayVpnRequest===req&&screen.isConnected)overlayVpn=status;
  }catch(_){if(overlayVpnRequest===req)overlayVpn=null;}
  finally{
    if(overlayVpnRequest===req){overlayVpnRequest=null;if(screen.isConnected)overlayPreview();}
  }
}

function overlayPreview() {
  const screen=document.getElementById('ping-screen'),mark=document.getElementById('ping-mark'),p=overlayValues();
  if(!screen||!mark||!p||screen.classList.contains("is-dragging"))return;
  const sw=window.screen?.width,sh=window.screen?.height;
  if(sw>0&&sh>0){
    screen.style.aspectRatio=sw+'/'+sh;
    const dimensions=document.getElementById('ping-screen-size');
    if(dimensions)dimensions.textContent='Экран браузера · '+sw+' × '+sh;
  }
  mark.style.opacity=p.opacity/100;
  mark.style.fontFamily=p.font;
  // Scale the position to the map, but keep the marker legible without
  // collapsing different slider values into the same minimum font size.
  const textScale=Math.max(.75,Math.min(1,screen.clientWidth/(sw||1920)));
  mark.style.fontSize=(p.size*textScale)+'px';
  mark.classList.toggle('transparent',p.transparent);
  const row=monitorSnapshot?.rows?.find(r=>r.path===monitorSelected);
  mark.querySelector('.ping-main').textContent=p.mode==='focus'?(row?monitorOverlayReading(row):'Активное окно · —'):'Ping '+(overlayPreviewMs==null?'—':overlayPreviewMs+' мс');

  const shield=mark.querySelector('.ping-vpn'), state=routeFlowStates(overlayVpn).vpn;
  shield.hidden=!p.vpn_panel;
  shield.dataset.state=state.kind;
  shield.querySelector('.ping-vpn-label').textContent=state.label;

  const x=Math.max(0,screen.clientWidth-mark.offsetWidth)*p.x/1000;
  const y=Math.max(0,screen.clientHeight-mark.offsetHeight)*p.y/1000;
  mark.style.transform='translate3d('+x+'px,'+y+'px,0)';
  document.getElementById('ping-size-value').textContent=p.size+' px';
  const opacity=document.getElementById('ping-opacity-value');if(opacity)opacity.textContent=p.opacity+'%';
}
function overlayValid(p) {
  const target=p?.target;
  if (!target || target.length>253) return false;
  if (!target.includes(':')) return /^[a-zA-Z0-9](?:[a-zA-Z0-9.-]*[a-zA-Z0-9])?$/.test(target);
  // Accept bare IPv6 exactly as the backend does. The URL parser is used
  // only to validate the literal; nothing is resolved or fetched here.
  if (!/^[0-9a-f:.]+$/i.test(target)) return false;
  try { return new URL('http://['+target+']/').hostname.startsWith('['); }
  catch (_) { return false; }
}
function overlaySaveNow() {
  const p=overlayValues();if(!overlayValid(p))return;
  const status=document.getElementById('ping-save-status');
  const json=JSON.stringify(p);
  if(json===overlayLast){
    if(status)status.textContent='Изменения применяются автоматически';
    return overlayQueue;
  }
  const revision=++overlayRevision;overlayLast=json;
  overlayQueue=overlayQueue.catch(()=>{}).then(async()=>{
    if(revision!==overlayRevision)return;
    try{await ZM.api('ping_overlay_set',p);if(status?.isConnected&&revision===overlayRevision&&json===JSON.stringify(overlayValues()))status.textContent='Применено автоматически';}
    catch(e){if(revision===overlayRevision){overlayLast='';if(status?.isConnected)status.textContent=e.message;else ZM.toast(e.message,'err');}}
  });
  return overlayQueue;
}
function overlayChanged(event) {
  if(event?.target?.id==='ping-target'){overlayPreviewMs=null;overlayProbeRequest++;}
  overlayPreview();
  if(!overlayTimer)overlayTimer=setTimeout(()=>{overlayTimer=null;overlaySaveNow();},450);
  clearTimeout(overlayProbeTimer);overlayProbeTimer=setTimeout(overlayProbe,600);
  const status=document.getElementById('ping-save-status');if(status)status.textContent=overlayValid(overlayValues())?'Применение…':'Проверьте адрес сервера';
}
async function overlayProbe() {
  const p=overlayValues();if(!overlayValid(p)||p.mode!=='server')return;
  const id=++overlayProbeRequest;
  try {const r=await ZM.api('ping_overlay_probe',{target:p.target});if(id===overlayProbeRequest&&overlayValues()?.target===p.target){overlayPreviewMs=r.ping_ms;overlayPreview();}}
  catch(_){if(id===overlayProbeRequest){overlayPreviewMs=null;overlayPreview();}}
}

ZM.page('monitor',{
  title:'Пинг приложений',noAutoRefresh:true,
  async render(){
    await overlayQueue;
    const p=await ZM.api('ping_overlay_get');
    const fonts=['Segoe UI','Consolas','Arial'].map(f=>'<option '+(p.font===f?'selected':'')+'>'+f+'</option>').join('');
    const mini='<div id="monitor-mini">'+ZMMini.grid([ZMMini.status({title:'Сетевые приложения',value:'собираем…',sub:'первый снимок соединений ещё не готов',state:'off'}),ZMMini.sparkline({title:'Средний TCP RTT, история',values:[],unit:' мс',optional:true})])+'</div>';
    return '<div class="monitor-layout"><div class="monitor-controls-stack"><section class="zm-card"><h3>Пинг поверх экрана</h3>'+
      '<div class="ping-overlay-form">'+
      '<label class="monitor-check ping-overlay-enabled"><input id="ping-enabled" type="checkbox" '+(p.enabled?'checked':'')+'> Показывать поверх окон</label>'+
      '<section class="ping-settings-group" aria-labelledby="ping-source-title"><h4 id="ping-source-title">Источник и экран</h4>'+
      '<div class="monitor-fields ping-settings-grid" data-kind="source"><label class="ping-field-wide"><span>Монитор</span><select id="ping-display"><option value="active" '+(p.screen!=='primary'?'selected':'')+'>За активным окном</option><option value="primary" '+(p.screen==='primary'?'selected':'')+'>Основной монитор</option></select></label>'+
      '<label><span>Источник</span><select id="ping-mode"><option value="server" '+(p.mode!=='focus'?'selected':'')+'>Выбранный сервер</option><option value="focus" '+(p.mode==='focus'?'selected':'')+'>Активное приложение</option></select></label>'+
      '<label><span>Сервер</span><input id="ping-target" type="text" maxlength="253" value="'+esc(p.target)+'"></label></div></section>'+
      '<section class="ping-settings-group" aria-labelledby="ping-appearance-title"><h4 id="ping-appearance-title">Внешний вид</h4>'+
      '<div class="monitor-fields ping-settings-grid" data-kind="appearance"><label class="ping-field-wide"><span>Шрифт</span><select id="ping-font">'+fonts+'</select></label>'+
      '<label><span class="ping-range-label"><span>Размер</span><output id="ping-size-value" for="ping-size">'+p.size+' px</output></span><input id="ping-size" type="range" min="12" max="48" value="'+p.size+'"></label>'+
      '<label><span class="ping-range-label"><span>Непрозрачность</span><output id="ping-opacity-value" for="ping-opacity">'+(p.opacity||100)+'%</output></span><input id="ping-opacity" type="range" min="20" max="100" value="'+(p.opacity||100)+'"></label></div>'+
      '<div class="monitor-options"><label class="monitor-check"><input id="ping-transparent" type="checkbox" '+(p.transparent?'checked':'')+'> Прозрачный фон</label>'+
      '<label class="monitor-check"><input id="ping-vpn-panel" type="checkbox" '+(p.vpn_panel?'checked':'')+'> Панель VPN</label></div></section></div>'+
      '<p class="hint">Переместите надпись на схеме. Положение применяется к выбранному монитору. Размер текста на схеме меняется сразу; для читаемости схема показывает его крупнее относительно экрана.</p><p id="ping-screen-size" class="hint"></p>'+
      '<div id="ping-screen" class="ping-screen" tabindex="0" role="group" aria-label="Схема экрана. Перетащите надпись или используйте стрелки."><span id="ping-mark" class="ping-mark"><span class="ping-main"></span><span class="ping-vpn" hidden>'+vpnShield+' <span class="ping-vpn-label"></span></span></span></div>'+
      '<div class="ping-anchor-tools" role="group" aria-label="Быстрое размещение">'+[['0:0','Сверху слева'],['1000:0','Сверху справа'],['500:500','По центру'],['0:1000','Снизу слева'],['1000:1000','Снизу справа']].map(([id,t])=>'<button type="button" class="btn sm" data-ping-anchor="'+id+'">'+t+'</button>').join('')+'</div>'+
      '<div class="monitor-fields"><label>По горизонтали<input id="ping-x" type="range" min="0" max="1000" value="'+p.x+'"></label><label>По вертикали<input id="ping-y" type="range" min="0" max="1000" value="'+p.y+'"></label></div>'+
      '<p id="ping-save-status" class="hint" role="status">Изменения применяются автоматически</p>'+
      '<p class="hint">Для активного приложения используется видимый сетевой адрес. В эксклюзивном полноэкранном режиме отображение зависит от Windows.</p></section>'+
      mini+'</div>'+
      '<div class="monitor-side"><section class="zm-card"><h3>Сетевые приложения</h3><p class="hint">Маршрут рассчитан по правилам менеджера. TCP — задержка наблюдаемого соединения, ICMP — ответ узла, не пинг приложения. Выберите имя для предпросмотра.</p>'+
      '<input id="monitor-search" type="search" placeholder="Поиск приложения или маршрута" aria-label="Поиск приложения">'+
      '<div id="monitor-status" class="hint" role="status">Собираем соединения…</div>'+
      '<div class="monitor-head"><button data-monitor-sort="name">Приложение <span class="monitor-sort-icon" aria-hidden="true">'+ZMRoutePresets.icon('routeSort')+'</span></button><button data-monitor-sort="route">Маршрут <span class="monitor-sort-icon" aria-hidden="true">'+ZMRoutePresets.icon('routeSort')+'</span></button><button data-monitor-sort="ping">Пинг <span class="monitor-sort-icon" aria-hidden="true">'+ZMRoutePresets.icon('routeSort')+'</span></button></div><div id="monitor-rows"></div></section></div></div>';
  },
  mounted(){
    clearInterval(monitorTimer);monitorSnapshot=null;monitorRequest=null;monitorSelected='';monitorPingHistory=[];overlayPreviewMs=null;
    overlayLast=JSON.stringify(overlayValues());
    const screen=document.getElementById('ping-screen'),mark=document.getElementById('ping-mark');
    let drag=null, frame=0, point=null, previewTimer=0, previewRequest=null, previewDirty=false, previewLast=-Infinity;
    const sendPreview=()=>{
      if(!drag||!overlayValues()?.enabled)return;
      previewDirty=true;
      if(previewTimer||previewRequest)return;
      const flush=()=>{
        previewTimer=0;if(!drag||!previewDirty)return;
        previewDirty=false;const p=overlayValues();if(!p)return;
        previewLast=performance.now();
        previewRequest=ZM.api('ping_overlay_preview',{x:p.x,y:p.y}).catch(()=>{}).finally(()=>{
          previewRequest=null;if(previewDirty&&drag)sendPreview();
        });
      };
      const wait=30-(performance.now()-previewLast);
      if(wait>0)previewTimer=setTimeout(flush,wait);
      else flush();
    };
    const inputX=document.getElementById('ping-x'),inputY=document.getElementById('ping-y');
    const place=()=>{
      frame=0;if(!drag||!point||!screen.isConnected)return;
      const x=Math.max(0,Math.min(drag.w,point.x-drag.left-drag.dx));
      const y=Math.max(0,Math.min(drag.h,point.y-drag.top-drag.dy));
      inputX.value=drag.w?Math.round(x/drag.w*1000):0;
      inputY.value=drag.h?Math.round(y/drag.h*1000):0;
      mark.style.transform='translate3d('+x+'px,'+y+'px,0)';
      sendPreview();
    };

    screen.addEventListener('pointerdown',e=>{
      if(e.button!==0||drag)return;
      e.preventDefault();const m=mark.getBoundingClientRect();
      clearTimeout(overlayTimer);overlayTimer=null;
      const onMark=e.clientX>=m.left&&e.clientX<=m.right&&e.clientY>=m.top&&e.clientY<=m.bottom;

      const r=screen.getBoundingClientRect();
      drag={id:e.pointerId,dx:onMark?e.clientX-m.left:m.width/2,dy:onMark?e.clientY-m.top:m.height/2,
        left:r.left+screen.clientLeft,top:r.top+screen.clientTop,
        w:Math.max(0,screen.clientWidth-mark.offsetWidth),h:Math.max(0,screen.clientHeight-mark.offsetHeight)};

      previewLast=-Infinity;point={x:e.clientX,y:e.clientY};screen.classList.add('is-dragging');
      screen.setPointerCapture(e.pointerId);place();
    });
    screen.addEventListener('pointermove',e=>{
      if(!drag||drag.id!==e.pointerId)return;
      e.preventDefault();point={x:e.clientX,y:e.clientY};if(!frame)frame=requestAnimationFrame(place);
    });
    const finish=e=>{
      if(!drag||drag.id!==e.pointerId)return;
      if(frame)cancelAnimationFrame(frame);
      if(e.type==='pointerup'){point={x:e.clientX,y:e.clientY};place();}
      drag=null;point=null;frame=0;screen.classList.remove('is-dragging');overlayPreview();
      clearTimeout(previewTimer);previewTimer=0;previewDirty=false;
      clearTimeout(overlayTimer);overlayTimer=null;
      Promise.resolve(previewRequest).then(()=>{if(screen.isConnected)overlaySaveNow();});
    };
    screen.addEventListener('pointerup',finish);screen.addEventListener('pointercancel',finish);
    screen.addEventListener('lostpointercapture',finish);
    screen.addEventListener('dragstart',e=>e.preventDefault());
    screen.addEventListener('keydown',e=>{
      const dirs={ArrowLeft:[-1,0],ArrowRight:[1,0],ArrowUp:[0,-1],ArrowDown:[0,1]};
      if(!dirs[e.key])return;e.preventDefault();const [dx,dy]=dirs[e.key],step=e.shiftKey?50:10;
      for(const [id,d] of [['ping-x',dx],['ping-y',dy]]){const el=document.getElementById(id);el.value=Math.max(0,Math.min(1000,Number(el.value)+d*step));}
      overlayChanged();
    });
    document.querySelectorAll('[id^="ping-"] input, .monitor-fields input, .monitor-fields select, .monitor-options input, #ping-enabled, #ping-display, #ping-opacity').forEach(el=>{
      if(el.id.startsWith('ping-'))el.addEventListener('input',overlayChanged);
    });
    document.getElementById('monitor-search').addEventListener('input',monitorRows);
    document.querySelector('.monitor-head').addEventListener('click',e=>{
      const b=e.target.closest('[data-monitor-sort]');if(!b)return;
      const key=b.dataset.monitorSort;monitorSort={key,dir:monitorSort.key===key?-monitorSort.dir:1};monitorRows();
    });
    document.getElementById('monitor-rows').addEventListener('click',e=>{
      const b=e.target.closest('[data-monitor-path]');if(!b)return;
      monitorSelected=b.dataset.monitorPath;
      const mode=document.getElementById('ping-mode');
      mode.value='focus';
      mode.dispatchEvent(new Event('input',{bubbles:true}));
      monitorRows();
    });
    monitorResize=overlayPreview;window.addEventListener('resize',monitorResize);
    if(typeof ResizeObserver!=='undefined'){screen._previewObserver=new ResizeObserver(overlayPreview);screen._previewObserver.observe(screen);}
    document.querySelectorAll("[data-ping-anchor]").forEach(b=>b.addEventListener("click",()=>{const [x,y]=b.dataset.pingAnchor.split(":");inputX.value=x;inputY.value=y;overlayChanged();}));
    document.getElementById("ping-vpn-panel").addEventListener("input",overlayRefreshVPN);
    overlayVpn=null;overlayPreview();monitorRefresh();overlayProbe();overlayRefreshVPN();
    monitorTimer=setInterval(()=>{if(!document.hidden){monitorRefresh();overlayProbe();overlayRefreshVPN();}},6000);
  },
  unmounted(){
    document.getElementById('ping-screen')?._previewObserver?.disconnect();
    clearInterval(monitorTimer);monitorTimer=null;clearTimeout(overlayTimer);overlayTimer=null;clearTimeout(overlayProbeTimer);
    overlaySaveNow();overlayProbeRequest++;
    if(monitorResize)window.removeEventListener('resize',monitorResize);
    monitorResize=null;monitorRequest=null;monitorSnapshot=null;overlayVpnRequest=null;overlayVpn=null;
  }
});
