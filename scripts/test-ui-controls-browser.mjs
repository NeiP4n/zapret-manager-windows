// Run against the actual embedded UI with a local, simulated API.
// CHROMIUM may point to a Chromium executable. No application services are started.
import { spawn } from 'node:child_process';
import { mkdtemp, rm, mkdir, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { pathToFileURL } from 'node:url';
import assert from 'node:assert/strict';
import { runReleaseRegressions } from './ui-release-regressions.mjs';
import { runVisualRegressions } from './ui-visual-regressions.mjs';
import { runVisualOverflowChecks } from './ui-visual-overflow.mjs';
import { runGridFrameChecks } from './ui-grid-frame-regressions.mjs';
import { checkResources } from './ui-resources-regression.mjs';
import { checkSystemGeometry } from './ui-system-geometry.mjs';
import { checkFlatReorder, checkFlatReload, checkFlatKeyboardAndGeometry } from './ui-flat-reorder-regression.mjs';
import { checkFlatDeletePreview } from './ui-flat-delete-preview.mjs';
import { createDiagnosticRunner } from './browser-diagnostic-runner.mjs';

function fixture() {
  const status = {
    sys: { version: 'test', dev: true }, jobs: [], ui_mode: 'advanced',
    theme: 'dark', theme_palette: {}, appearance_revision: '1',
    zapret: {}, zapret2: {}, doh: {}, bytetube: {}, vpn: {}, routing: {}, settings: {}
  };
  window.fetch = async (url) => {
    const cmd = String(url).split('/').pop();
    const data = cmd === 'status' ? status :
      cmd === 'self_check' ? {} :
      cmd === 'architecture_source' ? {code:'package example\nfunc Start() error { return nil }\n// <img src=x>\n'} :
      cmd === 'zapret_status' ? {installed:true,running:true,enabled:true,version:'test',strategy:'v7'} :
      cmd === 'lists_status' ? {lists:[]} :
      cmd === 'test_status' ? {has:{},auto:{}} :
      cmd === 'hosts_status' ? { items:Array.from({length:18},(_,i)=>({id:'filter'+i,title:'Сервис '+(i+1),count:i+1,enabled:false})) } :
      cmd === 'doh_status' ? { providers:[{id:'cloudflare',title:'Cloudflare',group:'plain'}], own:[], adapters:[], mode:'proxy', installed:false } :
      cmd === 'awg_status' ? { endpoints:[], i1_kinds:['quic','dns'], tunnels:[] } :
      cmd === 'rt_status' ? { installed:false, config:{steer:{},mixomo:{},sections:[]}, services:[] } :
      cmd === 'system_status' ? { mirrors: [{ ID:'', Name:'Прямое соединение' }], mirror:'', port:17777 } :
      cmd === 'vpn_status' ? { installed:true, enabled:true, running:true, ready:true, nodes:[{name:'Test',bad:false,country:{code:'DE',name:'Германия',flag:'DE'},active:true}], subs:[], buckets:{vpn:'example.com',direct:'app.exe',zapret:''}, buckets_off:{}, active_label:'Test' } :
      cmd === 'vpn_apps' ? { running:[{exe:'app.exe'}], installed:[{exe:'app.exe',name:'Duplicate'},{exe:'other.exe',name:'Other'}] } :
      cmd === 'rt_explain' ? { target:'example.com', route:'BLOCK', reason:'test policy' } :
      { items: [], jobs: [], routes: [], subs: [], nodes: [], buckets: {}, off: {} };
    return new Response(JSON.stringify(data), { status: 200, headers: { 'Content-Type': 'application/json' } });
  };
}
const dir = await mkdtemp(join(tmpdir(), 'zm-chromium-'));
const chrome = spawn(process.env.CHROMIUM || 'chromium', [
  '--headless=new', '--no-sandbox', '--disable-gpu', '--disable-dev-shm-usage',
  '--disable-background-networking', '--remote-debugging-port=0',
  '--user-data-dir=' + dir, 'about:blank'
], { stdio: ['ignore', 'ignore', 'pipe'] });
let ws;
try {
  const endpoint = await new Promise((ok, fail) => {
    let log = '';
    const timeout = setTimeout(() => fail(Error('Chromium startup timed out')), 15000);
    chrome.on('error', fail);
    chrome.on('exit', code => fail(Error('Chromium exited: ' + code)));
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
  const rpc = (method, params = {}) => new Promise((resolve, reject) => {
    const id = ++seq;
    pending.set(id, { resolve, reject });
    ws.send(JSON.stringify({ id, method, params }));
  });
  const evaluate = async expression => {
    const result = await rpc('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true });
    if (result.exceptionDetails) throw Error(result.exceptionDetails.exception?.description || 'Evaluation failed');
    return result.result.value;
  };
  await rpc('Page.enable');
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
  const diagnostic=createDiagnosticRunner({collect:process.env.UI_DIAGNOSTIC_ALL==='1'});
  await diagnostic.run('release regression suite',()=>runReleaseRegressions({rpc,evaluate}));
  // In diagnostic mode independently failing gates are retained and
  // reported; strict mode preserves the first failure.
  const check=async(label,expression)=>diagnostic.run(label,async()=>{
    const result=await evaluate(expression);
    assert.equal(result,true,label+': '+JSON.stringify(result));
    console.log('PASS '+label);
  });
  await check('icon editor restores the applied design and can reload it', `(async()=>{
    const api=ZM.api,preview=ZMAppIcon.previewURL,previous=ZMAppIcon.current();
    const src=document.createElement('canvas');src.width=src.height=256;
    const c=src.getContext('2d');c.fillStyle='#123456';c.fillRect(0,0,256,256);
    const png=src.toDataURL(),id='custom-0123456789abcdef';
    try {
      ZMAppIcon.previewURL=()=>png;
      ZM.api=function(cmd,...args){return cmd==='app_icon_get'?Promise.resolve({app_icon:id,design:{background:['#123456','#234567'],ink:['#abcdef'],letter:'Q'}}):api.call(this,cmd,...args);};
      ZMAppIcon.apply(id);ZM.uiMode='advanced';await ZM.go('appearance');
      const host=document.getElementById('icon-designer');
      for(let i=0;i<60&&!host.querySelector('.icon-source-status').textContent.startsWith('Основа');i++)await new Promise(r=>setTimeout(r,25));
      const input=host.querySelector('#icon-letter'),canvas=host.querySelector('[data-icon-render]'),ctx=canvas.getContext('2d');
      if(input.value!=='Q'||ctx.getImageData(10,10,1,1).data[0]!==18)return {initial:input.value,pixel:ctx.getImageData(10,10,1,1).data[0],status:host.querySelector('.icon-source-status').textContent,current:ZMAppIcon.current()};
      input.value='X';input.dispatchEvent(new Event('input',{bubbles:true}));
      host.querySelector('#reload-custom-icon').click();
      for(let i=0;i<60&&input.value!=='Q';i++)await new Promise(r=>setTimeout(r,25));
      return input.value==='Q'&&ctx.getImageData(10,10,1,1).data[0]===18;
    } finally {ZM.api=api;ZMAppIcon.previewURL=preview;ZMAppIcon.apply(previous);await ZM.go('dash');}
  })()`);
  await check('startup reveals the rendered dashboard and removes the splash', `(async()=>{
    for(let i=0;i<60&&document.getElementById('startup-screen');i++)await new Promise(r=>setTimeout(r,50));
    return !document.getElementById('startup-screen')&&ZM.cur==='dash'&&
      document.getElementById('page').dataset.page==='dash'&&!!document.querySelector('.dashboard-components');
  })()`);
  await check('incomplete choice rows and action rows are centered', `(()=>{
    const host=document.createElement('div');host.style.cssText='position:fixed;left:0;top:0;width:400px';
    host.innerHTML='<div class="vpn-tiles">'+Array.from({length:3},()=>'<button class="vpn-tile">Вариант</button>').join('')+'</div>'+
      '<div class="zm-card"><div class="zm-actions"><button class="btn">Первый</button><span class="right"></span><button class="btn dng">Удалить</button></div></div>';
    document.body.append(host);
    try {
      const group=host.firstElementChild, tiles=[...group.children].map(e=>e.getBoundingClientRect()), box=group.getBoundingClientRect();
      if(tiles[0].top!==tiles[1].top||tiles[2].top<=tiles[0].top||Math.abs((tiles[2].left+tiles[2].right)/2-(box.left+box.right)/2)>2)return 'choice row';
      const actions=host.querySelector('.zm-actions'),spacer=actions.querySelector('.right');
      return getComputedStyle(spacer).display==='none'&&getComputedStyle(actions).justifyContent==='center';
    } finally {host.remove();}
  })()`);
  for (const width of [860, 1024, 1200, 1366, 1600, 1920]) {
    await rpc('Emulation.setDeviceMetricsOverride',{width,height:900,deviceScaleFactor:1,mobile:false});
    for (const layout of ['adaptive','compact','stretch']) {
      await check('dashboard cards stay inside their bounds '+width+' '+layout, `(async()=>{
        const root=document.documentElement;
        root.dataset.blockLayout='${layout}';root.dataset.sidebar='left';ZM.uiMode='advanced';
        await ZM.go('dash');
        for(let i=0;i<8;i++)await new Promise(r=>requestAnimationFrame(r));
        const card=document.querySelector('.dashboard-traffic');
        if(!card)return 'missing traffic card: '+document.getElementById('page').innerText.slice(0,100);
        const bounds=card.getBoundingClientRect();
        const tiles=[...card.querySelectorAll('.vpn-tile')];
        if(tiles.some(t=>{const r=t.getBoundingClientRect();return r.top<bounds.top-1||r.bottom>bounds.bottom+1||r.left<bounds.left-1||r.right>bounds.right+1;}))
          return {bounds:[bounds.top,bounds.bottom],tiles:tiles.map(t=>{const r=t.getBoundingClientRect();return [r.top,r.bottom];})};
        const overlap=[...document.querySelectorAll('#page > .zm-card')].filter(c=>c!==card).some(c=>{
          const r=c.getBoundingClientRect();
          return Math.min(r.right,bounds.right)-Math.max(r.left,bounds.left)>2&&Math.min(r.bottom,bounds.bottom)-Math.max(r.top,bounds.top)>2;
        });
        return !overlap||'overlapping cards';
      })()`);
    }
  }
  await check('horizontal navigation follows palette and glass settings', `(async()=>{
    const previous={...ZM.palette};
    const base={...previous,sidebar:'#171717',panel:'#663333',panel_transparency:55,glass:true};
    const side=document.getElementById('side');
    try {
      for(const position of ['top','bottom']){
        ZM.applyPalette({...base,sidebar_position:position});
        const red=getComputedStyle(side),redColor=red.backgroundColor,blur=red.backdropFilter;
        ZM.applyPalette({...base,panel:'#224477',sidebar_position:position});
        const blue=getComputedStyle(side).backgroundColor;
        if(redColor===blue||!blur.includes('blur')||!redColor.includes('/'))return {position,redColor,blue,blur};
        ZM.applyPalette({...base,glass:false,panel_transparency:0,sidebar_position:position});
        if(getComputedStyle(side).backdropFilter!=='none')return 'blur remains when glass is off';
      }
      return true;
    }finally{ZM.applyPalette(previous);}
  })()`);
  for (const width of [320, 760, 1440]) for (const position of ['top', 'bottom']) {
    await rpc('Emulation.setDeviceMetricsOverride', {width,height:900,deviceScaleFactor:1,mobile:false});
    await check(`horizontal dock ${position} at ${width}px`, `(async()=>{
      const root=document.documentElement;root.dataset.sidebar='${position}';ZM.nav();
      root.style.setProperty('--sidebar-height','104px');
      await new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)));
      const side=document.getElementById('side'), nav=document.getElementById('nav');
      const s=side.getBoundingClientRect();
      const lanes=[...side.querySelectorAll(':scope > .zm-brand, :scope > #nav, :scope > .zm-side-foot')];
      const boxes=lanes.map(e=>e.getBoundingClientRect());
      const rect=b=>[b.left,b.top,b.right,b.bottom];
      if(boxes.some(b=>b.left<s.left-1||b.right>s.right+1||b.top<s.top-1||b.bottom>s.bottom+1))return {side:rect(s),lanes:boxes.map(rect)};
      for(let i=0;i<boxes.length;i++)for(let j=i+1;j<boxes.length;j++){
        const a=boxes[i],b=boxes[j];if(Math.min(a.right,b.right)-Math.max(a.left,b.left)>1&&Math.min(a.bottom,b.bottom)-Math.max(a.top,b.top)>1)return {overlap:boxes.map(rect)};
      }
      const foot=side.querySelector('.zm-side-foot'), f=foot.getBoundingClientRect();
      if([...foot.children].filter(e=>e.getClientRects().length).some(e=>{
        const b=e.getBoundingClientRect();return b.left<f.left-1||b.right>f.right+1||b.top<f.top-1||b.bottom>f.bottom+1;
      }))return 'utility controls clipped';
      const navBox=nav.getBoundingClientRect();
      const clipped=[...nav.querySelectorAll('a')].some(e=>{const b=e.getBoundingClientRect();return b.left<navBox.left-1||b.right>navBox.right+1||b.top<navBox.top-1||b.bottom>navBox.bottom+1;});
      const border=getComputedStyle(document.getElementById('systemLink')).borderTopWidth;
      root.style.removeProperty('--sidebar-height');
      return !clipped&&border==='0px'||{clipped,border};
    })()`);
  }
  // The dock matrix changes the synthetic viewport and inline sidebar
  // dimensions. Reset through the real resize control before geometry gates.
  await rpc('Emulation.setDeviceMetricsOverride',{width:1440,height:900,deviceScaleFactor:1,mobile:false});
  await evaluate(`(async()=>{
    const root=document.documentElement;
    root.dataset.sidebar='left'; ZM.nav();
    document.querySelector('.sidebar-resize').dispatchEvent(new MouseEvent('dblclick',{bubbles:true}));
    root.style.removeProperty('--sidebar-height');
    await new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)));
    window.scrollTo(0,0);
  })()`);
  await check('architecture controls centered and workbook prose aligned to reading edge', `(async()=>{
    await ZM.go('architecture');
    const style=s=>getComputedStyle(document.querySelector(s)), reading='#codex-architecture-content';
    const intro=style('.codex-architecture-intro h2').textAlign,
      topic=style('#codex-arch-index button').textAlign,
      heading=style(reading+' h2').textAlign,
      info=style('.codex-architecture-node-info').textAlign,
      diagram=style(reading+' .codex-architecture-diagram').justifyContent;
    return intro==='center'&&topic==='center'&&['start','left'].includes(heading)&&
      ['start','left'].includes(info)&&['flex-start','start','flow-start'].includes(diagram)||
      {intro,topic,heading,info,diagram};
  })()`);
  await check('architecture interactive examples and source reader', `(async()=>{
    await ZM.go('architecture');
    document.querySelector('#codex-arch-index [data-index="0"]').click();
    const example=document.querySelector('#codex-architecture-content .codex-architecture-example');
    if(!example||example.querySelectorAll('svg .example-node').length!==4)return false;
    const alternate=example.querySelector('.codex-example-outcomes [data-example-stage="3"]');
    alternate.click();
    if(alternate.getAttribute('aria-pressed')!=='true'||example.dataset.outcome!=='3')return false;
    const link=document.querySelector('#codex-architecture-content [data-act=archSource]');
    if(!link)return 'source link missing';
    link.click();
    const source=document.querySelector('.codex-architecture-source'),picker=document.querySelector('#codex-arch-file-picker');
    for(let i=0;i<30&&!source.querySelector('.syntax-keyword');i++)await new Promise(r=>setTimeout(r,50));
    return !source.hidden&&picker.value===link.dataset.id&&!!source.querySelector('.syntax-keyword')&&
      !source.querySelector('img')&&source.querySelector('pre').textContent.includes('<img src=x>')&&
      !source.querySelector('.codex-source-copy').disabled;
  })()`);
  await check('traffic warnings and notification controls have spacing', `(async()=>{
    const api=ZM.api.bind(ZM),mode=ZM.uiMode,root=document.documentElement;
    const compact=root.classList.contains('zm-compact');
    ZM.api=(cmd,args)=>cmd==='vpn_status'?Promise.resolve({installed:true,enabled:false,traffic_mode:'vpn',nodes:[{bad:'неверный адрес сервера'}],buckets:{},subs:[]}):api(cmd,args);
    try {
      for(const density of [false,true])for(const ui of ['simple','advanced']){
        root.classList.toggle('zm-compact',density);ZM.uiMode=ui;
        await ZM.go('dash');
        const group=document.querySelector('#dashboardTrafficMode');
        const choices=ui==='simple'?group?.querySelector('.zm-select-control'):group?.querySelector('.vpn-tiles');
        const warning=ui==='simple'?group?.querySelector('small.hint'):group?.querySelector('.notice');
        const gap=choices&&warning?warning.getBoundingClientRect().top-choices.getBoundingClientRect().bottom:null;
        if(!choices||!warning||gap<6||!warning.textContent.includes('VPN'))return {gate:'traffic warning gap',ui,density,gap};
        await ZM.go('notifications');
        const tools=document.querySelector('.notice-tools'),toggle=document.querySelector('.desktop-notice-toggle'),hint=document.querySelector('#desktop-notice-status');
        if(!tools||!toggle||!hint||toggle.getBoundingClientRect().top-tools.getBoundingClientRect().bottom<6||hint.getBoundingClientRect().top-toggle.getBoundingClientRect().bottom<4)return 'notification gap '+ui+' '+density;
      }
      return true;
    }finally{ZM.api=api;ZM.uiMode=mode;root.classList.toggle('zm-compact',compact);}
  })()`);
  await check('tunnel labels stay together at wide and narrow card widths', `(async()=>{
    const api=ZM.api.bind(ZM),root=document.documentElement,layout=root.dataset.blockLayout;
    ZM.api=(cmd,args)=>cmd==='awg_status'?Promise.resolve({client:true,endpoints:[],i1_kinds:['quic'],tunnels:[{name:'warp',warp:true,running:false,endpoint:'162.159.192.1:2408',address:'172.16.0.2'}]}):api(cmd,args);
    try {
      root.dataset.blockLayout='adaptive';await ZM.go('awg');
      for(let i=0;i<5;i++)await new Promise(r=>requestAnimationFrame(r));
      const heading=document.querySelector('.awg-tunnel-heading'),name=heading?.querySelector('b'),status=heading?.querySelector('[data-awg-status]'),type=heading?.querySelector('.badge');
      if(!name||!status||!type)return 'missing labels';
      const n=name.getBoundingClientRect(),t=type.getBoundingClientRect(),s=status.getBoundingClientRect();
      if(!['flex-start','start','flow-start'].includes(getComputedStyle(heading).justifyContent)||t.left-n.right>16||s.left-t.right>16)return {justify:getComputedStyle(heading).justifyContent,name:[n.x,n.right,n.y],type:[t.x,t.right,t.y],status:[s.x,s.right,s.y]};
      const card=heading.closest('.awg-tunnel'),page=document.getElementById('page');
      if(!card)return 'inner tunnel card missing';
      if(page.clientWidth>1100&&card.getBoundingClientRect().width>page.clientWidth*.8)return 'single tunnel unnecessarily spans page';
      card.style.maxWidth='260px';
      for(const label of heading.children){
        const box=label.getBoundingClientRect(),bounds=heading.getBoundingClientRect();
        if(box.left<bounds.left-1||box.right>bounds.right+1)return 'label overflows narrow card';
      }
      card.style.maxWidth='';
      return true;
    }finally{ZM.api=api;root.dataset.blockLayout=layout||'adaptive';}
  })()`);
  await check('block layout modes produce distinct grid spacing', `(async()=>{
    await ZM.go('appearance');
    const root=document.documentElement,old=root.dataset.blockLayout;
    try {
      const grid=document.querySelector('.appearance-panel-grid');if(!grid)return 'appearance grid missing';
      const gaps=[];
      for(const mode of ['adaptive','compact','stretch']){
        root.dataset.blockLayout=mode;await new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)));
        const css=getComputedStyle(grid);
        gaps.push({mode,gap:css.columnGap,row:css.rowGap,cols:css.gridTemplateColumns});
      }
      return gaps[0].gap==='16px'&&gaps[1].gap==='12px'&&gaps[2].gap==='22px'&&
        gaps.every(g=>g.row===g.gap)||gaps;
    }finally{root.dataset.blockLayout=old||'adaptive';}
  })()`);
  await check('appearance cards occupy independent vertical space', `(async()=>{
    await ZM.go('appearance');
    const root=document.documentElement,old=root.dataset.blockLayout;
    root.dataset.blockLayout='adaptive';
    try {
      for(let i=0;i<5;i++)await new Promise(r=>requestAnimationFrame(r));
      const grid=document.querySelector('.appearance-panel-grid'),panel=document.querySelector('.appearance-panel');
      if(!grid||!panel)return 'appearance grid missing';
      const stacks=[...grid.querySelectorAll(':scope > .appearance-stack')];
      if(stacks.length!==2)return 'expected two independent stacks';
      const boxes=stacks.map(e=>e.getBoundingClientRect());
      if(boxes[0].width===0||boxes[1].width===0||boxes[1].left<boxes[0].right-1)return 'expected two columns';
      for(const stack of stacks){
        const items=[...stack.querySelectorAll(':scope > .zm-card')].map(e=>e.getBoundingClientRect()).sort((a,b)=>a.top-b.top);
        if(items.length<2)return 'stack missing cards';
        for(let i=1;i<items.length;i++){
          const gap=items[i].top-items[i-1].bottom;
          if(gap<0||gap>35)return {gap};
        }
      }
      return !!panel.querySelector('#appearance-extras')&&!!panel.querySelector('#icon-designer');
    }finally{root.dataset.blockLayout=old||'adaptive';}
  })()`);
  await check('system interface mode shares independent card stacks and contains controls', `(async()=>{
    await ZM.go('system');
    for(let i=0;i<5;i++)await new Promise(r=>requestAnimationFrame(r));
    const card=document.querySelector('[data-act=uiModeSelect]')?.closest('.zm-card');
    const page=document.getElementById('page'),actions=card?.querySelector('.zm-actions');
    const computer=[...page.querySelectorAll('.zm-card')].find(x=>x.querySelector('h3')?.textContent==='Компьютер');
    if(!card||!actions||!computer)return 'system controls missing';
    const a=card.getBoundingClientRect(),p=page.getBoundingClientRect(),c=computer.getBoundingClientRect(),b=actions.getBoundingClientRect();
    const inside=(x,y)=>x.left>=y.left-1&&x.right<=y.right+1&&x.top>=y.top-1&&x.bottom<=y.bottom+1;
    const buttons=[...actions.querySelectorAll('[data-act=uiModeSelect]')];
    const stack=card.closest('.page-card-stack'), stacks=[...stack.parentElement.querySelectorAll(':scope > .page-card-stack')];
    const right=stacks.find(x=>x!==stack),other=right?.getBoundingClientRect();
    const aligned=['flex-start','start','flow-start'].includes(getComputedStyle(actions).justifyContent);
    return stacks.length===2&&stack===computer.closest('.page-card-stack')&&c.top>=a.bottom-1&&
      !!other&&other.left>=stack.getBoundingClientRect().right-1&&inside(a,p)&&inside(c,p)&&inside(b,a)&&buttons.length===2&&
      buttons.every(e=>inside(e.getBoundingClientRect(),b))&&aligned||
      {card:[a.left,a.right],computer:[c.left,c.right],page:[p.left,p.right],parent:card.parentElement.className,justify:getComputedStyle(actions).justifyContent};
  })()`);
  await diagnostic.run('system PowerShell geometry',()=>checkSystemGeometry({rpc,evaluate}));
  await diagnostic.run('disclosure interaction setup',async()=>{
    try {
  await evaluate(`(()=>{
    const box=document.createElement('section');box.id='disclosure-test';
    box.style.cssText='position:fixed;top:10px;left:10px;width:300px;z-index:30000';
    box.innerHTML='<details><summary>Полное описание</summary><p>Описание</p></details><details><summary>Термины</summary><p>Текст</p></details>';
    document.body.append(box);return true;
  })()`);
  const disclosure=await evaluate(`(()=>{const s=document.querySelector('#disclosure-test summary'),r=s.getBoundingClientRect();return {x:r.x+r.width/2,y:r.y+r.height/2,bg:getComputedStyle(s).backgroundColor};})()`);
  await rpc('Input.dispatchMouseEvent',{type:'mouseMoved',x:disclosure.x,y:disclosure.y});
  await check('disclosure hover and visible affordance', `(()=>{
    const s=document.querySelector('#disclosure-test summary'),r=s.getBoundingClientRect();
    return getComputedStyle(s).backgroundColor!==${JSON.stringify(disclosure.bg)} &&
      getComputedStyle(s,'::before').content!=='none' && r.height>=36 && getComputedStyle(s).cursor==='pointer';
  })()`);
  await check('disclosure keyboard focus and spacing', `(()=>{
    const box=document.getElementById('disclosure-test'),s=box.querySelector('summary');
    s.focus();s.parentElement.open=true;
    const ok=getComputedStyle(s).outlineStyle!=='none' && parseFloat(getComputedStyle(s).marginBottom)>=8;
    box.remove();return ok;
  })()`);
    } finally {await evaluate("document.getElementById('disclosure-test')?.remove()");}
  });
  await rpc('Emulation.setDeviceMetricsOverride',{width:1600,height:1000,deviceScaleFactor:1,mobile:false});
  await check('cards and sidebar choices stay inside their bounds in every density', `(async()=>{
    const root=document.documentElement,old=root.dataset.blockLayout;
    try{
      for(const mode of ['adaptive','compact','stretch']){
        root.dataset.blockLayout=mode;await ZM.go('appearance');
        for(let i=0;i<6;i++)await new Promise(r=>requestAnimationFrame(r));
        const cards=[...document.querySelectorAll('#page .zm-card')];
        for(const card of cards){
          const a=card.getBoundingClientRect();
          for(const control of card.querySelectorAll('.appearance-choice')){
            const b=control.getBoundingClientRect();
            if(b.left<a.left-1||b.right>a.right+1)return {mode,card:card.querySelector('h3')?.textContent,overflow:b.right-a.right};
          }
        }
        for(let i=0;i<cards.length;i++)for(let j=i+1;j<cards.length;j++){
          const a=cards[i].getBoundingClientRect(),b=cards[j].getBoundingClientRect();
          if(a.left<b.right-1&&a.right>b.left+1&&a.top<b.bottom-1&&a.bottom>b.top+1)return {mode,overlap:[i,j]};
        }
      }
      return true;
    }finally{root.dataset.blockLayout=old||'adaptive';}
  })()`);
  await check('large server groups remain contained and expandable', `(async()=>{
    const original=ZM.api,box=document.createElement('div');box.id='groups';box.style.width='280px';document.body.append(box);
    ZM.api=(cmd,args)=>cmd==='rt_groups'?Promise.resolve({groups:[{name:'VPN',type:'Selector',now:'Server 1',nodes:Array.from({length:200},(_,i)=>({name:'Server '+i}))}]}):original.call(ZM,cmd,args);
    try{
      await rtActs.groups();const d=box.querySelector('details'),list=box.querySelector('.engine-group-nodes');
      if(!d?.open||list.children.length!==200||list.scrollHeight<=list.clientHeight)return 'large list not bounded';
      d.querySelector('summary').click();await new Promise(r=>setTimeout(r,320));if(d.open)return 'group did not collapse';
      d.querySelector('summary').click();return d.open&&list.children.length===200;
    }finally{ZM.api=original;box.remove();}
  })()`);
  for (const id of ['simple','hosts','vpn','zapret','appearance']) {
    await evaluate(`(async()=>{ZM.uiMode='simple';await ZM.go('${id}');await new Promise(r=>setTimeout(r,80));return true;})()`);
    await check('wide workspace layout '+id, `(()=>{
      const page=document.getElementById('page'),rect=page.getBoundingClientRect();
      const main=document.querySelector('${id==='hosts'?'.site-filter-grid':id==='vpn'?'#vpnBuckets':id==='appearance'?'#page':id==='zapret'?'.zm-simple-feature-page':'.zm-simple-flat'}');
      if(!main)return 'missing content';
      const box=main.getBoundingClientRect();
      const minimum=0.55;
      if(box.width<rect.width*minimum)return {width:box.width,page:rect.width};
      if(document.documentElement.scrollWidth>innerWidth+1)return 'horizontal overflow';
      return true;
    })()`);
    if(process.env.UI_CAPTURE_DIR) {
      await mkdir(process.env.UI_CAPTURE_DIR,{recursive:true});
      const shot=await rpc('Page.captureScreenshot',{format:'png'});
      await writeFile(join(process.env.UI_CAPTURE_DIR,id+'.png'),Buffer.from(shot.data,'base64'));
    }
  }
  await check('centered dashboard summaries in narrow cards', `(()=>{
    const saved=ZM.eventsCache;
    const host=document.createElement('div');host.style.cssText='width:290px;position:fixed;left:0;top:0;';
    try {
      ZM.eventsCache=[{ts:1700000000,text:'Маршрутизация VPN — готово'},{ts:1700000001,text:'Применение профиля стиля'}];
      host.innerHTML=card('События',eventsHtml(),null,'dashboard-events-card')+
        card('Компоненты','<div class="tiles"><a class="tile"><span class="tt"><span class="dot"></span>DNS</span><span class="ts">cloudflare</span></a></div>',null,'dashboard-components')+
        card('Куда направлять трафик','<div id="dashboardTrafficMode"><button class="vpn-tile"><span class="vt-name">VPN</span><span class="vt-meta">Описание</span></button></div>',null,'dashboard-traffic');
      document.body.append(host);
      const rows=host.querySelectorAll('.dashboard-event');
      if(rows.length!==2||Array.from(rows).some(r=>getComputedStyle(r).textAlign!=='center'))return 'event alignment';
      if(rows[0].getBoundingClientRect().bottom>rows[1].getBoundingClientRect().top+1)return 'event overlap';
      for(const el of host.querySelectorAll('.tile,.vpn-tile'))if(getComputedStyle(el).alignItems!=='center'||getComputedStyle(el).textAlign!=='center')return 'tile alignment';
      return true;
    } finally {host.remove();ZM.eventsCache=saved;}
  })()`);
  await rpc('Emulation.setEmulatedMedia',{features:[{name:'prefers-reduced-motion',value:'reduce'}]});
  await rpc('Emulation.setDeviceMetricsOverride',{width:768,height:900,deviceScaleFactor:1,mobile:false});
  await check('retired network map is absent and old bookmarks fall back', `(async()=>{
    if(ZM.pages.healthmap || document.getElementById('mapLink') || document.querySelector('.net-viewport'))return false;
    await ZM.go('healthmap');
    return ZM.cur==='dash' && !document.querySelector('.network-map-card');
  })()`);
  await check('notifications and appearance controls', `(async()=>{
    await ZM.go('notifications');
    if(!document.getElementById('network-notices'))return false;
    await ZM.go('appearance');
    const canvas=document.querySelector('#icon-designer [data-icon-render]'),scale=document.getElementById('custom-bg-scale'),font=document.getElementById('custom-font-file');
    return !!canvas&&!!canvas.getContext('2d')&&scale?.min==='50'&&scale?.max==='200'&&!!font;
  })()`);
  await check('three icon slot previews and editor controls stay within narrow card', `(async()=>{
    await ZM.go('appearance');
    const card=document.getElementById('icon-designer'), old=card.style.width;
    try {
      card.style.width='310px';
      await new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)));
      const slots=[...card.querySelectorAll('.icon-slot')], renderer=card.querySelector('[data-icon-render]');
      const controls=card.querySelector('.icon-design-controls'),gallery=card.querySelector('.icon-slots');
      const inside=(inner,outer)=>{const a=inner.getBoundingClientRect(),b=outer.getBoundingClientRect();return a.width>0&&a.height>0&&a.left>=b.left-1&&a.right<=b.right+1&&a.top>=b.top-1&&a.bottom<=b.bottom+1;};
      return slots.length===3&&renderer.hidden&&getComputedStyle(renderer).display==='none'&&
        slots.every(slot=>inside(slot,gallery)&&inside(slot.querySelector('.icon-slot-preview'),slot))&&
        inside(controls,card)&&inside(card.querySelector('#apply-custom-icon'),controls)&&
        [...card.querySelectorAll('.icon-stop-group')].every(e=>inside(e,controls));
    }finally{card.style.width=old;}
  })()`);
  await check('appearance save actions grouped and centered', `(()=>{
    const bar=document.querySelector('.appearance-save-actions'), style=getComputedStyle(bar);
    return !!bar.querySelector('h3')&&style.justifyContent==='center'&&bar.querySelectorAll('button').length===3;
  })()`);
  await check('server list opens automatically and delete uses a vector icon', `(()=>{
    const box=document.createElement('div');box.innerHTML=serversCard();
    const header=routeCategoryHeader('Тест',1,'vpn','test',0,1);
    const row=document.createElement('div');row.innerHTML=header;
    return !!box.querySelector('[data-auto-groups]')&&!box.querySelector('[data-act=groups]')&&
      !!row.querySelector('.route-group-delete svg path');
  })()`);
  await check('typography settings', `(async()=>{
    await ZM.go('appearance');
    return !!document.querySelector('#font-controls [data-font-setting=font_size]')&&!!document.querySelector('#font-controls [data-font-setting=letter_spacing]')&&!!document.getElementById('block-layout');
  })()`);
  await check('sidebar resizing and reset', `(()=>{
    const root=document.documentElement,old=root.dataset.sidebar,grip=document.querySelector('.sidebar-resize');
    root.dataset.sidebar='left';
    return new Promise(resolve=>requestAnimationFrame(()=>{
      grip.dispatchEvent(new KeyboardEvent('keydown',{key:'ArrowRight',bubbles:true}));
      const changed=!!root.style.getPropertyValue('--sidebar-width');
      grip.dispatchEvent(new MouseEvent('dblclick',{bubbles:true}));
      const reset=!root.style.getPropertyValue('--sidebar-width');
      if(old===undefined)delete root.dataset.sidebar;else root.dataset.sidebar=old;
      resolve(changed&&reset);
    }));
  })()`);
  await diagnostic.run('sidebar real pointer interaction',async()=>{
  // Exercise real pointer capture while the workspace crosses grid breakpoints.
  await evaluate(`(async()=>{document.documentElement.dataset.sidebar='left';await ZM.go('appearance');window.scrollTo(0,0);await new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)));})()`);
  const gripPoint=await evaluate(`(()=>{const r=document.querySelector('.sidebar-resize').getBoundingClientRect();return {x:r.x+r.width/2,y:Math.max(20,r.y+20)};})()`);
  await rpc('Input.dispatchMouseEvent',{type:'mousePressed',button:'left',clickCount:1,...gripPoint});
  for(let i=1;i<=12;i++){
    await rpc('Input.dispatchMouseEvent',{type:'mouseMoved',button:'left',buttons:1,x:gripPoint.x+i*8,y:gripPoint.y});
    await evaluate('new Promise(r=>requestAnimationFrame(r))');
  }
  await rpc('Input.dispatchMouseEvent',{type:'mouseReleased',button:'left',clickCount:1,x:gripPoint.x+96,y:gripPoint.y});
  await check('sidebar drag settles without repeated card movement', `(async()=>{
    const root=document.documentElement, samples=[];
    for(let i=0;i<20;i++){
      await new Promise(r=>requestAnimationFrame(r));
      if(i>=10)samples.push([...document.querySelectorAll('#page .zm-card')].map(e=>{const r=e.getBoundingClientRect();return [r.x,r.y,r.width,r.height].map(n=>Math.round(n*10)/10)}));
    }
    const stable=samples.every(s=>JSON.stringify(s)===JSON.stringify(samples[0]));
    document.querySelector('.sidebar-resize').dispatchEvent(new MouseEvent('dblclick',{bubbles:true}));
    return stable&&!root.classList.contains('sidebar-resizing');
  })()`);
  });
  await check('application monitor, overlay controls and contextual guides', `(async()=>{
    const original=ZM.api.bind(ZM); let saved;
    ZM.api=async(cmd,args)=>{
      if(cmd==='ping_overlay_get') return {enabled:false,target:'1.1.1.1',font:'Segoe UI',size:18,x:100,y:200};
      if(cmd==='monitor_snapshot') return {loading:false,rows:[{name:'game.exe',path:'game.exe',address:'1.1.1.1',addresses:1,ping_ms:24,route:'VPN'}]};
      if(cmd==='ping_overlay_set') { saved=args; return args; }
      return original(cmd,args);
    };
    ZM.uiMode='advanced'; await ZM.go('monitor'); await Promise.resolve();
    if(!document.querySelector('.monitor-row')?.textContent.includes('24 мс')) return 'missing row';
    document.getElementById('ping-enabled').checked=true;
    document.getElementById('ping-x').value=900;
    await overlaySaveNow();
    if(!saved?.enabled||saved.x!==900) return 'save failed';
    document.getElementById('guide-open').click();
    const d=document.getElementById('page-guide');
    if(!d.open||d.querySelectorAll('.guide-node').length!==3||!d.textContent.includes('Пинг приложений')) return 'guide missing';
    document.getElementById('guide-close').click(); if(d.open) return 'guide did not close';
    await ZM.go('hosts'); document.getElementById('guide-open').click();
    if(!d.open||!d.textContent.includes('Hosts')) return 'wrong guide';
    d.close(); ZM.api=original; return true;
  })()`);
  await check('architecture topics and path selection', `(async()=>{
    await ZM.go('architecture');
    const topic=document.querySelector('#codex-arch-index [data-act=archTopic][data-index="3"]');
    const menu=document.querySelector('.codex-arch-menu');
    if(getComputedStyle(menu).display!=='none'&&menu.getAttribute('aria-expanded')!=='true')menu.click();
    topic.click();
    if(!document.querySelector('#codex-architecture-content').textContent.includes('Flowseal'))return 'topic';
    document.querySelector('[data-act=archRoute][data-route=vpn]').click();
    document.querySelector('[data-act=archPhase][data-index="2"]').click();
    return document.querySelector('.codex-architecture-stage').textContent.includes('узлу') &&
      document.activeElement.dataset.act==='archPhase' && document.getElementById('guide-open').hidden;
  })()`);
  await check('custom route lists and display names', `(async()=>{
    ZM.uiMode='simple'; await ZM.go('simple');
    const entry=Object.values(simpleRouteState).flat().find(r=>r.text==='example.com');
    if(!entry)return 'fixture missing';
    openRouteLists();
    document.getElementById('rl-name').value='Тестовый список';
    document.getElementById('rl-items').value='example.com';
    await commitRouteList();
    if(customRouteMeta('example.com')?.title!=='Тестовый список')return 'group missing';
    const pair=Object.entries(simpleRouteState).find(([,rs])=>rs.includes(entry));
    editRouteAlias(pair[0],pair[1].indexOf(entry));
    document.getElementById('rl-alias').value='Пример';
    await saveRouteAlias(document.querySelector('[data-act=routeAliasSave]'));
    const ok=routeDisplayName('example.com')==='Пример';
    routeLists={lists:[],aliases:{}};localStorage.removeItem(ROUTE_LIST_KEY);
    await ZM.refresh();return ok;
  })()`);
  await check('simple group deletion selects a route, preserves aliases, cancels and undoes exactly', `(async()=>{
    const api=ZM.api,call=ZM.call,confirm=ZM.confirm,priorUndo=simpleUndo,priorTxn=simpleRuleTxn;
    const priorQuery=simpleFilterQuery,priorFilter=simpleFilterRoute,priorLimit=simpleFlatLimit;
    const original={vpn:'YouTube.com\\nC:\\\\Apps\\\\GAME.EXE\\ngame.exe\\ndiscord.com\\ngooglevideo.com',direct:'ytimg.com\\nkeep.example',zapret:'youtube.com'};
    const off={vpn:'game.exe\\ngooglevideo.com',direct:'ytimg.com',zapret:''};
    let st={installed:true,enabled:true,running:true,ready:true,nodes:[{bad:false}],buckets:{...original},buckets_off:{...off},subs:[],traffic_mode:'vpn'};
    const writes=[],events=[];let yes=false,confirms=0;
    const wait=async predicate=>{for(let i=0;i<60;i++){if(predicate())return true;await new Promise(r=>setTimeout(r,25));}return false;};
    const open=()=>document.querySelector('[data-act=simpleFlatGroupDeleteOpen][data-group-type=category][data-group-id=video]').click();
    try {
      ZM.api=(c,a,o)=>{if(c==='vpn_status'){events.push(c);return Promise.resolve(st);}if(c==='backup_create')throw Error('duplicate client group backup');return api.call(ZM,c,a,o);};
      ZM.call=async(c,a)=>{if(c!=='vpn_buckets')throw Error('unexpected command '+c);events.push(c);writes.push(JSON.parse(JSON.stringify(a)));st={...st,buckets:a.buckets,buckets_off:a.off};return {job:a.group_edit.kind==='delete'?'fixture-delete':'fixture-undo'};};
      ZM.confirm=async()=>{confirms++;return yes;};
      simpleUndo=null;simpleRuleTxn=null;simpleFilterQuery='';simpleFilterRoute='';simpleFlatLimit=40;
      ZM.uiMode='simple';await ZM.go('simple');simplePaintFlat();events.length=0;
      open();const choose=()=>document.querySelector('#modal [data-act=simpleFlatGroupDeleteApply][data-scope=vpn]');
      if(!choose()||!document.querySelector('#modal [data-scope=all]'))return 'explicit group route choice missing';
      choose().click();if(!await wait(()=>confirms===1)||writes.length||events.length)return 'cancel mutated group';
      ZM.closeModal();open();yes=true;choose().click();
      if(!await wait(()=>!simpleApplying&&writes.length===1))return 'group deletion not completed';
      const first=writes[0], wanted={vpn:'C:\\\\Apps\\\\GAME.EXE\\ngame.exe\\ndiscord.com',direct:original.direct,zapret:original.zapret};
      const wantedOff={vpn:'game.exe',direct:off.direct,zapret:''};
      if(JSON.stringify(first.group_edit)!==JSON.stringify({kind:'delete',receipt:''})||JSON.stringify(first.expected)!==JSON.stringify({buckets:original,off})||
          JSON.stringify(st.buckets)!==JSON.stringify(wanted)||JSON.stringify(st.buckets_off)!==JSON.stringify(wantedOff)||
          events.join(',')!=='vpn_status,vpn_buckets,vpn_status'||simpleUndo?.groupReceipt!=='fixture-delete')return {first,events,txn:simpleRuleTxn};
      const undo=document.querySelector('[data-act=simpleUndo]');if(!undo)return 'group undo missing';
      undo.click();if(!await wait(()=>!simpleApplying&&writes.length===2))return 'group undo not completed';
      return JSON.stringify(writes[1].group_edit)===JSON.stringify({kind:'restore',receipt:'fixture-delete'})&&
        JSON.stringify(writes[1].expected)===JSON.stringify({buckets:wanted,off:wantedOff})&&
        JSON.stringify(st.buckets)===JSON.stringify(original)&&JSON.stringify(st.buckets_off)===JSON.stringify(off)&&!simpleUndo;
    }finally{
      ZM.closeModal();ZM.api=api;ZM.call=call;ZM.confirm=confirm;simpleUndo=priorUndo;simpleRuleTxn=priorTxn;
      simpleFilterQuery=priorQuery;simpleFilterRoute=priorFilter;simpleFlatLimit=priorLimit;
    }
  })()`);
  await check('advanced route group deletion respects cancellation and preserves other rules', `(async()=>{
    const confirm=ZM.confirm,save=saveSharedRouteState,api=ZM.api,oldState=vpnBkState,oldDirty=vpnBkDirty;
    try{
      ZM.api=(c,a,o)=>c==='vpn_status'?Promise.resolve({installed:true,enabled:true,nodes:[],subs:[],buckets:{vpn:'youtube.com\\ndiscord.com\\nkeep.example',direct:'googlevideo.com',zapret:''},buckets_off:{vpn:'discord.com',direct:'',zapret:''}}):api.call(ZM,c,a,o);
      ZM.uiMode='advanced';vpnBkState=null;vpnBkDirty=false;await ZM.go('vpn');
      const button=document.querySelector('[data-act=routeGroupDelete][data-bucket=vpn][data-group=video]');
      if(!button)return 'advanced group delete missing';
      const before=JSON.stringify(routeListSource());let saved=null;
      saveSharedRouteState=async next=>{saved=next;return true;};
      ZM.confirm=async()=>false;await deleteRouteGroup(button);
      if(saved||JSON.stringify(routeListSource())!==before)return 'cancel changed advanced';
      ZM.confirm=async()=>true;await deleteRouteGroup(button);
      return saved?.vpn?.map(x=>x.text).join(',')==='discord.com,keep.example'&&
        saved.vpn[0].on===false&&saved.direct[0].text==='googlevideo.com';
    }finally{ZM.api=api;ZM.confirm=confirm;saveSharedRouteState=save;vpnBkState=oldState;vpnBkDirty=oldDirty;}
  })()`);
  await rpc('Emulation.setDeviceMetricsOverride',{width:1280,height:900,deviceScaleFactor:1,mobile:false});
  await check('shared traffic controls and rule actions', `(async()=>{
    ZM.uiMode='simple';await ZM.go('simple');
    const mode=document.querySelector('#dashboardTrafficMode select[data-chg=simpleGlobalChange]');
    if(!mode||!['vpn','zapret','direct'].every(v=>[...mode.options].some(o=>o.value===v)))return 'home traffic mode missing';
    if(!document.querySelector('[data-flat-key] select[data-chg=simpleFlatChange]'))return 'flat rule route selector missing';
    const actions=()=>['routeListsOpen','simplePresetOpen','simpleCustomOpen'].every(a=>document.querySelector('[data-act='+a+']'));
    if(!actions())return 'home actions missing';
    await ZM.go('vpn');
    if(document.querySelector('#dashboardTrafficMode')||!actions())return 'VPN actions or mode incorrect';
    const shared=document.querySelector('.vpn-route-shared');if(shared)shared.open=true;
    document.querySelector('[data-act=simplePresetOpen]').click();
    if(!document.querySelector('.zm-preset-dialog'))return 'VPN preset did not open';
    ZM.closeModal();
    const more=document.querySelector('[data-simple-advanced]');more.open=true;
    const auto=document.querySelector('[data-act=vpnAuto]'),ping=document.querySelector('[data-act=vpnPing]');
    if(!auto||!ping||auto.parentElement!==ping.parentElement)return 'server actions missing';
    if(document.querySelector('[data-route-entry] select'))return 'per-rule route selector remains';
    return true;
  })()`);
  // The simple editor is now a flat, native route selector rather than
  // draggable lanes. Exercise the real DOM change event and confirmed
  // transaction/undo, not a direct call to a mocked moveEntry method.
  await check('flat route selector changes a rule and undo restores it', `(async()=>{
    const api=ZM.api,call=ZM.call,confirm=ZM.confirm,priorUndo=simpleUndo,priorTxn=simpleRuleTxn;
    const priorQuery=simpleFilterQuery,priorFilter=simpleFilterRoute,priorLimit=simpleFlatLimit;
    const original={vpn:'example.com',direct:'app.exe',zapret:''},off={vpn:'',direct:'',zapret:''};
    let st={installed:true,enabled:true,running:true,ready:true,nodes:[{bad:false}],buckets:{...original},buckets_off:{...off},subs:[],traffic_mode:'vpn'};
    const writes=[],events=[];
    const wait=async predicate=>{for(let i=0;i<60;i++){if(predicate())return true;await new Promise(r=>setTimeout(r,25));}return false;};
    try {
      ZM.api=(c,a,o)=>{if(c==='vpn_status'){events.push(c);return Promise.resolve(st);}if(c==='backup_create'){events.push(c);return Promise.resolve({ok:true,file:'fixture.json'});}return api.call(ZM,c,a,o);};
      ZM.call=async(c,a)=>{if(c!=='vpn_buckets')throw Error('unexpected command '+c);events.push(c);writes.push(JSON.parse(JSON.stringify(a)));st={...st,buckets:a.buckets,buckets_off:a.off};return {job:'fixture-job'};};
      ZM.confirm=async()=>true;
      simpleUndo=null;simpleRuleTxn=null;simpleFilterQuery='';simpleFilterRoute='';simpleFlatLimit=40;
      ZM.uiMode='simple';await ZM.go('simple');simplePaintFlat();events.length=0;
      const row=document.querySelector('[data-flat-route="vpn"][data-flat-key="example.com"]');
      const select=row?.querySelector('select[data-chg="simpleFlatChange"]');
      if(!select)return 'flat route selector missing';
      select.focus();select.value='direct';select.dispatchEvent(new Event('change',{bubbles:true}));
      if(!await wait(()=>!simpleApplying&&writes.length===1&&!!document.querySelector('[data-flat-route="direct"][data-flat-key="example.com"]')))return 'move not applied';
      const moved=JSON.stringify(st.buckets),movedOff=JSON.stringify(st.buckets_off);
      const firstExpected=JSON.stringify(writes[0].expected);
      if(firstExpected!==JSON.stringify({buckets:original,off})||events.join(',')!=='vpn_status,backup_create,vpn_buckets,vpn_status'||
         simpleRuleTxn?.storage!=='confirmed'||simpleRuleTxn?.runtime!=='applied')return {firstExpected,events,txn:simpleRuleTxn};
      const undo=document.querySelector('[data-act=simpleUndo]');if(!undo)return 'undo missing';
      undo.click();
      if(!await wait(()=>!simpleApplying&&writes.length===2&&!!document.querySelector('[data-flat-route="vpn"][data-flat-key="example.com"]')))return 'undo not applied';
      return JSON.stringify(writes[1].expected.buckets)===moved&&JSON.stringify(writes[1].expected.off)===movedOff&&
        JSON.stringify(st.buckets)===JSON.stringify(original)&&JSON.stringify(st.buckets_off)===JSON.stringify(off)&&
        !simpleUndo&&events.join(',')==='vpn_status,backup_create,vpn_buckets,vpn_status,vpn_status,backup_create,vpn_buckets,vpn_status';
    }finally{
      ZM.api=api;ZM.call=call;ZM.confirm=confirm;simpleUndo=priorUndo;simpleRuleTxn=priorTxn;
      simpleFilterQuery=priorQuery;simpleFilterRoute=priorFilter;simpleFlatLimit=priorLimit;ZM.uiMode='advanced';
    }
  })()`);
  await diagnostic.run('ping preview pointer drag',async()=>{
    try {
  await evaluate(`(async()=>{
    window.__monitorApi=ZM.api.bind(ZM);
    ZM.api=async(cmd,args)=>cmd==='ping_overlay_get'?{target:'1.1.1.1',font:'Arial',size:18,x:300,y:300}:
      cmd==='ping_overlay_set'?args:cmd==='monitor_snapshot'?{rows:[]}:window.__monitorApi(cmd,args);
    ZM.uiMode='advanced';await ZM.go('monitor');
    document.getElementById('ping-screen').scrollIntoView({block:'center',behavior:'instant'});
  })()`);
  const pingDrag=await evaluate(`(()=>{const m=document.getElementById('ping-mark').getBoundingClientRect(),s=document.getElementById('ping-screen');return {x:m.left+m.width/2,y:m.top+m.height/2,dx:Math.min(70,s.clientWidth/4),value:document.getElementById('ping-x').value,selection:getComputedStyle(s).userSelect};})()`);
  assert.equal(pingDrag.selection,'none');
  await rpc('Input.dispatchMouseEvent',{type:'mouseMoved',x:pingDrag.x,y:pingDrag.y});
  await rpc('Input.dispatchMouseEvent',{type:'mousePressed',x:pingDrag.x,y:pingDrag.y,button:'left',buttons:1,clickCount:1});
  await rpc('Input.dispatchMouseEvent',{type:'mouseMoved',x:pingDrag.x+pingDrag.dx,y:pingDrag.y,button:'left',buttons:1});
  await rpc('Input.dispatchMouseEvent',{type:'mouseReleased',x:pingDrag.x+pingDrag.dx,y:pingDrag.y,button:'left',buttons:0,clickCount:1});
  assert.ok(Number(await evaluate(`document.getElementById('ping-x').value`))>Number(pingDrag.value),'ping moved');
  assert.equal(await evaluate(`window.getSelection().toString()`),'');
  console.log('PASS ping preview pointer drag without text selection');
    }finally{
      await evaluate(`(async()=>{if(window.__monitorApi)ZM.api=window.__monitorApi;await ZM.go('system');})()`);
    }
  });
  await check('back to categories actually scrolls the document', `(async()=>{
    for(const mode of ['advanced','simple']){
      ZM.uiMode=mode;ZM.pages.zapret.tab='str';ZM.pages.zapret.simpleAdvancedOpen=true;await ZM.go('zapret');
      const footer=document.querySelector('[data-act=sectionTop]'), bar=document.querySelector('#page .tabs');
      if(!footer||!bar)return mode+' missing controls';
      const spacer=document.createElement('div');spacer.style.cssText='height:1400px;grid-column:1 / -1';
      footer.closest('nav').before(spacer);
      await new Promise(r=>setTimeout(r,350));
      footer.scrollIntoView({block:'end',behavior:'instant'});
      await new Promise(r=>setTimeout(r,100));
      const before=window.scrollY, expected=window.scrollY+bar.getBoundingClientRect().top-16;
      footer.click();
      for(let i=0;i<100&&Math.abs(window.scrollY-Math.max(0,expected))>3;i++)await new Promise(r=>setTimeout(r,20));
      if(before<=Math.max(0,expected)+10)return {mode,error:'insufficient scroll range',before,expected,scrollHeight:document.scrollingElement?.scrollHeight,innerHeight};
      if(Math.abs(window.scrollY-Math.max(0,expected))>3)return {mode,before,expected,after:window.scrollY};
      spacer.remove();
    }
    ZM.uiMode='advanced';return true;
  })()`);
  await check('Zapret section navigation reveals the selected section', `(async()=>{
    const original=window.scrollTo, calls=[];
    window.scrollTo=(...args)=>{calls.push(args);};
    try{
      ZM.uiMode='advanced'; ZM.pages.zapret.tab='str'; await ZM.go('zapret');
      const tab=document.querySelector('#page .tabs [data-tab=lists]');if(!tab)return 'missing tabs';
      tab.click();
      for(let i=0;i<50&&!calls.length;i++)await new Promise(r=>setTimeout(r,10));
      const active=document.querySelector('#page .tabs [data-tab=lists].on');
      if(!active||!calls.length||typeof calls.at(-1)[0]?.top!=='number')return {error:'section was not revealed',active:!!active,calls,tab:ZM.pages.zapret.tab,html:document.getElementById('page').innerText.slice(0,200)};
      if(document.activeElement!==active)return 'focus was lost';
      document.querySelector('[data-act=sectionTop]').click();
      if(!document.querySelector('#page .tabs.zm-section-highlight')||document.activeElement!==active)return 'return to categories';
      document.querySelector('[data-act=sectionNext]').click();
      for(let i=0;i<50&&ZM.pages.zapret.tab!=='test';i++)await new Promise(r=>setTimeout(r,10));
      if(ZM.pages.zapret.tab!=='test')return 'next section';
      for(let i=0;i<50&&!document.querySelector('#page .tabs [data-tab=test].on');i++)await new Promise(r=>setTimeout(r,10));
      ZM.uiMode='simple';ZM.pages.zapret.tab='str';ZM.pages.zapret.simpleAdvancedOpen=true;await ZM.go('zapret');
      calls.length=0;document.querySelector('#page .tabs [data-tab=lists]').click();
      for(let i=0;i<50&&!calls.length;i++)await new Promise(r=>setTimeout(r,10));
      if(!calls.length||!document.querySelector('[data-simple-advanced][open]'))return 'simple section collapsed';
      return true;
    }finally{window.scrollTo=original;ZM.pages.zapret.tab='str';ZM.uiMode='advanced';}
  })()`);
  await check('category actions stay on one line', `(async()=>{
    ZM.uiMode='simple'; await ZM.go('simple');
    const headers=[...document.querySelectorAll('[data-flat-category] > summary,[data-flat-bundle][open] > summary')].filter(e=>e.getClientRects().length);
    if(!headers.length)return 'no route categories';
    for(const h of headers){
      const buttons=[...h.querySelectorAll(':scope > .zm-flat-order-controls button')];
      if(buttons.length!==3||!h.querySelector('[data-act=simpleFlatGroupDeleteOpen]')||h.querySelectorAll('[data-act=simpleFlatMove]').length!==2)return 'missing actions';
      const rects=buttons.map(b=>b.getBoundingClientRect()),hr=h.getBoundingClientRect(),count=h.querySelector('.zm-flat-group-count').getBoundingClientRect();
      if(rects.some(r=>Math.abs((r.top+r.bottom-rects[0].top-rects[0].bottom)/2)>1)||rects.some((r,i)=>i&&r.left<rects[i-1].right-1))return {actionsWrap:rects.map(r=>r.toJSON())};
      if(rects.some(r=>r.left<hr.left-1||r.right>hr.right+1||r.top<hr.top-1||r.bottom>hr.bottom+1)||count.right>rects[0].left+1)return 'action outside header or over count';
    }
    ZM.uiMode='advanced'; return true;
  })()`);
  await check('select enhancement, keyboard, disabled options and form events', `(async()=>{
    const host=document.createElement('div'); host.id='select-test'; host.innerHTML='<label class="field"><span>Маршрут</span><select id="test-select"><option value="a">Alpha</option><option disabled value="b">Beta</option><option value="c">Charlie</option></select></label>';document.getElementById('page').append(host);
    await Promise.resolve();const s=host.querySelector('select'), b=host.querySelector('[role=combobox]');
    if(!b||getComputedStyle(s).display!=='none'||!b.getAttribute('aria-label').includes('Маршрут'))return 'missing control';
    let events=[];s.addEventListener('change',()=>events.push(s.value));
    const key=k=>b.dispatchEvent(new KeyboardEvent('keydown',{key:k,bubbles:true,cancelable:true}));
    b.focus();key('Enter');key('ArrowDown');key('Enter');
    if(s.value!=='c'||events.join(',')!=='c'||document.querySelector('.zm-select-list'))return 'keyboard commit';
    key('Enter');key('Home');key('Escape');if(s.value!=='c'||events.length!==1)return 'escape';
    key('Enter');key('Home');const popup=document.querySelector('.zm-select-list');
    if(getComputedStyle(popup).animationName!=='none')return 'reduced motion';
    popup.querySelector('[aria-disabled=true]').click();if(s.value!=='c')return 'disabled option';
    popup.querySelector('[role=option]').click();if(s.value!=='a'||events.join(',')!=='c,a')return 'pointer';
    s.disabled=true;await Promise.resolve();if(!b.disabled)return 'disabled sync';
    s.disabled=false;s.innerHTML='<option value="z">Zulu</option>';await Promise.resolve();if(!b.textContent.includes('Zulu'))return 'dynamic options';
    b.click();host.remove();await Promise.resolve();if(document.querySelector('.zm-select-list'))return 'orphan popup';
    return true;
  })()`);
  await check('simple route overview and immediate custom rule with slow app lookup', `(async()=>{
    ZM.uiMode='simple';await ZM.go('simple');
    if(document.querySelectorAll('.zm-route-flow-row').length!==3)return 'flow missing';
    const original=ZM.api.bind(ZM);let release;ZM.api=(cmd,args)=>cmd==='vpn_apps'?new Promise(r=>release=r):original(cmd,args);
    document.querySelector('[data-act=simpleCustomOpen]').click();
    const d=document.querySelector('.zm-simple-custom-dialog');
    if(!d||!d.querySelector('#simpleCustomValue')||!d.querySelector('#simpleCustomApp').disabled)return 'dialog did not open';
    d.querySelector('#simpleCustomValue').value='example.org';
    release({running:[{exe:'app.exe'}],installed:[{exe:'app.exe',name:'duplicate'},{exe:'other.exe'}]});
    await Promise.resolve();await Promise.resolve();
    if(d.querySelector('#simpleCustomApp').options.length!==3||d.querySelector('#simpleCustomValue').value!=='example.org')return 'app options';
    ZM.closeModal();ZM.api=original;return true;
  })()`);
  await check('preset dialog opaque, no stretched cards, own-rule action works', `(async()=>{
    document.documentElement.dataset.glass='true';
    document.querySelector('[data-act=simplePresetOpen]').click();
    const d=document.querySelector('.zm-preset-dialog'), c=d?.querySelector('.zm-preset-card');
    if(!d||!c)return 'missing presets';
    const style=getComputedStyle(d), color=style.backgroundColor;
    if(color.startsWith('rgba')&&!color.endsWith(', 1)')||style.backdropFilter!=='none')return 'transparent dialog '+color;
    if(getComputedStyle(c).alignSelf!=='start')return 'stretched cards';
    const toggle=d.querySelector('[data-preset]');
    const disclosure=c.querySelector('[data-preset-detail]');
    if(disclosure.querySelector('[data-preset-owner]'))return 'eager domain render';
    disclosure.open=true;await new Promise(r=>setTimeout(r,25));
    const detail=disclosure.querySelector('[data-preset-owner]');
    if(!detail||!detail.disabled)return 'initial enabled domain';
    toggle.click();if(detail.disabled)return 'domain not enabled';
    d.querySelector('[data-act=simpleCustomFromPreset]').click();
    if(!document.querySelector('.zm-simple-custom-dialog'))return 'own-rule transition';
    ZM.closeModal();delete document.documentElement.dataset.glass;return true;
  })()`);
  await check('route explanation marks BLOCK instead of internet success', `(async()=>{
    ZM.uiMode='advanced';await ZM.go('vpn');
    const t=document.getElementById('exT');if(!t)return document.getElementById('page').innerText.slice(0,200);
    t.value='example.com';await ZM.pages.vpn.act.explain.call(ZM.pages.vpn);
    return document.getElementById('exR').textContent.includes('Заблокировано')&&!!document.querySelector('#exR .is-blocked');
  })()`);
  await check('category collapse, lazy domain batches and offscreen bulk choice', `(async()=>{
    ZM.uiMode='simple';await ZM.go('simple');
    const groups=ZMRoutePresets.groups,bundles=ZMRoutePresets.bundles;
    const fixtureKey='browser-test-games', ids=Array.from({length:120},(_,i)=>'browser-test-game-'+i);
    for(const id of ids)bundles[id]={id,title:id,category:fixtureKey,domains:Array.from({length:120},(_,i)=>id+'-'+i+'.example')};
    groups[fixtureKey]={title:'Тестовая категория игр',bundles:ids};
    try {
      document.querySelector('[data-act=simplePresetOpen]').click();
      const d=document.querySelector('.zm-preset-dialog'),g=d.querySelector('[data-preset-group="'+fixtureKey+'"]');
      if(!g||g.querySelector('[data-preset]'))return 'eager category';
      g.open=true;await new Promise(r=>setTimeout(r,25));
      if(g.querySelectorAll('[data-preset]').length!==40)return 'wrong initial batch';
      const groupBox=g.querySelector('[data-chg=simplePresetGroup]');groupBox.click();
      if(presetChoice.size!==120||!groupBox.checked)return 'offscreen bulk selection lost';
      const detail=g.querySelector('[data-preset-detail]');
      detail.open=true;await new Promise(r=>setTimeout(r,25));
      if(detail.querySelectorAll('[data-preset-owner]').length!==40)return 'wrong domain batch';
      const first=detail.querySelector('[data-preset-owner]'),domain=first.dataset.presetDomain;first.click();
      detail.querySelector('[data-act=simplePresetDomainMore]').click();
      if(detail.querySelectorAll('[data-preset-owner]').length!==80||detail.querySelector('[data-preset-owner]').checked||!presetExcluded.get(ids[0]).has(domain))return 'domain exclusion lost';
      g.querySelector('[data-act=simplePresetMore]').click();
      if(g.querySelectorAll('[data-preset]').length!==80||!Array.from(g.querySelectorAll('[data-preset]')).every(b=>b.checked))return 'next batch not selected';
      g.querySelector('[data-preset]').click();
      if(!groupBox.indeterminate||presetChoice.size!==119)return 'mixed state missing';
      g.open=false;await new Promise(r=>setTimeout(r,25));g.open=true;await new Promise(r=>setTimeout(r,25));
      if(!groupBox.indeterminate||presetChoice.size!==119)return 'collapse lost choice';
      return true;
    }finally{ZM.closeModal();delete groups[fixtureKey];for(const id of ids)delete bundles[id];}
  })()`);
  await check('large route lists grouped by catalog and original rule index', `(async()=>{
    ZM.uiMode='simple';simpleFilterQuery='';simpleFilterRoute='';simpleFlatLimit=40;simpleFlatClosed.clear();const orig=ZM.api.bind(ZM);
    const values=['youtube.com','app.exe',...Array.from({length:3000},(_,i)=>'site'+i+'.example')];
    ZM.api=(cmd,args)=>cmd==='vpn_status'?Promise.resolve({buckets:{vpn:values.join(String.fromCharCode(10))},buckets_off:{vpn:'site0.example'},nodes:[]}):orig(cmd,args);
    try {
      await ZM.go('simple');
      const panel=document.getElementById('simple-exceptions-rows'),group=panel.querySelector('[data-flat-category=custom]');
      const video=panel.querySelector('[data-flat-category=video] [data-flat-bundle=youtube]');
      const rows=()=>[...panel.querySelectorAll('.zm-flat-rule')];
      const index=row=>Number(row.querySelector('[data-i]').dataset.i);
      if(!group||!video||!rows().some(r=>r.dataset.flatKey==='app.exe'))return 'category missing';
      const before=JSON.stringify(simpleRulesSnapshot(simpleStatus));
      const first=rows().find(r=>r.dataset.flatKey==='site0.example');
      if(rows().length!==40||!first||index(first)!==2||!first.classList.contains('is-off'))return 'initial flat batch/index/state';
      group.open=false;await new Promise(r=>setTimeout(r,25));group.open=true;
      panel.querySelector('[data-act=simpleFlatMore]').click();
      if(rows().length!==80||!rows().some(row=>index(row)===79)||rows().some(row=>values[index(row)]!==row.dataset.flatKey))return 'flat next batch/original index';
      if(simpleRouteState.vpn.length!==3002||JSON.stringify(simpleRulesSnapshot(simpleStatus))!==before)return 'hidden rules lost';
      return true;
    }finally{ZM.api=orig;}
  })()`);
  await check('subscription ID filter, search and server batch preserve independent controls', `(async()=>{
    ZM.uiMode='advanced';
    const orig=ZM.api.bind(ZM),subs=[{id:'one',name:'Same name',enabled:true},{id:'two',name:'Same name',enabled:true}];
    const nodes=Array.from({length:2400},(_,i)=>({name:'Server '+i,sub_id:i<1200?'one':'two',sub:'Same name',cfg:'cfg-'+i,country:{code:'DE',name:'Германия',flag:'DE'}}));
    ZM.api=(cmd,args)=>cmd==='vpn_status'?Promise.resolve({installed:true,enabled:true,running:true,ready:true,subs,nodes,buckets:{},buckets_off:{}}):orig(cmd,args);
    try {
      await ZM.go('vpn');
      const s=document.getElementById('vpnSubscriptionFilter'),input=document.getElementById('vpnNodeSearch');
      if(!s||!input||document.querySelectorAll('[data-act=vpnPick]').length!==60)return 'initial server limit';
      document.querySelector('[data-act=vpnSubShow][data-id=two]').click();
      if(s.value!=='two')return 'subscription card filter';
      if(document.querySelectorAll('[data-act=vpnPick]').length!==60||Array.from(document.querySelectorAll('[data-act=vpnPick]')).some(b=>Number(b.dataset.cfg.slice(4))<1200))return 'subscription id filter';
      document.querySelector('[data-act=vpnNodeMore]').click();if(document.querySelectorAll('[data-act=vpnPick]').length!==120)return 'server batch';
      input.value='Server 2399';input.dispatchEvent(new Event('input',{bubbles:true}));
      const picks=document.querySelectorAll('[data-act=vpnPick]');
      if(picks.length!==1||picks[0].dataset.cfg!=='cfg-2399'||document.getElementById('vpnNodeSearch')!==input)return 'search/focus';
      input.value='';input.dispatchEvent(new Event('input',{bubbles:true}));s.value='';s.dispatchEvent(new Event('change',{bubbles:true}));
      return true;
    }finally{ZM.api=orig;}
  })()`);
  await check('actual gaming platform and game categories, advanced rules retain full payload', `(async()=>{
    ZM.uiMode='simple';await ZM.go('simple');
    document.querySelector('[data-act=simplePresetOpen]').click();
    const d=document.querySelector('.zm-preset-dialog'),groups=ZMRoutePresets.groups;
    // The catalog is managed independently; render every declared game category.
    const expected=Object.entries(groups).filter(([key])=>['gaming','games','gaming_services','game_services'].includes(key));
    if(!expected.length||expected.some(([key,g])=>!d.querySelector('[data-preset-group="'+key+'"]')?.textContent.includes(g.title)))return 'gaming categories missing';
    ZM.closeModal();
    const original=ZM.api.bind(ZM),values=['youtube.com','app.exe',...Array.from({length:3000},(_,i)=>'advanced'+i+'.example')];
    ZM.api=(cmd,args)=>cmd==='vpn_status'?Promise.resolve({installed:true,buckets:{vpn:values.join('\\n')},buckets_off:{vpn:'advanced0.example'},nodes:[],subs:[]}):original(cmd,args);
    try {
      ZM.uiMode='advanced';await ZM.go('vpn');
      const group=document.querySelector('[data-vpn-rule-group=custom-sites][data-bucket=vpn]');
      if(!group||group.querySelectorAll('[data-act=vpnRouteToggle]').length!==32)return 'initial advanced batch';
      group.open=true;group.querySelector('[data-act=vpnRuleMore]').click();
      if(group.querySelectorAll('[data-act=vpnRouteToggle]').length!==64)return 'advanced next batch';
      const first=group.querySelector('[data-act=vpnRouteToggle]');
      if(first.dataset.i!=='2'||first.getAttribute('aria-pressed')!=='false')return 'disabled/index';
      first.click();const payload=vpnBkPayload();
      if(payload.buckets.vpn.split('\\n').length!==3002||payload.off.vpn.includes('advanced0.example'))return 'hidden rule payload lost';
      if(!document.querySelector('[data-vpn-rule-group=custom-sites][data-bucket=vpn]').open)return 'group collapse after edit';
      return true;
    }finally{ZM.api=original;}
  })()`);
  await check('catalog game targets: separate sections, independent exclusions, route-aware payload', `(async()=>{
    ZM.uiMode='simple';
    const originalAPI=ZM.api.bind(ZM),originalCall=ZM.call.bind(ZM),originalConfirm=ZM.confirm.bind(ZM);
    const games=ZMRoutePresets.groups.games.bundles.map(id=>ZMRoutePresets.bundles[id]).filter(b=>b.apps?.length&&b.domains?.length);
    if(games.length<2)return 'catalog requires two game bundles with executable and host rules';
    const [a,b]=games;
    const norm=ZMRoutePresets.normalizeDomain;
    let persisted={buckets:{vpn:'',direct:'',zapret:''},off:{vpn:'',direct:'',zapret:''}},writes=[],backups=0;
    ZM.api=(cmd,args)=>cmd==='vpn_status'?Promise.resolve({buckets:persisted.buckets,buckets_off:persisted.off,nodes:[]}):cmd==='backup_create'?(backups++,Promise.resolve({ok:true,file:'fixture.zip'})):originalAPI(cmd,args);
    ZM.call=async(cmd,args)=>{if(cmd!=='vpn_buckets')throw Error('unexpected command '+cmd);if(JSON.stringify(args.expected)!==JSON.stringify(persisted))throw Error('wrong raw expected');persisted={buckets:JSON.parse(JSON.stringify(args.buckets)),off:JSON.parse(JSON.stringify(args.off))};writes.push(persisted);return {job:'fixture-'+writes.length};};
    ZM.confirm=async()=>true;
    const wait=()=>new Promise(r=>setTimeout(r,25));
    async function chooseGames(){
      await ZM.go('simple');
      document.querySelector('[data-act=simplePresetOpen]').click();
      const d=document.querySelector('.zm-preset-dialog'),g=d.querySelector('[data-preset-group=games]');
      g.open=true;await wait();
      for(const bundle of [a,b])g.querySelector('[data-preset="'+bundle.id+'"]').click();
      const detail=g.querySelector('[data-preset-detail="'+a.id+'"]');detail.open=true;await wait();
      const second=g.querySelector('[data-preset-detail="'+b.id+'"]');second.open=true;await wait();
      return {d,detail,second};
    }
    const route=(d,id)=>{const s=d.querySelector('#simplePresetRoute');s.value=id;s.dispatchEvent(new Event('change',{bubbles:true}));};
    const app=(detail)=>detail.querySelector('[data-target-type=apps] [data-preset-app="1"]');
    const host=(detail)=>detail.querySelector('[data-target-type]:not([data-target-type=apps]) [data-preset-app="0"]');
    try{
      let {d,detail,second}=await chooseGames();
      if(!host(detail)||!app(detail)||!app(detail).disabled||app(detail).checked||!detail.textContent.includes('Для .exe выберите «Через VPN» или «Напрямую».'))return 'missing separate game sections or Zapret hint';
      route(d,'vpn');
      if(app(detail).disabled||!app(detail).checked||!host(detail).checked)return 'VPN process state';
      const omittedHost=norm(host(detail).dataset.presetDomain),omittedApp=norm(app(detail).dataset.presetDomain);
      host(detail).click();app(detail).click();
      route(d,'zapret');if(!app(detail).disabled||app(detail).checked)return 'Zapret exclusion state';
      route(d,'direct');if(app(detail).disabled||app(detail).checked||host(detail).checked)return 'independent exclusion lost on route change';
      route(d,'vpn');
      await ZM.pages.simple.act.simplePresetApply.call(ZM.pages.simple);
      const got=writes[0]?.buckets.vpn.split(String.fromCharCode(10))||[];
      const expected=[...new Set([a,b].flatMap(bundle=>[...bundle.domains,...bundle.apps].map(norm).filter(x=>bundle!==a||x!==omittedHost&&x!==omittedApp)))];
      if(got.length!==expected.length||expected.some(x=>!got.includes(x))||got.includes(omittedApp)||got.includes(omittedHost)||!got.includes(norm(b.apps[0])))return 'VPN payload '+JSON.stringify(got);
      ({d,detail,second}=await chooseGames());
      await ZM.pages.simple.act.simplePresetApply.call(ZM.pages.simple);
      const zapret=writes[1]?.buckets.zapret.split(String.fromCharCode(10))||[];
      const expectedZapret=[...new Set([...a.domains,...b.domains].map(norm))];
      if(zapret.length!==expectedZapret.length||expectedZapret.some(x=>!zapret.includes(x))||zapret.some(x=>x.toLowerCase().endsWith('.exe')))return 'Zapret payload';
      if(backups!==2||writes.length!==2)return 'transaction backup/write count';
      return true;
    }finally{ZM.closeModal();ZM.api=originalAPI;ZM.call=originalCall;ZM.confirm=originalConfirm;}
  })()`);
  await check('catalog suffix classification agrees with exact flat group display and delete plan', `(async()=>{
    ZM.uiMode='simple';simpleFilterQuery='';simpleFilterRoute='';simpleFlatLimit=40;simpleFlatClosed.clear();
    const original=ZM.api,values=['discord.com','gateway.discord.com','youtube.com','gateway.youtube.com','deadbydaylight.com','gateway.deadbydaylight.com','DeadByDaylight-Win64-Shipping.exe','notdiscord.com','discord.com.evil.example'];
    const buckets={vpn:values.join(String.fromCharCode(10)),direct:'keep.example',zapret:''},off={vpn:'gateway.discord.com',direct:'',zapret:''};
    ZM.api=(cmd,args,o)=>cmd==='vpn_status'?Promise.resolve({buckets,buckets_off:off,nodes:[]}):original.call(ZM,cmd,args,o);
    try{
      await ZM.go('simple');
      const panel=document.getElementById('simple-exceptions-rows'),errors=[];
      for(const value of values){
        const expected=ZMRoutePresets.classifyTarget(value)?.bundle||null;
        const row=[...panel.querySelectorAll('.zm-flat-rule')].find(e=>e.dataset.flatKey===value);
        const actual=row?.closest('[data-flat-bundle]')?.dataset.flatBundle||null;
        if(!row||actual!==expected)errors.push({value,expected,actual});
        if(value==='gateway.discord.com'&&!row?.classList.contains('is-off'))errors.push({value,off:false});
      }
      const plan=simpleFlatGroupPlan('bundle','discord',simpleRulesSnapshot(simpleStatus),'vpn');
      const wanted=values.filter(x=>x!=='discord.com'&&x!=='gateway.discord.com').join(String.fromCharCode(10));
      if(plan?.counts.vpn.total!==2||plan.counts.vpn.off!==1||plan.target.buckets.vpn!==wanted||plan.target.off.vpn!==''||plan.target.buckets.direct!=='keep.example')errors.push({deletePlan:plan});
      return errors.length?errors:true;
    }finally{ZM.api=original;}
  })()`);
  await diagnostic.run('exact full raw delete preview',()=>checkFlatDeletePreview({rpc,evaluate}));
  await check('styled native checkbox, mixed state and reduced motion', `(()=>{
    const d=document.createElement('details');d.className='zm-disclosure';d.innerHTML='<summary>Test</summary><label class="zm-check-row"><input type="checkbox">Test</label>';
    document.body.append(d);d.open=true;const c=d.querySelector('input');c.indeterminate=true;
    const ok=getComputedStyle(c).appearance==='none'&&c.indeterminate&&getComputedStyle(d,'::details-content').transitionDuration==='0s';
    d.remove();return ok;
  })()`);
  await rpc('Emulation.setEmulatedMedia',{features:[{name:'prefers-reduced-motion',value:'no-preference'}]});
  await check('native disclosure has opening and closing size transition', `(()=>{
    const d=document.createElement('details');d.innerHTML='<summary>Test</summary><div>Content</div>';document.body.append(d);
    const style=getComputedStyle(d,'::details-content'),ok=style.transitionProperty.includes('block-size')&&style.transitionDuration.includes('0.2s');
    d.remove();return ok;
  })()`);
  await check('Дополнительно toggles natively and has a size transition', `(async()=>{
    ZM.uiMode='simple';await ZM.go('simple');
    const d=document.querySelector('.zm-nav-more'),summary=d?.querySelector('summary');
    if(!summary)return 'missing nav disclosure';
    if(d.open)summary.click();
    summary.click();
    if(!d.open||!getComputedStyle(d,'::details-content').transitionProperty.includes('block-size'))return 'opening';
    summary.click();return !d.open;
  })()`);
  await rpc('Emulation.setEmulatedMedia',{features:[{name:'prefers-reduced-motion',value:'reduce'}]});
  // The flat editor deliberately uses a route selector and three independent
  // controls. Test real geometry at both one-row and narrow two-row widths.
  for(const [width,row] of [[768,'auto'],[320,'2']]){
    await rpc('Emulation.setDeviceMetricsOverride',{width,height:900,deviceScaleFactor:1,mobile:false});
    await check('route card geometry at '+width+'px', `(async()=>{
      ZM.uiMode='simple';simpleFilterQuery='';simpleFilterRoute='';simpleFlatLimit=40;simpleFlatClosed.clear();
      await ZM.go('simple');
      const root=document.documentElement,densitySizes=[],saved={...ZM.palette};
      try{for(const layout of ['adaptive','compact']){
        ZM.applyPalette({...appearanceDefaults('dark'),font_size:14,block_layout:layout});
        if(root.dataset.blockLayout!==layout)return 'density mode not applied';
        await new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)));
        const rule=document.querySelector('.zm-flat-rule'),name=rule?.querySelector('.zm-flat-label'),sel=rule?.querySelector('.zm-select-control'),native=rule?.querySelector('select[data-chg=simpleFlatChange]');
        const controls=[rule?.querySelector('[data-act=simpleRouteToggle]'),rule?.querySelector('.route-rename'),rule?.querySelector('[data-act=simpleRouteDelete]'),sel];
        if(!rule||!name||!native||controls.some(x=>!x)||rule.querySelector('[data-route-handle]'))return 'missing actual flat controls';
        if(getComputedStyle(sel).gridRowStart!=='${row}')return 'incorrect selector grid row '+getComputedStyle(sel).gridRowStart;
        if(name.getBoundingClientRect().width<80)return 'entry name squeezed';
        const rect=rule.getBoundingClientRect(),rr=controls.map(e=>e.getBoundingClientRect());
        for(let i=0;i<rr.length;i++){
          const a=rr[i];if(a.width<=0||a.left<rect.left-1||a.right>rect.right+1||a.top<rect.top-1||a.bottom>rect.bottom+1)return 'controls overflow';
          for(let j=i+1;j<rr.length;j++){const b=rr[j];if(Math.min(a.right,b.right)-Math.max(a.left,b.left)>1&&Math.min(a.bottom,b.bottom)-Math.max(a.top,b.top)>1)return 'controls overlap';}
        }
        if(rule.scrollWidth>rule.clientWidth+1)return 'row overflow';
        const cardStyle=getComputedStyle(rule.closest('.zm-card'));
        densitySizes.push({row:rect.height,select:sel.getBoundingClientRect().height,padding:parseFloat(cardStyle.paddingTop)+parseFloat(cardStyle.paddingBottom)});
      }
      const [normal,compact]=densitySizes;
      if(!(compact.row<normal.row||compact.select<normal.select||compact.padding<normal.padding))return {densitySizes};
      return true;
      }finally{ZM.applyPalette(saved);}
    })()`);
  }
  await rpc('Emulation.setDeviceMetricsOverride',{width:768,height:900,deviceScaleFactor:1,mobile:false});
  await diagnostic.run('flat category/bundle visual order and unchanged raw payload',()=>checkFlatReorder({evaluate}));
  await diagnostic.run('flat reorder keyboard and geometry',()=>checkFlatKeyboardAndGeometry({rpc,evaluate}));
  // Reload the actual file-backed SPA and verify both independent scopes.
  await rpc('Page.reload',{ignoreCache:true});
  for(let i=0;i<100;i++){
    try {if(await evaluate("typeof ZM !== 'undefined' && !!ZM.cur && typeof simpleFlatOrder !== 'undefined'"))break;}catch{}
    await new Promise(r=>setTimeout(r,100));
  }
  await diagnostic.run('flat category/bundle order reload and existing scope persistence',()=>checkFlatReload({evaluate}));
  await check('modal keyboard focus, escape, safe confirmation and replacement', `(async()=>{
    ZM.uiMode='advanced';await ZM.go('system');
    const trigger=document.querySelector('[data-act=conn]');trigger.focus();
    let pending=ZM.confirm('Подтверждение','Описание','Применить',true);
    let d=document.querySelector('.zm-dialog'),no=d.querySelector('[data-x=no]'),yes=d.querySelector('[data-x=yes]');
    const key=(k,shift=false)=>document.activeElement.dispatchEvent(new KeyboardEvent('keydown',{key:k,shiftKey:shift,bubbles:true,cancelable:true}));
    if(d.getAttribute('role')!=='dialog'||!d.getAttribute('aria-labelledby')||document.activeElement!==no||!document.querySelector('.zm-shell').inert)return 'initial focus/inert';
    key('Tab',true);if(document.activeElement!==yes)return 'backward wrap';
    key('Tab');if(document.activeElement!==no)return 'forward wrap';
    key('Escape');if(await pending!==false||document.activeElement!==trigger||document.querySelector('.zm-shell').inert)return 'cancel and restore';
    pending=ZM.prompt('Ввод','Текст','draft');
    ZM.modal('<h3>Другой диалог</h3><button data-x="close" onclick="ZM.closeModal()">Закрыть</button>');
    if(await pending!==null)return 'replaced prompt not cancelled';
    key('Escape');if(!document.getElementById('modal').hidden)return 'replacement close';
    const toggle=document.querySelector('.tog input');
    return !!toggle&&!!document.getElementById(toggle.getAttribute('aria-labelledby'))&&!!document.querySelector('#systemLink[aria-current=page]');
  })()`);
  await check('select lifecycle: fieldset disable and removed standalone control', `(async()=>{
    const host=document.createElement('fieldset');host.innerHTML='<select aria-label="Тест"><option>a</option><option>b</option></select>';document.getElementById('page').append(host);
    await Promise.resolve();const s=host.querySelector('select'),b=host.querySelector('.zm-select-control');
    if(!b)return 'missing';
    host.disabled=true;await Promise.resolve();if(!b.disabled)return 'disabled fieldset';
    host.disabled=false;await Promise.resolve();if(b.disabled)return 'enabled fieldset';
    s.value='b';s.dispatchEvent(new Event('input',{bubbles:true}));if(b.textContent!=='b')return 'input sync';
    b.click();s.remove();await Promise.resolve();await Promise.resolve();
    if(host.querySelector('.zm-select-control')||document.querySelector('.zm-select-list'))return 'orphan';
    host.remove();return true;
  })()`);
  await check('monitor ignores old visit and suppresses overlapping snapshot requests', `(async()=>{
    ZM.uiMode='advanced';const orig=ZM.api.bind(ZM);let pending=[];
    ZM.api=(cmd,args)=>cmd==='monitor_snapshot'?new Promise(r=>pending.push(r)):cmd==='ping_overlay_get'?Promise.resolve({font:'Arial',size:24,x:500,y:500}):orig(cmd,args);
    try {
      await ZM.go('monitor');const old=pending[0];monitorRefresh();if(pending.length!==1)return 'overlap';
      await ZM.go('system');await ZM.go('monitor');
      const current=pending[1];current({rows:[{name:'CURRENT',route:'VPN',address:'test'}]});await Promise.resolve();
      old({rows:[{name:'STALE',route:'VPN',address:'test'}]});await Promise.resolve();
      const text=document.getElementById('monitor-rows').textContent;
      return text.includes('CURRENT')&&!text.includes('STALE');
    }finally{ZM.api=orig;await ZM.go('system');}
  })()`);
  await check('simple route and VPN updates ignore out-of-order visits', `(async()=>{
    const original=ZM.api.bind(ZM),fixture=text=>({installed:true,buckets:{vpn:text},buckets_off:{},nodes:[],subs:[]});
    let resolveOld;
    ZM.uiMode='simple';
    ZM.api=(cmd,args)=>cmd==='vpn_status'?new Promise(r=>resolveOld=r):original(cmd,args);
    const old=ZM.go('simple');
    ZM.api=(cmd,args)=>cmd==='vpn_status'?Promise.resolve(fixture('new.example')):original(cmd,args);
    await ZM.go('hosts');await ZM.go('simple');
    resolveOld(fixture('old.example'));await old;
    if(simpleRouteState.vpn[0].text!=='new.example'||!document.getElementById('page').textContent.includes('new.example'))return 'stale simple state';
    ZM.uiMode='advanced';await ZM.go('vpn');
    ZM.api=(cmd,args)=>cmd==='vpn_status'?new Promise(r=>resolveOld=r):original(cmd,args);
    const update=ZM.pages.vpn.update();
    ZM.api=(cmd,args)=>cmd==='vpn_status'?Promise.resolve(fixture('newer.example')):original(cmd,args);
    await ZM.go('system');await ZM.go('vpn');resolveOld(fixture('old.example'));await update;
    const ok=ZM.pages.vpn.st.buckets.vpn==='newer.example'&&!document.getElementById('page').textContent.includes('old.example');
    ZM.api=original;return ok;
  })()`);
  // Complete guide matrix, including narrow/mobile, compact and horizontal layouts.
  let guideCount=0,resourcesCount=0;
  for(const width of [320,768,1280]) {
    await rpc('Emulation.setDeviceMetricsOverride',{width,height:720,deviceScaleFactor:1,mobile:false});
    for(const compact of [false,true])for(const id of await evaluate('Object.keys(ZM.pages)')){
      if(id==='resources'){
        await diagnostic.run('Resources width='+width+' compact='+compact,()=>checkResources({evaluate,width,compact}));
        resourcesCount++;
        continue;
      }
      await diagnostic.run('Guide '+id+' width='+width+' compact='+compact,async()=>{
        try {
        const result=await evaluate(`(async()=>{
        ZM.uiMode=${JSON.stringify(id==='simple'?'simple':'advanced')};await ZM.go(${JSON.stringify(id)});
        document.documentElement.classList.toggle('zm-compact',${compact});
        if(ZM.cur==='architecture')return document.getElementById('guide-open').hidden&&!!document.querySelector('.codex-architecture-path')&&!!document.querySelector('#codex-architecture-content h2')?true:'architecture missing';
        const open=document.getElementById('guide-open');open.focus();open.click();
        const d=document.getElementById('page-guide'),close=document.getElementById('guide-close'),r=d.getBoundingClientRect();
        const detail=ZMGuideDetails[ZM.cur],g=ZMGuideFlows[ZM.cur];
        if(!detail||!g||!d.open||d.querySelectorAll('.guide-sections section').length!==3||d.querySelectorAll('.guide-node').length!==3)return 'missing guide '+ZM.cur;
        if(!d.querySelector('#guide-description').textContent.includes(detail[1])||!d.querySelector('#guide-diagram').textContent.includes(g[0][0]))return 'wrong content';
        if(g.some(n=>n.length!==2||!n[1])||!d.querySelector('.guide-node p')?.textContent)return 'missing diagram explanation';
        if(d.scrollWidth>d.clientWidth+1||r.width>innerWidth+1||document.activeElement!==close)return 'guide overflow/focus';
        d.dispatchEvent(new MouseEvent('click',{bubbles:true,clientX:r.left+3,clientY:r.top+3}));
        if(!d.open)return 'padding click closes guide';
        d.scrollTop=d.scrollHeight;close.click();await new Promise(r=>setTimeout(r,0));
        open.click();if(d.scrollTop!==0)return 'old guide scroll';close.click();
        return true;
      })()`);
        assert.equal(result,true,'Guide '+id+' width='+width+' compact='+compact+': '+result);
        }finally{
          await evaluate("(()=>{const d=document.getElementById('page-guide');if(d?.open)d.close();})()");
        }
      });
      guideCount++;
    }
  }
  console.log('Checked '+guideCount+' detailed guide/architecture combinations and '+resourcesCount+' standalone resources combinations');
  await rpc('Emulation.setDeviceMetricsOverride',{width:768,height:900,deviceScaleFactor:1,mobile:false});
  let installedCount=0;
  for(const width of [320,768,1280])for(const compact of [false,true]){
    await rpc('Emulation.setDeviceMetricsOverride',{width,height:900,deviceScaleFactor:1,mobile:false});
    await check('installed component editors and ByeTube preset change '+width+'px compact='+compact, `(async()=>{
    const original=ZM.api.bind(ZM);
    document.documentElement.classList.toggle('zm-compact',${compact});
    const statuses={
      zapret_status:{installed:true,enabled:true,running:true,strategy:'v7',version:'test'},
      strategy_list:{items:['Test']},
      discord_status:{available:['Dv1'],active:true,fakes:['test']},
      game_status:{active:true,fakes:['test']},
      lists_status:{lists:[{id:'user',count:1,path:'test'}]},
      test_status:{has:{},auto:{}},test_results:{items:[],domains:[]},nfqws_opt_get:{content:'test'},ports_get:{sync:true},
      z2_status:{installed:true,enabled:true,running:true},z2_list_get:{items:[{i:0,on:true,label:'Test',text:'test'}]},z2_blob_get:{items:[],total:0},z2_opt_get:{content:'test'},z2_ports_get:{sync:true},
      bt_status:{installed:true,config:{opts:'--one',port:1080,pac:false},presets:[{ID:'one',Label:'One',Name:'First',Opts:'--one'},{ID:'two',Label:'Two',Name:'Second',Opts:'--two'}],default_list:[]},bt_results:{rows:[]},
      rt_status:{installed:true,mode:'off',config:{steer:{services:[]},mixomo:{},sections:[{id:'a',name:'test',mode:'warp',services:[]}]},services:[{id:'test',title:'Test'}]},rt_catalogs:{catalogs:[]},rt_mixomo_get:{content:'test'},
      tg_status:{items:[{id:'go',title:'Test',config:{installed:true,mode:'socks5',port:1080}},{id:'rs',title:'Test',config:{installed:true,port:1443}}]},
      doh_status:{installed:true,running:true,mode:'proxy',providers:[{id:'test',title:'Test'}],own:[],adapters:[],stats:{queries:1,cache_hits:0,errors:0}},
      awg_status:{client:true,endpoints:[],i1_kinds:['quic'],tunnels:[{name:'Test',running:true}]}
    };
    let btReads=0;ZM.api=(cmd,args)=>{if(cmd==='bt_status')btReads++;return Object.hasOwn(statuses,cmd)?Promise.resolve(statuses[cmd]):original(cmd,args);};
    try {
      for(const mode of ['simple','advanced']){
        ZM.uiMode=mode;
        for(const tab of ['str','dg','lists','test','edit']){
          ZM.pages.zapret.tab=tab;await ZM.go('zapret');
          const text=document.getElementById('page').innerText;if(text.startsWith('Ошибка')||document.documentElement.scrollWidth>innerWidth+1)return 'zapret '+mode+'/'+tab+': '+text.slice(0,120)+' width='+document.documentElement.scrollWidth;
        }
        for(const id of ['zapret2','bytetube','steer','forkozz','mixomo','tgproxy','doh','awg']){
          await ZM.go(id);const text=document.getElementById('page').innerText;if(text.startsWith('Ошибка')||document.documentElement.scrollWidth>innerWidth+1)return id+' '+mode+': '+text.slice(0,120)+' width='+document.documentElement.scrollWidth;
          if(id==='awg'){
            const tunnel=document.querySelector('.awg-tunnel');
            if(!tunnel || !tunnel.querySelector('.awg-address') || tunnel.querySelectorAll('button').length<3 ||
              tunnel.scrollWidth>tunnel.clientWidth+1)return 'WARP card geometry '+mode;
          }
          if(id==='bytetube'){
            const select=document.getElementById('bPreset'),input=document.getElementById('bOpts'),reads=btReads;
            select.value='two';select.dispatchEvent(new Event('change',{bubbles:true}));
            if(input.value!=='--two'||btReads!==reads)return 'preset request or stale value';
            select.value='custom';select.dispatchEvent(new Event('change',{bubbles:true}));if(input.value!=='--two')return 'custom lost value';
          }
        }
      }
      return true;
    }finally{ZM.api=original;ZM.pages.zapret.tab='str';}
  })()`);
    installedCount+=26;
  }
  console.log('Checked '+installedCount+' installed editor combinations');
  // Check real layout and rendering at several sizes in both modes. API
  // fixtures keep side effects simulated and do not test installed services.
  const ids=await evaluate('Object.keys(ZM.pages)');
  let count=0; const errors=[];
  for(const compact of [false,true])for(const width of [320,360,768,1280,1920]){
    await rpc('Emulation.setDeviceMetricsOverride',{width,height:900,deviceScaleFactor:1,mobile:false});
    for(const mode of ['simple','advanced']){
      await evaluate(`ZM.uiMode='${mode}'; document.documentElement.classList.toggle('zm-compact',${compact}); void 0`);
      for(const id of ids){
        await diagnostic.run('page matrix '+id+' '+mode+' '+width+' compact='+compact,async()=>{
        const result=await evaluate(`(async()=>{await ZM.go(${JSON.stringify(id)});document.documentElement.classList.toggle('zm-compact',${compact});const p=document.getElementById('page');return {width:document.documentElement.scrollWidth,viewport:innerWidth,text:p.innerText.slice(0,120)}})()`);
        if(result.width>result.viewport+1||result.text.startsWith('Ошибка')) errors.push({id,mode,compact,width,...result});

        });
        count++;
      }
    }
  }
  console.log('Checked '+count+' page/viewport/mode/density combinations');
  let sidebarCount=0;
  for(const width of [320,768,1280])for(const position of ['left','right','top','bottom']){
    await rpc('Emulation.setDeviceMetricsOverride',{width,height:900,deviceScaleFactor:1,mobile:false});
    for(const mode of ['simple','advanced'])for(const id of ids){
      await diagnostic.run('sidebar matrix '+id+' '+mode+' '+width+' '+position,async()=>{
      const result=await evaluate(`(async()=>{
        ZM.uiMode='${mode}';document.documentElement.dataset.sidebar='${position}';await ZM.go(${JSON.stringify(id)});
        document.documentElement.dataset.sidebar='${position}';ZM.nav();
        const p=document.getElementById('page'),side=document.getElementById('side'),burger=document.getElementById('burger');
        if(${width}<=900&&['left','right'].includes('${position}')){
          burger.click();const r=side.getBoundingClientRect();burger.click();
          if(r.left< -1||r.right>innerWidth+1)return 'drawer geometry';
        }
        return document.documentElement.scrollWidth<=innerWidth+1&&!p.innerText.startsWith('Ошибка') || {scrollWidth:document.documentElement.scrollWidth,innerWidth,text:p.innerText.slice(0,100),overflow:Array.from(document.querySelectorAll('body *')).filter(e=>e.getBoundingClientRect().right>innerWidth+1).slice(0,4).map(e=>({tag:e.tagName,id:e.id,cls:String(e.className),text:e.textContent.slice(0,40)}))};
      })()`);
      if(result!==true)errors.push({id,mode,width,position,result});
      });
      sidebarCount++;
    }
  }
  console.log('Checked '+sidebarCount+' sidebar/page combinations');

  if(errors.length){console.error(JSON.stringify(errors.slice(0,12)));process.exitCode=1;}
  await diagnostic.run('visual regression suite',()=>runVisualRegressions({rpc,evaluate}));
  await diagnostic.run('visual icon and max typography bounds',()=>runVisualOverflowChecks({rpc,evaluate}));
  await diagnostic.run('measured and native grid first eight frames',()=>runGridFrameChecks({rpc,evaluate}));
  diagnostic.finish();
} finally {
  ws?.close();
  chrome.kill();
  await new Promise(r => { if (chrome.exitCode !== null) r(); else chrome.once('exit', r); });
  await rm(dir, { recursive: true, force: true, maxRetries: 15, retryDelay: 200 })
    .catch(error => console.warn('Chromium profile cleanup:', error.message));
}
