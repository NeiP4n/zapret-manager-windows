'use strict';
// Run with node --test tools/ui-theme.test.cjs (no dependencies).
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const ui = path.join(__dirname, '../internal/web/ui');

function panel(marker, stored) {
  const attrs = new Map(marker ? [['data-theme', marker]] : []);
  const elements = new Map();
  const element = id => {
    const e = { value: '', disabled: false, dataset: {}, innerHTML: '', textContent: '' };
    elements.set(id, e);
    return e;
  };
  for (const id of ['themeBtn', 'skin', 'topJobs', 'ver', 'systemThemeArt', 'systemStylePresetRows']) element(id);
  const local = new Map(stored ? [['zm-theme', stored]] : []);
  const ctx = vm.createContext({
    document: {
      documentElement: {
        getAttribute: k => attrs.get(k) ?? null,
        setAttribute: (k, v) => attrs.set(k, v),
        removeAttribute: k => attrs.delete(k)
      },
      getElementById: id => elements.get(id) || null
    },
    localStorage: { getItem: k => local.get(k) ?? null, setItem: (k, v) => local.set(k, v) },
    console
  });
  for (const f of ['theme.js', 'core.js', 'p_sys.js']) vm.runInContext(fs.readFileSync(path.join(ui, f), 'utf8'), ctx);
  const zm = vm.runInContext('ZM', ctx);
  zm.nav = () => {};
  zm.toast = () => {};
  zm.selfChecked = true;
  zm.cur = 'system';
  return { zm, attrs, elements, element };
}

test('server theme wins on empty or stale browser storage', () => {
  for (const stored of [undefined, 'dark', 'light', 'auto']) {
    const p = panel('auto', stored);
    assert.equal(p.zm.theme, 'auto');
    assert.equal(p.attrs.has('data-theme'), false);
  }
  assert.equal(panel(undefined, 'auto').zm.theme, 'dark');
  assert.equal(panel('dark', 'auto').zm.theme, 'dark');
  assert.equal(panel('light', 'dark').zm.theme, 'light');
});

test('both selectors stay disabled during a write, including a new render', async () => {
  const { zm, elements, element } = panel('dark');
  let finish;
  let calls = 0;
  zm.api = cmd => {
    if (cmd === 'ui_theme_set') { calls++; return new Promise(r => { finish = r; }); }
    return Promise.resolve({ items: [] });
  };
  const save = zm.selectTheme('auto');
  assert.equal(elements.get('themeBtn').disabled, true);
  assert.equal(elements.get('skin').disabled, true);
  const rerendered = element('skin');
  zm.pages.system.mounted();
  assert.equal(rerendered.disabled, true);
  assert.equal(await zm.selectTheme('light'), false);
  assert.equal(calls, 1);
  finish(null);
  assert.equal(await save, true);
  assert.equal(zm.theme, 'auto');
  assert.equal(elements.get('themeBtn').disabled, false);
  assert.equal(rerendered.disabled, false);
  zm.api = () => Promise.reject(new Error('save failed'));
  assert.equal(await zm.selectTheme('light'), false);
  assert.equal(zm.theme, 'auto');
  assert.equal(rerendered.disabled, false);
});

test('server poll updates system art and discards stale art requests', async () => {
  const { zm, elements } = panel('dark');
  let server = 'ultrakill';
  let finishArt;
  zm.api = cmd => {
    if (cmd === 'status') return Promise.resolve({ theme: server, sys: { version: 'test' }, jobs: [] });
    if (cmd === 'skin_list') return new Promise(r => { finishArt = r; });
    return Promise.resolve({ items: [] });
  };
  await zm.pollDash();
  assert.equal(zm.theme, 'ultrakill');
  assert.equal(elements.get('skin').value, 'ultrakill');
  server = 'auto';
  await zm.pollDash();
  assert.equal(zm.theme, 'auto');
  finishArt({ slots: [{ id: 'bg' }], have: {} });
  await new Promise(r => setImmediate(r));
  assert.equal(elements.get('systemThemeArt').innerHTML, '');
  server = 'ultrakill';
  await zm.pollDash();
  finishArt({ slots: [{ id: 'bg' }], have: {} });
  await new Promise(r => setImmediate(r));
  assert.match(elements.get('systemThemeArt').innerHTML, /Арты ULTRAKILL/);
  server = 'light';
  await zm.pollDash();
  assert.equal(elements.get('systemThemeArt').innerHTML, '');
  assert.equal(elements.get('skin').value, 'light');
});

test('terminal async Conflict from either appearance job forces resync and is not silent', () => {
  const { zm, elements } = panel('dark');
  zm.appearanceRevision = '3';
  let polls = 0, renders = 0;
  const toasts = [];
  zm.pollDash = () => { polls++; return Promise.resolve(); };
  zm.refresh = () => { renders++; };
  zm.toast = (msg, kind) => { toasts.push([msg, kind]); };
  const conflict = { revision: '4', theme: 'light', skin: 'light', active: '' };
  zm.processAppearanceJobConflict('style_preset_apply', { failed: true, conflict });
  assert.equal(zm.appearanceRevision, '4');
  assert.equal(zm.theme, 'light');
  assert.equal(elements.get('themeBtn').value, 'light');
  assert.equal(polls, 1);
  assert.equal(renders, 1);
  assert.match(toasts[0][0], /Conflict/);
  assert.equal(toasts[0][1], 'err');
  zm.processAppearanceJobConflict('style_preset_apply', { failed: true, conflict });
  assert.equal(renders, 1, 'same terminal conflict should not refresh twice');
  zm.processAppearanceJobConflict('backup_restore', {
    failed: true, conflict: { revision: '5', theme: 'auto', skin: 'auto', active: '' }
  });
  assert.equal(zm.theme, 'auto');
  assert.equal(zm.appearanceRevision, '5');
  assert.equal(polls, 2);
  assert.equal(renders, 2);
});
