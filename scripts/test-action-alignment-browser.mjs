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
  const evidence=[];
  const measure=async function(mode,route,focus=''){
    localStorage.setItem('zm-test-palette',JSON.stringify({block_layout:mode}));
    ZM.uiMode=route==='simple'?'simple':'advanced'; await ZM.go(route);
    ZM.applyPalette({block_layout:mode,font_size:14});
    await new Promise(r=>setTimeout(r,140));
    if(route==='simple'){const details=document.querySelector('.zm-inspector-form')?.closest('details'); if(details)details.open=true;}
    if(route==='zapret'&&focus){const t=document.querySelector('#page [data-tab="'+focus+'"]');t?.click();await new Promise(r=>setTimeout(r,140));}
    await new Promise(requestAnimationFrame); await new Promise(requestAnimationFrame);
    const visible=e=>e.getBoundingClientRect().width>0&&e.getBoundingClientRect().height>0;
    const rect=e=>{const {x,y,width,height,right}=e.getBoundingClientRect();return {x,y,w:width,h:height,right}};
    const groups=[...document.querySelectorAll('#page .zm-actions,#page .zm-row,#page .zm-inspector-form,#page .zm-card h3')].filter(g=>visible(g)&&[...g.children].some(b=>b.matches('.btn')&&visible(b)));
    const sample=groups.map(g=>({kind:g.className||g.tagName,box:rect(g),controls:[...g.children].flatMap(e=>g.matches('.zm-inspector-form')&&e.matches('label')?[...e.querySelectorAll('input,.zm-select-control')]:[e]).filter(e=>e.matches('.btn,.zm-select-control,input:is([type=text],[type=search],[type=number],:not([type]))')&&visible(e)).map(e=>({...rect(e),cls:e.className,label:e.innerText?.trim()||e.id,btn:e.matches('.btn'),overflow:e.scrollWidth-e.clientWidth,line:parseFloat(getComputedStyle(e).lineHeight),padding:parseFloat(getComputedStyle(e).paddingTop)+parseFloat(getComputedStyle(e).paddingBottom)}))}));
    const target=route==='simple'?document.querySelector('.zm-inspector-form'):groups.find(g=>g.textContent.includes(route==='system'?'Проверить связь':'Сохранить и применить')&&g.classList.contains('zm-actions'));
    if(target)target.scrollIntoView({block:'center'});
    return sample;
  };
  const views=['dash','zapret','zapret2','hosts','doh','awg','tgproxy','bytetube','steer','forkozz','mixomo','vpn','simple','system','appearance','monitor','architecture','notifications'];
  const sampleOnly=process.argv.includes('--sample');
  for(const width of (sampleOnly?[390,1280]:[390,900,1280]))for(const mode of (sampleOnly?['adaptive']:['adaptive','compact','stretch'])){
    await rpc('Emulation.setDeviceMetricsOverride',{width,height:930,deviceScaleFactor:1,mobile:false});
    for(const route of (sampleOnly?['simple','system']:views)){
      const sample=await evaluate('('+measure.toString()+')('+[mode,route].map(JSON.stringify).join(',')+')');
      evidence.push({width,mode,route,sample});
      if(mode==='adaptive'&&[390,1280].includes(width)&&['system','simple'].includes(route)){
        const shot=await rpc('Page.captureScreenshot',{format:'jpeg',quality:92,fromSurface:true});
        await writeFile('evidence/buttons-'+(process.env.BUTTONS_PHASE||'after')+'-'+route+'-'+width+'.jpg',Buffer.from(shot.data,'base64'));
      }
    }
  }
  const measurement=evidence.flatMap(v=>v.sample.flatMap(g=>g.controls.filter(b=>b.btn).map(b=>({...b,view:v.route,mode:v.mode,width:v.width,kind:g.kind}))));
  const defects=[];
  for(const {width,mode,route,sample} of evidence)for(const {kind,box,controls} of sample){
    if(kind==='zm-inspector-form'&&controls.length===3&&new Set(controls.map(c=>c.x)).size===3&&Math.max(...controls.map(c=>c.y+c.h))-Math.min(...controls.map(c=>c.y+c.h))>1) defects.push({width,mode,route,kind,misaligned:controls.map(c=>[c.label,c.y+c.h])});
    for(const b of controls.filter(b=>b.btn)){
      if(b.h<(kind==='H3'?(mode==='adaptive'?34:26):(mode==='adaptive'?40:36))-1 || b.overflow>2 || b.right>box.right+3)
        defects.push({width,mode,route,kind,label:b.label,height:b.h,overflow:b.overflow,rightOver:b.right-box.right});
      for(const other of controls.filter(x=>x!==b && Math.abs(x.y+x.h/2-b.y-b.h/2)<=4)){
        if(kind!=='H3' && kind!=='zm-inspector-form' && Math.abs(b.h-other.h)>2 &&
           b.h<=(b.line+b.padding+2.5 || 100) && other.h<=(other.line+other.padding+2.5 || 100))
          defects.push({width,mode,route,kind,label:b.label,neighbor:other.label,heights:[b.h,other.h]});
      }
    }
  }
  await writeFile('evidence/buttons-'+(process.env.BUTTONS_PHASE||'after')+'.json',JSON.stringify({cases:evidence.length,buttons:measurement.length,defects,evidence},null,2));
  console.log(JSON.stringify({cases:evidence.length,buttons:measurement.length,defects:defects.length,examples:defects.slice(0,18)}));
  assert.ok(measurement.length>12,'action buttons were rendered');
  assert.equal(defects.length,0,'action button height / alignment / text fit');

} finally {
  ws?.close();
  chrome.kill();
  await new Promise(r => { if (chrome.exitCode !== null) r(); else chrome.once('exit', r); });
  await rm(dir, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 }).catch(() => {});
}