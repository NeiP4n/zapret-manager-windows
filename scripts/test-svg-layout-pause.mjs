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
      cmd==='self_check' ? {} :
      cmd==='architecture_source' ? {code:'package example\nfunc Start() error { return nil }\n'} :
      cmd==='zapret_status' ? {installed:true,running:true,enabled:true,version:'test',strategy:'v7'} :
      cmd==='z2_status' ? {installed:true,running:true,enabled:true,version:'test'} : cmd==='z2_list_get' ? {items:[{i:1,on:true,label:'Demo',text:'fixture'}]} : cmd==='z2_blob_get' ? {items:[],total:0} : cmd==='bt_status' ? {installed:true,running:true,config:{version:'test',port:1080,opts:'fixture',default_domains:true},presets:[],default_list:['example.test'],domains:1} : cmd==='lists_status' ? {lists:[]} :
      cmd==='test_status' ? {has:{},auto:{}} :
      cmd==='hosts_status' ? {items:Array.from({length:18},(_,i)=>({id:'filter'+i,title:'Сервис '+(i+1),count:i+1,enabled:false}))} :
      cmd === 'doh_status' ? { installed: true, running: true, mode: 'proxy', providers: [{ id: 'cloudflare', title: 'Cloudflare', group: 'plain' },{ id: 'google', title: 'Google', group: 'plain' },{ id: 'demo', title: 'Demo provider', group: 'geo' }], own: [], adapters: ['Ethernet','Tailscale','Wi-Fi'].map(name=>({name,desc:'Test adapter',current:'192.0.2.1',static4:true})), stats: { queries: 218,cache_hits:112,errors:0,server_ips:'192.0.2.1' }, boot_check:{need:true,host:'dns.example.test',src:'provider',ok:2,total:2,list:[{ip:'192.0.2.1',ok:true},{ip:'192.0.2.2',ok:true}]}, failover:{fo:true,direct:true,pref:'cloudflare',active:'cloudflare',chain:['google'],events:[{at:1766123400000,text:'Fixture failover event'}]} } :
      cmd==='awg_status' ? {client:true,endpoints:[],i1_kinds:['quic'],tunnels:[{name:'Test',running:true}]} :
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
  const ids = ['monitor','appearance','mixomo'];
  const mouse=(type,x,y)=>rpc('Input.dispatchMouseEvent',{type,x,y,button:'left',buttons:type==='mouseReleased'?0:1,clickCount:type==='mouseMoved'?0:1});

  async function dragCell(pageId, mode, record=false){
    await evaluate(`(async()=>{
      ZM.uiMode=${JSON.stringify(pageId)}==='simple'?'simple':'advanced';
      document.documentElement.dataset.sidebar='left';
      ZM.applyPalette({block_layout:${JSON.stringify(mode)},font_size:14,line_height:150,letter_spacing:0,media:''});
      await ZM.go(${JSON.stringify(pageId)});
      ZM.applyPalette({block_layout:${JSON.stringify(mode)},font_size:14,line_height:150,letter_spacing:0,media:''});
      document.querySelector('.sidebar-resize').dispatchEvent(new MouseEvent('dblclick',{bubbles:true}));
      await new Promise(r=>setTimeout(r,220));
    })()`);
    const start = await evaluate(`(()=>{
      const side=document.getElementById('side'),g=side.querySelector('.sidebar-resize').getBoundingClientRect();
      const p=document.getElementById('page');
      if(ZM.cur==='doh')p.querySelector('.doh-adapters')?.scrollIntoView({block:'center'});
      return {route:ZM.cur,x:g.left+g.width/2,y:g.top+30,side:side.offsetWidth,
        held:document.documentElement.classList.contains('sidebar-resizing'), cols:getComputedStyle(p.querySelector('.dashboard-flow')||p).gridTemplateColumns.trim().split(/\\s+/).length,
        error:p.innerText.startsWith('Ошибка')?p.innerText.slice(0,100):''};
    })()`);
    await evaluate(`(()=>{
      const p=document.getElementById('page'),side=document.getElementById('side');
      const cards=[...p.querySelectorAll('.zm-card')].filter(e=>e.getClientRects().length).slice(0,14);
      if(!window.__origAnimate) window.__origAnimate=Element.prototype.animate;
      window.__waapi=0;
      Element.prototype.animate=function(k,o){if(p.contains(this)&&Array.isArray(k)&&k.some(f=>f.translate))window.__waapi++;return window.__origAnimate.call(this,k,o);};
      const opacityOf=e=>{let n=1;for(let cur=e;cur&&cur!==p.parentElement;cur=cur.parentElement)n*=Number(getComputedStyle(cur).opacity);return n;};
      window.__trace=[]; window.__sampling=true;window.__intentionalPause=false;
      function frame(t){
        if(!window.__sampling)return;
        const boxes=cards.map(e=>{const b=e.getBoundingClientRect();return [Math.round(b.left*10)/10,Math.round(b.top*10)/10,Math.round(b.width*10)/10,Math.round(b.height*10)/10,opacityOf(e)];});
        let overlaps=0;
        for(let i=0;i<cards.length;i++)for(let j=i+1;j<cards.length;j++){
          if(cards[i].contains(cards[j])||cards[j].contains(cards[i]))continue;
          const a=boxes[i],b=boxes[j];
          if(Math.min(a[0]+a[2],b[0]+b[2])-Math.max(a[0],b[0])>3&&Math.min(a[1]+a[3],b[1]+b[3])-Math.max(a[1],b[1])>3)overlaps++;
        }
        const pr=p.getBoundingClientRect();
        window.__trace.push({t:Math.round(t),side:side.offsetWidth,pageLeft:Math.round(pr.left*10)/10,pageW:Math.round(pr.width),
          held:document.documentElement.classList.contains('sidebar-resizing'), cols:getComputedStyle(p.querySelector('.dashboard-flow')||p).gridTemplateColumns.trim().split(/\\s+/).length,boxes,overlaps,waapi:window.__waapi,pause:window.__intentionalPause,
          overflow:document.documentElement.scrollWidth-innerWidth});
        requestAnimationFrame(frame);
      }
      requestAnimationFrame(frame);
    })()`);
    if(record){
      frames=[]; recording=true;
      await rpc('Page.startScreencast',{format:'jpeg',quality:62,maxWidth:960,maxHeight:686,everyNthFrame:2});
    }
    // One continuous pointer drag: right 300, reverse to -70, reverse to +130, back to 0.
    const waypoints=process.env.QA_PAUSE==="1"?[264,300,-70,130,0]:[300,-70,130,0];
    const segments=[]; let middleShot=false;
    await mouse('mousePressed',start.x,start.y);
    let current=0;
    for(const target of waypoints){
      const step = target>current?36:-36;
      const segStart=Date.now();
      for(let d=current+step; step>0?d<=target:d>=target; d+=step){
        await mouse('mouseMoved',start.x+d,start.y);
        await sleep(8);
        if(d>185 && !middleShot){
          middleShot=true;
          const shot=await rpc('Page.captureScreenshot',{format:'jpeg',quality:68});
          await mkdir(join(outDir,'mid'),{recursive:true});
          await writeFile(join(outDir,'mid',pageId+'-'+mode+'.jpg'),Buffer.from(shot.data,'base64'));
        }
      }
      if(current!==target && (target-current)%36!==0){ await mouse('mouseMoved',start.x+target,start.y); await sleep(16); }
      if(target===264){
        const started=Date.now();
        await evaluate('window.__intentionalPause=true');
        async function proof(label){
          const a=await rpc('Page.captureScreenshot',{format:'jpeg',quality:68});
          await writeFile(join(outDir,pageId+'-'+mode+'-'+label+'.jpg'),Buffer.from(a.data,'base64'));
        }
        await proof('pause-start');
        await sleep(Math.max(0,380-(Date.now()-started)));
        await proof('pause-end');
        await evaluate('window.__intentionalPause=false');
      }
      segments.push({from:current,to:target,ms:Date.now()-segStart});
      current=target;
    }
    await mouse('mouseReleased',start.x,start.y);
    await sleep(320);
    if(record){ recording=false; await rpc('Page.stopScreencast'); }
    const trace=await evaluate('window.__sampling=false; window.__trace');
    const end=await evaluate(`(()=>{const side=document.getElementById('side'),p=document.getElementById('page');
      return {side:side.offsetWidth,held:document.documentElement.classList.contains('sidebar-resizing'), cols:getComputedStyle(p.querySelector('.dashboard-flow')||p).gridTemplateColumns.trim().split(/\\s+/).length,
      dragging:document.documentElement.classList.contains('sidebar-resizing')};})()`);
    // Metrics
    let maxFrameGap=0, stalls=0, teleports=0, maxTeleport=0, overlapFrames=0, maxOverlaps=0, maxOverflow=0;
    const teleportEvents=[];
    for(let i=1;i<trace.length;i++){
      const gap=trace[i].t-trace[i-1].t;
      maxFrameGap=Math.max(maxFrameGap,gap);
      if(gap>50) stalls++;
      overlapFrames+=trace[i].overlaps?1:0;
      maxOverlaps=Math.max(maxOverlaps,trace[i].overlaps);
      maxOverflow=Math.max(maxOverflow,trace[i].overflow);
      const pageDx=trace[i].pageLeft-trace[i-1].pageLeft;
      for(let c=0;c<Math.min(trace[i].boxes.length,trace[i-1].boxes.length);c++){
        const dx=(trace[i].boxes[c][0]-trace[i-1].boxes[c][0])-pageDx;
        const dy=trace[i].boxes[c][1]-trace[i-1].boxes[c][1];
        const dist=Math.hypot(dx,dy);
        if(dist>80 && !trace[i].pause && !trace[i-1].pause && trace[i].held && trace[i].boxes[c][4]>.65 && trace[i].boxes[c][1]<1000 && trace[i].boxes[c][1]+trace[i].boxes[c][3]>0){teleports++; if(teleportEvents.length<8)teleportEvents.push({frame:i,card:c,dx:Math.round(dx),dy:Math.round(dy),side:trace[i].side,cols:trace[i].cols});}
        if(!trace[i].pause && !trace[i-1].pause && trace[i].held && trace[i].boxes[c][4]>.65 && trace[i].boxes[c][1]<1000 && trace[i].boxes[c][1]+trace[i].boxes[c][3]>0)maxTeleport=Math.max(maxTeleport,dist);
      }
    }
    const colsSeen=[...new Set(trace.map(r=>r.cols))];
    const sideMin=Math.min(...trace.map(r=>r.side)), sideMax=Math.max(...trace.map(r=>r.side));
    const result={page:pageId,actualRoute:start.route,mode,width:viewport,startSide:start.side,endSide:end.side,startCols:start.cols,endCols:end.cols,
      colsSeen,sideMin,sideMax,frames:trace.length,waapi:trace.at(-1)?.waapi||0,
      maxFrameGap,stalls,teleports,maxTeleport:Math.round(maxTeleport),teleportEvents,
      overlapFrames,maxOverlaps,maxOverflow,dragging:end.dragging,error:start.error,segments,
      screencastFrames:record?frames.length:0};
    if(record){
      const name=`${pageId}-${mode}`;
      const fdir=join(outDir,'frames',name);
      await mkdir(fdir,{recursive:true});
      for(let i=0;i<frames.length;i++) await writeFile(join(fdir,String(i).padStart(4,'0')+'.jpg'),Buffer.from(frames[i],'base64'));
      await writeFile(join(outDir,name+'-trace.json'),JSON.stringify(trace));
      result.framesDir=fdir;
    }
    console.log(JSON.stringify(result));
    return result;
  }

  const results=[];
  if(phase==='single'){results.push(await dragCell(process.env.TEST_PAGE||'appearance',process.env.TEST_MODE||'adaptive',true));} else if(phase==='matrix'){
    for(const mode of ['adaptive','compact','stretch'])
      for(const id of ids) results.push(await dragCell(id,mode,false));
  } else if(phase==='deep'){
    for(const mode of ['adaptive','compact','stretch']) results.push(await dragCell('dash',mode,true));
    results.push(await dragCell('hosts','adaptive',true));
    results.push(await dragCell('appearance','compact',true));
    results.push(await dragCell('vpn','stretch',true));
  } else if(phase==='old'){
    results.push(await dragCell('dash','adaptive',true));
    results.push(await dragCell('dash','compact',false));
    results.push(await dragCell('dash','stretch',false));
  }
  await writeFile(join(outDir,phase+'-results.json'),JSON.stringify(results,null,1));
  const bad=results.filter(r=>r.actualRoute!==r.page||r.error||r.dragging||r.maxOverflow>1||r.overlapFrames>0||r.teleports>0||Math.abs(r.endSide-r.startSide)>2);
  if(bad.length)process.exitCode=1;
  console.log('SUMMARY',phase,'cells',results.length,'bad',bad.length,
    'maxTeleport',Math.max(...results.map(r=>r.maxTeleport)),
    'overlapFrames',results.reduce((a,r)=>a+r.overlapFrames,0),
    'stalls',results.reduce((a,r)=>a+r.stalls,0),
    'waapiMax',Math.max(...results.map(r=>r.waapi)));
} finally {
  ws?.close(); chrome.kill();
  await new Promise(r=>{if(chrome.exitCode!==null)r();else chrome.once('exit',r);});
  await rm(dir,{recursive:true,force:true,maxRetries:10,retryDelay:200}).catch(()=>{});
}
