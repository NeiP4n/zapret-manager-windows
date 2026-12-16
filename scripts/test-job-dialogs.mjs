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

for (const mode of ['quiet', 'silent']) {
  for (const [label, terminal] of [
    ['success', { exists: true, running: false, failed: false }],
    ['failure', { exists: true, running: false, failed: true, error: 'test failure' }],
    ['follow-up', { exists: true, running: false, failed: false, action: 'defender:zapret' }],
  ]) {
    test(mode + ': ' + label, async () => {
      const f = fixture(terminal, { running: true, offline: true });
      let resolved = false;
      const result = f.zm.jobDialog('example', 'Test job', mode)
        .then(value => { resolved = true; return value; });

      await settle(); // failed read: no popup, retry
      assert.equal(f.modals.length, 0);
      assert.equal(resolved, false);
      await f.nextPoll(); // running: still no popup
      assert.equal(f.modals.length, 0);
      assert.equal(resolved, false);
      await f.nextPoll(); // terminal

      const shouldOpen = mode === 'quiet' && label !== 'success';
      assert.equal(f.modals.length, shouldOpen ? 1 : 0);
      if (shouldOpen) {
        assert.equal(resolved, false, 'quiet waits for the terminal dialog to close');
        assert.equal(f.nodes.get('[data-x=close]').disabled, false);
        if (label === 'follow-up') {
          assert.equal(f.nodes.get('[data-x=defallow]').style.display, '');
        }
        await f.close();
      } else {
        assert.equal(resolved, true, 'no dialog may block completion');
      }
      assert.deepEqual(await result, terminal);
      assert.equal(f.closed, shouldOpen ? 1 : 0);
      assert.equal(f.timers.length, 0, 'terminal job stops polling');
      assert.deepEqual(f.calls, shouldOpen
        ? ['job_status', 'job_status', 'job_status', 'log_tail']
        : ['job_status', 'job_status', 'job_status']);
    });
  }
}
