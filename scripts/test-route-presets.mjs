import assert from 'node:assert/strict';
import { existsSync, readFileSync } from 'node:fs';
import vm from 'node:vm';
import { fileURLToPath } from 'node:url';

const sourcePath = fileURLToPath(new URL('../internal/web/ui/route_presets.js', import.meta.url));
const context = {};
context.window = context;
vm.runInNewContext(existsSync(sourcePath) ? readFileSync(sourcePath, 'utf8') : '', context);
const presets = context.ZMRoutePresets;
assert.ok(presets, 'route_presets.js must expose ZMRoutePresets');

const vk = presets.bundles.vk;
assert.ok(vk.domains.includes('vk.com') && vk.domains.includes('vk.ru'), 'VK bundle includes both common domains');
assert.ok(presets.bundles.youtube.domains.includes('youtube.com'), 'YouTube bundle includes its root domain');
assert.ok(presets.bundles.youtube.domains.includes('googlevideo.com'), 'YouTube bundle includes the video stream CDN');
assert.ok(presets.bundles.tiktok.domains.includes('tiktokcdn-us.com'), 'TikTok bundle includes regional video CDNs');
assert.ok(presets.bundles.spotify.domains.includes('spotifycdn.com'), 'Spotify bundle includes the audio CDN');
assert.ok(presets.bundles.telegram.domains.includes('telegram-cdn.org'), 'Telegram bundle includes the media CDN');
assert.ok(presets.groups.ai.bundles.length >= 5, 'AI category has separate service bundles');

const aiDomains = presets.collectDomains(['ai']);
assert.ok(aiDomains.includes('chatgpt.com') && aiDomains.includes('claude.ai') && aiDomains.includes('deepseek.com'), 'AI category expands into service domains');

const existing = [
  { text: 'custom.example', on: true },
  { text: 'VK.COM', on: false },
];
const merged = presets.mergeEntries(existing, ['vk.com', 'vk.ru']);
assert.deepEqual(JSON.parse(JSON.stringify(merged)), [
  { text: 'custom.example', on: true },
  { text: 'VK.COM', on: false },
  { text: 'vk.ru', on: true },
], 'merge preserves manual and disabled entries without duplicates');

const parsed = presets.parseBuckets({ vpn: 'youtube.com\ncustom.example', direct: '', zapret: 'tool.exe' }, { vpn: 'custom.example' });
assert.deepEqual(JSON.parse(JSON.stringify(parsed)), {
  vpn: [{ text: 'youtube.com', on: true }, { text: 'custom.example', on: false }],
  direct: [], zapret: [{ text: 'tool.exe', on: true }],
}, 'bucket parsing keeps disabled entries and application rules');
assert.deepEqual(JSON.parse(JSON.stringify(presets.serializeBuckets(parsed))), {
  buckets: { vpn: 'youtube.com\ncustom.example', direct: '', zapret: 'tool.exe' },
  off: { vpn: 'custom.example', direct: '', zapret: '' },
}, 'serialization sends the complete list and disabled entries');

const conflicts = presets.findConflicts(['vk.com', 'youtubei.googleapis.com'], {
  vpn: ['vk.com', 'googleapis.com'], direct: [], zapret: [],
}, 'zapret');
assert.deepEqual(JSON.parse(JSON.stringify(conflicts)), [
  { domain: 'vk.com', bucket: 'vpn', entry: 'vk.com', kind: 'exact' },
  { domain: 'youtubei.googleapis.com', bucket: 'vpn', entry: 'googleapis.com', kind: 'parent' },
], 'cross-bucket exact and parent-domain overlaps are reported');
assert.deepEqual(JSON.parse(JSON.stringify(presets.findConflicts(['fakevk.ru'], { vpn: ['vk.ru'], direct: [], zapret: [] }, 'zapret'))), [], 'similar-looking unrelated domains do not conflict');

process.stdout.write('route preset catalog checks passed\n');
