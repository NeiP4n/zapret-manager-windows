'use strict';
// Expand a collapsed or batched destination before focusing the same rule.
function focusRouteHandle(body,index,render) {
  if(!body)return false;
  const selector='[data-route-entry][data-i="'+index+'"] [data-route-handle]';
  let handle=body.querySelector(selector);
  if(!handle){body.innerHTML=render();handle=body.querySelector(selector);}
  if(!handle)return false;
  handle.focus({preventScroll:true});handle.scrollIntoView({block:'nearest'});
  if(document.activeElement!==handle){
    // A just-opened details animates its content size; focus once it settles.
    setTimeout(()=>{if(handle.isConnected&&document.activeElement===document.body)handle.focus({preventScroll:true});},60); setTimeout(()=>{if(handle.isConnected&&document.activeElement===document.body)handle.focus({preventScroll:true});},220);
    return true;
  }
  return true;
}
// Pointer capture keeps dragging reliable across scrolling, touch and narrow cards.
function bindRouteDrag(root,page) {
  let drag=null, suppressClick=false;
  root.addEventListener('click',e=>{if(suppressClick){suppressClick=false;e.preventDefault();e.stopImmediatePropagation();}},true);
  root.addEventListener('keydown',async e=>{
    const handle=e.target.closest('[data-route-handle]'),card=handle?.closest('[data-route-entry]');
    if(!card||!['ArrowLeft','ArrowRight'].includes(e.key))return;
    e.preventDefault();
    // Follow the reading order of the Simple screen without changing the VPN page.
    const simpleLanes=card.closest('.zm-simple-page > .zm-simple-lanes');
    const lanes=simpleLanes
      ? Array.from(simpleLanes.querySelectorAll(':scope > [data-route-lane]'), lane=>lane.dataset.routeLane)
      : ['zapret','vpn','direct'];
    const i=lanes.indexOf(card.dataset.bucket);
    if(i<0)return;
    const to=lanes[(i+(e.key==='ArrowRight'?1:-1)+lanes.length)%lanes.length];
    const from=card.dataset.bucket, text=card.dataset.routeKey, navigation=ZM.navigationEpoch;
    try { await page.placeEntry?.(from,+card.dataset.i,to,null); }
    catch(err){ ZM.toast(err.message || String(err),'err'); }
    // Never steal focus if the user moved to a different control/page while saving.
    if(!root.isConnected || ZM.navigationEpoch!==navigation || (document.activeElement!==document.body && document.activeElement!==handle))return;
    if(!page.focusEntry?.(to,text))page.focusEntry?.(from,text);
  });
  function target(x,y) {
    const lane=document.elementFromPoint(x,y)?.closest('[data-route-lane]');
    return lane && root.contains(lane) ? lane : null;
  }
  function update() {
    if(!drag || !drag.active)return;
    const d=drag,scroller=document.querySelector('.zm-main') || document.scrollingElement;
    const bounds=scroller?.getBoundingClientRect(),top=Math.max(0,bounds?.top||0),bottom=Math.min(innerHeight,bounds?.bottom||innerHeight);
    const edge=48, speed=d.y<top+edge?-Math.min(12,Math.ceil((top+edge-d.y)/5)):d.y>bottom-edge?Math.min(12,Math.ceil((d.y-bottom+edge)/5)):0;
    if(speed)scroller?.scrollBy(0,speed);
    const scroll=scroller?.scrollTop||0;
    if(d.lastX===d.x&&d.lastY===d.y&&d.lastScroll===scroll){d.frame=requestAnimationFrame(update);return;}
    d.lastX=d.x;d.lastY=d.y;d.lastScroll=scroll;
    const lane=target(d.x,d.y);
    if(d.lane!==lane) { d.lane?.classList.remove('is-drop'); d.lane=lane; }
    d.lane?.classList.add('is-drop');
    const hit=document.elementFromPoint(d.x,d.y);
    const row=hit?.closest('[data-route-entry]');
    const category=hit?.closest('[data-route-category]');
    const sourceCategory=d.card.closest('[data-route-category]')?.dataset.routeCategory;
    const sameCategory=r=>r.closest('[data-route-category]')?.dataset.routeCategory===sourceCategory;
    let anchor=row&&row!==d.card&&row.dataset.bucket===lane?.dataset.routeLane&&sameCategory(row)?row:null;
    // Choose a stable boundary without inserting a layout element under the
    // pointer. Reflowing the list here makes the target alternate each frame.
    if(!anchor&&lane){
      const candidates=[...lane.querySelectorAll('[data-route-entry]')].filter(r=>r!==d.card&&sameCategory(r)&&r.getClientRects().length);
      let distance=Infinity;
      for(const r of candidates){const box=r.getBoundingClientRect(),delta=Math.abs(d.y-(box.top+box.height/2));
        if(delta<distance){distance=delta;anchor=r;}}
    }
    const box=anchor?.getBoundingClientRect()||category?.getBoundingClientRect()||lane?.getBoundingClientRect();
    const after=anchor?d.y>box.top+box.height/2:true;
    const marker=d.placeholder;
    if(lane&&box) {
      marker.style.left=box.left+'px';marker.style.width=box.width+'px';
      marker.style.top=(anchor?(after?box.bottom:box.top):box.bottom)+'px';
      marker.hidden=false;
      d.placement={bucket:lane.dataset.routeLane,index:anchor?+anchor.dataset.i:null,after};
    } else { marker.hidden=true; d.placement=null; }
    d.ghost.style.transform=`translate3d(${d.x+12}px,${d.y+12}px,0)`;
    d.frame=requestAnimationFrame(update);
  }
  function finish(commit) {
    if(!drag)return;
    if(commit && drag.active) update();
    const d=drag; drag=null;
    if(d.active){suppressClick=true;setTimeout(()=>{suppressClick=false;},0);}
    cancelAnimationFrame(d.frame); d.abort.abort();
    d.ghost?.remove(); d.targets?.remove(); d.placeholder?.remove(); d.lane?.classList.remove('is-drop');
    d.card.classList.remove('is-dragging'); document.body.classList.remove('route-drag-active');
    if(d.handle.hasPointerCapture(d.pointer)) d.handle.releasePointerCapture(d.pointer);
    if(commit && d.active) {
      const lane=target(d.x,d.y);
      const p=d.placement;
      if(lane && p && p.bucket===lane.dataset.routeLane)
        page.placeEntry?.(d.bucket,d.index,p.bucket,p.index,p.after);
    }
  }
  root.addEventListener('pointerdown',e=>{
    if(e.button!==0 || drag)return;
    const card=e.target.closest('[data-route-entry]');
    if(!card || !root.contains(card))return;
    const control=e.target.closest('button,input,select,textarea,a,label');
    if(control&&!control.matches('[data-route-handle]'))return;
    const handle=control||card;
    e.preventDefault();
    if(control)control.focus({preventScroll:true});
    const abort=new AbortController();
    drag={handle,card,abort,pointer:e.pointerId,bucket:card.dataset.bucket,index:+card.dataset.i,
      x:e.clientX,y:e.clientY,startX:e.clientX,startY:e.clientY,active:false};
    handle.setPointerCapture(e.pointerId);
    document.addEventListener('pointermove',ev=>{
      if(!drag || ev.pointerId!==drag.pointer)return;
      const d=drag; d.x=ev.clientX; d.y=ev.clientY;
      if(!d.active && Math.hypot(d.x-d.startX,d.y-d.startY)>=5) {
        d.active=true;
        window.getSelection()?.removeAllRanges();
        d.ghost=document.createElement('div'); d.ghost.className='route-drag-ghost';
        d.ghost.textContent=d.card.querySelector('.zm-simple-entry-text b')?.textContent || 'Правило';
        document.body.append(d.ghost); d.card.classList.add('is-dragging');
        d.placeholder=document.createElement('div'); d.placeholder.className='route-insert-placeholder';
        d.placeholder.textContent='Вставить сюда'; d.placeholder.hidden=true;document.body.append(d.placeholder);
        d.targets=document.createElement('div');d.targets.className='route-drop-targets';
        for(const [id,label] of [['zapret','Zapret'],['vpn','Через VPN'],['direct','Напрямую']]){
          const target=document.createElement('div');target.dataset.routeLane=id;target.textContent=label;d.targets.append(target);
        }
        root.append(d.targets);
        document.body.classList.add('route-drag-active'); d.frame=requestAnimationFrame(update);
      }
      if(d.active)ev.preventDefault();
    },{signal:abort.signal,passive:false});
    document.addEventListener('pointerup',ev=>{if(drag && ev.pointerId===drag.pointer){drag.x=ev.clientX;drag.y=ev.clientY;finish(true);}},{signal:abort.signal});
    document.addEventListener('pointercancel',ev=>{if(drag && ev.pointerId===drag.pointer)finish(false);},{signal:abort.signal});
    document.addEventListener('lostpointercapture',ev=>{if(drag && ev.pointerId===drag.pointer)finish(false);},{signal:abort.signal});
    window.addEventListener('blur',()=>finish(false),{signal:abort.signal});
    document.addEventListener('keydown',ev=>{if(ev.key==='Escape')finish(false);},{signal:abort.signal});
  });
}
