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
      cmd === 'lists_status' ? { lists: [] } :
      cmd === 'test_status' ? { has: {}, auto: {} } :
      cmd === 'hosts_status' ? { items: Array.from({ length: 18 }, (_, i) => ({ id: 'filter' + i, title: 'Сервис ' + (i + 1), count: i + 1, enabled: false })) } :
      cmd === 'doh_status' ? { installed: true, running: true, mode: 'proxy', providers: [{ id: 'cloudflare', title: 'Cloudflare', group: 'plain' }], own: [], adapters: [], stats: { queries: 1, cache_hits: 0, errors: 0 } } :
      cmd === 'awg_status' ? { client: true, endpoints: [], i1_kinds: ['quic'], tunnels: [{ name: 'Test', running: true }] } :
      cmd === 'rt_status' ? { installed: true, mode: 'off', config: { steer: {}, mixomo: {}, sections: [{ id: 'a', name: 'test', mode: 'warp', services: [] }] }, services: [{ id: 'test', title: 'Test' }] } :
      cmd === 'system_status' ? { mirrors: [{ ID: '', Name: 'Прямое соединение' }], mirror: '', port: 17777 } :
      cmd === 'vpn_status' ? { installed: true, enabled: true, running: true, ready: true, nodes: [{ name: 'Test', bad: false, country: { code: 'DE', name: 'Германия', flag: 'DE' }, active: true }], subs: [], buckets: { vpn: 'example.com', direct: 'app.exe', zapret: '' }, buckets_off: {}, active_label: 'Test' } :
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

  await rpc('Emulation.setDeviceMetricsOverride', {width:1400,height:1000,deviceScaleFactor:1,mobile:false});
  const mouse = (type,x,y) => rpc('Input.dispatchMouseEvent',{type,x,y,button:'left',buttons:type==='mouseReleased'?0:1,clickCount:type==='mouseMoved'?0:1});
  async function measure(){
    return evaluate(`(async()=>{
      await new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(()=>requestAnimationFrame(r))));
      const side=document.getElementById('side'), p=document.getElementById('page');
      const g=side.querySelector('.sidebar-resize').getBoundingClientRect();
      const card=[...p.querySelectorAll('.zm-card')].find(e=>e.getBoundingClientRect().width>0) || p, heading=card.querySelector('h3'), h=heading?.getBoundingClientRect().width?heading:card;
      const r=h.getBoundingClientRect(), c=getComputedStyle(p);
      return {x:g.left+g.width/2,y:g.top+25,side:side.offsetWidth,left:r.left,width:r.width,
        columns:c.gridTemplateColumns.trim().split(/\\s+/).length,rows:c.gridAutoRows,
        top:r.top,dragging:document.documentElement.classList.contains('sidebar-resizing')};
    })()`);
  }
  const results=[];
  await mkdir('evidence', {recursive:true});
  for (const width of [1400,900]) {
    await rpc('Emulation.setDeviceMetricsOverride',{width,height:1000,deviceScaleFactor:1,mobile:false});
    for (const mode of ['adaptive','compact','stretch']) {
      const result=await evaluate(`(async()=>{
        await ZM.go('dash');
        ZM.applyPalette({block_layout:'${mode}',font_size:14,line_height:150});
        document.documentElement.dataset.sidebar='left';
        document.querySelector('.sidebar-resize').dispatchEvent(new MouseEvent('dblclick',{bubbles:true}));
        window.dispatchEvent(new Event('sidebar-resize-end'));
        await new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(()=>requestAnimationFrame(r))));
        const p=document.querySelector('#page'), loc=(q)=>p.querySelector(q), rect=e=>e?e.getBoundingClientRect().toJSON():null;
        const stack=(q)=>{const s=loc(q);return s?[...s.children].filter(e=>e.getBoundingClientRect().height>0).map(rect):[]};
        const traffic=loc('.dashboard-traffic'), events=loc('.dashboard-events-card');
        return {traffic:rect(traffic),events:rect(events),components:rect(loc('.dashboard-components')),
          left:stack('.dashboard-stack-status'),right:stack('.dashboard-stack-data'),
          page:rect(p),flow:rect(loc('.dashboard-flow')),
          padding:parseFloat(getComputedStyle(traffic).paddingLeft),font:parseFloat(getComputedStyle(events).fontSize),
          actions:p.querySelectorAll('[data-act],[href]').length,
          scroll:p.scrollWidth,client:p.clientWidth};
      })()`);
      const shot=await rpc('Page.captureScreenshot',{format:'png'});
      await writeFile('evidence/dashboard-'+width+'-'+mode+'.png',Buffer.from(shot.data,'base64'));
      console.log(width,mode,JSON.stringify(result));
      results.push({width,mode,...result});
    }
  }
  for(const d of results){
    const tag=d.width+'/'+d.mode;
    assert.ok(d.left.length>=2 && d.right.length>=2,tag+' both stacks retain their controls');
    assert.ok(Math.abs(d.traffic.width-d.flow.width)<=2 && d.traffic.bottom<=d.flow.top,tag+' route spans the full row before the stacks');
    for(const stack of [d.left,d.right]) for(let i=1;i<stack.length;i++){
      const gap=stack[i].top-stack[i-1].bottom;
      assert.ok(gap>=-1&&gap<=26,tag+' stack gap '+gap);
    }
    assert.ok(d.scroll<=d.client+2 && d.actions>10,tag+' page overflow or missing controls');
    if(d.width===1400){
      assert.ok(Math.abs(d.left[0].top-d.right[0].top)<=2,tag+' both columns start at the same row');
      assert.ok(d.events.width>280,tag+' journal retains a readable width');
      assert.ok(Math.abs(d.events.left-d.components.left)<=2,tag+' journal aligns with data column');
    }else{
      assert.ok(d.right[0].top>=d.left.at(-1).bottom,tag+' narrow workspace stacks in order');
      assert.ok(Math.abs(d.right[0].left-d.left[0].left)<=2,tag+' narrow workspace aligns columns');
    }
    console.log('PASS dashboard layout '+tag);
  }
  const modes=results.filter(d=>d.width===1400);
  assert.ok(modes[1].padding<modes[0].padding,'compact padding shrinks');
  assert.equal(modes[1].font,modes[0].font,'compact font remains readable');
  assert.ok(modes[2].events.width>modes[0].events.width+35,'stretch gives data more useful width');

} finally {
  ws?.close();
  chrome.kill();
  await new Promise(r => { if (chrome.exitCode !== null) r(); else chrome.once('exit', r); });
  await rm(dir, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 }).catch(() => {});
}