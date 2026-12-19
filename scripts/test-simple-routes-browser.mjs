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
  await rpc('Emulation.setDeviceMetricsOverride',{width:1280,height:950,deviceScaleFactor:1,mobile:false});
  await evaluate("clearInterval(ZM.timer)");
  function mock() {
    const orig=window.fetch, records=[];
    const state={nodes:[{name:'Test server',bad:false}],installed:true,enabled:true,running:true,ready:true,zapret_on:true,traffic_mode:'vpn',
      buckets:{vpn:'example.org\nupdates.example.com',direct:'app.exe',zapret:'video.example.test\narchive.example.test'},buckets_off:{zapret:'archive.example.test'},active_label:'Тестовый сервер'};
    window.routeUiRecords=records;window.routeUiState=state;
    window.fetch=async (url,opts)=>{
      const cmd=String(url).split('/').pop();let b={};try{b=JSON.parse(opts?.body||'{}')}catch{}
      let data;
      if(cmd==='vpn_status')data=state;
      if(cmd==='backup_create') {records.push({cmd,b});data={ok:true,file:'fixture.zmb'};}
      if(cmd==='vpn_buckets'){records.push({cmd,b});state.buckets=b.buckets;state.buckets_off=b.off;data={job:'test'};}
      if(cmd==='vpn_traffic_mode'){records.push({cmd,b});state.traffic_mode=b.mode;data={job:'test'};}
      if(cmd==='job_status')data={exists:true,running:false,failed:false};
      if(cmd==='rt_explain_preview'){
        records.push({cmd,b});
        const calc=source=>{
          const k=['vpn','direct','zapret'].find(k=>(source[k]||'').split('\n').includes(b.target||b.program));
          return {winner:k,route:k==='vpn'?'VPN':k==='zapret'?'Zapret':'напрямую',reason:k?'Совпало правило '+(b.target||b.program):'Основной режим',matches:k?[k]:[]};
        };
        data={current:calc(state.buckets),...(b.draft?{preview:calc(b.draft.buckets)}:{})};
      }
      if(data)return new Response(JSON.stringify(data),{status:200,headers:{'Content-Type':'application/json'}});
      return orig(url,opts);
    };
  }
  await evaluate('('+mock.toString()+')()');
  await evaluate("(async()=>{ZM.uiMode='simple';await ZM.go('simple');})()");
  const wait=ms=>new Promise(r=>setTimeout(r,ms));
  const until=async (s)=>{for(let i=0;i<80;i++){if(await evaluate(s))return;await wait(35);}throw Error(s)};
  const q=(s)=>'document.querySelector('+JSON.stringify(s)+')';
  const click=(s)=>evaluate(q(s)+'.click()');
  const fill=(s,v,ev)=>evaluate('(()=>{const e='+q(s)+';e.value='+JSON.stringify(v)+';e.dispatchEvent(new Event('+JSON.stringify(ev)+',{bubbles:true}));})()');
  const writes=()=>evaluate("routeUiRecords.filter(r=>['vpn_buckets','backup_create','vpn_traffic_mode'].includes(r.cmd))");
  const snap=async n=>{const s=await rpc('Page.captureScreenshot',{format:'jpeg',quality:90,fromSurface:true});await writeFile('evidence/routes-'+n+'.jpg',Buffer.from(s.data,'base64'));};
  assert.ok(await evaluate("!!document.querySelector('#simpleGlobalRoute') && !!document.querySelector('#simple-exceptions') && !document.querySelector('#simpleRouteFlow')?.closest('details')?.open"),'default, search and one visible exception list replace the prominent scheme');
  await fill('#simple-inspect-target','example.org','input'); await click('[data-act=simpleRouteInspect]');
  await until("document.querySelector('#simple-inspect-result')?.textContent.includes('Через VPN')");
  assert.deepEqual(await writes(),[]);
  await snap('desktop');
  await fill('#simple-exceptions-search','archive','input');
  assert.equal(await evaluate("document.querySelectorAll('#simple-exceptions [data-flat-route]').length"),1);
  assert.match(await evaluate("document.querySelector('#simple-exceptions-rows').textContent"),/Выключено/);
  await fill('#simple-exceptions-filter','vpn','change');
  assert.match(await evaluate("document.querySelector('#simple-exceptions-rows').textContent"),/Ничего/);
  await fill('#simple-exceptions-filter','','change'); await fill('#simple-exceptions-search','example.org','input');
  await fill('#simple-exceptions-rows select','direct','change');
  await until("!!document.querySelector('.zm-dialog [data-x=yes]')");
  assert.deepEqual(await writes(),[]);
  await snap('difference');
  await click('.zm-dialog [data-x=no]');
  assert.deepEqual(await writes(),[]);
  await fill('#simple-exceptions-rows select','direct','change');
  await click('.zm-dialog:not([inert]) [data-x=yes]');
  await until("document.querySelector('[data-rule-storage=confirmed]')!==null");
  const saved=await writes();
  assert.deepEqual(saved.map(x=>x.cmd),['backup_create','vpn_buckets']);
  assert.match(saved[1].b.buckets.direct,/example\.org/);
  assert.doesNotMatch(saved[1].b.buckets.vpn,/example\.org/);
  assert.equal(saved[1].b.off.zapret,'archive.example.test');
  assert.match(saved[1].b.expected.buckets.vpn,/example\.org/);
  assert.equal(await evaluate("!!document.querySelector('[data-act=simpleUndo]')"),true);
  assert.equal(await evaluate("!!document.querySelector('#simple-exceptions-rows [data-flat-route]') && document.querySelector('#simple-exceptions-search').value==='example.org'"),true);
  await fill('#simpleGlobalRoute','direct','change');
  await until("document.querySelector('.zm-dialog:not([inert])')?.textContent.includes('временно не применяются')");
  await click('.zm-dialog:not([inert]) [data-x=no]');
  assert.equal((await writes()).length,2);
  assert.equal(await evaluate("document.querySelector('#simpleGlobalRoute').value"),'vpn');
  await fill('#simple-exceptions-search','app.exe','input');
  assert.equal(await evaluate("document.querySelector('#simple-exceptions-rows option[value=zapret]').disabled"),true);
  await click('[data-act=simpleCustomOpen]'); await until("!!document.getElementById('simpleCustomValue')");
  await click('.zm-dialog:not([inert]) [data-x=no]');
  await rpc('Emulation.setDeviceMetricsOverride',{width:390,height:930,deviceScaleFactor:1,mobile:false});
  await fill('#simple-exceptions-search','','input');
  await fill('#simple-inspect-target','app.exe','input');await click('[data-act=simpleRouteInspect]');
  await until("document.querySelector('#simple-inspect-result')?.textContent.includes('Напрямую')");
  await evaluate("document.querySelector('.zm-main').scrollTop=0");
  assert.ok(await evaluate("document.querySelector('.zm-main').scrollWidth<=document.querySelector('.zm-main').clientWidth+2"));
  await wait(100);
  await snap('mobile');
  await evaluate("document.getElementById('simple-exceptions').scrollIntoView({block:'start'})");
  await wait(100);
  await snap('mobile-list');
  console.log('PASS unified list, filter and disabled state, read-only inspect, cancellation, protected write, default warning, app constraint, add modal, and mobile');

} finally {
  ws?.close();
  chrome.kill();
  await new Promise(r => { if (chrome.exitCode !== null) r(); else chrome.once('exit', r); });
  await rm(dir, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 }).catch(() => {});
}