import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import vm from 'node:vm';

function render(code) {
  const ui = vm.createContext({ ZMTheme:{initial:'dark',server:'dark',valid:()=>false},rtActs:{},document:{} });
  for (const file of ['core.js','p_vpn.js']) {
    vm.runInContext(readFileSync(new URL('../internal/web/ui/'+file,import.meta.url),'utf8'), ui);
  }
  return vm.runInContext(code,ui);
}

test('direct override shows one route without inactive VPN failures', () => {
  for (const state of ["{traffic_mode:'direct'}","{traffic_mode:'vpn',direct_all:true}"]) {
    const html = render('routeFlowOverview('+state+')');
    assert.match(html,/Все подключения/);
    assert.doesNotMatch(html,/не подтверждён|Через VPN|Нет активных правил/);
  }
});
test('VPN with an empty Zapret scope explains the pause', () => {
  const text = render("routeFlowStates({traffic_mode:'vpn',zapret_empty_scope:true,zapret_preference:true}).zapret.label");
  assert.match(text,/пауза/i);
  assert.match(text,/адрес/i);
});
test('second adapter alone does not demand disabling a VPN', () => {
  const text=render("vpnSummaryNotices({running:true,mode:'generated',foreign:{foreign_tun:true}})");
  assert.doesNotMatch(text,/выключите|отключите/i);
  assert.match(text,/туннел/i);
});
