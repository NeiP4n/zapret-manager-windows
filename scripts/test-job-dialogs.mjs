import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { test } from 'node:test';
import vm from 'node:vm';

const core = readFileSync(fileURLToPath(new URL('../internal/web/ui/core.js', import.meta.url)), 'utf8');
assert.ok(core.includes('const mode = opts.mode || \'auto\';'), 'jobs default to auto-close after success in both modes');
assert.ok(core.includes('this.queuedJobDialog(r.job'), 'concurrent jobs queue their completion dialogs');
assert.ok(core.includes("if (mode === 'auto' && !r.state.failed && !action)"), 'failed jobs and required follow-up actions stay visible');
// Exercise the actual dialog implementation rather than the spelling of
// the condition. No real API, DOM, timers or platform operations are used.
const settle = () => new Promise(resolve => setImmediate(resolve));

function fixture(terminal, { running = false, offline = false } = {}) {
  terminal = { exists: true, ...terminal };
  const timers = [];
  let nextTimer = 1;
  const calls = [];
  const modals = [];
  let closed = 0;
  let click;
  const nodes = new Map();
  const context = vm.createContext({
    ZMTheme: { initial: 'dark', server: 'dark' },
    document: { getElementById: () => ({ contains: () => true }) },
    setTimeout: fn => { const id=nextTimer++; timers.push({id,fn}); return id; },
    clearTimeout: id => { const i=timers.findIndex(t=>t.id===id); if(i>=0)timers.splice(i,1); },
  });
  vm.runInContext(core, context, { filename: 'core.js' });
  const zm = vm.runInContext('ZM', context);
  zm.api = async (cmd, args) => {
    calls.push(cmd);
    assert.equal(args.job, 'example');
    if (cmd === 'job_status') {
      if (offline) { offline = false; throw new Error('offline'); }
      if (running) { running = false; return { running: true }; }
      return { exists: true, ...terminal };
    }
    assert.equal(cmd, 'log_tail');
    return { lines: [], state: { exists: true, ...terminal } };
  };
  zm.modal = html => {
    modals.push(html);
    return {
      querySelector(selector) {
        if (!nodes.has(selector)) nodes.set(selector, {
          style: {}, disabled: false, focus() {}, insertAdjacentHTML() {},
        });
        return nodes.get(selector);
      },
      addEventListener(event, callback) {
        assert.equal(event, 'click');
        click = callback;
      },
    };
  };
  zm.closeModal = () => { closed++; };
  return {
    zm, timers, calls, modals, nodes,
    get closed() { return closed; },
    async nextPoll() {
      assert.ok(timers.length, 'expected a scheduled poll');
      await timers.shift().fn();
      await settle();
    },
    async close() {
      assert.equal(typeof click, 'function');
      await click({ target: { dataset: { x: 'close' } } });
    },
  };
}

test('replacing a running job dialog releases the queue', async () => {
  const f = fixture({ running: true });
  f.zm.api = async () => ({ lines: [], state: { exists: true, running: true } });
  const result = f.zm.jobDialog('example', 'Test job', 'modal');
  await settle();
  assert.equal(f.timers.length, 1, 'running job schedules a poll');
  f.zm.modalCancel();
  assert.equal(await result, null, 'replaced dialog settles without cancelling the job');
  assert.equal(f.timers.length, 0, 'replacement clears its pending poll');
});

test('missing job is reported as an error instead of being called successful', async () => {
  const f = fixture({ running: false });
  f.zm.api = async () => ({ lines: [], state: { exists: false, running: false } });
  const result = f.zm.jobDialog('example', 'Test job', 'modal');
  await settle();
  assert.equal(f.nodes.get('[data-x=close]').disabled, false);
  await f.close();
  const terminal = await result;
  assert.equal(terminal.failed, true);
  assert.match(terminal.error, /недоступна/);
});

// Quiet/silent policy lives in ZM.call: it decides whether a terminal job
// needs a follow-up dialog. Exercise that public path, not jobDialog alone.
function callFixture(terminal) {
  const timers = [], calls = [], modals = [], nodes = new Map(), toasts = [];
  let closed = 0, click;
  const context = vm.createContext({
    ZMTheme: { initial: 'dark', server: 'dark' },
    document: { getElementById: () => ({ contains: () => true }), querySelector: () => null },
    setTimeout: (fn) => { const id = timers.length + 1; timers.push({ id, fn }); return id; },
    clearTimeout: (id) => { const i = timers.findIndex(t => t.id === id); if (i >= 0) timers.splice(i, 1); },
  });
  vm.runInContext(core, context, { filename: 'core.js' });
  const zm = vm.runInContext('ZM', context);
  zm.cur = 'test';
  zm.pollDash = async () => {};
  zm.toast = (msg, kind) => { toasts.push({ msg, kind }); };
  zm.api = async (cmd, args) => {
    calls.push(cmd);
    if (cmd === 'start') return { job: 'example' };
    assert.equal(args.job, 'example');
    if (cmd === 'job_status') return { exists: true, ...terminal };
    if (cmd === 'log_tail') return { lines: [], state: { exists: true, ...terminal } };
    throw new Error('unexpected command ' + cmd);
  };
  zm.modal = html => {
    modals.push(html);
    return {
      querySelector(selector) {
        if (!nodes.has(selector)) nodes.set(selector, {
          style: {}, disabled: false, focus() {}, insertAdjacentHTML() {}, scrollTop: 0, scrollHeight: 0,
        });
        return nodes.get(selector);
      },
      addEventListener(event, callback) { assert.equal(event, 'click'); click = callback; },
    };
  };
  zm.closeModal = () => { closed++; };
  return {
    zm, timers, calls, modals, nodes, toasts,
    get closed() { return closed; },
    async close() {
      assert.equal(typeof click, 'function');
      await click({ target: { dataset: { x: 'close' } } });
    },
  };
}

for (const mode of ['quiet', 'silent']) {
  for (const [label, terminal] of [
    ['success', { exists: true, running: false, failed: false }],
    ['failure', { exists: true, running: false, failed: true, error: 'test failure' }],
    ['follow-up', { exists: true, running: false, failed: false, action: 'defender:zapret' }],
  ]) {
    test(mode + ': ' + label, async () => {
      const f = callFixture(terminal);
      const result = await f.zm.call('start', {}, {
        mode, title: 'Test job', feedback: false, reload: false,
      });
      await settle();
      await settle();
      const shouldOpen = mode === 'quiet' && label !== 'success';
      assert.equal(f.modals.length, shouldOpen ? 1 : 0);
      if (shouldOpen) {
        assert.equal(f.nodes.get('[data-x=close]').disabled, false);
        if (label === 'follow-up') {
          assert.equal(f.nodes.get('[data-x=defallow]').style.display, '');
        }
        await f.close();
      }
      if (label === 'failure') assert.equal(result, null, 'failed call reports no success');
      else assert.deepEqual(result, { job: 'example' });
      assert.equal(f.closed, shouldOpen ? 1 : 0);
      assert.equal(f.timers.length, 0, 'terminal job stops polling');
      assert.deepEqual(f.calls, shouldOpen
        ? ['start', 'job_status', 'log_tail']
        : ['start', 'job_status']);
      if (mode === 'silent' && label === 'failure') {
        assert.ok(f.toasts.some(t => t.kind === 'err' && /test failure/.test(t.msg)), 'silent failure still reports an error toast');
      }
    });
  }
}
