
'use strict';
(() => {
  const page=document.getElementById('page'), main=page?.closest('main');
  if(!page || !main)return;
  const marker=document.createElement('div'), label=document.createElement('span');
  marker.id='zm-scroll-location'; marker.setAttribute('aria-hidden','true'); marker.append(label);
  document.body.append(marker);

  const headings='h2,h3,[role=heading][aria-level="2"],[role=heading][aria-level="3"]';
  const skip='[hidden],[inert],[aria-hidden=true],[role=dialog],.zm-mini,.zm-actions,.zm-row,table,nav,form';
  const noise='button,input,select,textarea,svg,.badge,.muted,.r,.hint,.zm-simple-count,[aria-hidden=true]';
  const modal=document.getElementById('modal'), guide=document.getElementById('page-guide');
  let frame=0, timer=0, indexed=false, rows=[], container=window, last=NaN;
  const position=()=>container===window ? window.scrollY : container.scrollTop;
  const top=()=>container===window ? 0 : container.getBoundingClientRect().top+container.clientTop;
  const blocked=()=>page.closest('[inert]') || (modal && !modal.hidden) || guide?.open;
  const visible=e=>{
    if(!e || !e.getClientRects().length || e.closest(skip) || getComputedStyle(e).visibility!=='visible')return false;
    const closed=e.closest('details:not([open])');
    return !closed || closed.querySelector(':scope > summary')?.contains(e);
  };
  const clean=s=>s.replace(/\s+/g,' ').trim().slice(0,120);
  function nameOf(el) {
    if(!el)return '';
    const copy=el.cloneNode(true);
    copy.querySelectorAll(noise).forEach(e=>e.remove());
    return clean(copy.textContent || '');
  }
  function sectionName(region) {
    const ids=region.getAttribute('aria-labelledby')?.trim().split(/\s+/) || [];
    for(const id of ids){
      const node=document.getElementById(id);
      if(page.contains(node) && visible(node)){
        const name=nameOf(node);
        if(name)return name;
      }
    }
    return '';
  }
  function cardHeaderName(h) {
    // Headers often contain a title plus a prose description and buttons.
    const title=h.querySelector(headings+',h4,strong,b,[role=heading]');
    return nameOf(title) || clean([...h.childNodes].filter(n=>n.nodeType===Node.TEXT_NODE).map(n=>n.textContent).join(' '));
  }
  function pageName(){
    const title=clean(document.getElementById('title')?.textContent || '');
    const tab=page.querySelector(':scope > .tabs :is(.on,[aria-selected=true]), :scope > [role=tablist] [aria-selected=true]');
    const sub=nameOf(tab);
    return sub && sub!==title ? [title,sub].filter(Boolean).join(' · ') : title;
  }
  function collect() {
    const shift=position()-top(), keyed=new Map();
    function add(key, element, name, rank){
      if(!name || !visible(element) || (keyed.get(key)?.rank || 0)>=rank)return;
      const rect=element.getBoundingClientRect(), parent=key.getBoundingClientRect();
      if(rect.height<=0 || rect.width<=0)return;
      keyed.set(key,{name,rank,y:rect.top+shift,x:rect.left,end:Math.max(rect.bottom,parent.bottom)+shift});
    }
    for(const h of page.querySelectorAll('[data-scroll-section],section[aria-labelledby],'+headings+',.zm-card > header,details > summary')){
      if(!visible(h))continue;
      const card=h.closest('.zm-card'), marked=h.closest('[data-scroll-section]');
      const region=h.closest('section[aria-labelledby]');
      if(h.hasAttribute('data-scroll-section')){
        add(h,h,clean(h.dataset.scrollSection || '') || nameOf(h.querySelector(headings)),4);
      }else if(h===region){
        add(h,h,sectionName(h),3);
      }else if(h.matches(headings)){
        // H2s can introduce a non-card region, e.g. the architecture module.
        // H3s outside cards are considered only when direct section headings.
        const group=h.closest('section,article,.zm-simple-lanes > *');
        const structural=h.matches('h2,[aria-level="2"]') || h.parentElement===group ||
          h.parentElement===page || h.closest('.zm-simple-lanes > * header');
        if(card || structural){
          const key=marked || region || card || (group?.querySelector(headings)===h ? group : h);
          add(key,h,nameOf(h),2);
        }
      }else if(h.tagName==='HEADER' && card){
        add(card,h,cardHeaderName(h),1);
      }else if(h.tagName==='SUMMARY'){
        const details=h.parentElement;
        if(!card && (details.parentElement===page || details.parentElement?.matches('section,article')))
          add(details,h,nameOf(h),1);
      }
    }
    const items=[...keyed.values()].sort((a,b)=>a.y-b.y||a.x-b.x);
    rows=[];
    for(const item of items){
      let row=rows.at(-1);
      if(!row || item.y-row.y>=12){row={y:item.y,end:item.end,items:[]};rows.push(row);}
      row.items.push(item);
      row.end=Math.max(row.end,item.end);
    }
    for(const row of rows){
      const names=new Map();
      for(const item of row.items.sort((a,b)=>a.x-b.x)){
        const key=item.name.toLocaleLowerCase();
        if(!names.has(key))names.set(key,item.name);
      }
      row.name=[...names.values()].slice(0,2).join(' · ');
    }
    const general=pageName();
    if(general)rows.unshift({y:-Infinity,end:Infinity,name:general});
    indexed=true;
  }
  function hide() { marker.classList.remove('on'); indexed=false; }
  function reset(){
    hide();
    clearTimeout(timer);
    if(frame)cancelAnimationFrame(frame);
    frame=0; last=NaN;
  }
  function paint() {
    frame=0;
    if(blocked()){hide();return;}
    if(!indexed)collect();
    if(!rows.length)return;
    const pos=position(), viewTop=top(), height=container===window?innerHeight:container.clientHeight;
    const pageBounds=page.getBoundingClientRect();
    const available=Math.min(innerWidth,pageBounds.right)-Math.max(0,pageBounds.left);
    const bottom=Math.min(innerHeight,viewTop+height);
    if(height<76 || bottom<76 || available<90){hide();return;}
    const anchor=pos+Math.min(144,height*.24);
    let lo=0, hi=rows.length;
    while(lo<hi){
      const mid=(lo+hi)>>1;
      if(rows[mid].y<=anchor)lo=mid+1; else hi=mid;
    }
    // A heading that has already gone completely out of view should not
    // obscure an upcoming visible section. Never force the final DOM card.
    const previous=rows[lo-1], next=rows[lo];
    const section=next && next.y<pos+height && (!previous || previous.end<=pos) ? next : (previous || next);
    if(!section)return;
    if(label.textContent!==section.name)label.textContent=section.name;
    const transform='translate('+Math.round(Math.min(innerWidth-10,pageBounds.right-12))+'px,'+
      Math.round(bottom-12)+'px) translate(-100%,-100%)';
    if(marker.style.transform!==transform)marker.style.transform=transform;
    const width=Math.min(available-20,360)+'px';
    if(marker.style.maxWidth!==width)marker.style.maxWidth=width;
    marker.classList.add('on');
  }
  document.addEventListener('scroll',e=>{
    const target=e.target===document ? window : e.target;
    if(target!==window && target!==main && target!==page)return;
    if(blocked()){reset();return;}
    if(container!==target){container=target;last=NaN;indexed=false;}
    const now=position();
    if(now===last)return;
    last=now;
    if(!frame)frame=requestAnimationFrame(paint);
    clearTimeout(timer);
    timer=setTimeout(hide,850);
  },{passive:true,capture:true});
  new ResizeObserver(()=>{indexed=false;}).observe(page);
  const change=new MutationObserver(records=>{
    indexed=false;
    if(records.some(r=>r.target===page&&(r.type==='attributes' || r.removedNodes.length)))reset();
  });
  change.observe(page,{subtree:true,childList:true,attributes:true,attributeFilter:['data-page','open','hidden','inert','aria-hidden','data-scroll-section']});
  const visibility=new MutationObserver(()=>{if(blocked())reset();});
  for(const el of [modal,guide,page.closest('.zm-shell')]){
    if(el)visibility.observe(el,{attributes:true,attributeFilter:['hidden','inert','open']});
  }
  window.addEventListener('hashchange',reset);
})();
