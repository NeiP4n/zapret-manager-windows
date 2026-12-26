import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { test } from 'node:test';
import vm from 'node:vm';

const coreSrc = readFileSync(fileURLToPath(new URL('../internal/web/ui/core.js', import.meta.url)), 'utf8');
const zapretSrc = readFileSync(fileURLToPath(new URL('../internal/web/ui/p_zapret.js', import.meta.url)), 'utf8');
const settle = () => new Promise(resolve => setImmediate(resolve));

function dialogFixture() {
  const timers = [];
  let nextTimer = 1;
  const nodes = new Map();
  const toasts = [];
  const modals = [];
  let click;
  let closed = 0;
  let cancelResult = { ok: true };
  const context = vm.createContext({
    ZMTheme: { initial: 'dark', server: 'dark' },
    document: { getElementById: () => ({ contains: () => true }) },
    setTimeout: fn => { const id = nextTimer++; timers.push({ id, fn }); return id; },
    clearTimeout: id => { const i = timers.findIndex(t => t.id === id); if (i >= 0) timers.splice(i, 1); },
  });
  vm.runInContext(coreSrc, context, { filename: 'core.js' });
  const zm = vm.runInContext('ZM', context);
  zm.api = async cmd => {
    if (cmd === 'jobs_cancel') {
      if (cancelResult instanceof Error) throw cancelResult;
      return cancelResult;
    }
    if (cmd === 'job_status') return { exists: true, running: true };
    return { lines: [], state: { exists: true, running: true } };
  };
  zm.modal = html => {
    modals.push(html);
    return {
      querySelector(selector) {
        if (!nodes.has(selector)) nodes.set(selector, {
          style: {}, dataset: {}, disabled: false, focus() {},
          insertAdjacentHTML() {}, scrollTop: 0, scrollHeight: 0,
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
    zm, timers, nodes, modals, toasts,
    get closed() { return closed; },
    async click(x) { await click({ target: { dataset: { x } } }); await settle(); },
    async cancelError() { cancelResult = new Error('сеть недоступна'); },
  };
}

test('job dialog close works while the job is still running', async () => {
  const f = dialogFixture();
  assert.ok(!f.modals.length);
  const result = f.zm.jobDialog('strategy_test', 'Тест стратегий', 'auto');
  await settle();
  assert.ok(f.modals[0].includes('data-x="close"'), 'close button exists');
  assert.ok(!f.modals[0].includes('data-x="close" disabled'), 'close button is never disabled');
  assert.equal(f.timers.length, 1, 'running job schedules a poll');
  await f.click('close');
  assert.equal(await result, null, 'closing a running dialog settles it');
  assert.equal(f.closed, 1, 'modal closed');
  assert.equal(f.timers.length, 0, 'closing stops polling the abandoned dialog');
});

test('cancel failure re-enables the button and keeps the dialog usable', async () => {
  const f = dialogFixture();
  await f.cancelError();
  const result = f.zm.jobDialog('strategy_test', 'Тест стратегий', 'auto');
  await settle();
  await f.click('cancel');
  const cancelBtn = f.nodes.get('[data-x=cancel]');
  assert.equal(cancelBtn.disabled, false, 'cancel button is enabled again after a failed request');
  assert.equal(f.closed, 0, 'dialog stays open');
  await f.click('close');
  assert.equal(await result, null);
  assert.equal(f.closed, 1);
  assert.equal(f.timers.length, 0);
});

test('a failed refresh keeps the working page and shows a toast instead of replacing it', async () => {
  const toasts = [];
  let pageEl;
  const context = vm.createContext({
    ZMTheme: { initial: 'dark', server: 'dark' },
    document: {
      body: { classList: { toggle() {} } },
      getElementById: id => id === 'page' ? pageEl : { contains: () => true },
    },
    setTimeout, clearTimeout,
  });
  vm.runInContext(coreSrc, context, { filename: 'core.js' });
  const zm = vm.runInContext('ZM', context);
  zm.toast = (msg, kind) => toasts.push({ msg, kind });
  zm.cur = 'zapret';
  zm.navigationEpoch = 1;
  zm.pages = { zapret: { render: async () => { throw new Error('контрольный тест не завершён: context canceled'); } } };
  pageEl = {
    dataset: { page: 'zapret' },
    children: [{}],
    innerHTML: '<div class="zm-card">рабочая страница</div>',
    classList: { add() {}, remove() {} },
    querySelector: () => null,
    addEventListener() {},
  };
  const rendered = await zm.render();
  assert.equal(rendered, false);
  assert.equal(pageEl.innerHTML, '<div class="zm-card">рабочая страница</div>', 'working page is preserved');
  assert.equal(toasts.length, 1, 'error is shown as a toast');
  assert.equal(toasts[0].kind, 'err');
  assert.match(toasts[0].msg, /context canceled/);
  assert.ok(!coreSrc.includes('el.innerHTML = `<div class="zm-card"><h3>Ошибка</h3>'), 'render no longer swaps the page for the old error card');
});

test('a first page load failure shows a retry card inside the page, not a dead tab', async () => {
  const toasts = [];
  let pageEl;
  let retries = 0;
  const context = vm.createContext({
    ZMTheme: { initial: 'dark', server: 'dark' },
    document: {
      body: { classList: { toggle() {} } },
      getElementById: id => id === 'page' ? pageEl : { contains: () => true },
    },
    setTimeout, clearTimeout,
  });
  vm.runInContext(coreSrc, context, { filename: 'core.js' });
  const zm = vm.runInContext('ZM', context);
  zm.toast = (msg, kind) => toasts.push({ msg, kind });
  zm.cur = 'zapret';
  zm.navigationEpoch = 1;
  zm.pages = { zapret: { render: async () => { throw new Error('служба недоступна'); } } };
  pageEl = {
    dataset: { page: 'zapret' },
    children: [],
    innerHTML: '',
    classList: { add() {}, remove() {} },
    querySelector(selector) {
      if (selector === '.empty') return null;
      if (selector === '[data-render-error]') return pageEl.innerHTML.includes('data-render-error') ? {} : null;
      if (selector === '[data-render-retry]') return { addEventListener() { retries++; } };
      return null;
    },
    addEventListener() {},
  };
  const rendered = await zm.render();
  assert.equal(rendered, true);
  assert.match(pageEl.innerHTML, /data-render-error/);
  assert.match(pageEl.innerHTML, /Повторить/);
  assert.match(pageEl.innerHTML, /служба недоступна/);
  assert.equal(retries, 1, 'retry button is wired');
  assert.equal(toasts.length, 1);
});

test('zapret test UI words the stop as a normal outcome and hides raw cancel text', () => {
  assert.match(zapretSrc, /stopped: 'остановлен пользователем'/, 'autobest journal words a stop');
  assert.match(zapretSrc, /— остановлен пользователем/, 'test results card words a stop');
  assert.match(zapretSrc, /context canceled/i, 'raw cancel text is filtered from stored results');
  assert.match(zapretSrc, /Тест уже остановлен/, 'repeated stop click is harmless');
});
