'use strict';
// Whole-card masonry: a grid item is always a complete card, or a logical
// group that contains whole cards. Card content (status badge, toggle,
// filters) never becomes a page grid item, groups are never flattened into
// their contents, and placement follows DOM order (grid-auto-flow: row).
// Only a pure card container (.zm-cards) is transparent, and even then its
// whole cards join the page grid in DOM order; a plain stack div inside it
// stays one item with its cards stacked. Columns are sized from the
// workspace container width, capped so cards keep a readable proportion.
(() => {
  if (!('ResizeObserver' in window)) return;
  const observed = new Set();
  let frame = 0;
  function schedule() {
    if (!frame) frame = requestAnimationFrame(layout);
  }
  const resize = new ResizeObserver(schedule);
  const GROUP = '.zm-cards, .zm-simple-more-body, .zm-simple-feature-page, .vpn-summary-stack, .zapret-summary-stack, .zapret-controls-stack';
  function itemsOf(group, page) {
    if (group === page) {
      return Array.from(group.children).flatMap(child =>
        child.classList && child.classList.contains('zm-cards')
          ? Array.from(child.children) : [child]);
    }
    return Array.from(group.children);
  }
  function wideEligible(child, group, page) {
    if (!child.classList.contains('zm-card')) return false;
    if (page.dataset.page === 'appearance') return false;
    return group === page
      || group.classList.contains('zm-simple-more-body')
      || group.classList.contains('zm-simple-feature-page');
  }
  // Track minima fit inside the content box, not padding or borders.
  function trackSpace(group) {
    const css = getComputedStyle(group);
    return Math.max(0, group.clientWidth - (parseFloat(css.paddingLeft)||0) - (parseFloat(css.paddingRight)||0));
  }
  // A native group must not retain measured spans or columns from the
  // previous density/page. Keep the sidebar's explicit drag lock intact.
  function releaseMeasured(group, page, columns = true) {
    const wasMeasured = group.classList.contains('adaptive-grid');
    group.classList.remove('adaptive-grid');
    for (const child of itemsOf(group, page)) {
      child.style?.removeProperty('--adaptive-span');
      child.classList?.remove('zm-wide');
    }
    if (columns && wasMeasured && !group.dataset.sidebarGridHold)
      group.style.removeProperty('grid-template-columns');
  }
  function releasePage(page) {
    for (const group of page.querySelectorAll('.adaptive-grid')) releaseMeasured(group, page);
    releaseMeasured(page, page);
    page.classList.remove('masonry-page', 'zm-few', 'pack-rows');
    if (!page.dataset.sidebarGridHold) page.style.removeProperty('grid-template-columns');
    for (const child of observed) resize.unobserve(child);
    observed.clear();
  }
  function layout() {
    if (frame) cancelAnimationFrame(frame);
    frame = 0;
    const page = document.getElementById('page');
    if (!page) return;
    const mode = document.documentElement.dataset.blockLayout || 'adaptive';
    const packed = mode !== 'adaptive' && /^(system|steer|forkozz|mixomo|zapret2|bytetube|vpn)$/.test(page.dataset.page);
    page.classList.toggle('pack-rows',packed);
    // The loading placeholder and explicit DoH columns are native layouts.
    // In particular, failover .zm-cards contains controls, not cards.
    if (page.querySelector(':scope > .zm-page-loading') ||
        (page.dataset.page === 'doh' && page.querySelector(':scope > .doh-layout')) ||
        (page.dataset.page === 'dash' && page.querySelector(':scope > .dashboard-layout')) || (page.dataset.page === 'appearance' && page.querySelector(':scope > .appearance-panel')) || (page.dataset.page === 'vpn' && page.querySelector(':scope > .vpn-simple-workspace')) || (page.dataset.page === 'zapret' && page.querySelector(':scope > .zapret-overview')) || page.dataset.page === 'mixomo' || (page.dataset.page === 'tgproxy' && page.querySelector(':scope > .tg-proxy-grid'))) {
      releasePage(page);
      return;
    }
    // Compact/stretch are native row layouts (see style.css): measured
    // masonry spans and wide cards belong to adaptive only, so clear
    // them instead of leaving adaptive geometry behind.
    if (mode !== 'adaptive' && !packed) {
      for (const group of [page, ...page.querySelectorAll('.adaptive-grid')]) releaseMeasured(group, page, false);
      page.classList.add('masonry-page');
      // Row modes still need the mode's column count: CSS auto-fit alone
      // collapses compact tracks to adaptive width at common workspace
      // sizes. Columns follow --card-min; rows stay native via CSS.
      const rootStyle = getComputedStyle(document.documentElement);
      const cardMin = parseFloat(rootStyle.getPropertyValue('--card-min')) || 360;
      const gap = parseFloat(rootStyle.getPropertyValue('--layout-gap')) || 16;
      for (const group of [page, ...page.querySelectorAll(GROUP)]) {
        if (group.dataset.sidebarGridHold) continue;
        if (group.classList.contains('zm-simple-feature-page') || !group.getClientRects().length) {
          group.style.removeProperty('grid-template-columns');
          continue;
        }
        const width = trackSpace(group);
        const items = itemsOf(group, page)
          .filter(child => child instanceof HTMLElement && child.getClientRects().length);
        if (!width || !items.length) continue;
        const maxCols = Math.max(1, Math.floor((width + gap) / (cardMin + gap)));
        const cols = items.length === 1 && items[0].classList.contains('zm-card')
          ? Math.min(2, maxCols) : maxCols;
        group.style.setProperty('grid-template-columns',
          `repeat(${cols},minmax(min(100%,${cardMin}px),1fr))`, 'important');
      }
      page.querySelectorAll('.zm-card').forEach(card => {
        card.classList.remove('zm-wide');
        card.style.removeProperty('--adaptive-span');
      });
      for (const child of observed) resize.unobserve(child);
      observed.clear();
      return;
    }
    page.classList.add('masonry-page');
    page.classList.remove('zm-few');
    if(packed)page.querySelectorAll('.zm-card.zm-wide').forEach(card=>card.classList.remove('zm-wide'));
    const groups = [page, ...page.querySelectorAll(GROUP)].filter(group =>
      !(group.parentElement === page && group.classList.contains('zm-cards'))
      && group.getClientRects().length
      // Only a whole-card group is eligible. A nested control grid uses
      // its own CSS tracks and must never acquire 4px rows or spans.
      && (group === page || [...group.children].some(child => child.matches('.zm-card') || child.querySelector('.zm-card'))));
    for (const group of page.querySelectorAll('.adaptive-grid'))
      if (!groups.includes(group)) releaseMeasured(group, page);
    const rootStyle = getComputedStyle(document.documentElement);
    const cardMin = parseFloat(rootStyle.getPropertyValue('--card-min')) || 360;
    const current = new Set();
    const sizes = [];
    const colWrites = [];
    const wideWrites = [];
    for (const group of groups) {
      group.classList.add('adaptive-grid');
      const items = itemsOf(group, page)
        .filter(child => child instanceof HTMLElement && child.getClientRects().length);
      const gap = parseFloat(getComputedStyle(group).getPropertyValue('--layout-gap')) || 16;
      const width = trackSpace(group);
      if (!group.dataset.sidebarGridHold && width > 0 && items.length) {
        const maxCols = Math.max(1, Math.floor((width + gap) / (cardMin + gap)));
        let cols = maxCols;
        // A lone card gets two columns of room; a lone band gets them all.
        if (items.length === 1) cols = items[0].classList.contains('zm-card') ? Math.min(2, maxCols) : maxCols;
        colWrites.push([group,
          `repeat(${cols},minmax(min(100%,${cardMin}px),1fr))`]);
      }
      for (const child of items) {
        current.add(child);
        if (!observed.has(child)) resize.observe(child);
        const rect = child.getBoundingClientRect();
        if (!packed && !group.dataset.sidebarGridHold && wideEligible(child, group, page)) {
          // A wider card gets shorter. Never feed that shorter height back into
          // the expansion decision or the card can flip columns on every frame.
          const wideFits = width >= Math.max(1100, cardMin * 2 + gap);
          const isWide = child.classList.contains('zm-wide');
          if (wideFits && !isWide && rect.height > 680 && rect.width < 600) wideWrites.push([child, true]);
          if (!wideFits && isWide) wideWrites.push([child, false]);
        }
        const span = Math.max(1, Math.ceil((rect.height + gap + 4) / 4));
        sizes.push([child, span]);
      }
    }
    // Batch writes after measuring to avoid a layout pass for every card.
    let columnsChanged = false;
    for (const [group, cols] of colWrites) {
      if (group.style.getPropertyValue('grid-template-columns') === cols) continue;
      group.style.setProperty('grid-template-columns', cols, 'important');
      columnsChanged = true;
    }
    for (const [child, wide] of wideWrites) {
      if (child.classList.contains('zm-wide') !== wide) {
        child.classList.toggle('zm-wide',wide);
        columnsChanged = true;
      }
    }
    if (columnsChanged) {
      for (const size of sizes) {
        const [child] = size;
        const gap = parseFloat(getComputedStyle(child.parentElement).getPropertyValue('--layout-gap')) || 16;
        size[1] = Math.max(1, Math.ceil((child.getBoundingClientRect().height + gap + 4) / 4));
      }
    }

    for (const [child, span] of sizes) if (child.style.getPropertyValue('--adaptive-span') !== String(span))
      child.style.setProperty('--adaptive-span', String(span));
    for (const child of observed) if (!current.has(child)) resize.unobserve(child);
    observed.clear();
    for (const child of current) observed.add(child);
  }
  new MutationObserver(()=>queueMicrotask(layout)).observe(document.getElementById('page'), {childList:true, subtree:true});
  new MutationObserver(schedule).observe(document.documentElement, {attributes:true, attributeFilter:['data-block-layout']});
  window.addEventListener('resize', schedule);
  window.addEventListener('sidebar-resize', () => {
    if (frame) cancelAnimationFrame(frame);
    layout();
  });
  window.addEventListener('sidebar-resize-end', schedule);
  window.ZMRefreshAdaptiveLayout = () => { if (frame) cancelAnimationFrame(frame); layout(); };
  document.addEventListener('toggle', schedule, true);
  schedule();
})();

