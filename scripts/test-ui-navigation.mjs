import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = fileURLToPath(new URL('../internal/web/ui/', import.meta.url));
const files = readdirSync(root).filter(name => name.endsWith('.js'));
const source = files.map(name => readFileSync(join(root, name), 'utf8')).join('\n');
const ids = [...source.matchAll(/ZM\.page\(['"]([^'"]+)['"]/g)].map(match => match[1]).filter(id => id !== 'simple');
const core = readFileSync(join(root, 'core.js'), 'utf8');

assert.ok(ids.length > 10, 'all existing feature pages are inventoried');
const labelBlock = core.match(/const SIMPLE_PAGE_LABELS = \{([\s\S]*?)\};/)?.[1] || '';
for (const id of ['bytetube', 'tgproxy']) {
  assert.ok(ids.includes(id), 'registered page: ' + id);
  assert.ok(labelBlock.includes(id + ':'), 'simple-mode label uses the registered page ID: ' + id);
}
assert.ok(!labelBlock.includes('byetube:'), 'obsolete ByeTube alias must not replace the registered page ID');
assert.ok(core.includes("this.order.filter(id => !primaryIDs.has(id) && this.pages[id])"), 'remaining pages stay reachable inside simple-mode Дополнительно');
assert.ok(core.includes('Обход блокировок') && core.includes("['dash']"), 'Advanced navigation still contains its established grouping');
assert.ok(core.includes('VPN и маршрутизация') && core.includes("['vpn', 'steer', 'forkozz', 'mixomo', 'awg']"), 'Advanced VPN nav labels stay unchanged');

process.stdout.write('navigation mode checks passed\n');
