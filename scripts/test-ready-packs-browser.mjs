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
  await rpc('Emulation.setDeviceMetricsOverride',{width:1340,height:960,deviceScaleFactor:1,mobile:false});
  function testWrites(){
    clearInterval(ZM.timer);window.presetWrites=[];window.presetPayload=null;
    const orig=window.fetch;
    const json=data=>new Response(JSON.stringify(data),{status:200,headers:{'Content-Type':'application/json'}});
    window.fetch=async (url,opts)=>{
      const cmd=String(url).split('/').pop();
      if(['backup_create','vpn_buckets'].includes(cmd))presetWrites.push(cmd);
      if(cmd==='backup_create')return json({ok:true,file:'fixture.zmb'});
      if(cmd==='vpn_buckets'){presetPayload=JSON.parse(opts.body);return json({job:'preset-1'});}
      if(cmd==='job_status')return json({exists:true,running:false,failed:false});
      if(cmd==='vpn_status'&&presetPayload){
        const prev=await (await orig(url,opts)).json();
        return json({...prev,buckets:presetPayload.buckets,buckets_off:presetPayload.off});
      }
      return orig(url,opts);
    };
  }
  await evaluate('('+testWrites.toString()+')()');
  await evaluate("(async()=>{ZM.uiMode='simple';await ZM.go('simple');})()");
  const w=(ms=75)=>new Promise(r=>setTimeout(r,ms));
  const q=(s)=>'document.querySelector('+JSON.stringify(s)+')';
  const click=(s)=>evaluate(q(s)+'.click()');
  const fill=(s,v,ev)=>evaluate('(()=>{const e='+q(s)+';e.value='+JSON.stringify(v)+';e.dispatchEvent(new Event('+JSON.stringify(ev)+',{bubbles:true}));})()');
  const snapshot=async name=>{const s=await rpc('Page.captureScreenshot',{format:'jpeg',quality:92,fromSurface:true});await writeFile('evidence/presets-'+name+'.jpg',Buffer.from(s.data,'base64'));};

  const divider=await evaluate("(()=>{const e=document.querySelector('#nav .zm-nav-more');return !!e&&getComputedStyle(e).borderTopWidth==='1px'&&getComputedStyle(e).borderTopStyle==='solid';})()");
  assert.ok(divider,'simple sidebar extra has a one-pixel divider');
  await snapshot('simple-divider');
  await click('[data-act=simplePresetOpen]'); await w();
  assert.ok(await evaluate("!!ZMRoutePresets.bundles.notebooklm && !!ZMRoutePresets.bundles.osu && !!document.querySelector('[data-preset-filter=ai]')"),'AI and games filters are available');
  await click('[data-preset-filter=ai]');await w();
  assert.ok(await evaluate("document.querySelectorAll('.zm-preset-list [data-preset]').length>=30"),'at least 30 individual AI kits');
  await snapshot('ai-more');
  await fill('#simplePresetSearch','notebooklm','input');await w();
  await click('[data-preset-detail=notebooklm] summary');await w();
  assert.equal(await evaluate("document.querySelector('[data-preset-detail=notebooklm] .zm-pack-official').getAttribute('href')"),'https://notebook.google.com/');
  assert.deepEqual(await evaluate("[...document.querySelectorAll('[data-preset-detail=notebooklm] [data-preset-address]')].map(e=>e.getAttribute('href'))"),['https://notebook.google.com/','https://notebooklm.google.com/']);
  await evaluate("Object.defineProperty(navigator,'clipboard',{configurable:true,value:{writeText:async t=>{window.presetClipboard=t;}}})");
  await click('[data-preset-detail=notebooklm] [data-act=presetCopyAddresses]');await w();
  assert.equal(await evaluate('window.presetClipboard'),"https://notebook.google.com/\nhttps://notebooklm.google.com/");
  await snapshot('all-links');
  assert.deepEqual(await evaluate('presetWrites'),[],'opening/copying links does not change routing');
  await fill('#simplePresetSearch','','input');await click('[data-preset-filter=games]');await w();
  await snapshot('games-more');
  await fill('#simplePresetSearch','осу','input');await w();
  assert.equal(await evaluate("document.querySelector('.zm-preset-list [data-preset]')?.dataset.preset"),'osu');
  await click('[data-preset-detail=osu] summary');await w();
  assert.equal(await evaluate("document.querySelector('[data-preset-detail=osu] .zm-pack-official').getAttribute('href')"),'https://osu.ppy.sh/');
  await click('.zm-pack-dialog [data-x=no]');
  await w();

  await click('[data-act=simplePresetOpen]'); await w();
  assert.ok(await evaluate("!!document.querySelector('#simplePresetSearch') && !!document.querySelector('.zm-brand-svg')"),'searchable cards have local SVG marks');

  assert.ok(await evaluate("!!ZMRoutePresets.bundles.rutracker && !!document.querySelector('[data-preset-filter=music]')"),'RuTracker and music filter are present');
  const lookup=async (text,id)=>{
    await fill('#simplePresetSearch',text,'input');await w();
    assert.equal(await evaluate("document.querySelector('.zm-preset-list [data-preset]')?.dataset.preset"),id,text);
  };
  await lookup('рутреккер','rutracker');
  await lookup('https://rutracker.org/forum/index.php','rutracker');
  await lookup('Яндекс.Музыка','yandexmusic');
  await lookup('МТС Music','kionmusic');
  await lookup('эпл музыка','applemusic');
  await lookup('cdn.modrinth.com','modrinth');
  assert.match(await evaluate("document.querySelector('.zm-preset-list').textContent"),/cdn\.modrinth\.com/);
  await fill('#simplePresetSearch','','input');
  await click('[data-preset-filter=music]');await w();
  assert.equal(await evaluate("document.querySelectorAll('.zm-preset-list [data-preset]').length"),15);
  assert.equal(await evaluate("document.querySelector('[data-preset-filter=music]').getAttribute('aria-pressed')"),'true');
  await snapshot('music-more');
  await fill('#simplePresetSearch','rutracker','input');await w();
  assert.equal(await evaluate("document.querySelectorAll('.zm-preset-list [data-preset]').length"),0,'filter limits scope');
  await click('[data-preset-filter=all]');await w();
  assert.equal(await evaluate("document.querySelector('.zm-preset-list [data-preset]')?.dataset.preset"),'rutracker');
