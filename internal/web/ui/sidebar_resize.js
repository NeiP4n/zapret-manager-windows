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
 grip.addEventListener('pointerdown',e=>{
  if(e.button!==0)return;e.preventDefault();
  const p=position(),r=side.getBoundingClientRect();
  drag={id:e.pointerId,p,x:e.clientX,y:e.clientY,size:horizontal(p)?r.width:r.height};
  grip.setPointerCapture(e.pointerId);root.classList.add('sidebar-resizing');
 });
 grip.addEventListener('pointermove',e=>{
  if(!drag||drag.id!==e.pointerId)return;
  latest={x:e.clientX,y:e.clientY};
  if(!frame)frame=requestAnimationFrame(()=>{
   frame=0;if(!drag||!latest)return;
   const {p}=drag,delta=horizontal(p)?latest.x-drag.x:latest.y-drag.y;
   set(p,drag.size+delta*(['right','bottom'].includes(p)?-1:1));
  });
 });
 const finish=e=>{
  if(!drag)return;
  if(frame){cancelAnimationFrame(frame);frame=0;}
  if(e&&e.type==='pointerup'){
   const {p}=drag,delta=horizontal(p)?e.clientX-drag.x:e.clientY-drag.y;
   set(p,drag.size+delta*(['right','bottom'].includes(p)?-1:1));
  }
  drag=null;latest=null;root.classList.remove('sidebar-resizing');save();
  window.dispatchEvent(new Event('sidebar-resize-end'));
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
 window.addEventListener('resize',()=>apply());apply();
})();
