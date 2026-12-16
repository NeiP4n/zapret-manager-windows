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
  const retry = { hidden: true, addEventListener() {} };
  const message = { textContent: '' };
  const screen = { classList: { contains() { return false; }, add() {} }, remove() {} };
  const elements = { 'startup-retry': retry, 'startup-message': message, 'startup-screen': screen };
  const timers = new Map();
  let next = 0;
  const ZM = { dash: null, async go() {} };
  const context = vm.createContext({
    ZM, performance: { now: () => elapsed }, document: { getElementById: id => elements[id] },
    location: { reload() {}, hash: '' }, matchMedia: () => ({ matches: true }),
    setTimeout(fn, delay) { const id = ++next; timers.set(id, { fn, delay }); return id; },
    clearTimeout(id) { timers.delete(id); },
  });
  vm.runInContext(section, context);
  const startup = vm.runInContext('ZMStartup', context);
  startup.start();
  return { ZM, startup, retry, message, timers };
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
