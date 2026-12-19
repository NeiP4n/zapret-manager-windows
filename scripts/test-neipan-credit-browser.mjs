// Block layout modes against the real embedded UI. All backend calls are
// mocked; no application services are started. CHROMIUM may point to a
// Chromium executable.
import { spawn } from 'node:child_process';
import { mkdtemp, rm, mkdir, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { pathToFileURL } from 'node:url';
import assert from 'node:assert/strict';

function fixture() {
  const saved = () => { try { return JSON.parse(localStorage.getItem('zm-test-palette') || '{}'); } catch { return {}; } };
  window.__savedPalette = null;
  window.fetch = async (url, opts) => {
    const cmd = String(url).split('/').pop();
    let body = {};
    try { body = JSON.parse(opts?.body || '{}'); } catch {}
    const palette = { block_layout: 'adaptive', ...saved() };
    const status = { sys: { version: 'test', dev: true }, jobs: [], ui_mode: 'advanced',
      theme: 'dark', theme_palette: palette, appearance_revision: '1',
      zapret: {}, zapret2: {}, doh: {}, bytetube: {}, vpn: {}, routing: {}, settings: {} };
    const data = cmd === 'status' ? status :
      cmd === 'ui_appearance_set' ? (window.__savedPalette = body.palette,
        localStorage.setItem('zm-test-palette', JSON.stringify(body.palette)),
        { ok: true, appearance: { theme: body.theme, palette: body.palette, revision: '2' } }) :
      cmd === 'self_check' ? {} :
      cmd === 'architecture_source' ? { code: 'package example\nfunc Start() error { return nil }\n' } :
      cmd === 'zapret_status' ? { installed: true, running: true, enabled: true, version: 'test', strategy: 'v7' } :
      cmd === 'discord_status' ? {available:[],active:false} : cmd === 'test_results' ? {} : cmd === 'lists_status' ? {lists:['exclude','user','google'].map(id=>({id,count:0,mtime:0,path:'fixture.txt'}))} :
      cmd === 'test_status' ? { has: {}, auto: {} } :
      cmd === 'hosts_status' ? { items: Array.from({ length: 18 }, (_, i) => ({ id: 'filter' + i, title: 'Сервис ' + (i + 1), count: i + 1, enabled: false })) } :
      cmd === 'doh_status' ? { installed: true, running: true, mode: 'proxy', providers: [{ id: 'cloudflare', title: 'Cloudflare', group: 'plain' },{ id: 'google', title: 'Google', group: 'plain' },{ id: 'demo', title: 'Demo provider', group: 'geo' }], own: [], adapters: ['Ethernet','Tailscale','Wi-Fi'].map(name=>({name,desc:'Test adapter',current:'192.0.2.1',static4:true})), stats: { queries: 218,cache_hits:112,errors:0,server_ips:'192.0.2.1' }, boot_check:{need:true,host:'dns.example.test',src:'provider',ok:2,total:2,list:[{ip:'192.0.2.1',ok:true},{ip:'192.0.2.2',ok:true}]}, failover:{fo:true,direct:true,pref:'cloudflare',active:'cloudflare',chain:['google'],events:[{at:1766123400000,text:'Fixture failover event'}]} } :
      cmd === 'awg_status' ? { client: true, endpoints: [], i1_kinds: ['quic'], tunnels: [{ name: 'Test', running: true }] } :
      cmd === 'rt_status' ? { installed: true, mode: 'off', config: { steer: {}, mixomo: {}, sections: [{ id: 'a', name: 'test', mode: 'warp', services: [] }] }, services: Array.from({length:18},(_,i)=>({id:'s'+i,title:'Sample service '+(i+1)})) } :
      cmd === 'system_status' ? { mirrors: [{ ID: '', Name: 'Прямое соединение' }], mirror: '', port: 17777 } :
      cmd === 'vpn_status' ? { installed: true, enabled: true, running: true, ready: true, nodes: [{ name: 'Test', bad: false, country: { code: 'DE', name: 'Германия', flag: 'DE' }, active: true }], subs: [], buckets: { vpn: Array.from({length:18},(_,i)=>'example'+i+'.com').join('\n'), direct: 'app.exe', zapret: 'example.org' }, buckets_off: {}, active_label: 'Test' } :
      cmd === 'vpn_apps' ? { running: [{ exe: 'app.exe' }], installed: [{ exe: 'other.exe', name: 'Other' }] } :
      { items: [], jobs: [], routes: [], subs: [], nodes: [], buckets: {}, off: {} };
    return new Response(JSON.stringify(data), { status: 200, headers: { 'Content-Type': 'application/json' } });
  };
}

const dir = await mkdtemp(join(tmpdir(), 'zm-block-layout-'));
const chrome = spawn(process.env.CHROMIUM || 'chromium', [
  '--headless=new', '--no-sandbox', '--disable-gpu', '--disable-dev-shm-usage',
  '--disable-background-networking', '--remote-debugging-port=0',
  '--user-data-dir=' + dir, 'about:blank'
], { stdio: ['ignore', 'ignore', 'pipe'] });
let ws;
try {
  const endpoint = await new Promise((ok, fail) => {
    let log = '';
    const timeout = setTimeout(() => fail(Error('Chromium startup timed out')), 20000);
    chrome.on('error', fail);
    chrome.stderr.on('data', chunk => {
      log += chunk;
      const match = log.match(/DevTools listening on (ws:\/\/\S+)/);
      if (match) { clearTimeout(timeout); ok(match[1]); }
    });
  });
  const base = new URL(endpoint);
  const pages = await (await fetch('http://' + base.host + '/json/list')).json();
  ws = new WebSocket(pages.find(p => p.type === 'page').webSocketDebuggerUrl);
  await new Promise((ok, fail) => { ws.onopen = ok; ws.onerror = fail; });
  let seq = 0;
  const pending = new Map();
  ws.onmessage = ({ data }) => {
    const msg = JSON.parse(data), p = pending.get(msg.id);
    if (!p) return;
    pending.delete(msg.id);
    if (msg.error) p.reject(Error(msg.error.message)); else p.resolve(msg.result);
  };
  const rpc = (method, params = {}) => new Promise((res, rej) => {
    const id = ++seq;
    pending.set(id, { resolve: res, reject: rej });
    ws.send(JSON.stringify({ id, method, params }));
  });
  const evaluate = async expression => {
    const result = await rpc('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true });
    if (result.exceptionDetails) throw Error(result.exceptionDetails.exception?.description || 'Evaluation failed');
    return result.result.value;
  };
  await rpc('Page.enable');
  await rpc('Network.enable');
  await rpc('Network.setBlockedURLs',{urls:['http://*','https://*']});
  await rpc('Emulation.setEmulatedMedia', { features: [{ name: 'prefers-reduced-motion', value: 'reduce' }] });
  await rpc('Page.addScriptToEvaluateOnNewDocument', { source: '(' + fixture.toString() + ')()' });
  await rpc('Page.navigate', { url: pathToFileURL(resolve('internal/web/ui/index.html')).href });
  let ready = false;
  for (let i = 0; i < 100; i++) {
    try { ready = await evaluate("typeof ZM !== 'undefined' && !!ZM.cur"); } catch {}
    if (ready) break;
    await new Promise(r => setTimeout(r, 100));
  }
  assert.ok(ready, 'SPA did not start');
  await evaluate('clearInterval(ZM.timer)');



  await mkdir('evidence',{recursive:true});
  await rpc('Emulation.setDeviceMetricsOverride',{width:1280,height:940,deviceScaleFactor:1,mobile:false});
assert.equal(await evaluate("document.querySelector('.zm-author-credit')?.textContent.trim()"),'NeiPan','exact credit text');
  const results=[];
  for(const [width,side] of [[1280,'left'],[1280,'right'],[1280,'top'],[1280,'bottom'],[390,'left']]){
    await rpc('Emulation.setDeviceMetricsOverride',{width,height:940,deviceScaleFactor:1,mobile:false});
    const result=await evaluate("(async()=>{ZM.uiMode="+(width===390?"'simple'":"'advanced'")+";await ZM.go("+(width===390?"'simple'":"'dash'")+");ZM.applyPalette({sidebar_position:"+JSON.stringify(side)+"});if(innerWidth<600){document.getElementById('side').classList.add('open');} await new Promise(r=>setTimeout(r,150));const a=document.querySelector('.zm-author-credit'), p=a.parentElement, version=document.getElementById('ver');const q=a.getBoundingClientRect(), r=p.getBoundingClientRect(), v=version.getBoundingClientRect();return {text:a.textContent.trim(),inside:q.left>=r.left-1&&q.right<=r.right+1&&q.top>=r.top-1&&q.bottom<=r.bottom+1,noOverlap:q.left>=v.right-1||q.top>=v.bottom-1||q.bottom<=v.top+1,visible:q.width>0&&q.height>0&&q.bottom<=innerHeight+1,side:document.documentElement.dataset.sidebar};})()");
    assert.ok(result.inside&&result.noOverlap&&result.visible,JSON.stringify({width,side,...result}));
    results.push({width,side,...result});
    if(width===1280&&side==='left'){
      const shot=await rpc('Page.captureScreenshot',{format:'png',clip:{x:0,y:685,width:235,height:255,scale:1}});
      await writeFile('evidence/neipan-name-only.png',Buffer.from(shot.data,'base64'));
    }
  }
  console.log(JSON.stringify(results));

} finally {
  ws?.close();
  chrome.kill();
  await new Promise(r => { if (chrome.exitCode !== null) r(); else chrome.once('exit', r); });
  await rm(dir, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 }).catch(() => {});
}