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
  await rpc('Emulation.setEmulatedMedia',{features:[{name:'prefers-reduced-motion',value:'no-preference'}]});
  await rpc('Emulation.setDeviceMetricsOverride',{width:1400,height:940,deviceScaleFactor:1,mobile:false});
  const wait = ms=>new Promise(r=>setTimeout(r,ms));
  const go=async route=>evaluate('(async()=>{ZM.uiMode='+JSON.stringify(route==='simple'?'simple':'advanced')+'; await ZM.go('+JSON.stringify(route)+');await new Promise(r=>setTimeout(r,120));})()');
  const animated=()=>evaluate("document.getAnimations().map(a=>a.animationName || '').filter(n=>n.includes('zm-layout-') || n.includes('vt-group'))");
  const poll=async (fn,pred,ms=600)=>{const end=Date.now()+ms;do{const v=await fn();if(pred(v))return v;await wait(18);}while(Date.now()<end);return await fn();};
  const getMode=()=>evaluate('document.documentElement.dataset.blockLayout');
  const snapshot=async filename=>{const s=await rpc('Page.captureScreenshot',{format:'jpeg',quality:90,fromSurface:true});await writeFile('evidence/'+filename,Buffer.from(s.data,'base64'));};
  await go('appearance');
  const choose=mode=>evaluate("(()=>{const s=document.querySelector('#block-layout');s.value="+JSON.stringify(mode)+";s.dispatchEvent(new Event('change',{bubbles:true}));return s.value;})()");
  // First assert the actual selection event starts individually named card & detail transitions.
  const clickAt=async selector=>{
    const point=await evaluate("(()=>{const e=document.querySelector("+JSON.stringify(selector)+");if(!e)return null;e.scrollIntoView({block:'center'});const r=e.getBoundingClientRect();return [r.x+r.width/2,r.y+r.height/2];})()");
    assert.ok(point,selector);
    for(const type of ['mousePressed','mouseReleased']) await rpc('Input.dispatchMouseEvent',{type,x:point[0],y:point[1],button:'left',clickCount:1});
  };
  await poll(()=>evaluate("!document.getElementById('startup-screen')"),Boolean,3500);
  await clickAt('#block-layout + .zm-select-control');
  await clickAt('.zm-select-list .zm-select-option:nth-child(2)');


  const actual=await poll(animated,a=>a.some(n=>n.includes('zm-layout-card'))&&a.some(n=>n.includes('zm-layout-detail')));
  assert.ok(actual.some(n=>n.includes('zm-layout-card'))&&actual.some(n=>n.includes('zm-layout-detail')), 'mode selector animates card bounds and inner controls, not just translation of the page');
  await wait(350);
  assert.equal(await getMode(),'compact');
  assert.equal(await poll(()=>evaluate("document.querySelectorAll('#page [data-zm-layout-snapshot]').length"),n=>n===0,1300),0,'cleans all ephemeral snapshot names');
  if (!process.argv.includes('--full')) {console.log('selector animation PASS');} else {
  const routes=process.argv.includes('--visual')?['dash','appearance']:['dash','zapret','zapret2','hosts','doh','awg','tgproxy','bytetube','steer','forkozz','mixomo','vpn','simple','system','appearance','monitor','architecture','notifications'];
  const sample=[];
  for(const width of (process.argv.includes('--visual')?[1400]:[900,1400])){
    await rpc('Emulation.setDeviceMetricsOverride',{width,height:940,deviceScaleFactor:1,mobile:false});
    for(const route of routes){
      await go(route);
      await evaluate("ZM.applyPalette({block_layout:'adaptive'})");
      await wait(40);
      if(width===1400&&route==='dash')await snapshot('layout-motion-01-before.jpg');
      for(const mode of ['compact','stretch','adaptive']){
        await evaluate("window.ZMAnimateBlockLayout(()=>ZM.applyPalette({block_layout:"+JSON.stringify(mode)+"}))");
        const names=await poll(animated,a=>a.some(n=>n.includes('zm-layout-')));
        assert.ok(names.length, route+'/'+mode+'/'+width);
        assert.equal(await getMode(),mode);
        if(width===1400&&route==='dash'&&mode==='compact') {
          if (process.argv.includes('--frames')) {
            for(const ms of [0,38,76,114,152,190,228,266,299]){
              await evaluate("(()=>{for(const a of document.getAnimations()){if(a.animationName?.includes('zm-layout-')||a.animationName?.startsWith('zm-mode-')){a.pause();a.currentTime="+ms+";}}})()");
              await snapshot('layout-motion-frame-'+String(ms).padStart(3,'0')+'.jpg');
            }
            await evaluate("(()=>{for(const a of document.getAnimations())if(a.playState==='paused'&&(a.animationName?.includes('zm-layout-')||a.animationName?.startsWith('zm-mode-')))a.play();})()");
          } else await snapshot('layout-motion-02-mid.jpg');
        }
        const remaining=await poll(()=>evaluate("document.querySelectorAll('#page [data-zm-layout-snapshot]').length"),n=>n===0,1300);
        assert.equal(remaining,0,route+' snapshot cleanup');
        const overflow=await evaluate("(()=>{const m=document.querySelector('.zm-main');return m.scrollWidth-m.clientWidth;})()");
        assert.ok(overflow<=2,route+'/'+mode+' overflow '+overflow);
        sample.push({width,route,mode,animations:names.length});
        if(width===1400&&route==='dash'&&mode==='compact')await snapshot('layout-motion-03-after.jpg');
      }
    }
  }
  await go('appearance');
  await choose('compact'); await choose('stretch'); await choose('adaptive'); await wait(420);
  assert.equal(await getMode(),'adaptive','rapid changes end at latest choice');
  assert.equal((await poll(animated,a=>!a.length,1400)).length,0,'rapid changes do not leave animation running');
  await rpc('Emulation.setEmulatedMedia',{features:[{name:'prefers-reduced-motion',value:'reduce'}]});
  await choose('compact');
  assert.equal(await getMode(),'compact','reduced motion is synchronous');
  assert.equal((await animated()).length,0,'respects OS motion preference');
  await rpc('Emulation.setEmulatedMedia',{features:[{name:'prefers-reduced-motion',value:'no-preference'}]});
  await evaluate("document.startViewTransition=undefined");
  await choose('stretch');
  assert.equal(await getMode(),'stretch','unsupported browser still applies choice');
  await writeFile('evidence/layout-motion.json',JSON.stringify(sample,null,2));
  console.log(JSON.stringify({scenarios:sample.length,selector:true,rapid:true,reducedMotion:true,fallback:true}));
  }

} finally {
  ws?.close();
  chrome.kill();
  await new Promise(r => { if (chrome.exitCode !== null) r(); else chrome.once('exit', r); });
  await rm(dir, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 }).catch(() => {});
}