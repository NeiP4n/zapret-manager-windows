'use strict';

let monitorTimer=null, monitorSnapshot=null, monitorResize=null, monitorRequest=null;
let monitorSort={key:'name',dir:1}, monitorSelected='', overlayTimer=null, overlayProbeTimer=null;
let overlayQueue=Promise.resolve(), overlayRevision=0, overlayLast='', overlayProbeRequest=0, overlayPreviewMs=null;
const vpnShield='<svg class="ping-vpn-icon" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 2l9 4v6c0 5-4 8-9 10-5-2-9-5-9-10V6z"/><path d="m8 12 3 3 5-6"/></svg>';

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
  box.innerHTML=rows.length?rows.map(r=>
    '<div class="monitor-row '+(monitorSelected===r.path?'selected':'')+'"><div class="monitor-name"><button type="button" class="monitor-pick" data-monitor-path="'+esc(r.path)+'" title="Показать в предпросмотре">'+esc(r.name)+'</button><small>'+esc(r.address||(r.udp?'UDP · адрес не виден':'Адрес неизвестен'))+(r.addresses>1?' · адресов: '+r.addresses:'')+'</small></div>'+
    '<span class="monitor-route">'+esc(routeName(r.route))+'</span><b class="monitor-ms">'+(r.ping_ms==null?'—':esc(r.ping_ms)+' мс')+'</b></div>'
  ).join(''):'<p class="hint">'+(monitorSnapshot.loading?'Собираем соединения…':'Подходящих приложений пока нет.')+'</p>';
  document.querySelectorAll('[data-monitor-sort]').forEach(b=>{
    const active=b.dataset.monitorSort===monitorSort.key;
    b.setAttribute('aria-pressed',String(active));
    b.querySelector('span').textContent=active?(monitorSort.dir===1?' ↑':' ↓'):' ↕';
  });
}

