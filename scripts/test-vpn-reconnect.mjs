import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import vm from 'node:vm';

const source = name => readFileSync(new URL('../internal/web/ui/' + name, import.meta.url), 'utf8');

function fixture() {
  const elements = Object.fromEntries(['vpnTop', 'vpnMode', 'vpnSubs', 'vpnNodes', 'vpnBuckets', 'topJobs', 'ver',
    '[data-vpn-status-copy]', '[data-vpn-status-badge]', '[data-vpn-server-name]', '[data-vpn-reconnect]', '[data-vpn-server-hint]', '[data-vpn-status-notices]'
  ].map(id => [id, { innerHTML: id === 'vpnBuckets' ? 'unsaved editor' : 'old', hidden: false, contains: () => false }]));
  const calls = [];
  let vpnOffline = true, statusOffline = false;
  const before = { installed: true, enabled: true, running: false, subs: [], nodes: [] };
  const after = { ...before, enabled: false };
  const context = vm.createContext({
    ZMTheme: { initial: 'dark', server: 'dark', valid: () => false },
    rtActs: {},
    document: { hidden: false, activeElement: null, getElementById: id => elements[id] || null, querySelector: sel => elements[sel] || null },
  });
  vm.runInContext(source('core.js'), context);
  vm.runInContext(source('p_vpn.js'), context);
  const zm = vm.runInContext('ZM', context);
  const page = zm.pages.vpn;
  zm.cur = 'vpn';
  zm.uiMode = 'advanced';
  zm.selfChecked = true;
  zm.nav = () => {};
  zm.api = async cmd => {
    calls.push(cmd);
    if (cmd === 'status') {
      if (statusOffline) throw new Error('offline');
      return { ui_mode: 'advanced', sys: { version: 'test' } };
    }
    assert.equal(cmd, 'vpn_status', 'recovery may only read status');
    if (vpnOffline) throw new Error('vpn_status offline');
    return after;
  };
  page.st = before;
  vm.runInContext('vpnBkDirty = true', context);
  return { zm, page, before, after, calls, elements,
    online: () => { vpnOffline = false; },
    statusOffline: value => { statusOffline = value; } };
}

const flush = () => new Promise(resolve => setImmediate(resolve));

test('VPN update retains last successful state and retries after a temporary API failure', async () => {
  const f = fixture();
  await f.page.update();
  assert.equal(f.page.st, f.before);
  f.online();
  await f.page.update();
  assert.equal(f.page.st, f.after);
  assert.deepEqual(f.calls, ['vpn_status', 'vpn_status']);
  assert.match(f.elements['[data-vpn-status-copy]'].innerHTML, /VPN выключен/);
  assert.equal(f.elements.vpnBuckets.innerHTML, 'unsaved editor');
});

test('dashboard recovery retries VPN status, preserves editor, then stops extra requests', async () => {
  const f = fixture();
  await f.page.update();
  f.statusOffline(true);
  await f.zm.pollDash();
  await flush();
  assert.deepEqual(f.calls, ['vpn_status', 'status']);
  f.statusOffline(false);
  await f.zm.pollDash(); // service responds, but vpn_status still fails
  await flush();
  assert.deepEqual(f.calls, ['vpn_status', 'status', 'status', 'vpn_status']);
  assert.equal(f.page.st, f.before);
  f.online();
  await f.zm.pollDash();
  await flush();
  assert.equal(f.page.st, f.after);
  assert.match(f.elements['[data-vpn-status-copy]'].innerHTML, /VPN выключен/);
  assert.equal(f.elements.vpnBuckets.innerHTML, 'unsaved editor');
  const count = f.calls.filter(cmd => cmd === 'vpn_status').length;
  await f.zm.pollDash();
  await flush();
  assert.equal(f.calls.filter(cmd => cmd === 'vpn_status').length, count);
});