assert.match(await evaluate("document.querySelector('[data-preset-count=rutracker]').textContent"),/1 правило/);
  await snapshot('rutracker-more');
  await click('[data-act=presetSearchClear]');await w();
  assert.equal(await evaluate("document.querySelector('#simplePresetSearch').value"),'');
  assert.equal(await evaluate("document.activeElement.id"),'simplePresetSearch');
  assert.deepEqual(await evaluate('presetWrites'),[]);

  const stats=await evaluate("(async()=>{const r=document.querySelector('.zm-preset-dialog');for(const d of r.querySelectorAll('[data-preset-group]'))d.open=true;await new Promise(r=>setTimeout(r,180));const cards=[...r.querySelectorAll('[data-preset]')];const ids=cards.map(x=>x.dataset.preset);const all=Object.keys(ZMRoutePresets.bundles);const missing=all.filter(x=>!ids.includes(x));const marks=[...r.querySelectorAll('.zm-brand-svg')];await Promise.all(marks.filter(e=>e.tagName==='IMG').map(e=>e.decode().catch(()=>{})));return {total:ids.length,missing,marks:marks.length,images:marks.filter(x=>x.tagName==='IMG').length,notLoaded:marks.filter(x=>x.tagName==='IMG'&&!x.naturalWidth).length};})()");
  assert.deepEqual(stats.missing,[]);
  const coverage=await evaluate("(()=>{const p=ZMRoutePresets;const all=Object.keys(p.bundles);const seen=Object.values(p.groups).flatMap(g=>g.bundles);return {total:all.length,duplicate:seen.length-new Set(seen).size,missing:all.filter(id=>!p.bundleLinks(id).home||p.bundleLinks(id).addresses.length!==new Set(p.bundles[id].domains).size).length};})()");
  assert.deepEqual(coverage,{total:142,duplicate:0,missing:0});
  assert.equal(stats.total,stats.marks);
  assert.equal(stats.notLoaded,0);
  assert.ok(stats.images>=40);
  await fill('#simplePresetSearch','ytimg','input'); await w();
  assert.deepEqual(await evaluate("[...document.querySelectorAll('.zm-preset-dialog [data-preset]')].map(e=>e.dataset.preset)"),['youtube','youtubemusic']);
  await click('[data-preset=youtube]');
  await click('[data-preset-detail=youtube] summary'); await w();
  assert.ok(await evaluate("document.querySelector('[data-preset-detail=youtube]').textContent.includes('Альтернативные адреса') && document.querySelector('[data-preset-detail=youtube]').textContent.includes('Служебные домены')"));
  const dis=await evaluate("(()=>{const all=ZMRoutePresets.collectPresetTargets; const sid='youtube.com';return [all(['youtube'],new Map([['youtube',new Set([sid])]]),'vpn').includes(sid),all(['dbd'],new Map(),'zapret').some(x=>/\\.exe$/i.test(x)),ZMRoutePresets.bundles.telegram.domains.includes('telegram-cdn.org')];})()");
  assert.deepEqual(dis,[false,false,true]);
  await snapshot('domain-detail');
  await fill('#simplePresetSearch','dead by','input'); await w();
  await click('[data-preset=dbd]');
  await click('[data-preset-detail=dbd] summary'); await w();
  assert.ok(await evaluate("document.querySelector('[data-preset-detail=dbd] input[data-preset-app=\"1\"]').disabled"));
  await fill('#simplePresetRoute','vpn','change');
  assert.equal(await evaluate("document.querySelector('[data-preset-detail=dbd] input[data-preset-app=\"1\"]').disabled"),false);
  assert.deepEqual(await evaluate('presetWrites'),[]);
  await fill('#simplePresetSearch','','input'); await w();
  await click('[data-preset-group=ai] summary'); await w();
  await snapshot('catalog');
  await rpc('Emulation.setDeviceMetricsOverride',{width:390,height:940,deviceScaleFactor:1,mobile:false});
  await fill('#simplePresetSearch','Telegram','input'); await w();
  await click('[data-preset-detail=telegram] summary'); await w();
  assert.ok(await evaluate("document.querySelector('[data-preset-detail=telegram]').textContent.includes('telegram-cdn.org')"));
  assert.ok(await evaluate("(()=>{const d=document.querySelector('.zm-preset-dialog');return d.scrollWidth-d.clientWidth<=2;})()"));
  assert.ok(await evaluate("document.querySelector('[data-act=simplePresetApply]').getBoundingClientRect().bottom<=innerHeight+1"),'confirmation button stays visible in a narrow window');
  await snapshot('mobile');
  await click('[data-act=simplePresetApply]');
  assert.ok(await evaluate("document.querySelector('.zm-dialog').textContent.includes('уникальных правил')"));
  assert.deepEqual(await evaluate('presetWrites'),[]);
  await click('.zm-dialog [data-x=no]');await w();
  assert.equal(await evaluate("document.querySelector('#simplePresetSearch').value"),'Telegram');
  assert.equal(await evaluate("document.querySelector('#simplePresetRoute').value"),'vpn');
  assert.deepEqual(await evaluate('presetWrites'),[]);
  await click('[data-preset=telegram]');
  await click('[data-act=simplePresetApply]');
  await click('.zm-dialog [data-x=yes]');await w(270);
  assert.deepEqual(await evaluate('presetWrites'),['backup_create','vpn_buckets']);
  const payload=await evaluate('presetPayload');
  assert.ok(payload.expected.buckets.direct.includes('app.exe'),'write carries previous rules');
  assert.ok(payload.buckets.vpn.includes('telegram.org') && payload.buckets.vpn.includes('googlevideo.com'));
  assert.ok(payload.buckets.vpn.includes('telegram-cdn.org'));
  assert.ok(payload.buckets.vpn.includes('DeadByDaylight-Win64-Shipping.exe'.toLowerCase()));
  console.log(JSON.stringify({stats,implemented:['logo-svg','search aliases','grouped domains','applications scoped to route','no writes before confirmation','mobile']}));

} finally {
  ws?.close();
  chrome.kill();
  await new Promise(r => { if (chrome.exitCode !== null) r(); else chrome.once('exit', r); });
  await rm(dir, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 }).catch(() => {});
}