// Morph visible surfaces after a deliberate mode choice, not on resize.
(() => {
  const root = document.documentElement;
  const reduced = matchMedia('(prefers-reduced-motion: reduce)');
  const cards = '.zm-card,.zm-simple-lane,.zm-mini-card,.vpn-tile,.tile';
  const details = 'h2,h3,h4,p,.badge,.btn,.zm-select-control,input:not([type=hidden]),textarea,.switch,summary,.appearance-choice,.monitor-row,.zm-simple-entry,.zm-inspector-result,.mini-val,.mono';
  let active = null;
  let sequence = 0;
  function stop(state) {
    if (active !== state) return;
    state.apply();
    active = null;
    for (const [el, name, group] of state.named) {
      el.style.viewTransitionName = name;
      el.style.viewTransitionClass = group;
      delete el.dataset.zmLayoutSnapshot;
    }
    root.classList.remove('zm-mode-morph');
    root.style.removeProperty('--zm-mode-clip');
  }
  function skip() {
    if (!active) return;
    const state = active;
    state.transition?.skipTransition();
    stop(state);
  }
  reduced.addEventListener?.('change', () => { if (reduced.matches) skip(); });
  window.addEventListener('hashchange', skip);
  document.addEventListener('pointerdown', e => {
    if (e.target.closest?.('[role=separator],#nav a')) skip();
  }, true);
  function protectCrossings(named) {
    const rects = named.filter(([e]) => e.dataset.zmLayoutSnapshot !== 'surface').map(record=>{
      const [el,,,old] = record;
      return {el,old,next:el.getBoundingClientRect()};
    });
    const moved = new Set(rects.filter(({old,next}) => old.width && next.width &&
      (Math.abs(old.left-next.left) > Math.max(55,Math.min(old.width*.45,110)) ||
       Math.abs(old.top-next.top) > Math.max(36,Math.min(old.height*.45,85)))).map(x=>x.el));
    const mix = (a,b,t)=>a+(b-a)*t;
    const project = ({old:a,next:b},t)=>({
      left:mix(a.left,b.left,t), right:mix(a.right,b.right,t),
      top:mix(a.top,b.top,t), bottom:mix(a.bottom,b.bottom,t)
    });
    const overlap = (a,b)=>Math.min(a.right,b.right)-Math.max(a.left,b.left)>5 &&
      Math.min(a.bottom,b.bottom)-Math.max(a.top,b.top)>5;
    for (let i=0;i<rects.length;i++) {
      const a=rects[i];
      if (!a.old.width || !a.next.width) continue;
      for(let j=i+1;j<rects.length;j++){
        const b=rects[j];
        if(!b.old.width || !b.next.width || a.el.contains(b.el) || b.el.contains(a.el)) continue;
        if(a.el.dataset.zmLayoutSnapshot!=='card' && b.el.dataset.zmLayoutSnapshot!=='card' && a.el.parentElement!==b.el.parentElement) continue;
        if(overlap(a.old,b.old) || overlap(a.next,b.next)) continue;
        if([.2,.4,.6,.8].some(t=>overlap(project(a,t),project(b,t)))) {
          moved.add(a.el); moved.add(b.el);
        }
      }
    }
    // Keep siblings in a reflowing tile grid in the same phase. Otherwise
    // a resizing neighbour can enter the bounds of a tile still fading out.
    const reflowGroups = new Set(rects.filter(({el}) =>
      moved.has(el) && el.dataset.zmLayoutSnapshot==='card').map(({el})=>el.parentElement));
    for (const {el} of rects) if (el.dataset.zmLayoutSnapshot==='card' &&
      reflowGroups.has(el.parentElement)) moved.add(el);
    for (const {el} of rects) {
      for (let p=el;p && p!==document.getElementById('page');p=p.parentElement) {
        if (!moved.has(p)) continue;
        el.style.viewTransitionClass += ' zm-morph-relocate';
        break;
      }
    }
  }


  window.ZMAnimateBlockLayout = update => {
    skip();
    const page = document.getElementById('page'), main = page?.closest('.zm-main');
    const sync = () => {
      update();
      window.ZMRefreshAdaptiveLayout?.();
    };
    if (!main || document.hidden || reduced.matches ||
        typeof document.startViewTransition !== 'function' ||
        root.classList.contains('sidebar-resizing') || root.classList.contains('sidebar-release-snapshot')) {
      sync();
      return;
    }
    const clip = main.getBoundingClientRect();
    const near = el => {
      const r = el.getBoundingClientRect();
      return r.width > 0 && r.height > 0 && r.bottom > clip.top && r.top < clip.bottom &&
        r.right > clip.left && r.left < clip.right;
    };
    const seenCards = new Set([...page.querySelectorAll(cards)].filter(near).slice(0, 24));
    const elements = [...page.querySelectorAll(details)].filter(el => near(el) ||
      (!el.getClientRects().length && seenCards.has(el.closest(cards)) && el.matches('.badge,.btn')));
    const named = [];
    const scope = ++sequence;
    const tag = (el, kind) => {
      if (el.dataset.zmLayoutSnapshot || el.style.viewTransitionName) return;
      named.push([el, el.style.viewTransitionName, el.style.viewTransitionClass, el.getBoundingClientRect()]);
      el.style.viewTransitionName = 'zm-layout-' + kind + '-' + scope + '-' + named.length;
      el.style.viewTransitionClass = 'zm-morph-' + kind;
      el.dataset.zmLayoutSnapshot = kind;
    };
    for (const card of seenCards) tag(card, 'card');
    for (const el of elements.slice(0, 56)) tag(el, 'detail');
    if (!named.length) { sync(); return; }
    tag(page, 'surface');
    const state = { named, applied:false, apply() {
      if (this.applied) return;
      this.applied = true;
      sync();
      protectCrossings(named);
    }};
    active = state;
    root.style.setProperty('--zm-mode-clip','inset('+[clip.top,innerWidth-clip.right,innerHeight-clip.bottom,clip.left].map(v=>Math.max(0,v)+'px').join(' ')+')');
    root.classList.add('zm-mode-morph');
    try {
      state.transition = document.startViewTransition(() => state.apply());
      state.transition.ready.catch(() => {});
      state.transition.finished.then(() => stop(state), () => stop(state));
    } catch (_) {
      stop(state);
    }
  };
})();



