import assert from 'node:assert/strict';
// Independent sidebar drag verification. Real CDP pointer drag, mocked API,
// no services. Usage: node independent-drag-check.mjs <uiRoot> <outDir> [matrix|deep|old]
import { spawn } from 'node:child_process';
import { mkdtemp, rm, mkdir, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { pathToFileURL } from 'node:url';

const root = resolve(process.argv[2]);
const outDir = resolve(process.argv[3]);
const phase = process.argv[4] || 'matrix'; const viewport=Number(process.env.AUDIT_WIDTH)||1400;
await mkdir(outDir, { recursive: true });

function fixture() {
  window.fetch = async (url) => {
    const cmd = String(url).split('/').pop();
    const status = { sys:{version:'test',dev:true}, jobs:[], ui_mode:'advanced', theme:'dark',
      theme_palette:{block_layout:'adaptive'}, appearance_revision:'1',
      zapret:{}, zapret2:{}, doh:{}, bytetube:{}, vpn:{}, routing:{}, settings:{} };
    const data = cmd==='status' ? status :
      cmd==='backup_list' ? {items:Array.from({length:5},(_,i)=>({name:'Автобэкап: перед изменением маршрутов № '+i,file:'auto-'+i+'.zmb',created:1797617820+i,size:4514816,auto:true,files:32,app:'1.3.20'}))} :
      cmd==='self_check' ? {} :
      cmd==='architecture_source' ? {code:'package example\nfunc Start() error { return nil }\n'} :
      cmd==='zapret_status' ? {installed:true,running:true,enabled:true,version:'test',strategy:'v7'} :
      cmd==='z2_status' ? {installed:true,running:true,enabled:true,version:'test'} : cmd==='z2_list_get' ? {items:[{i:1,on:true,label:'Demo',text:'fixture'}]} : cmd==='z2_blob_get' ? {items:[],total:0} : cmd==='bt_status' ? {installed:true,running:true,config:{version:'test',port:1080,opts:'fixture',default_domains:true},presets:[],default_list:['example.test'],domains:1} : cmd==='lists_status' ? {lists:[]} :
      cmd==='test_status' ? {has:{},auto:{}} :
      cmd==='hosts_status' ? {items:Array.from({length:18},(_,i)=>({id:'filter'+i,title:'Сервис '+(i+1),count:i+1,enabled:false}))} :
      cmd === 'doh_status' ? { installed: true, running: true, mode: 'proxy', providers: [{ id: 'cloudflare', title: 'Cloudflare', group: 'plain' },{ id: 'google', title: 'Google', group: 'plain' },{ id: 'demo', title: 'Demo provider', group: 'geo' }], own: [], adapters: ['Ethernet','Tailscale','Wi-Fi'].map(name=>({name,desc:'Test adapter',current:'192.0.2.1',static4:true})), stats: { queries: 218,cache_hits:112,errors:0,server_ips:'192.0.2.1' }, boot_check:{need:true,host:'dns.example.test',src:'provider',ok:2,total:2,list:[{ip:'192.0.2.1',ok:true},{ip:'192.0.2.2',ok:true}]}, failover:{fo:true,direct:true,pref:'cloudflare',active:'cloudflare',chain:['google'],events:[{at:1766123400000,text:'Fixture failover event'}]} } :
      cmd==='awg_status' ? {client:true,endpoints:[],i1_kinds:['quic'],tunnels:[{name:'Test',running:true}]} :
      cmd==='rt_groups' ? {groups:[{name:'VPN',type:'Selector',now:'Berlin',nodes:Array.from({length:14},(_,i)=>({name:['Berlin Premium','Amsterdam Fast','Helsinki Standard'][i%3]+' '+(i+1),delay:41+i*7}))},{name:'VPN auto',type:'URLTest',now:'Amsterdam',nodes:[]}]} :
      cmd==='rt_status' ? {installed:true,mode:'off',config:{steer:{services:[]},mixomo:{},sections:[{id:'a',name:'test',mode:'warp',services:[]}]},services:[{id:'test',title:'Test'}]} :
      cmd==='system_status' ? {mirrors:[{ID:'',Name:'Прямое соединение'}],mirror:'',port:17777} :
      cmd==='vpn_status' ? {installed:true,enabled:true,running:true,ready:true,nodes:[{name:'Test',bad:false,country:{code:'DE',name:'Германия',flag:'DE'},active:true}],subs:[],buckets:{vpn:'example.com',direct:'app.exe',zapret:''},buckets_off:{},active_label:'Test'} :
      cmd==='vpn_apps' ? {running:[{exe:'app.exe'}],installed:[{exe:'other.exe',name:'Other'}]} :
      {items:[],jobs:[],routes:[],subs:[],nodes:[],buckets:{},off:{}};
    return new Response(JSON.stringify(data), {status:200,headers:{'Content-Type':'application/json'}});
  };
}

const dir = await mkdtemp(join(tmpdir(), 'zm-sidebar-independent-'));
const chrome = spawn(process.env.CHROMIUM, ['--headless=new','--no-sandbox','--disable-gpu','--disable-dev-shm-usage',
  '--disable-background-networking','--remote-debugging-port=0','--user-data-dir='+dir,'about:blank'],
  {stdio:['ignore','ignore','pipe']});
let ws;
const sleep = ms => new Promise(r=>setTimeout(r,ms));
try {
  const endpoint = await new Promise((ok,fail)=>{
    let log=''; const t=setTimeout(()=>fail(Error('Chromium timeout')),20000);
    chrome.on('error',fail);
    chrome.stderr.on('data',c=>{log+=c;const m=log.match(/DevTools listening on (ws:\/\/\S+)/);if(m){clearTimeout(t);ok(m[1]);}});
  });
  const base = new URL(endpoint);
  const pages = await (await fetch('http://'+base.host+'/json/list')).json();
  ws = new WebSocket(pages.find(p=>p.type==='page').webSocketDebuggerUrl);
  await new Promise((ok,fail)=>{ws.onopen=ok;ws.onerror=fail;});
  let seq=0; const pending=new Map(); let frames=[]; let recording=false;
  const rpc=(method,params={})=>new Promise((res,rej)=>{const id=++seq;pending.set(id,{resolve:res,reject:rej});ws.send(JSON.stringify({id,method,params}));});
  ws.onmessage=({data})=>{
    const m=JSON.parse(data);
    if(m.method==='Page.screencastFrame'){
      if(recording) frames.push(m.params.data);
      void rpc('Page.screencastFrameAck',{sessionId:m.params.sessionId});
      return;
    }
    const p=pending.get(m.id); if(!p)return; pending.delete(m.id);
    m.error?p.reject(Error(m.error.message)):p.resolve(m.result);
  };
  const evaluate=async expr=>{
    const r=await rpc('Runtime.evaluate',{expression:expr,awaitPromise:true,returnByValue:true});
    if(r.exceptionDetails) throw Error(r.exceptionDetails.exception?.description||'eval failed');
    return r.result.value;
  };
  await rpc('Page.enable');
  await rpc('Network.enable');
  await rpc('Network.setBlockedURLs',{urls:['http://*','https://*']});
  await rpc('Emulation.setEmulatedMedia',{features:[{name:'prefers-reduced-motion',value:'no-preference'}]});
  await rpc('Page.addScriptToEvaluateOnNewDocument',{source:'('+fixture.toString()+')()'});
  await rpc('Emulation.setDeviceMetricsOverride',{width:viewport,height:1000,deviceScaleFactor:1,mobile:false});
  await rpc('Page.navigate',{url:pathToFileURL(join(root,'internal/web/ui/index.html')).href});
  let ready=false;
  for(let i=0;i<100;i++){try{ready=await evaluate("typeof ZM!=='undefined'&&!!ZM.cur");}catch{} if(ready)break; await sleep(100);}
  if(!ready) throw Error('SPA did not start');
  await evaluate('clearInterval(ZM.timer); localStorage.removeItem("zm.sidebar-size.v1")');
  for(let i=0;i<50;i++){ if(!await evaluate("!!document.getElementById('startup-screen')")) break; await sleep(100); }

  await rpc('Emulation.setEmulatedMedia',{features:[{name:'prefers-reduced-motion',value:'reduce'}]});




  const setup=()=>{
    ZM.uiMode='advanced';
    const original=window.fetch;
    const json=data=>Promise.resolve(new Response(JSON.stringify(data),{headers:{'Content-Type':'application/json'}}));
    const pack=id=>ZMRoutePresets.bundles[id].domains;
    const rules={vpn:[...pack('vk').map((x,i)=>i===0?' *.'+x.toUpperCase()+'. ':x),...pack('instagram'),...pack('facebook')].join('\n'),direct:pack('x').join('\n'),zapret:''};
    const off={vpn:[pack('instagram')[1],...pack('facebook')].join('\n')};
    window.presetFixture={reads:0,writes:[]};
    // An unrelated Simple view snapshot would falsely mark Reddit if reused from VPN.
    simpleRouteState=ZMRoutePresets.parseBuckets({vpn:pack('reddit').join('\n')},{});
    simpleStatus={buckets:{vpn:pack('reddit').join('\n')},buckets_off:{}};
    window.fetch=async (url,opts)=>{
      const cmd=String(url).split('/').pop();
      if(['vpn_buckets','backup_create'].includes(cmd))presetFixture.writes.push(cmd);
      if(cmd==='vpn_status'){
        presetFixture.reads++;
        const data=await (await original(url,opts)).json();
        return json({...data,buckets:rules,buckets_off:off});
      }
      return original(url,opts);
    };
  };
  await evaluate('('+setup.toString()+')()');
  await evaluate("(async()=>{await ZM.go('vpn');await new Promise(r=>setTimeout(r,150));})()");
  const click=selector=>evaluate('(()=>{const e=document.querySelector('+JSON.stringify(selector)+');if(!e)throw Error('+JSON.stringify(selector)+');e.click();})()');
  const fill=(selector,value,event)=>evaluate("(()=>{const n=document.querySelector("+JSON.stringify(selector)+");n.value="+JSON.stringify(value)+";n.dispatchEvent(new Event("+JSON.stringify(event)+",{bubbles:true}));})()");
  const membership=id=>evaluate("(()=>{const e=document.querySelector('[data-preset-membership='+ "+JSON.stringify(id)+" +']');return [e.hidden,e.dataset.state,e.textContent];})()");
  const wait=(ms=100)=>new Promise(r=>setTimeout(r,ms));
  const reads=await evaluate('presetFixture.reads');
  await click('[data-act=simplePresetOpen]');
  await evaluate("(()=>{const g=document.querySelector('[data-preset-group=social]');if(!g.open)g.open=true;g.scrollIntoView({block:'start'});})()");
  await wait();
  assert.match((await membership('vk'))[2],/Добавлен.*Через VPN/,'VPN uses its own saved buckets, including normalized rules');
  assert.equal((await membership('vk'))[1],'full');
  assert.match((await membership('instagram'))[2],/частично.*3\/5.*выключенные/);
  assert.match((await membership('facebook'))[2],/выключены.*Через VPN/);
  assert.equal((await membership('facebook'))[1],'disabled');
  assert.match((await membership('x'))[2],/Добавлен.*Напрямую/);
  assert.equal((await membership('reddit'))[0],true,'does not read stale Simple bucket');
  assert.match(await evaluate("document.querySelector('[data-preset-group=social] .zm-category-count').textContent"),/^Выбрано 0\/\d+$/);
  assert.equal(await evaluate("document.querySelector('[data-preset=vk]').checked"),false,'installed pack remains unselected');
  const zero=await rpc('Page.captureScreenshot',{format:'png',fromSurface:true});
  await writeFile(join(outDir,'catalog-status-zero-1450.png'),Buffer.from(zero.data,'base64'));
  await click('[data-preset=vk]');
  await fill('#simplePresetRoute','direct','change');
  assert.match((await membership('vk'))[2],/Через VPN/,'selected destination does not rewrite existing route badge');
  assert.match(await evaluate("document.querySelector('[data-preset-group=social] .zm-category-count').textContent"),/^Выбрано 1\/\d+$/);
  assert.equal(await evaluate('presetFixture.reads'),reads,'opening and changing selection are purely UI');
  for(const width of [1450,390]) {
    await rpc('Emulation.setDeviceMetricsOverride',{width,height:970,deviceScaleFactor:1,mobile:false});
    await evaluate("document.querySelector('[data-preset-group=social]').scrollIntoView({block:'start',behavior:'instant'})");
    const overflow=await evaluate("(()=>{const n=document.querySelector('.zm-preset-list');return n.scrollWidth-n.clientWidth;})()");
    assert.ok(overflow<=2, 'catalog must not scroll horizontally: '+overflow);
    const img=await rpc('Page.captureScreenshot',{format:'png',fromSurface:true});
    await writeFile(join(outDir,'catalog-status-'+width+'.png'),Buffer.from(img.data,'base64'));
  }
  await evaluate("ZM.pages.vpn.st=null");
  await fill('#simplePresetRoute','vpn','change');
  assert.equal((await membership('vk'))[1],'full','current editor remains authoritative without status');
  await evaluate("vpnBkState=null");
  await fill('#simplePresetRoute','vpn','change');
  assert.equal(await evaluate("document.querySelector('[data-preset-membership-unavailable]').hidden"),false);
  assert.equal((await membership('vk'))[0],true);
  assert.deepEqual(await evaluate('presetFixture.writes'),[]);
  console.log('PASS saved VPN membership full/partial/disabled/other route, normalized wildcard, independent count, stale Simple isolation, unavailable state, no reads/writes from catalog');
} finally {
  ws?.close(); chrome.kill();
  await new Promise(r=>{if(chrome.exitCode!==null)r();else chrome.once('exit',r);});
  await rm(dir,{recursive:true,force:true,maxRetries:10,retryDelay:200}).catch(()=>{});
}
