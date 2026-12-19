'use strict';
// Preserve the native select as the source of form values and events.
const ZMSelect = (() => {
  const enhanced = new WeakMap();
  let active = null, serial = 0, observer;
  const enabled = o => !!o && !o.disabled && !o.parentElement?.disabled;
  const options = s => Array.from(s.options);
  function name(s) {
    return s.getAttribute('aria-label') || Array.from(s.labels || [], label => {
      const copy = label.cloneNode(true);
      copy.querySelectorAll('select, .zm-select-control').forEach(el => el.remove());
      return copy.textContent.trim();
    }).filter(Boolean).join(' ') || s.title || s.name || s.id || 'Выбор';
  }
  function sync(st) {
    const {select:s, button:b, text} = st;
    text.textContent = s.selectedOptions[0]?.label.trim() || 'Выберите…';
    b.disabled = s.matches(':disabled');
    const label = name(s);
    b.setAttribute('aria-label', label + ': ' + text.textContent);
    if (s.getAttribute('aria-labelledby')) b.setAttribute('aria-labelledby', s.getAttribute('aria-labelledby') + ' ' + text.id);
    else b.removeAttribute('aria-labelledby');
    b.setAttribute('aria-required', String(s.required));
    if (b.disabled && active === st) close();
  }
  function close() {
    if (!active) return;
    const st = active; active = null;
    st.button.setAttribute('aria-expanded','false');
    st.button.removeAttribute('aria-activedescendant');
    st.button.removeAttribute('aria-controls');
    const popup = st.popup; st.popup = null; st.search = '';
    if (popup && !matchMedia('(prefers-reduced-motion: reduce)').matches) {
      primeMotionExit(popup); popup.classList.add('zm-select-out'); popup.setAttribute('aria-hidden','true');
      popup.style.pointerEvents = 'none';
      setTimeout(() => popup.remove(), 160);
    } else if (popup) popup.remove();
  }
  function position(st) {
    if (!st.button.isConnected) { close(); return; }
    const rect = st.button.getBoundingClientRect();
    const width = Math.min(Math.max(rect.width,160),window.innerWidth-16);
    const below = window.innerHeight-rect.bottom-12, above = rect.top-12;
    const flip = below<160 && above>below;
    Object.assign(st.popup.style,{
      width:width+'px',left:Math.max(8,Math.min(rect.left,window.innerWidth-width-8))+'px',
      maxHeight:Math.max(48,Math.min(300,flip?above:below))+'px',
      top:flip?'auto':rect.bottom+5+'px',bottom:flip?window.innerHeight-rect.top+5+'px':'auto',
    });
  }
  function highlight(st,i,scroll=true) {
    if (!enabled(options(st.select)[i]) || !st.popup) return;
    if (st.index !== i) {
      st.popup.children[st.index]?.classList.remove('is-active');
      st.index=i;
      st.popup.children[i].classList.add('is-active');
    }
    const el=st.popup.children[i];
    st.button.setAttribute('aria-activedescendant',el.id);
    // Scroll the list itself. scrollIntoView also moves the document, which
    // can throw the user to the top of a long settings page.
    if(scroll){
      const itemTop=el.getBoundingClientRect().top-st.popup.getBoundingClientRect().top+st.popup.scrollTop;
      if(itemTop<st.popup.scrollTop)st.popup.scrollTop=itemTop;
      else if(itemTop+el.offsetHeight>st.popup.scrollTop+st.popup.clientHeight)
        st.popup.scrollTop=itemTop+el.offsetHeight-st.popup.clientHeight;
    }
  }
  function move(st,dir,edge=false) {
    if(active!==st)return;
    const all=options(st.select);
    let i=edge?(dir>0?-1:all.length):st.index;
    for(i+=dir;i>=0&&i<all.length;i+=dir)if(enabled(all[i])){highlight(st,i);break;}
  }
  function choose(st,i) {
    if(active!==st||!enabled(options(st.select)[i]))return;
    const changed=st.select.selectedIndex!==i;
    st.select.selectedIndex=i;
    close();sync(st);st.button.focus({preventScroll:true});
    if(changed){
      st.select.dispatchEvent(new Event('input',{bubbles:true}));
      st.select.dispatchEvent(new Event('change',{bubbles:true}));
    }
  }
  function open(st) {
    close();sync(st);if(st.button.disabled)return;
    const popup=document.createElement('div');
    popup.id=st.id;popup.className='zm-select-list';popup.setAttribute('role','listbox');
    popup.setAttribute('aria-label',name(st.select));
    for(const [i,o] of options(st.select).entries()){
      const el=document.createElement('div');
      el.id=st.id+'-'+i;el.className='zm-select-option';
      el.setAttribute('role','option');el.setAttribute('aria-selected',String(o.selected));
      el.setAttribute('aria-disabled',String(!enabled(o)));el.textContent=o.label.trim();
      el.addEventListener('pointermove',()=>highlight(st,i,false));
      el.addEventListener('pointerdown',e=>e.preventDefault());
      el.addEventListener('click',()=>choose(st,i));popup.append(el);
    }
    st.popup=popup;st.index=-1;active=st;document.body.append(popup);
    st.button.setAttribute('aria-expanded','true');st.button.setAttribute('aria-controls',st.id);
    position(st);
    if(enabled(options(st.select)[st.select.selectedIndex]))highlight(st,st.select.selectedIndex);else move(st,1,true);
  }
  function key(st,e) {
    const opened=active===st;
    if(e.key==='Escape'&&opened){e.preventDefault();e.stopPropagation();close();return;}
    if(e.key==='Tab'){if(opened)close();return;}
    if(['Enter',' ','ArrowDown','ArrowUp','Home','End'].includes(e.key)){
      e.preventDefault();
      if(!opened){open(st);if(e.key==='Home')move(st,1,true);if(e.key==='End')move(st,-1,true);return;}
      if(e.key==='Enter'||e.key===' ')choose(st,st.index);
      else move(st,['ArrowDown','Home'].includes(e.key)?1:-1,['Home','End'].includes(e.key));return;
    }
    if(e.key.length===1&&!e.ctrlKey&&!e.metaKey&&!e.altKey){
      e.preventDefault();if(!opened)open(st);if(active!==st)return;
      const now=Date.now();st.search=now-(st.searchAt||0)>700?e.key:(st.search||'')+e.key;st.searchAt=now;
      const term=st.search.toLocaleLowerCase(),all=options(st.select);
      for(let offset=1;offset<=all.length;offset++){const i=(st.index+offset+all.length)%all.length;
        if(enabled(all[i])&&all[i].label.trim().toLocaleLowerCase().startsWith(term)){highlight(st,i);break;}}
    }
  }
  function enhance(s) {
    if(enhanced.has(s)){const st=enhanced.get(s);if(s.nextElementSibling!==st.button)s.insertAdjacentElement('afterend',st.button);sync(st);return;}
    if(s.multiple||s.size>1||s.dataset.nativeSelect!==undefined)return;
    const b=document.createElement('button'),text=document.createElement('span');
    b.type='button';b.className='zm-select-control';
    for(const prop of ['width','maxWidth','minWidth','flex','marginLeft'])if(s.style[prop])b.style[prop]=s.style[prop];
    b.setAttribute('role','combobox');b.setAttribute('aria-haspopup','listbox');b.setAttribute('aria-expanded','false');
    b.append(text);const st={select:s,button:b,text,id:'zm-select-list-'+ ++serial,index:-1,search:''};
    text.id = st.id + '-value';
    enhanced.set(s,st);s.insertAdjacentElement('afterend',b);
    s.classList.add('zm-select-source');s.tabIndex=-1;s.setAttribute('aria-hidden','true');
    s.addEventListener('focus',()=>b.focus());
    for (const label of s.labels || []) label.addEventListener('click', e => {
      if (!e.target.closest('button,input,textarea,select,a') && !b.disabled) { e.preventDefault(); b.focus(); }
    });
    b.addEventListener('click',e=>{e.preventDefault();if(active===st)close();else open(st);});
    b.addEventListener('keydown',e=>key(st,e));
    b.addEventListener('blur',()=>{if(active===st)close();});
    s.addEventListener('input',()=>sync(st));
    s.addEventListener('change',()=>{if(active===st)close();sync(st);});sync(st);
  }
  function scan(root){if(root.matches?.('select'))enhance(root);root.querySelectorAll?.('select').forEach(enhance);}
  function start(){
    if(observer)return;scan(document);
    observer=new MutationObserver(records=>{
      if(active&&!active.select.isConnected)close();
      for(const r of records){
        const s=r.target.closest?.('select');
        if(s&&enhanced.has(s)){if(active?.select===s)close();sync(enhanced.get(s));}
        r.removedNodes.forEach(n=>{
          if(n.nodeType!==1)return;
          const removed=n.matches('select')?[n]:Array.from(n.querySelectorAll('select'));
          for(const s of removed)if(!s.isConnected&&enhanced.has(s))enhanced.get(s).button.remove();
        });
        r.addedNodes.forEach(n=>{if(n.nodeType===1)scan(n);});
        if(r.type==='attributes'&&r.target.matches?.('fieldset'))r.target.querySelectorAll('select').forEach(enhance);
      }
    });
    observer.observe(document.body,{childList:true,subtree:true,attributes:true,attributeFilter:['disabled','selected','label','aria-label','aria-labelledby']});
    document.addEventListener('pointerdown',e=>{if(active&&!active.button.contains(e.target)&&!active.popup.contains(e.target))close();},true);
    window.addEventListener('resize',close);
    window.addEventListener('scroll',e=>{if(active&&e.target!==active.popup&&!active.popup.contains(e.target))close();},true);
  }
  return {start,close,scan};
})();
