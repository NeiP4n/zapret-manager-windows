const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const ui = name => fs.readFileSync(path.join(__dirname, '../ui', name), 'utf8');

function startup(elapsed) {
  const source = ui('enhancements.js');
  const start = source.indexOf('const ZMStartup =');
  const end = source.indexOf('const startupPoll=', start);
  assert.ok(start >= 0 && end > start, 'startup implementation exists');
  const section = source.slice(start, end);
  const listeners = {};
  const retry = { hidden: true, addEventListener(event, handler) { listeners[event] = handler; } };
  const message = { textContent: '' };
  const classes = new Set();
  const screen = { removed: false, classList: { contains(name) { return classes.has(name); }, add(name) { classes.add(name); } }, remove() { this.removed = true; } };
  const elements = { 'startup-retry': retry, 'startup-message': message, 'startup-screen': screen };
  const timers = new Map();
  let next = 0, reloads = 0;
  const ZM = { dash: null, async go() {} };
  const context = vm.createContext({
    ZM, performance: { now: () => elapsed }, document: { getElementById: id => id === 'startup-screen' && screen.removed ? null : elements[id] },
    location: { reload() { reloads++; }, hash: '' }, matchMedia: () => ({ matches: true }),
    setTimeout(fn, delay) { const id = ++next; timers.set(id, { fn, delay }); return id; },
    clearTimeout(id) { timers.delete(id); },
  });
  vm.runInContext(section, context);
  const startup = vm.runInContext('ZMStartup', context);
  startup.start();
  return { ZM, startup, retry, message, screen, timers, clickRetry() { listeners.click(); }, reloadCount() { return reloads; }, fireTimer(id) { const t = timers.get(id); assert.ok(t); timers.delete(id); t.fn(); } };
}

test('retry appears after ten seconds from navigation start', () => {
  const { retry, message, timers } = startup(1200);
  const timer = timers.get(1);
  assert.equal(timer.delay, 8800);
  assert.equal(retry.hidden, true);
  timer.fn();
  assert.equal(retry.hidden, false);
  assert.match(message.textContent, /дольше/);
  assert.equal(startup(11000).timers.get(1).delay, 0);
});

test('successful startup cancels retry and hidden button cannot be displayed by button styles', async () => {
  const { ZM, startup: controller, retry, timers } = startup(100);
  ZM.dash = {};
  await controller.ready(ZM);
  assert.equal(timers.has(1), false);
  assert.equal(retry.hidden, true);
  assert.match(ui('style.css'), /#startup-retry\[hidden\]\s*\{\s*display:none\s*!important/);
});

test('navigation rejection exposes retry and allows a later startup attempt', async () => {
  const { ZM, startup: controller, retry, message, screen, timers } = startup(100);
  let attempts = 0;
  ZM.dash = {};
  ZM.go = async () => {
    attempts++;
    if (attempts === 1) throw new Error('injected navigation rejection');
  };
  await controller.ready(ZM);
  assert.equal(attempts, 1);
  assert.equal(retry.hidden, false);
  assert.match(message.textContent, /Не удалось открыть панель/);
  assert.equal(screen.removed, false);
  assert.equal(timers.size, 0);

  await controller.ready(ZM);
  assert.equal(attempts, 2);
  assert.equal(retry.hidden, true);
  assert.equal(screen.classList.contains('done'), true);
  assert.equal(screen.removed, true);
});

test('pending navigation keeps watchdog and reload retry available; a late success completes once', async () => {
  const { ZM, startup: controller, retry, message, screen, timers, clickRetry, reloadCount, fireTimer } = startup(100);
  let release, attempts = 0;
  ZM.dash = {};
  ZM.go = () => {
    attempts++;
    return new Promise(resolve => { release = resolve; });
  };
  const pending = controller.ready(ZM);
  await controller.ready(ZM);
  assert.equal(attempts, 1);
  assert.equal(timers.has(1), true, 'startup watchdog must remain armed during navigation');
  fireTimer(1);
  assert.equal(retry.hidden, false);
  assert.match(message.textContent, /дольше/);
  assert.equal(screen.removed, false);
  clickRetry();
  assert.equal(reloadCount(), 1);
  release();
  await pending;
  assert.equal(screen.removed, true);
  assert.equal(retry.hidden, true);
  assert.equal(timers.size, 0);
});