// Unified motion: details close, tab indicator, list removal.
(() => {
  const reduced = () => matchMedia('(prefers-reduced-motion: reduce)').matches;
  window.ZMAnimateRemove = (el, done) => {
    if (!el || !el.isConnected) { done && done(); return; }
    if (reduced()) { el.remove(); done && done(); return; }
    el.classList.add('zm-removing');
    const h = el.getBoundingClientRect().height;
    el.style.height = h + 'px'; el.style.overflow = 'hidden';
    requestAnimationFrame(() => { el.style.height = '0px'; el.style.opacity = '0'; el.style.marginTop = '0'; el.style.marginBottom = '0'; el.style.paddingTop = '0'; el.style.paddingBottom = '0'; });
    setTimeout(() => { el.remove(); done && done(); }, 240);
  };
  // Details use native CSS motion. Server groups keep their own clipped animation.
  function placeIndicators() {
    document.querySelectorAll('#page .tabs').forEach(bar => {
      let ind = bar.querySelector(':scope > .tabs-indicator');
      if (!ind) { ind = document.createElement('span'); ind.className = 'tabs-indicator'; bar.append(ind); }
      const on = bar.querySelector('button.on');
      if (!on) { ind.style.opacity = '0'; return; }
      const br = bar.getBoundingClientRect(), r = on.getBoundingClientRect();
      ind.style.opacity = '1';
      ind.style.width = r.width + 'px';
      ind.style.transform = 'translateX(' + (r.left - br.left + bar.scrollLeft) + 'px)';
    });
  }
  window.ZMPlaceTabIndicators = placeIndicators;
  new MutationObserver(() => requestAnimationFrame(placeIndicators))
    .observe(document.getElementById('page'), {childList:true, subtree:true});
  window.addEventListener('resize', () => requestAnimationFrame(placeIndicators));
  requestAnimationFrame(placeIndicators);
})();
