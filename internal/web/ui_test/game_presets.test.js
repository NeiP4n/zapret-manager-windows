const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const test = require('node:test');
const vm = require('node:vm');

const context = { window: {} };
vm.runInNewContext(fs.readFileSync(path.join(__dirname, '../ui/route_presets.js'), 'utf8'), context);
const p = context.window.ZMRoutePresets;
const plain = x => JSON.parse(JSON.stringify(x));

test('each bundle belongs to one category and contains valid host names', () => {
  const members = Object.values(p.groups).flatMap(g => Array.from(g.bundles));
  assert.equal(new Set(members).size, members.length);
  assert.deepEqual([...members].sort(), Object.keys(p.bundles).sort());
  for (const [id, b] of Object.entries(p.bundles)) {
    assert.equal(b.id, id);
    assert.ok(p.groups[b.category].bundles.includes(id));
    for (const d of b.domains) assert.match(d, /^[a-z0-9.-]+$/);
    for (const a of b.apps || []) assert.match(a, /^[a-z0-9_. -]+\.exe$/i);
  }
});
test('Muse AI is available in the AI group and resolves to its domain', () => {
  assert.ok(p.groups.ai.bundles.includes('muse'));
  assert.deepEqual(plain(p.collectTargets(['muse'], [], 'vpn')), ['muse.ai']);
  assert.equal(p.classifyTarget('www.muse.ai').id, 'ai');
});
test('game targets include executable rules for process-aware routes', () => {
  assert.deepEqual(plain(p.collectTargets(['dbd','dota2','cs2'], [], 'vpn')), [
    'deadbydaylight.com','dota2.com','counter-strike.net',
    'deadbydaylight-win64-shipping.exe','dota2.exe','cs2.exe'
  ]);
  assert.deepEqual(plain(p.collectTargets(['dbd'], [], 'zapret')), ['deadbydaylight.com']);
  assert.deepEqual(plain(p.collectTargets(['dbd'], ['deadbydaylight.com','DeadByDaylight-Win64-Shipping.exe'], 'direct')), []);
});
test('process conflicts are exact and preserve disabled state when moved', () => {
  const state = { vpn: [{text:'CS2.EXE',on:false}], direct: [], zapret: [] };
  assert.equal(p.findConflicts(['cs2.exe'], state, 'direct')[0].kind, 'exact');
  const moved = p.moveDomains(state, 'direct', ['cs2.exe']);
  assert.equal(moved.direct[0].on, false);
  assert.equal(moved.vpn.length, 0);
});
test('saved subdomains and game executables resolve to their categories', () => {
  assert.equal(p.classifyTarget('gateway.discord.com').id, 'messaging');
  assert.equal(p.classifyTarget('CS2.EXE').bundle, 'cs2');
  assert.equal(p.classifyTarget('notdiscord.com'), null);
});
