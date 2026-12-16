'use strict';
// Size grid rows from the actual card heights so short cards do not leave
// a tall empty row beside them. Keep DOM and keyboard order unchanged.
(() => {
  if (!('ResizeObserver' in window)) return;
  const observed = new Set();
  let frame = 0;
  function schedule() {
    if (document.documentElement.classList.contains('sidebar-resizing')) return;
    if (!frame) frame = requestAnimationFrame(layout);
  }
  const resize = new ResizeObserver(schedule);
  function layout() {
    frame = 0;
    if (document.documentElement.classList.contains('sidebar-resizing')) return;
    const groups = document.querySelectorAll('#page, .zm-cards');
    const current = new Set();
    const sizes = [];
    for (const group of groups) {
      if (group.id==='page') {
        const special=['simple','hosts','vpn','zapret'].includes(group.dataset.page);
        group.classList.toggle('masonry-page', !special);
      }
      // Top-level card groups can share the page's grid. Their children are
      // measured as page items, while nested grids retain their own layout.
      if (group.matches('#page.masonry-page > .zm-cards')) continue;
      if (!group.getClientRects().length) continue;
      group.classList.add('adaptive-grid');
      if (getComputedStyle(group).gridAutoRows !== '4px') continue;
      const children = group.matches('#page.masonry-page')
        ? Array.from(group.children).flatMap(child=>child.matches('.zm-cards') ? Array.from(child.children) : [child])
        : Array.from(group.children);
      const gap = parseFloat(getComputedStyle(group).getPropertyValue('--layout-gap')) || 18;
      for (const child of children) {
        if (!(child instanceof HTMLElement) || !child.getClientRects().length) continue;
        current.add(child);
        if (!observed.has(child)) resize.observe(child);
        const height = child.getBoundingClientRect().height;
        const span = Math.max(1, Math.ceil((height + gap) / 4));
        sizes.push([child,span]);
      }
    }
    // Batch writes after measuring to avoid a layout pass for every card.
    for (const [child,span] of sizes) if (child.style.getPropertyValue('--adaptive-span') !== String(span))
      child.style.setProperty('--adaptive-span', String(span));
    for (const child of observed) if (!current.has(child)) resize.unobserve(child);
    observed.clear();
    for (const child of current) observed.add(child);
  }
  new MutationObserver(schedule).observe(document.getElementById('page'), {childList:true, subtree:true});
  new MutationObserver(schedule).observe(document.documentElement, {attributes:true, attributeFilter:['data-block-layout']});
  window.addEventListener('resize', schedule);
  window.addEventListener('sidebar-resize-end', schedule);
  document.addEventListener('toggle', schedule, true);
  schedule();
})();
