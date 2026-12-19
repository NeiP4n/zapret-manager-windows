'use strict';
(() => {
 const side=document.getElementById('side'),root=document.documentElement;
 if(!side)return;
 const grip=document.createElement('div');
 grip.className='sidebar-resize';grip.tabIndex=0;
 grip.setAttribute('role','separator');grip.setAttribute('aria-label','Размер боковой панели');
 grip.title='Перетащите для изменения размера. Двойной щелчок возвращает исходный размер.';
 side.append(grip);
 const key='zm.sidebar-size.v1';
 let sizes={};
 try{sizes=JSON.parse(localStorage.getItem(key)||'{}')||{};}catch(_){}
 const position=()=>['left','right','top','bottom'].includes(root.dataset.sidebar)?root.dataset.sidebar:'left';
 const horizontal=p=>p==='left'||p==='right';
 function bounds(p){
  const dockMin=innerWidth<=480?214:innerWidth<=1000?154:104;
  return horizontal(p)?[Math.min(160,innerWidth*.45),Math.max(120,Math.min(560,innerWidth*(innerWidth<=900?.9:.48)))]:
   [dockMin,Math.max(dockMin,Math.min(400,innerHeight*.55))];
 }
 function apply(p=position()){
  const [min,max]=bounds(p),n=Number(sizes[p]);
  const property=horizontal(p)?'--sidebar-width':'--sidebar-height';
  root.style.removeProperty(horizontal(p)?'--sidebar-height':'--sidebar-width');
  if(Number.isFinite(n)&&n>0){
   const value=Math.round(Math.max(min,Math.min(max,n)))+'px';
   if(root.style.getPropertyValue(property)!==value)root.style.setProperty(property,value);
  }else root.style.removeProperty(property);
  grip.dataset.position=p;grip.setAttribute('aria-orientation',horizontal(p)?'vertical':'horizontal');
  const value=Number.isFinite(n)&&n>0?Math.max(min,Math.min(max,n)):(horizontal(p)?236:side.getBoundingClientRect().height);
  grip.setAttribute('aria-valuemin',String(Math.round(min)));grip.setAttribute('aria-valuemax',String(Math.round(max)));grip.setAttribute('aria-valuenow',String(Math.round(value)));
 }
 function save(){try{localStorage.setItem(key,JSON.stringify(sizes));}catch(_){}}
 function set(p,n){const [min,max]=bounds(p);sizes[p]=Math.round(Math.max(min,Math.min(max,n)));apply(p);}
 let drag=null, frame=0, latest=null;
 // Ordinary drag movement uses native layout. Only discontinuities (e.g.
 // a card moving to another grid row) need a short positional animation.
 const motion=matchMedia('(prefers-reduced-motion: reduce)'), active=new Map();
 function captureContent(){
  const page=document.getElementById('page'), result=[];
  if(!page||motion.matches||typeof page.animate!=='function')return {result};
  const pageBox=page.getBoundingClientRect();
  const visit=el=>{
   const style=getComputedStyle(el);
   if(style.display==='contents'||(el.classList.contains('zm-cards')&&style.display==='grid')||
      el.matches('.vpn-diagnostics,.vpn-diagnostics-grid,.vpn-diagnostics-stack,.z2-editor-workspace,.z2-editor-layout,.z2-editor-column,.monitor-controls-stack,.page-card-stacks,.page-card-stack,.dashboard-layout,.dashboard-flow,.dashboard-stack,.appearance-panel,.appearance-panel-grid,.appearance-stack,.zapret-str-layout,.zapret-str-stack,.vpn-workspace,.zapret-overview,.zapret-summary-stack,.zapret-controls-stack,.vpn-simple-workspace,.vpn-summary-stack,.vpn-simple-workspace .zm-simple-more-body,.appearance-profile-list,.doh-layout,.doh-main-col,.doh-side,.hosts-layout,.hosts-side,.hosts-stack')){
    for(const child of el.children)visit(child);
    return;
   }
   if(!(el instanceof HTMLElement)||style.position==='fixed')return;
   const box=el.getBoundingClientRect();
   if(box.width&&box.height&&box.bottom>-160&&box.top<innerHeight+160){
    result.push([el,box]);
   }
  };
  for(const el of page.children)visit(el);
  return {page,pageBox,result};
 }
 function softenDiscreteReflow(before){
  if(!before.result.length)return;
  const newPage=before.page.getBoundingClientRect();
  const naturalX=newPage.left-before.pageBox.left, naturalY=newPage.top-before.pageBox.top;
  for(const [el,from] of before.result){
   if(!el.isConnected||!el.getClientRects().length)continue;
   const to=el.getBoundingClientRect();
   const distance=Math.hypot(to.left-from.left-naturalX,to.top-from.top-naturalY);
   if(distance<64)continue;
   // At column boundaries animate opacity in the new slot, not a geometric
   // path across other cards. Ordinary drag still uses the shared page glide.
   active.get(el)?.cancel();
   const anim=el.animate([{opacity:.18},{opacity:1}],{duration:125,easing:'ease-out'});
   active.set(el,anim);
   const clear=()=>{if(active.get(el)===anim)active.delete(el);};
   anim.onfinish=anim.oncancel=clear;
  }
 }

 // Keep the handle attached to the pointer while a single compositor
 // offset lets visible content ease behind it. Never start a new CSS/WAAPI
 // animation for each pixel. Individual cards only animate grid jumps.
 let contentFrame=0, glideX=0, glideY=0, contentTime=0;
 function glidePage(p,delta){
  const page=document.getElementById('page');
  if(!page||motion.matches||!delta)return;
  if(p==='left')glideX=Math.max(-14,Math.min(14,glideX-delta));
  if(p==='top')glideY=Math.max(-14,Math.min(14,glideY-delta));
  if(p==='right')glideX=Math.max(-10,Math.min(10,glideX+delta*.22));
  if(p==='bottom')glideY=Math.max(-10,Math.min(10,glideY+delta*.22));
  root.classList.add('sidebar-gliding');
  page.style.translate=glideX+'px '+glideY+'px';
  if(!contentFrame){
   contentTime=performance.now();
   contentFrame=requestAnimationFrame(t=>easeContent(t,page));
  }
 }
 function easeContent(t,page){
  const decay=Math.exp(-Math.max(1,t-contentTime)/47);
  contentTime=t;glideX*=decay;glideY*=decay;
  if(Math.abs(glideX)<.25&&Math.abs(glideY)<.25){
   glideX=0;glideY=0;contentFrame=0;page.style.removeProperty('translate');root.classList.remove('sidebar-gliding');return;
  }
  root.classList.add('sidebar-gliding');
  page.style.translate=glideX+'px '+glideY+'px';
  contentFrame=requestAnimationFrame(next=>easeContent(next,page));
 }
 motion.addEventListener('change',()=>{
  if(motion.matches){
   for(const anim of active.values())anim.cancel();active.clear();
   cancelAnimationFrame(contentFrame); contentFrame=0; glideX=0; glideY=0;
   document.getElementById('page')?.style.removeProperty('translate');root.classList.remove('sidebar-gliding');
   resumeTracks();
  }
 });
 const lockedGrids=new Map(), heldStyles=[];
 function holdStyle(el,prop,value){
  heldStyles.push([el,prop,el.style.getPropertyValue(prop),el.style.getPropertyPriority(prop)]);
  el.style.setProperty(prop,value,'important');
 }
 const trackedGrids='.vpn-diagnostics-grid,.vpn-diagnostics-stack,.zapret-status-meta,.zapret-status-ports,.z2-editor-layout,.z2-editor-column,.monitor-controls-stack,.page-card-stacks,.page-card-stack,.zm-cards,.adaptive-grid,.dashboard-flow,.zapret-card-pair,.route-service-layout,.zm-simple-page > .zm-simple-lanes,.zm-simple-page .zm-simple-lane-entries,.zapret-str-layout,.hosts-layout,.hosts-side,.vpn-workspace,.zapret-overview,.zapret-summary-stack,.zapret-controls-stack,.vpn-simple-workspace,.vpn-summary-stack,.vpn-simple-workspace .zm-simple-more-body,.appearance-profile-list,.doh-layout,.monitor-layout,.architecture-layout,.appearance-overview,.appearance-panel-grid,.appearance-stack,.zm-mini-grid,.tiles,.vpn-tiles,.site-filter-grid,.grid-btns,.row2,.zm-route-flow-row,.zm-mini-actions,.checks,.zm-simple-mode-choices,.architecture-topics';
 function holdTracks(){
  if(lockedGrids.size||motion.matches)return;
  const page=document.getElementById('page');
  if(!page)return;
  const groups=[page,...page.querySelectorAll(trackedGrids)];
  const tracks=[];
  for(const el of groups){
   const style=getComputedStyle(el);
   if(style.display!=='grid'||!el.getClientRects().length)continue;
   const cols=style.gridTemplateColumns.trim().split(/\s+/);
   if(!cols.length||!cols.every(x=>/^\d+(?:\.\d+)?px$/.test(x)))continue;
   const widths=cols.map(parseFloat).filter(x=>x>.1);
   const sum=widths.reduce((a,b)=>a+b,0);
   if(!sum)continue;
   const places=[];
   if(style.gridAutoRows.trim().startsWith('4px')){
    const box=el.getBoundingClientRect(), gap=parseFloat(style.columnGap)||0;
    let offset=box.left+(parseFloat(style.paddingLeft)||0)+(parseFloat(style.borderLeftWidth)||0);
    const centers=widths.map(w=>{const x=offset+w/2;offset+=w+gap;return x;});
    const items=[...el.children].flatMap(child=>
      getComputedStyle(child).display==='contents'?[...child.children]:[child]);
    for(const child of items){
     if(!(child instanceof HTMLElement)||!child.getClientRects().length)continue;
     const r=child.getBoundingClientRect(), cols=centers.map((x,i)=>x>=r.left-.5&&x<=r.right+.5?i:-1).filter(i=>i>=0);
     if(cols.length)places.push([child,cols[0]+1,cols.at(-1)+2]);
    }
   }
   // A container query changes the span of a route filter card at the same
   // breakpoint as the grid. Freeze both for one gesture; freezing tracks
   // alone leaves the card free to jump to a different column.
   const routeSpans=el.classList.contains('route-service-layout')
    ? Array.from(el.children, child=>{
       const item=getComputedStyle(child);
       return [child,item.gridColumnStart,item.gridColumnEnd];
      })
    : [];
   tracks.push([el,widths.map(w=>'minmax(0,'+(w/sum).toFixed(5)+'fr)').join(' '),places,routeSpans]);
  }
  for(const [el,cols,places,routeSpans] of tracks){
   lockedGrids.set(el,[el.style.getPropertyValue('grid-template-columns'),el.style.getPropertyPriority('grid-template-columns')]);
   el.dataset.sidebarGridHold='1';
   el.style.setProperty('grid-template-columns',cols,'important');
   for(const [card,start,end] of routeSpans){
    holdStyle(card,'grid-column-start',start);
    holdStyle(card,'grid-column-end',end);
   }
   if(places.length){
    holdStyle(el,'grid-auto-flow','row dense');
    for(const [card,start,end] of places){
     holdStyle(card,'grid-column-start',String(start));
     holdStyle(card,'grid-column-end',String(end));
    }
   }
  }
 }
 function resumeTracks(animate=true){
  if(!lockedGrids.size)return;
  const before=captureContent(), previous=[];
  const trackCount=el=>getComputedStyle(el).gridTemplateColumns.trim().split(/\s+/).filter(x=>parseFloat(x)>0).length;
  for(const el of lockedGrids.keys()) if(el.isConnected)previous.push([el,trackCount(el)]);
  for(const [el,[value,priority]] of lockedGrids){
   delete el.dataset.sidebarGridHold;
   if(value)el.style.setProperty('grid-template-columns',value,priority);
   else el.style.removeProperty('grid-template-columns');
  }
  lockedGrids.clear();
  for(const [el,prop,value,priority] of heldStyles.splice(0).reverse()){
   if(value)el.style.setProperty(prop,value,priority);
   else el.style.removeProperty(prop);
  }
  window.dispatchEvent(new Event('sidebar-resize'));
  if(motion.matches||!animate)return;
  const changed=previous.filter(([el,n])=>trackCount(el)!==n).map(([el])=>el);
  if(!changed.length){softenDiscreteReflow(before);return;}
  for(const el of changed){
   if(changed.some(parent=>parent!==el&&parent.contains(el)))continue;
   // The slot changes once at rest. Fade the entire affected group, including
   // cards that enter from outside the viewport, with no overlapping paths.
   el.animate([{opacity:.12},{opacity:1}],{duration:145,easing:'ease-out'});
  }
 }
 function updateDrag(x,y){
  const {p}=drag,delta=horizontal(p)?x-drag.x:y-drag.y;
  const [min,max]=bounds(p);
  const target=Math.round(Math.max(min,Math.min(max,drag.size+delta*(['right','bottom'].includes(p)?-1:1))));
  if(sizes[p]===target)return;
  const page=document.getElementById('page');
  const before=page && (page.clientWidth<1080||['appearance','hosts','doh'].includes(page.dataset.page))?captureContent():null;
  // Keep the layout fixed until the pointer is released, even during a pause.
  holdTracks();
  const appliedDelta=target-(sizes[p]??drag.size);
  set(p,target);
  window.dispatchEvent(new Event('sidebar-resize'));
  if(before)softenDiscreteReflow(before);
  glidePage(p,appliedDelta);
 }
 let settling=null;
 function applyRelease(animate){
  root.classList.remove('sidebar-resizing');
  resumeTracks(animate);save();
  window.dispatchEvent(new Event('sidebar-resize-end'));
 }
 function settleRelease(){
  const state={committed:false,transition:null,commit:null};
  state.commit=(animate=false)=>{
   if(state.committed)return;
   state.committed=true;applyRelease(animate);
  };
  settling=state;
  root.classList.add('sidebar-release-snapshot');
  const cleanup=()=>{
   if(settling!==state)return;
   state.commit(true);
   settling=null;root.classList.remove('sidebar-release-snapshot');
  };
  try{
   state.transition=document.startViewTransition(()=>state.commit());
   state.transition.finished.then(cleanup,cleanup);
  }catch(_){cleanup();}
 }

 grip.addEventListener('pointerdown',e=>{
  if(e.button!==0)return;e.preventDefault(); if(settling){ const prior=settling; prior.transition?.skipTransition(); prior.commit(); settling=null; root.classList.remove('sidebar-release-snapshot'); }
  const p=position(),r=side.getBoundingClientRect();
  drag={id:e.pointerId,p,x:e.clientX,y:e.clientY,size:horizontal(p)?r.width:r.height};
  grip.setPointerCapture(e.pointerId);root.classList.add('sidebar-resizing');
 });
 grip.addEventListener('pointermove',e=>{
  if(!drag||drag.id!==e.pointerId)return;
  latest={x:e.clientX,y:e.clientY};
  if(!frame)frame=requestAnimationFrame(()=>{
   frame=0;if(!drag||!latest)return;
   updateDrag(latest.x,latest.y);
  });
 });
 const finish=e=>{
  if(!drag)return;
  if(frame){cancelAnimationFrame(frame);frame=0;}
  if(e&&e.type==='pointerup')updateDrag(e.clientX,e.clientY);
  const changed=Math.abs((sizes[drag.p]??drag.size)-drag.size)>=64;
  drag=null;latest=null;
  if(e?.type==='pointerup'&&changed&&!motion.matches&&lockedGrids.size&&typeof document.startViewTransition==='function'){
   settleRelease();
  }else applyRelease(true);
 };
 grip.addEventListener('pointerup',finish);grip.addEventListener('pointercancel',finish);grip.addEventListener('lostpointercapture',finish);
 grip.addEventListener('dblclick',()=>{delete sizes[position()];apply();save();});
 grip.addEventListener('keydown',e=>{
  const p=position(),neg=['right','bottom'].includes(p)?-1:1;
  const delta=horizontal(p)?({ArrowLeft:-1,ArrowRight:1})[e.key]:({ArrowUp:-1,ArrowDown:1})[e.key];
  if(!delta)return;e.preventDefault();
  const r=side.getBoundingClientRect();set(p,(horizontal(p)?r.width:r.height)+delta*neg*(e.shiftKey?30:10));save();
 });
 new MutationObserver(()=>apply()).observe(root,{attributes:true,attributeFilter:['data-sidebar']});
 window.addEventListener('zm:reset-sidebar-size',()=>{
  if(drag)finish();
  if(settling){const prior=settling;prior.transition?.skipTransition();prior.commit();settling=null;root.classList.remove('sidebar-release-snapshot');}
  sizes={};apply();try{localStorage.removeItem(key);}catch(_){}
 });
 window.addEventListener('resize',()=>apply());apply();
})();
