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
  window.__consoleEnabled=false; window.__consoleDeny=false; window.__consoleRequests=[];
  window.fetch = async (url, opts) => {
    const cmd = String(url).split('/').pop();
    const status = { sys:{version:'test',dev:true}, jobs:[], ui_mode:'advanced', theme:'dark',
      theme_palette:{block_layout:'adaptive'}, appearance_revision:'1',
      zapret:{}, zapret2:{}, doh:{}, bytetube:{}, vpn:{}, routing:{}, settings:{} };
    if(cmd==='console_path_get'){
      await new Promise(r=>setTimeout(r,400));
      return new Response(JSON.stringify(window.__pathState),{status:200,headers:{'Content-Type':'application/json'}});
    }
    if(cmd==='console_cli_install'||cmd==='console_path_install'){
      const body=JSON.parse(opts?.body||'{}');
      if(body.confirm!==true||body.scope!==(window.__pathState.scope||'machine'))throw Error('Confirmation missing or wrong scope');
      window.__pathRequests.push(cmd);
      await new Promise(r=>setTimeout(r,80));
      if(window.__pathDeny)return new Response(JSON.stringify({error:'fixture path denied'}),{status:403,headers:{'Content-Type':'application/json'}});
      if(cmd==='console_cli_install')window.__pathState.installed=true;
      else {
        if(!window.__pathState.installed)throw Error('PATH called for absent CLI');
        window.__pathState.in_path=true;
      }
      return new Response(JSON.stringify(window.__pathState),{status:200,headers:{'Content-Type':'application/json'}});
    }
    if(cmd==='console_access_set'){
      const data=JSON.parse(opts?.body||'{}');
      window.__consoleRequests.push(data.enabled);
      if(window.__consoleDeny) return new Response(JSON.stringify({error:'fixture denied'}),{status:403,headers:{'Content-Type':'application/json'}});
      window.__consoleEnabled=data.enabled;
    }
    const data = (cmd==='console_access_get'||cmd==='console_access_set') ? {enabled:window.__consoleEnabled} : cmd==='status' ? status :
      cmd==='backup_list' ? {items:Array.from({length:5},(_,i)=>({name:'Автобэкап: перед изменением маршрутов № '+i,file:'auto-'+i+'.zmb',created:1797617820+i,size:4514816,auto:true,files:32,app:'1.3.20'}))} :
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

  await rpc('Emulation.setEmulatedMedia',{features:[{name:'prefers-reduced-motion',value:'reduce'}]});
  const all=['system'];
  const modes=(process.env.TEST_MODES||'compact,stretch,adaptive').split(',');
  const uis=(process.env.TEST_UIS||'advanced,simple').split(',');
  const report=[];
  async function prepare(){
    const p=document.querySelector('#page');
    const auto=p.querySelector('#bkp .bkp-auto');
    if(!auto||auto.open||!auto.querySelector('summary').textContent.includes('(5)')||p.querySelector('#bkp > .bkp-list'))throw Error('Automatic backups should start collapsed');
    auto.querySelector('summary').click();
    if(!auto.open||auto.querySelectorAll('[data-act=bkprev]').length!==5)throw Error('Missing backup previews');
    auto.querySelector('summary').click();
    const card=p.querySelector('.system-console-card');
    if(!card)throw Error('Console card did not render');
    const details=card.querySelector('.system-console-details');
    const status=card.querySelector('.system-console-setup-status');
    const pathStatus=card.querySelector('.system-console-path-status');
    const reason=card.querySelector('#system-console-path-reason');
    const install=card.querySelector('[data-act=consoleCLIInstall]');
    const path=card.querySelector('[data-act=consolePathInstall]');
    const toggle=card.querySelector('#system-console-access');
    const settle=(ms=120)=>new Promise(r=>setTimeout(r,ms));
    const requested=action=>window.__pathRequests.filter(x=>x===action).length;
    if(toggle.checked||toggle.disabled||!details.hidden||!install.disabled||!path.disabled||!pathStatus.textContent.includes('Проверяем'))throw Error('Setup did not load independently');
    await settle(480);
    const visibleActions=()=>[...card.querySelectorAll('.system-console-setup-actions button')].filter(b=>b.getClientRects().length).map(b=>b.dataset.act).join(',');
    if(visibleActions()!=='consoleCLIInstall,consolePathInstall')throw Error('Duplicate PATH buttons');
    const portable={available:true,installed:false,in_path:false,portable_available:true};
    systemConsolePathUpdate(card,portable);
    if(visibleActions()!=='consoleCLIInstall,consolePortablePath')throw Error('Portable add button missing');
    systemConsolePathUpdate(card,{...portable,portable_in_path:true});
    if(visibleActions()!=='consoleCLIInstall,consolePortableRemove'||details.dataset.path!=='true')throw Error('Portable PATH not recognized');
    systemConsolePathUpdate(card,window.__pathState);
    if(install.hidden||path.hidden||(!window.__pathState.path_blocked_reason&&!path.disabled)||install.textContent!=='Установить CLI'||path.textContent!=='Добавить в PATH')throw Error('Two buttons missing or PATH enabled before install');
    window.findAuditScroll=()=>{
      for(let e=p;e;e=e.parentElement){const s=getComputedStyle(e);if(/auto|scroll/.test(s.overflowY)&&e.scrollHeight>e.clientHeight+30)return e;}
      return document.scrollingElement;
    };
    const confirm=async (button,yes,copy)=>{
      button.click();await settle(24);
      const dialogs=[...document.querySelectorAll('.zm-dialog')]; const d=dialogs.at(-1);
      if(!d||!d.textContent.includes(copy)||!install.disabled||!path.disabled)throw Error('Missing specific confirm or pending controls not locked');
      d.querySelector('[data-x='+ (yes?'yes':'no') +']').click();await settle(140);
    };
    if(window.__pathState.install_blocked_reason) {
      if(install.disabled||path.disabled||!reason.textContent.includes(window.__pathState.path_blocked_reason)||pathStatus.textContent!=='CLI не установлен.')throw Error('blocked actions must explain, not be dead');
      install.click(); await settle();
      if(!status.textContent.includes('Установить CLI не удалось')||status.textContent.includes(window.__pathState.install_blocked_reason)||!details.hidden)throw Error('Install help missing');
      toggle.click(); await settle();
      path.click(); await settle();
      if(!status.textContent.includes('Добавить в PATH не удалось')||details.hidden||!details.open||details.querySelector('[data-console-command]').textContent!=='zmc'||!details.querySelector('.system-console-command-help').textContent.includes('.'+String.fromCharCode(92)+'zmc.exe'))throw Error('PATH help or portable commands missing');
      if(window.__pathRequests.length)throw Error('A forbidden request was made');
      findAuditScroll().scrollTop=0; return 'blocked';
    }
    if(install.disabled)throw Error('file-only install should be available');
    await confirm(install,false,'PATH и доступ из консоли не изменятся');
    if(window.__pathRequests.length||install.disabled||(!window.__pathState.path_blocked_reason&&!path.disabled))throw Error('Cancel performed an operation');
    window.__pathDeny=true;await confirm(install,true,'PATH и доступ из консоли не изменятся');
    if(requested('console_cli_install')!==1||requested('console_path_install')||install.disabled||(!window.__pathState.path_blocked_reason&&!path.disabled)||!status.textContent.includes('Не удалось установить CLI'))throw Error('File-only rejection did not recover');
    window.__pathDeny=false;await confirm(install,true,'PATH и доступ из консоли не изменятся');
    if(requested('console_cli_install')!==2||requested('console_path_install')||!install.disabled||window.__pathState.in_path||!pathStatus.textContent.includes('Установлен.')||toggle.checked)throw Error('File-only install changed PATH/access');
    if(window.__pathState.path_blocked_reason) {
      if(path.disabled||!reason.textContent.includes(window.__pathState.path_blocked_reason))throw Error('PATH-specific block not shown');
      path.click(); await settle();
      if(requested('console_path_install')||!status.textContent.includes('Добавить в PATH не удалось'))throw Error('Blocked PATH did not explain or endpoint called');
      findAuditScroll().scrollTop=0; return 'blocked';
    }
    if(path.disabled)throw Error('PATH action did not become available');
    const pathCopy=window.__pathState.scope==='user'?'PATH текущего пользователя':'для всех пользователей';
    if(window.__pathState.scope==='user'&&card.querySelector('.system-console-scope').hidden)throw Error('User scope is not visible');
    await confirm(path,false,pathCopy);
    if(requested('console_path_install')||path.disabled)throw Error('Cancelled path action made a request');
    await confirm(path,true,pathCopy);
    if(requested('console_cli_install')!==2||requested('console_path_install')!==1||!path.disabled||!pathStatus.textContent.includes('введите zmc')||toggle.checked||!details.hidden)throw Error('PATH action altered file/access or status absent');
    toggle.click();await settle();
    if(!toggle.checked||details.hidden)throw Error('Console access enable failed');
    details.querySelector('summary').click();
    findAuditScroll().scrollTop=0; return details.open;
  }
  function geometry(){
    const p=document.querySelector('#page'),s=findAuditScroll(), pr=p.getBoundingClientRect();
    const visible=e=>e.getClientRects().length && getComputedStyle(e).visibility!=='hidden' && e.getBoundingClientRect().height>2;
    const label=e=>(e.querySelector('h2,h3,h4,summary,.ct')?.textContent||e.className).toString().trim().slice(0,90);
    const cards=[...p.querySelectorAll('.zm-card')].filter(visible).map(e=>{
      const r=e.getBoundingClientRect(),st=getComputedStyle(e);
      const child=[...e.children].filter(x=>visible(x)&&getComputedStyle(x).position!=='absolute');
      const texts=[...e.childNodes].filter(n=>n.nodeType===3&&n.textContent.trim()).flatMap(t=>{const rr=new Range();rr.selectNodeContents(t);return [...rr.getClientRects()];});
      const b=[...child.map(x=>x.getBoundingClientRect()),...texts].map(x=>x.bottom);
      const bottom=b.length ? Math.max(...b) : r.top;
      return {label:label(e),x:Math.round(r.left),localY:Math.round(r.top-pr.top),w:Math.round(r.width),h:Math.round(r.height),bot:Math.round(r.bottom-bottom-parseFloat(st.paddingBottom||0)),child:child.length,container:e.parentElement.className};
    });
    const blocks=[...p.querySelectorAll('h2,h3,h4,summary')].filter(visible).map(e=>[e.textContent.trim(),Math.round(e.getBoundingClientRect().top-pr.top)]);
    const outer=cards.filter(a=>!cards.some(b=>a!==b&&a.x>=b.x&&a.x+a.w<=b.x+b.w&&a.localY>=b.localY&&a.localY+a.h<=b.localY+b.h&&b.w*b.h>a.w*a.h));
    const gaps=[];
    for(const a of outer)for(const b of outer){
      const cover=Math.min(a.x+a.w,b.x+b.w)-Math.max(a.x,b.x);
      const gap=b.localY-a.localY-a.h;
      if(gap>65&&cover>Math.min(a.w,b.w)/2&&!outer.some(c=>c!==a&&c!==b&& c.localY<a.localY+a.h+gap-5&&c.localY+c.h>a.localY+a.h+5&&Math.min(a.x+a.w,b.x+b.w,c.x+c.w)-Math.max(a.x,b.x,c.x)>cover/2))
        gaps.push({above:a.label,below:b.label,gap,x:a.x,y:a.localY+a.h,cover});
    }
    const error=[...p.querySelectorAll('.zm-error,.page-error')].filter(visible).map(e=>e.textContent.slice(0,120));
    return {route:ZM.cur,mode:document.documentElement.dataset.blockLayout,scrollSize:s.scrollHeight-s.clientHeight,height:Math.round(pr.height),cards,blocks,gaps,error,body:p.textContent.trim().slice(0,150)};
  }
  for(const ui of uis)for(const mode of modes)for(const pageId of all){
    if(ui==='advanced'&&pageId==='simple')continue;
    await evaluate(`(async()=>{
      window.__consoleEnabled=false;window.__consoleDeny=false;window.__pathDeny=false;window.__pathRequests=[];window.__pathState={available:true,installed:false,in_path:false}; if(${JSON.stringify(process.env.PATH_CASE==='user')})window.__pathState.scope='user';
      if(${JSON.stringify(process.env.PATH_CASE==="both")})Object.assign(window.__pathState,{install_blocked_reason:"Не удалось подтвердить безопасность папки.",path_blocked_reason:"Не удалось подтвердить безопасность папки."}); if(${JSON.stringify(process.env.PATH_CASE==="path")})Object.assign(window.__pathState,{path_blocked_reason:"Системный PATH недоступен."});
      ZM.uiMode=${JSON.stringify(ui)};
      const pal={block_layout:${JSON.stringify(mode)},font_size:14,line_height:150,letter_spacing:0,media:''};
      ZM.applyPalette(pal); ZM.nav(); await ZM.go(${JSON.stringify(pageId)}); ZM.applyPalette(pal);
      await new Promise(r=>setTimeout(r,90));
    })()`);
    const open=await evaluate('('+prepare.toString()+')()');
    if(open==='blocked'){await evaluate("document.querySelector('.system-console-card').scrollIntoView({block:'center'})");const shot=await rpc('Page.captureScreenshot',{format:'png',fromSurface:true});await writeFile(join(outDir,ui+'-'+mode+'-blocked.png'),Buffer.from(shot.data,'base64'));report.push({ui,wanted:mode,pageId,route:pageId,mode,error:[],shots:[],blocked:true});continue;}
    await sleep(130);
    const info=await evaluate('('+geometry.toString()+')()');
    info.console = await evaluate(`(async()=>{
      const p=document.querySelector('#page'),card=p.querySelector('.system-console-card');
      const texts=[...card.querySelectorAll('code[data-console-command]')].map(e=>e.textContent);
      const expected=['zmc'];
      const buttons=[...card.querySelectorAll('button[data-act=consoleCopy]')];
      const calls=[];const previous=navigator.clipboard;
      let fail=false;
      Object.defineProperty(navigator,'clipboard',{value:{writeText:async t=>{if(fail)throw Error('fixture clipboard denied'); calls.push(t);}},configurable:true});
      const prior=window.fetch;const commands=[];
      window.fetch=(url,...args)=>{commands.push(String(url));return prior(url,...args);};
      for(const b of buttons){b.click();await Promise.resolve();}
      const status=card.querySelector('.system-console-copy-status');const ok=status.textContent.includes('скопирована');
      fail=true;buttons[0].click();await Promise.resolve();const fallback=window.getSelection().toString()===expected[0]&&status.textContent.includes('Ctrl+C');
      window.getSelection().removeAllRanges();status.textContent='';
      window.fetch=prior;Object.defineProperty(navigator,'clipboard',{value:previous,configurable:true});
      if(JSON.stringify(texts)!==JSON.stringify(expected)||JSON.stringify(calls)!==JSON.stringify(expected)||!ok||!fallback||commands.length)throw Error(JSON.stringify({texts,calls,ok,fallback,commands}));
      const r=card.getBoundingClientRect();
      if(card.scrollWidth-card.clientWidth>1||p.scrollWidth-p.clientWidth>1)throw Error('Console card overflow');
      return {copies:calls.length,fallback,cardWidth:Math.round(r.width),overflow:p.scrollWidth-p.clientWidth};
    })()`);
    if(!open)throw Error('Console details should start closed and be actionable');
    const record={ui,pageId,wanted:mode,open,...info,shots:[]};
    if(info.route===pageId&&!info.error.length){
      const stops=[...new Set([0,...Array.from({length:Math.floor(info.scrollSize/745)},(_,j)=>(j+1)*745),info.scrollSize])].filter(y=>y>=0);
      for(const y of stops){
        await evaluate('findAuditScroll().scrollTop='+y);
        await sleep(28);
        const f=ui+'-'+mode+'-'+pageId+'-'+y+'.png';
        const s=await rpc('Page.captureScreenshot',{format:'png',fromSurface:true});
        await writeFile(join(outDir,f),Buffer.from(s.data,'base64'));
        record.shots.push([y,f]);
      }
    }
    await evaluate("document.querySelector('.system-console-card').scrollIntoView({block:'center'})"); const capture=await rpc('Page.captureScreenshot',{format:'png',fromSurface:true}); await writeFile(join(outDir,ui+'-'+mode+'-console-detail.png'),Buffer.from(capture.data,'base64'));     info.console.disable=await evaluate(`(async()=>{
      const card=document.querySelector('.system-console-card'),toggle=card.querySelector('#system-console-access');
      toggle.click(); await new Promise(r=>setTimeout(r,85));
      const last=window.__consoleRequests.slice(-2),d=card.querySelector('.system-console-details');
      if(toggle.checked||!d.hidden||d.open||JSON.stringify(last)!=='[true,false]')throw Error('Toggle off or API contract failed '+JSON.stringify(last));
      return true;
    })()`);
    report.push(record);
  }
  await writeFile(join(outDir,'report.json'),JSON.stringify(report));
  console.log(JSON.stringify({cells:report.length,visible:report.filter(r=>r.route===r.pageId&&!r.error.length&&r.mode===r.wanted).length,shots:report.reduce((a,r)=>a+r.shots.length,0),nonmatches:report.filter(r=>r.route!==r.pageId||r.mode!==r.wanted||r.error.length).map(({ui,wanted,pageId,route,mode,error})=>({ui,wanted,pageId,route,mode,error}))}));

} finally {
  ws?.close(); chrome.kill();
  await new Promise(r=>{if(chrome.exitCode!==null)r();else chrome.once('exit',r);});
  await rm(dir,{recursive:true,force:true,maxRetries:10,retryDelay:200}).catch(()=>{});
}
