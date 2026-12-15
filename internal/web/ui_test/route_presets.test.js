const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const test = require('node:test');
const vm = require('node:vm');

const context = { window: {} };
const source = fs.readFileSync(path.join(__dirname, '../ui/route_presets.js'), 'utf8');
vm.runInNewContext(source, context);
const presets = context.window.ZMRoutePresets;

test('moving an exact preset domain preserves its disabled state', () => {
  const state = {
    vpn: [],
    direct: [{ text: 'youtube.com', on: false }],
    zapret: [],
  };

  const next = presets.moveDomains(state, 'vpn', ['youtube.com']);

  assert.deepEqual(JSON.parse(JSON.stringify(next)), {
    vpn: [{ text: 'youtube.com', on: false }],
    direct: [],
    zapret: [],
  });
});

test('new preset domains are enabled and existing target state stays intact', () => {
  const state = {
    vpn: [{ text: 'example.com', on: false }],
    direct: [{ text: 'youtube.com', on: false }],
    zapret: [],
  };

  const next = presets.moveDomains(state, 'vpn', ['youtube.com', 'new.example']);

  assert.deepEqual(JSON.parse(JSON.stringify(next)), {
    vpn: [
      { text: 'example.com', on: false },
      { text: 'youtube.com', on: false },
      { text: 'new.example', on: true },
    ],
    direct: [],
    zapret: [],
  });
});
