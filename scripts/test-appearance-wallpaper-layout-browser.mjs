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

  const baseFetch=window.fetch;
  window.__mode='socks5'; window.__mockSecret={}; window.__mutations=[];
  window.fetch=async(url,opts)=>{
    const cmd=String(url).split('/').pop();
    const response=data=>new Response(JSON.stringify(data),{status:200,headers:{'Content-Type':'application/json'}});
    if(cmd==='tg_status'){
      const cfg=(mode,port)=>({installed:true, mode,port,version:'test',secret:'',auto_min:0});
      return response({items:[
        {id:'go',title:'Go',config:cfg(window.__mode,1080),link:window.__mode==='mtproto'&&window.__mockSecret.go?'tg://proxy?server=example.test&port=1080&secret='+'dd'+'e'.repeat(32):window.__mode==='socks5'?'tg://socks?server=example.test&port=1080':''},
        {id:'rs',title:'Rust',config:{...cfg('',1443),socks_on:true,installed:!window.__mixed,faketls:'faketls.example.test'},link:'tg://proxy?server=example.test&port=1443&secret=ee'+(window.__mockSecret.rs?'e'.repeat(32):'')+'66616b65746c732e6578616d706c652e74657374',socks_ok:true,socks_link:'tg://socks?server=example.test&port=1081'}
      ].filter(t=>!window.__single||t.id==='go'),lan_ip:'192.0.2.1'});
    }
    if(cmd==='tg_action'||cmd==='tg_config'){
      const b=JSON.parse(opts?.body||'{}');
      window.__mutations.push([cmd,b.id,b.action]);
      if(cmd==='tg_config')window.__mode=b.config.mode;
      if(cmd==='tg_action')window.__mockSecret[b.id]=true;
      if(window.__failAction&&cmd==='tg_action')return new Response(JSON.stringify({error:'mock-sensitive-eeeeeeee'}),{status:500});
      return response(null);
    }
    return baseFetch(url,opts);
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



  const inspect=()=>evaluate(`(() => {
    const p=document.querySelector('#page'), profile=p.querySelector('.appearance-profiles-card');
    const card=id=>p.querySelector('#'+id)?.closest('.zm-card');
    const rect=n=>{const b=n.getBoundingClientRect();return {x:b.x,y:b.y,b:b.bottom,r:b.right,w:b.width,h:b.height};};
    const left=p.querySelector('.appearance-stack-style'),right=p.querySelector('.appearance-stack-surfaces');
    return {panels:rect(p),photo:rect(card('appearance-media-drop')),start:rect(card('startup-wallpaper-preview')),trans:rect(card('appearance-media-opacity')),
      profile:rect(profile), left:rect(left),right:rect(right),gap:Math.abs(left.getBoundingClientRect().bottom-right.getBoundingClientRect().bottom),
      overflow:document.documentElement.scrollWidth>innerWidth||p.scrollWidth>p.clientWidth+1,
      controls:['appearance-media-file','appearance-media-url','startup-wallpaper-url','startup-wallpaper-file','startup-wallpaper-remove','appearance-panel-transparency'].map(id=>document.querySelectorAll('#'+id).length),
      auth:!!document.getElementById('appearance-allow-local')};
  })()`);
  const size=width=>rpc('Emulation.setDeviceMetricsOverride',{width,height:980,deviceScaleFactor:1,mobile:false});
  const snap=async(id)=>{const a=await rpc('Page.captureScreenshot',{format:'jpeg',quality:94});await writeFile('evidence/'+id+'.jpg',Buffer.from(a.data,'base64'));};
  const media=()=>evaluate("document.querySelector('#appearance-media-opacity').closest('.zm-card').scrollIntoView({block:'start',behavior:'instant'})");
  let ran=0;
  for(const width of [1450,1250,980,390]) for(const ui of ['simple','advanced']) for(const density of ['compact','adaptive','stretch']){
    await size(width);
    await evaluate(`ZM.uiMode='${ui}'; ZM.palette.block_layout='${density}'; document.documentElement.dataset.blockLayout='${density}'; ZM.go('appearance')`);
    await new Promise(r=>setTimeout(r,140));
    const a=await inspect();
    if(width===1450&&ui==='simple'){
      await media();
      await snap((process.env.APPEARANCE_BASELINE?'before':'after')+'-simple-'+density);
    }
    if(width===390&&ui==='simple'&&density==='stretch'){await media();await snap((process.env.APPEARANCE_BASELINE?'before':'after')+'-simple-mobile');}
    if(process.env.APPEARANCE_BASELINE){
      if(ui==='simple')console.log(width+' '+density+' baseline '+JSON.stringify(a));
      continue;
    }
    assert.ok(!a.overflow,'fits '+JSON.stringify({width,ui,density,a}));
    assert.deepEqual(a.controls,[1,1,1,1,1,1]);
    assert.equal(a.auth,false,'no local-address override exposed');
    assert.ok(Math.min(a.start.y,a.photo.y)>=Math.max(a.left.b,a.right.b),'wallpaper row follows settings stacks');
    assert.ok(a.profile.y>=Math.max(a.start.b,a.photo.b),'profiles after both editors');
    if(Math.abs(a.left.y-a.right.y)<2){
      assert.ok(a.photo.r<a.start.x && Math.abs(a.photo.y-a.start.y)<2,'editors aligned LTR in one row '+JSON.stringify(a));
      assert.ok(a.photo.h>0 && a.start.h>0 && Math.abs(a.photo.h-a.start.h)<60,'paired editors have similar heights '+JSON.stringify(a));
      assert.ok(a.gap<225,'no large blank below one stack '+JSON.stringify({width,ui,density,a}));
    }else{
      assert.ok(a.right.y>a.left.b && Math.abs(a.left.x-a.right.x)<2 && a.start.y>a.photo.b && Math.abs(a.start.x-a.photo.x)<2,'single-column reading order');
    }
    assert.deepEqual(await evaluate('window.__mutations'),[]);
    ran++;
  }
  if(process.env.APPEARANCE_BASELINE)assert.fail('Baseline stacks have both wallpaper cards in right column');
  console.log('PASS '+ran+' Appearance cases incl all three density and two UI modes; all original editor controls present and local-address permission untouched');

} finally {
  ws?.close();
  chrome.kill();
  await new Promise(r => { if (chrome.exitCode !== null) r(); else chrome.once('exit', r); });
  await rm(dir, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 }).catch(() => {});
}