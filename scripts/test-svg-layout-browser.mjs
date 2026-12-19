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
  const result=[];
  function readGeometry(mode, route) {
    return (async()=>{
      localStorage.setItem('zm-test-palette',JSON.stringify({block_layout:mode})); ZM.uiMode=route==='simple'?'simple':'advanced'; ZM.applyPalette({block_layout:mode,font_size:14}); await ZM.go(route);
      if(route==='zapret'){
        const button=document.querySelector('#page [data-act="tab"][data-tab="test"]');
        if(!button){await ZM.pages.zapret.render();throw Error('Missing Zapret tab: '+document.getElementById('page').innerText.slice(0,200));}
        if(button.getAttribute('aria-pressed')!=='true') button.click();
        for(let i=0;i<25&&!document.querySelector('#page [data-tab="test"][aria-pressed="true"]');i++) await new Promise(r=>setTimeout(r,40));
      }
      ZM.applyPalette({block_layout:mode,font_size:14});
      await new Promise(r=>setTimeout(r,180)); document.querySelector('.zm-main').scrollTop=route==='zapret'?320:route==='simple'?560:260;
      const q=(s)=>document.querySelector(s), box=(el)=>{const a=el?.getBoundingClientRect();return a?[a.x,a.y,a.width,a.height,a.right,a.bottom]:null};
      const icon=(e)=>{if(!e)return null;const a=box(e), b=e.getBBox(), vb=e.viewBox.baseVal;return [a[2],a[3], b.width*a[2]/vb.width,b.height*a[3]/vb.height]};
      const tab=q('#page [data-act=tab][aria-pressed=true]');
      const pair=q('#page > .zapret-card-pair');
      const checks=q('#page .route-service-layout .checks');
      return {id:ZM.cur,mode:document.documentElement.dataset.blockLayout,overflow:document.documentElement.scrollWidth-innerWidth,
       nav:icon(q('#appearanceLink svg')),laneIcon:icon(q('#page .zm-simple-lane-icon svg')),entry:icon(q('#page .zm-simple-entry-icon svg')),
       flat:box(q('#simple-exceptions')), overview:box(q('.zm-flat-overview')),
       flatIcon:icon(q('.zm-flat-icon svg')), flatRows:[...document.querySelectorAll('#simple-exceptions [data-flat-route]')].map(box),
       pair:pair?[box(pair),...[...pair.children].map(box)]:null,tab:tab?.textContent,
       engine:box(q('#page > .zm-card:has(~ .route-service-layout)')),routeGroup:box(q('#page > .route-service-layout')),checks:box(checks),chart:box(q('#page .arch-svg-scroll svg'))};
    })();
  }
  for(const width of [1000,1500])for(const mode of ['adaptive','compact','stretch']){
    await rpc('Emulation.setDeviceMetricsOverride',{width,height:970,deviceScaleFactor:1,mobile:false});
    for(const route of ['simple','zapret','steer','mixomo','architecture','monitor','appearance']){
      const data=await evaluate('('+readGeometry.toString()+')('+JSON.stringify(mode)+','+JSON.stringify(route)+')');
      result.push({width,expectedMode:mode,route,...data});
      if(width===1500 && ['simple','zapret','steer','mixomo','appearance'].includes(route) && process.env.QA_SHOTS==='1') {
        const a=await rpc('Page.captureScreenshot',{format:'png'});await writeFile('evidence/'+route+'-'+mode+'.png',Buffer.from(a.data,'base64'));
      }
    }
  }
  await writeFile('evidence/svg-layout-'+(process.env.QA_TAG||'current')+'.json',JSON.stringify(result,null,2));
  const failures=[];
  for(const r of result) {
    const bad=(kind)=>failures.push(r.route+'/'+r.mode+'/'+r.width+': '+kind);
    if(r.id!==r.route || r.mode!==r.expectedMode)bad('actual route/mode mismatch');
    if(r.overflow>1)bad('page overflow '+r.overflow);
    if(!r.nav||r.nav[0]<21||r.nav[1]<21||Math.max(r.nav[2],r.nav[3])<15)bad('navigation icon under 21px');
    if(r.route==='simple'){
      if(!r.flatIcon || r.flatIcon[0]<18 || r.flatIcon[1]<18)bad('small exception icon');
      if(!r.flat || !r.overview || !r.flatRows.length)bad('unified routes panel missing');
      else {
        if(Math.abs(r.flat[0]-r.overview[0])>2 || Math.abs(r.flat[2]-r.overview[2])>2 || r.flat[1]<r.overview[5]-1)bad('main and exception cards misaligned');
        if(r.flatRows.some((row,i)=>i>0&&row[1]<r.flatRows[i-1][5]-1))bad('exception rows overlap');
      }
    }
    if(r.route==='zapret' && (!r.tab?.includes('автоподбор') || !r.pair || r.pair.length!==3 || (r.width===1500 && r.pair[1][2]+r.pair[2][2]<r.pair[0][2]*.94)))bad('two cards leave unused row');
    if(['steer','mixomo'].includes(r.route) && r.routeGroup && (!r.engine || r.engine[2]<r.routeGroup[2]*.95))bad('engine card occupies only part of its row');
    if(['steer','mixomo'].includes(r.route) && (!r.routeGroup||!r.checks||r.width===1500&&r.checks[2]<r.routeGroup[2]*.5))bad('checkbox list cramped');
  }
  for(const f of failures) console.log(f);
  console.log('cases='+result.length+' failures='+failures.length);
  assert.equal(failures.length,0);

} finally {
  ws?.close();
  chrome.kill();
  await new Promise(r => { if (chrome.exitCode !== null) r(); else chrome.once('exit', r); });
  await rm(dir, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 }).catch(() => {});
}