async function monitorRefresh() {
  const box=document.getElementById('monitor-rows');
  if(!box||ZM.cur!=='monitor'||monitorRequest?.box===box)return;
  const req={box,nav:ZM.navigationEpoch};monitorRequest=req;
  try {
    const snap=await ZM.api('monitor_snapshot');
    if(monitorRequest===req&&ZM.cur==='monitor'&&ZM.navigationEpoch===req.nav&&box.isConnected){monitorSnapshot=snap;monitorRows();overlayPreview();}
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
function overlayPreview() {
  const screen=document.getElementById('ping-screen'),mark=document.getElementById('ping-mark'),p=overlayValues();
  if(!screen||!mark||!p)return;
  const sw=window.screen?.width,sh=window.screen?.height;
  if(sw>0&&sh>0){
    screen.style.aspectRatio=sw+'/'+sh;
    const dimensions=document.getElementById('ping-screen-size');
    if(dimensions)dimensions.textContent='Экран браузера · '+sw+' × '+sh;
  }
  mark.style.opacity=p.opacity/100;
  mark.style.fontFamily=p.font;
  mark.style.fontSize=Math.max(8,Math.min(p.size, p.size*screen.clientWidth/(sw||1920)))+'px';
  mark.classList.toggle('transparent',p.transparent);
  const row=monitorSnapshot?.rows?.find(r=>r.path===monitorSelected);
  mark.querySelector('.ping-main').textContent=p.mode==='focus'?(row?row.name+' · '+(row.ping_ms==null?'—':row.ping_ms+' мс'):'Активное окно · —'):'Ping '+(overlayPreviewMs==null?'—':overlayPreviewMs+' мс');
  mark.querySelector('.ping-vpn').hidden=!p.vpn_panel;
  const x=Math.max(0,screen.clientWidth-mark.offsetWidth)*p.x/1000;
  const y=Math.max(0,screen.clientHeight-mark.offsetHeight)*p.y/1000;
  mark.style.transform='translate3d('+x+'px,'+y+'px,0)';
  document.getElementById('ping-size-value').textContent=p.size+' px';
  const opacity=document.getElementById('ping-opacity-value');if(opacity)opacity.textContent=p.opacity+'%';
}
function overlayValid(p) {return p&&p.target.length<=253&&/^[a-zA-Z0-9](?:[a-zA-Z0-9.-]*[a-zA-Z0-9])?$/.test(p.target);}
function overlaySaveNow() {
  const p=overlayValues();if(!overlayValid(p))return;
  const json=JSON.stringify(p);if(json===overlayLast)return;
  const revision=++overlayRevision;overlayLast=json;
  overlayQueue=overlayQueue.catch(()=>{}).then(async()=>{
    if(revision!==overlayRevision)return;
    try{await ZM.api('ping_overlay_set',p);const s=document.getElementById('ping-save-status');if(s&&revision===overlayRevision)s.textContent='Применено автоматически';}
    catch(e){if(revision===overlayRevision){overlayLast='';const s=document.getElementById('ping-save-status');if(s)s.textContent=e.message;}}
  });
  return overlayQueue;
}
function overlayChanged() {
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
    const p=await ZM.api('ping_overlay_get');
    const fonts=['Segoe UI','Consolas','Arial'].map(f=>'<option '+(p.font===f?'selected':'')+'>'+f+'</option>').join('');
    return '<div class="monitor-layout"><section class="zm-card"><h3>Пинг поверх экрана</h3>'+
      '<label class="monitor-check"><input id="ping-enabled" type="checkbox" '+(p.enabled?'checked':'')+'> Показывать поверх окон</label>'+
      '<label class="field">Монитор<select id="ping-display"><option value="active" '+(p.screen!=='primary'?'selected':'')+'>За активным окном</option><option value="primary" '+(p.screen==='primary'?'selected':'')+'>Основной монитор</option></select></label>'+
      '<div class="monitor-fields"><label>Источник<select id="ping-mode"><option value="server" '+(p.mode!=='focus'?'selected':'')+'>Выбранный сервер</option><option value="focus" '+(p.mode==='focus'?'selected':'')+'>Активное приложение</option></select></label>'+
      '<label>Сервер<input id="ping-target" type="text" maxlength="253" value="'+esc(p.target)+'"></label>'+
      '<label>Шрифт<select id="ping-font">'+fonts+'</select></label>'+
      '<label>Размер <span id="ping-size-value"></span><input id="ping-size" type="range" min="12" max="48" value="'+p.size+'"></label></div>'+
      '<label class="field"><span>Непрозрачность пинга</span><input id="ping-opacity" type="range" min="20" max="100" value="'+(p.opacity||100)+'"><output id="ping-opacity-value" for="ping-opacity">'+(p.opacity||100)+'%</output></label>'+
      '<div class="monitor-options"><label class="monitor-check"><input id="ping-transparent" type="checkbox" '+(p.transparent?'checked':'')+'> Прозрачный фон</label>'+
      '<label class="monitor-check"><input id="ping-vpn-panel" type="checkbox" '+(p.vpn_panel?'checked':'')+'> Панель VPN</label></div>'+
      '<p class="hint">Переместите надпись на схеме. Положение применяется к выбранному монитору. Предпросмотр использует размеры экрана браузера.</p><p id="ping-screen-size" class="hint"></p>'+
      '<div id="ping-screen" class="ping-screen" tabindex="0" role="group" aria-label="Схема экрана. Перетащите надпись или используйте стрелки."><span id="ping-mark" class="ping-mark"><span class="ping-main"></span><span class="ping-vpn" hidden>'+vpnShield+' VPN</span></span></div>'+
      '<div class="monitor-fields"><label>По горизонтали<input id="ping-x" type="range" min="0" max="1000" value="'+p.x+'"></label><label>По вертикали<input id="ping-y" type="range" min="0" max="1000" value="'+p.y+'"></label></div>'+
      '<p id="ping-save-status" class="hint" role="status">Изменения применяются автоматически</p>'+
      '<p class="hint">Для активного приложения используется видимый сетевой адрес. В эксклюзивном полноэкранном режиме отображение зависит от Windows.</p></section>'+
      '<section class="zm-card"><h3>Сетевые приложения</h3><p class="hint">Маршрут рассчитан по правилам менеджера. ICMP может не отвечать, а для UDP адрес часто недоступен. Выберите имя для предпросмотра.</p>'+
      '<input id="monitor-search" type="search" placeholder="Поиск приложения или маршрута" aria-label="Поиск приложения">'+
      '<div id="monitor-status" class="hint" role="status">Собираем соединения…</div>'+
      '<div class="monitor-head"><button data-monitor-sort="name">Приложение <span>↕</span></button><button data-monitor-sort="route">Маршрут <span>↕</span></button><button data-monitor-sort="ping">Пинг <span>↕</span></button></div><div id="monitor-rows"></div></section></div>';
  },
  mounted(){
    clearInterval(monitorTimer);monitorSnapshot=null;monitorRequest=null;monitorSelected='';
    overlayLast=JSON.stringify(overlayValues());
    const screen=document.getElementById('ping-screen'),mark=document.getElementById('ping-mark');
    let drag=null, frame=0, point=null, previewTimer=0, previewRequest=null, previewDirty=false;
    const sendPreview=()=>{
      if(!drag||!overlayValues()?.enabled)return;
      previewDirty=true;
      if(previewTimer||previewRequest)return;
      previewTimer=setTimeout(()=>{
        previewTimer=0;if(!drag||!previewDirty)return;
        previewDirty=false;const p=overlayValues();if(!p)return;
        previewRequest=ZM.api('ping_overlay_preview',{x:p.x,y:p.y}).catch(()=>{}).finally(()=>{
          previewRequest=null;if(previewDirty&&drag)sendPreview();
        });
      },60);
    };
    const place=()=>{
      frame=0;if(!drag||!point)return;
      const r=screen.getBoundingClientRect();
      document.getElementById('ping-x').value=Math.round(Math.max(0,Math.min(1,(point.x-r.left-drag.dx)/Math.max(1,r.width-mark.offsetWidth)))*1000);
      document.getElementById('ping-y').value=Math.round(Math.max(0,Math.min(1,(point.y-r.top-drag.dy)/Math.max(1,r.height-mark.offsetHeight)))*1000);
      overlayPreview();sendPreview();
    };
    screen.addEventListener('pointerdown',e=>{
      if(e.button!==0||drag)return;
      e.preventDefault();const m=mark.getBoundingClientRect();
      clearTimeout(overlayTimer);overlayTimer=null;
      const onMark=e.clientX>=m.left&&e.clientX<=m.right&&e.clientY>=m.top&&e.clientY<=m.bottom;
      drag={id:e.pointerId,dx:onMark?e.clientX-m.left:m.width/2,dy:onMark?e.clientY-m.top:m.height/2};
      point={x:e.clientX,y:e.clientY};screen.classList.add('is-dragging');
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
      drag=null;point=null;frame=0;screen.classList.remove('is-dragging');
      clearTimeout(previewTimer);previewTimer=0;previewDirty=false;
      clearTimeout(overlayTimer);overlayTimer=null;
      Promise.resolve(previewRequest).then(()=>overlaySaveNow());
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
      monitorSelected=b.dataset.monitorPath;document.getElementById('ping-mode').value='focus';overlayChanged();monitorRows();
    });
    monitorResize=overlayPreview;window.addEventListener('resize',monitorResize);
    if(typeof ResizeObserver!=='undefined'){screen._previewObserver=new ResizeObserver(overlayPreview);screen._previewObserver.observe(screen);}
    overlayPreview();monitorRefresh();overlayProbe();
    monitorTimer=setInterval(()=>{if(!document.hidden){monitorRefresh();overlayProbe();}},6000);
  },
  unmounted(){
    document.getElementById('ping-screen')?._previewObserver?.disconnect();
    clearInterval(monitorTimer);clearTimeout(overlayTimer);overlayTimer=null;clearTimeout(overlayProbeTimer);
    overlaySaveNow();overlayProbeRequest++;
    if(monitorResize)window.removeEventListener('resize',monitorResize);
    monitorResize=null;monitorRequest=null;monitorSnapshot=null;
  }
});
