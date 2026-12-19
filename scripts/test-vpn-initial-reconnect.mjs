import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import vm from 'node:vm';

const source = name => readFileSync(new URL('../internal/web/ui/' + name, import.meta.url), 'utf8');
const flush = () => new Promise(resolve => setImmediate(resolve));

function fixture(mode) {
  const elements = {
    page: { innerHTML: '', querySelector: () => null },
    topJobs: {}, ver: {},
  };
  const calls = [];
  let vpnOffline = true, statusOffline = false;
  const context = vm.createContext({
    ZMTheme: { initial: 'dark', server: 'dark', valid: () => false },
    rtActs: {}, explainCard: () => '', serversCard: () => '',
    document: {
      hidden: false, body: { classList: { toggle() {} } },
      getElementById: id => elements[id] || null,
    },
  });
  context.window = context;
  for (const name of ['core.js', 'route_presets.js', 'mini.js', 'p_simple.js', 'p_vpn.js']) {
    vm.runInContext(source(name), context);
  }
  const zm = vm.runInContext('ZM', context);
  zm.cur = 'vpn';
  zm.uiMode = mode;
  zm.selfChecked = true;
  zm.nav = () => {};
  zm.api = async cmd => {
    calls.push(cmd);
    if (cmd === 'status') {
      if (statusOffline) throw new Error('offline');
      return { ui_mode: mode, sys: { version: 'test' } };
    }
    assert.equal(cmd, 'vpn_status', 'recovery may only read status');
    if (vpnOffline) throw new Error('vpn_status offline');
    return { installed: true, enabled: false, running: false, subs: [], nodes: [] };
  };
  return { zm, calls, elements,
    online: () => { vpnOffline = false; },
    statusOffline: value => { statusOffline = value; } };
}

for (const mode of ['advanced', 'simple']) {
  test(mode + ': failed first render recovers on successful status polling', async () => {
    const f = fixture(mode);
    await f.zm.render();
    assert.match(f.elements.page.innerHTML, /Ошибка/);
    f.statusOffline(true);
    await f.zm.pollDash();
    await flush();
    assert.deepEqual(f.calls, ['vpn_status', 'status']);
    f.statusOffline(false);
    await f.zm.pollDash(); // service is reachable; VPN status is not yet ready
    await flush();
    assert.deepEqual(f.calls, ['vpn_status', 'status', 'status', 'vpn_status']);
    assert.match(f.elements.page.innerHTML, /Ошибка/);
    f.online();
    await f.zm.pollDash();
    await flush();
    assert.match(f.elements.page.innerHTML, /VPN выключен/);
    assert.match(f.elements.page.innerHTML, /vpnOnOff/);
    assert.equal(f.zm.pages.vpn.st.enabled, false);
    const count = f.calls.filter(cmd => cmd === 'vpn_status').length;
    await f.zm.pollDash();
    await flush();
    assert.equal(f.calls.filter(cmd => cmd === 'vpn_status').length, count);
  });
}

test('VPN recovery does not overwrite another page after navigation', async () => {
  const f = fixture('advanced');
  await f.zm.render();
  let rejectStatus;
  const api = f.zm.api;
  f.zm.api = cmd => cmd === 'vpn_status'
    ? new Promise((resolve, reject) => { rejectStatus = reject; })
    : api(cmd);
  await f.zm.pollDash();
  await flush();
  assert.equal(typeof rejectStatus, 'function');
  f.zm.cur = 'dash';
  f.elements.page.innerHTML = 'dashboard';
  rejectStatus(new Error('offline'));
  await flush();
  assert.equal(f.elements.page.innerHTML, 'dashboard');
});
