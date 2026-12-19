'use strict';
// Micro-card library (XS 80-120px, S 120-200px, M 200-300px tall) for
// filling masonry voids with useful, real data only: status, metric,
// sparkline of measured values, component health, recent events and
// quick actions. No invented numbers: missing data renders as an honest
// empty state. Cards marked optional are hidden in compact block layout,
// occupy voids in adaptive, and render fully in stretch.
const ZMMini = (() => {
  const wrap = (size, optional, cls, inner) =>
    `<section class="zm-card zm-mini zm-mini-${size || 's'}${cls ? ' ' + cls : ''}"${optional ? ' data-mini-optional="1"' : ''}>${inner}</section>`;
  const head = (title, right) =>
    `<div class="zm-mini-head"><span class="zm-mini-title">${esc(title)}</span>${right || ''}</div>`;
  const dot = state => `<span class="dot ${state || 'off'}"></span>`;

  // MiniStatus: one state, one value.
  function status(o) {
    const body = `${head(o.title, dot(o.state))}
      <div class="zm-mini-value">${esc(o.value ?? 'нет данных')}</div>
      ${o.sub ? `<p class="zm-mini-sub">${esc(o.sub)}</p>` : ''}`;
    return wrap(o.size || 'xs', o.optional, '', o.href ? `<a class="zm-mini-link" href="${esc(o.href)}">${body}</a>` : body);
  }

  // MiniMetric: a number, optionally with a real proportion bar.
  function metric(o) {
    const bar = typeof o.bar === 'number' && isFinite(o.bar)
      ? `<div class="bar ${o.bar > 85 ? 'hi' : o.bar > 60 ? 'mid' : ''}"><i style="width:${Math.max(0, Math.min(100, o.bar))}%"></i></div>` : '';
    return wrap(o.size || 'xs', o.optional, '', `${head(o.title)}
      <div class="zm-mini-value">${esc(o.value ?? 'нет данных')}</div>${bar}
      ${o.sub ? `<p class="zm-mini-sub">${esc(o.sub)}</p>` : ''}`);
  }

  // Sparkline: only measured values; fewer than two points is stated, not drawn.
  function sparkline(o) {
    const values = (o.values || []).filter(v => typeof v === 'number' && isFinite(v));
    let chart;
    if (values.length < 2) {
      chart = '<p class="zm-mini-sub">Данных пока мало — график появится после нескольких измерений.</p>';
    } else {
      const min = Math.min(...values), max = Math.max(...values), span = max - min || 1;
      const pts = values.map((v, i) =>
        `${(i * 100 / (values.length - 1)).toFixed(1)},${(30 - (v - min) * 26 / span).toFixed(1)}`).join(' ');
      chart = `<svg class="zm-mini-spark" viewBox="0 0 100 32" preserveAspectRatio="none" aria-hidden="true"><polyline points="${pts}"/></svg>
        <p class="zm-mini-sub">сейчас ${esc(values[values.length - 1])}${esc(o.unit || '')} · мин ${esc(min)} · макс ${esc(max)} · точек ${values.length}</p>`;
    }
    return wrap(o.size || 's', o.optional, '', `${head(o.title)}${chart}`);
  }

  // HealthSummary: component states in one glance.
  function health(o) {
    const items = o.items || [];
    const rows = items.map(i => {
      const inner = `${dot(i.state)}<span class="zm-mini-health-label">${esc(i.label)}</span><span class="zm-mini-health-sub">${esc(i.sub || '')}</span>`;
      return i.href ? `<a class="zm-mini-health-row" href="${esc(i.href)}">${inner}</a>` : `<div class="zm-mini-health-row">${inner}</div>`;
    }).join('');
    return wrap(o.size || 'm', o.optional, '', `${head(o.title || 'Состояние компонентов')}
      <div class="zm-mini-health">${rows || '<p class="zm-mini-sub">Компонентов пока нет.</p>'}</div>`);
  }

  // RecentEvents: last real journal entries, or an honest empty state.
  function events(o) {
    const items = (o.items || []).slice(0, o.limit || 5);
    const rows = items.map(e =>
      `<div class="zm-mini-event"><span class="zm-mini-event-time">${esc(e.time || '')}</span><span>${esc(e.text || '')}</span></div>`).join('');
    return wrap(o.size || 'm', o.optional, '', `${head(o.title || 'Последние события')}
      ${rows || `<p class="zm-mini-sub">${esc(o.empty || 'Событий пока нет.')}</p>`}`);
  }

  // QuickActions: real navigation shortcuts, not duplicate controls.
  function actions(o) {
    const links = (o.links || []).map(l =>
      `<a class="zm-mini-action" href="${esc(l.href)}"><b>${esc(l.label)}</b>${l.sub ? `<span>${esc(l.sub)}</span>` : ''}</a>`).join('');
    return wrap(o.size || 's', o.optional, '', `${head(o.title || 'Быстрые переходы')}
      <div class="zm-mini-actions">${links}</div>`);
  }

  // Hint: one useful explanation with an optional way onward.
  function hint(o) {
    return wrap(o.size || 's', o.optional, 'zm-mini-hint', `${head(o.title || 'Подсказка')}
      <p class="zm-mini-sub zm-mini-hint-text">${esc(o.text || '')}</p>
      ${o.href ? `<a class="btn sm" href="${esc(o.href)}">${esc(o.label || 'Открыть')}</a>` : ''}`);
  }

  // A row of micro-cards that joins the page masonry as one logical group.
  const grid = cards => `<div class="zm-mini-grid">${cards.filter(Boolean).join('')}</div>`;

  return { status, metric, sparkline, health, events, actions, hint, grid };
})();
