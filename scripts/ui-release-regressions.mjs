// Release regressions: the actual embedded UI, with a fake backend only.
import assert from 'node:assert/strict';

export async function runReleaseRegressions({rpc,evaluate}) {
  const size=width=>rpc('Emulation.setDeviceMetricsOverride',{width,height:900,deviceScaleFactor:1,mobile:false});
  const run=fn=>evaluate('('+fn.toString()+')()');
  const failures=[];
  async function check(id,fn,verify) {
    try {const result=await run(fn);verify(result);console.log('PASS release '+id);}
    catch(e){failures.push(id+': '+e.message);console.error('FAIL release '+id+': '+e.message);}
  }
  await size(1280);
  await check('B-004 bounded API reads and writes, no automatic replay',async()=>{
    const original=window.fetch,timeout=AbortSignal.timeout,seen={},budgets=[];
    const cmds=['status','vpn_status','job_status','log_tail','monitor_snapshot','ping_overlay_probe','self_check','awg_status','doh_status','hosts_status','system_status','rt_status','zapret_status','vpn_apps','ping_overlay_set','vpn_buckets'];
    AbortSignal.timeout=ms=>{budgets.push(ms);return timeout.call(AbortSignal,30);};
    try {
      window.fetch=(url,opts)=>new Promise((resolve,reject)=>{
        const cmd=String(url).split('/').pop(),v=seen[cmd]||={attempts:0,aborted:false};v.attempts++;
        opts.signal?.addEventListener('abort',()=>{v.aborted=true;reject(opts.signal.reason);},{once:true});
        setTimeout(()=>resolve(new Response('{}')),100);
      });
      const results=await Promise.allSettled(cmds.map(c=>ZM.api(c,{})));
      return {seen,budgets,rejected:results.filter(x=>x.status==='rejected').length};
    }finally{window.fetch=original;AbortSignal.timeout=timeout;}
  },r=>{assert.equal(r.rejected,16,JSON.stringify(r));assert.equal(Object.keys(r.seen).length,16);assert.ok(Object.values(r.seen).every(v=>v.aborted&&v.attempts===1),JSON.stringify(r));assert.ok(r.budgets.every(n=>n>0&&Number.isFinite(n)));});
  await check('B-005 cancel old VPN polling on navigation',async()=>{
    const orig=window.fetch,results=[];
    const response=b=>new Response(JSON.stringify({installed:true,enabled:true,running:true,ready:true,nodes:[{bad:false}],buckets:{vpn:b},buckets_off:{},subs:[]}));
    try{
      for(const id of ['vpn','simple']){
        ZM.uiMode=id==='simple'?'simple':'advanced';await ZM.go(id);
        let oldResolve,oldSignal,calls=0;
        window.fetch=(url,opts)=>String(url).endsWith('/vpn_status')?(oldSignal=opts.signal,new Promise(r=>oldResolve=r)):orig(url,opts);
        ZM.pages[id].live();await Promise.resolve();
        window.fetch=orig;await ZM.go('system');
        const aborted=oldSignal?.aborted===true;
        await ZM.go(id);
        window.fetch=(url,opts)=>String(url).endsWith('/vpn_status')?(calls++,Promise.resolve(response('new.example'))):orig(url,opts);
        ZM.pages[id].live();await new Promise(r=>setTimeout(r,50));
        const count=calls;
        oldResolve?.(response('stale.example'));await new Promise(r=>setTimeout(r,30));
        results.push({id,aborted,count,stale:document.getElementById('page').innerText.includes('stale.example')});
        window.fetch=orig;await ZM.go('system');
      }
      return results;
    }finally{window.fetch=orig;}
  },r=>{assert.equal(r.length,2);for(const v of r){assert.ok(v.aborted,JSON.stringify(v));assert.equal(v.count,1,JSON.stringify(v));assert.equal(v.stale,false,JSON.stringify(v));}});
  await check('B-006 VPN summary and diagram use same fresh state',async()=>{
    const original=ZM.api.bind(ZM),results=[];
    try{
      for(const mode of ['simple','advanced']){
        ZM.uiMode=mode;const st={installed:true,enabled:true,running:true,ready:false,nodes:[{name:'T',bad:false}],buckets:{vpn:'audit.example'},buckets_off:{},subs:[],active_label:'T'};
        ZM.api=(c,a,o)=>c==='vpn_status'?Promise.resolve({...st}):original(c,a,o);await ZM.go('vpn');
        const sel=mode==='simple'?'.zm-simple-status-copy':'#vpnTop';
        const initial=document.querySelector(sel)?.innerText;
        const toggle=document.getElementById('vpnOn');toggle?.focus();
        ZM.api=(c,a,o)=>c==='vpn_status'?Promise.resolve({...st,ready:true,active_label:'Fresh'}):original(c,a,o);
        ZM.pages.vpn.live();await new Promise(r=>setTimeout(r,50));
        results.push({mode,initial,after:document.querySelector(sel)?.innerText,flow:document.getElementById('vpnRouteFlow').innerText,focus:document.activeElement===toggle});
      }return results;
    }finally{ZM.api=original;}
  },r=>{for(const v of r){assert.notEqual(v.after,v.initial,JSON.stringify(v));assert.match(v.after,/Fresh/);assert.match(v.flow,/VPN готов/);assert.ok(v.focus,JSON.stringify(v));}});
  await check('B-006 VPN mode transitions clear obsolete status warnings',async()=>{
    const original=ZM.api.bind(ZM),results=[];
    try{
      for(const mode of ['simple','advanced']){
        ZM.uiMode=mode;
        let st={installed:true,enabled:true,running:true,ready:true,direct_all:true,traffic_mode:'',nodes:[{name:'T',bad:false}],buckets:{vpn:'audit.example'},buckets_off:{},subs:[],active_label:'Fresh'};
        ZM.api=(c,a,o)=>c==='vpn_status'?Promise.resolve({...st}):original(c,a,o);await ZM.go('vpn');
        const read=()=>({summary:document.querySelector(mode==='simple'?'.vpn-summary-stack':'#vpnTop')?.innerText,flow:document.getElementById('vpnRouteFlow')?.innerText});
        const directAll=read();
        st={...st,direct_all:false};await ZM.pages.vpn.live();
        const normal=read();
        st={...st,traffic_mode:'direct'};await ZM.pages.vpn.live();
        const direct=read();
        ZM.api=(c,a,o)=>c==='vpn_status'?Promise.reject(Error('offline')):original(c,a,o);await ZM.pages.vpn.live();
        const unavailable=read();
        results.push({mode,directAll,normal,direct,unavailable});
      }return results;
    }finally{ZM.api=original;}
  },r=>{for(const v of r){
    assert.match(v.directAll.summary,/Всё напрямую/);
    assert.match(v.normal.summary,/VPN готов/);assert.match(v.normal.flow,/VPN готов/);
    assert.doesNotMatch(v.normal.summary,/Всё напрямую/);
    assert.match(v.direct.summary,/Режим напрямую/);assert.match(v.direct.flow,/Режим напрямую/);
    assert.doesNotMatch(v.direct.summary,/VPN готов/);
    assert.match(v.unavailable.summary,/Состояние недоступно/);assert.match(v.unavailable.flow,/Состояние недоступно/);
  }});
  await check('B-007 moving a rule keeps focus in both editors',async()=>{
    const api=ZM.api.bind(ZM),call=ZM.call.bind(ZM),confirm=ZM.confirm,oldState=vpnBkState,oldDirty=vpnBkDirty;
    const fixture=()=>({installed:true,enabled:true,running:true,ready:true,nodes:[{bad:false}],buckets:{vpn:'example.com',direct:'app.exe',zapret:''},buckets_off:{},subs:[],traffic_mode:'auto'});
    let st=fixture(),writes=0,backups=0;
    const settle=async predicate=>{for(let i=0;i<30;i++){const value=predicate();if(value)return value;await new Promise(r=>setTimeout(r,25));}return null;};
    try {
      ZM.api=(c,a,o)=>c==='vpn_status'?Promise.resolve(st):c==='backup_create'?(backups++,Promise.resolve({ok:true,file:'mock-backup.json'})):api(c,a,o);
      ZM.call=async(c,a)=>{if(c==='vpn_buckets'){writes++;st={...st,buckets:a.buckets,buckets_off:a.off};return {ok:true};}throw Error('unexpected command '+c);};
      ZM.confirm=async()=>true;
      ZM.uiMode='advanced';vpnBkState=null;vpnBkDirty=false;await ZM.go('vpn');
      const h=document.querySelector('[data-route-entry][data-bucket="vpn"][data-route-key="example.com"] [data-route-handle]');
      if(!h)throw Error('Advanced route handle not rendered');
      h.closest('details').open=true;h.focus();
      const label=h.getAttribute('aria-label');
      h.dispatchEvent(new KeyboardEvent('keydown',{key:'ArrowRight',bubbles:true,cancelable:true}));
      const advanced=await settle(()=>{const a=document.activeElement;return a.closest('[data-route-entry]')?.dataset.bucket==='direct'&&a.getAttribute('aria-label')===label;});
      const advancedWrites=writes;
      st=fixture();ZM.uiMode='simple';await ZM.go('simple');
      const row=document.querySelector('#simple-exceptions [data-flat-route="vpn"][data-flat-key="example.com"]');
      const sel=row?.querySelector('select[data-chg="simpleFlatChange"]');
      if(!sel)throw Error('Simple route selector not rendered');
      sel.value='direct';await ZM.pages.simple.act.simpleFlatChange.call(ZM.pages.simple,sel);
      const simple=await settle(()=>{const row=document.activeElement.closest('[data-flat-route]');return row?.dataset.flatRoute==='direct'&&row?.dataset.flatKey==='example.com';});
      return {advanced:!!advanced,simple:!!simple,advancedWrites,writes,backups};
    }finally{ZM.api=api;ZM.call=call;ZM.confirm=confirm;vpnBkState=oldState;vpnBkDirty=oldDirty;}
  },r=>{assert.deepEqual(r,{advanced:true,simple:true,advancedWrites:0,writes:1,backups:1});});
  await check('INTEG-SIMPLE-ALIAS flat process move preserves selected off-state and exact transaction',async()=>{
    const api=ZM.api,call=ZM.call,confirm=ZM.confirm,oldMode=ZM.uiMode;
    const original={vpn:'C:\\Apps\\GAME.EXE\nother.example',direct:'game.exe',zapret:'keep.example'};
    const originalOff={vpn:'other.example',direct:'game.exe',zapret:''};
    let st={installed:true,enabled:true,running:true,ready:true,nodes:[{bad:false}],buckets:{...original},buckets_off:{...originalOff},subs:[],traffic_mode:'vpn'};
    const events=[],writes=[],confirms=[];
    try {
      ZM.api=(c,a,o)=>{if(c==='vpn_status'){events.push(c);return Promise.resolve(st);}if(c==='backup_create'){events.push(c);return Promise.resolve({ok:true,file:'fixture.json'});}return api.call(ZM,c,a,o);};
      ZM.call=async(c,a)=>{if(c!=='vpn_buckets')throw Error('unexpected command '+c);events.push(c);writes.push(JSON.parse(JSON.stringify(a)));st={...st,buckets:a.buckets,buckets_off:a.off};return {job:'fixture-job'};};
      ZM.confirm=async(...args)=>{confirms.push(args);return true;};
      ZM.uiMode='simple'; await ZM.go('simple');simpleFilterRoute='';simpleFilterQuery='';simplePaintFlat();events.length=0;
      const row=document.querySelector('[data-flat-route="direct"][data-flat-key="game.exe"]');
      const sel=row?.querySelector('select[data-chg="simpleFlatChange"]');
      if(!sel)throw Error('disabled process flat row not rendered');
      const zapret=sel.querySelector('option[value="zapret"]');
      sel.value='vpn';await ZM.pages.simple.act.simpleFlatChange.call(ZM.pages.simple,sel);
      await new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)));
      return {events,writes,confirms:confirms.length,zapretDisabled:!!zapret?.disabled,storage:simpleRuleTxn?.storage,runtime:simpleRuleTxn?.runtime,
        undo:!!simpleUndo,stale:!!document.querySelector('[data-flat-key="'+CSS.escape('C:\\Apps\\GAME.EXE')+'"]'),selected:!!document.querySelector('[data-flat-route="vpn"][data-flat-key="game.exe"].is-off')};
    }finally{ZM.api=api;ZM.call=call;ZM.confirm=confirm;ZM.uiMode=oldMode;}
  },r=>{assert.equal(r.confirms,1);assert.deepEqual(r.events,['vpn_status','backup_create','vpn_buckets','vpn_status']);assert.equal(r.writes.length,1);
    assert.deepEqual(r.writes[0].expected,{buckets:{vpn:'C:\\Apps\\GAME.EXE\nother.example',direct:'game.exe',zapret:'keep.example'},off:{vpn:'other.example',direct:'game.exe',zapret:''}});
    assert.deepEqual(r.writes[0].buckets,{vpn:'other.example\ngame.exe',direct:'',zapret:'keep.example'});
    assert.deepEqual(r.writes[0].off,{vpn:'other.example\ngame.exe',direct:'',zapret:''});
    assert.equal(r.storage,'confirmed');assert.equal(r.runtime,'applied');assert.equal(r.zapretDisabled,true);assert.equal(r.undo,true);assert.equal(r.stale,false);assert.equal(r.selected,true);
  });
  await check('B-008 primary button has legible user accent contrast',async()=>{
    ZM.uiMode='advanced';await ZM.go('system');ZM.applyTheme('dark');
    const button=document.createElement('button');button.className='btn pri';button.textContent='Audit';document.getElementById('page').append(button);
    const l=s=>s.match(/\d+(?:\.\d+)?/g).slice(0,3).map(Number).map(x=>x/255).map(v=>v<=.04045?v/12.92:((v+.055)/1.055)**2.4).reduce((a,v,i)=>a+v*[.2126,.7152,.0722][i],0);
    const out=[];try{for(const accent of ['#808080','#777777','#000000','#ffffff','#bb3300','#e99b80']){ZM.applyPalette({accent,media:'',font_size:14});const c=getComputedStyle(button),a=l(c.color),b=l(c.backgroundColor);out.push({accent,ratio:(Math.max(a,b)+.05)/(Math.min(a,b)+.05)});}return out;}finally{button.remove();ZM.applyPalette({});}
  },r=>{for(const v of r)assert.ok(v.ratio>=4.5,JSON.stringify(v));});
  await size(320);
  await check('B-009 AWG buttons fit large typography on narrow viewport',async()=>{
    ZM.uiMode='advanced';await ZM.go('awg');
    const paint=()=>new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)));
    ZM.applyPalette({font_size:24,line_height:200,letter_spacing:5,block_layout:'adaptive',media:''});await paint();
    const p=document.getElementById('page'),r={width:p.clientWidth,scroll:p.scrollWidth};ZM.applyPalette({});return r;
  },r=>assert.ok(r.scroll<=r.width+1,JSON.stringify(r)));
  await size(1280);
  await check('B-010 DoH columns and cards preserve visual reading order',async()=>{
    const out=[],paint=()=>new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)));
    ZM.uiMode='advanced';
    for(const theme of ['dark','light']){ZM.applyTheme(theme);for(const density of ['adaptive','compact','stretch']){
      ZM.applyPalette({font_size:14,line_height:150,letter_spacing:0,block_layout:density,media:''});await ZM.go('doh');await paint();
      const layout=document.querySelector('#page .doh-layout'),main=layout?.querySelector('.doh-main-col'),side=layout?.querySelector('.doh-side');
      const mr=main?.getBoundingClientRect(),sr=side?.getBoundingClientRect();
      const ordered=col=>{const y=[...col.querySelectorAll(':scope > .zm-card')].map(e=>e.getBoundingClientRect());return y.length>=2&&y.every((r,i)=>i===0||r.top>=y[i-1].bottom-1);};
      const found=!!main?.querySelector('.doh-adapters')&&[...side?.querySelectorAll('h3')||[]].some(e=>e.textContent.includes('Если сервер перестал отвечать'));
      const domOrder=layout?.firstElementChild===main&&main?.nextElementSibling===side;
      const columnOrder=mr&&sr&&(sr.left>=mr.right-1||sr.top>=mr.bottom-1);
      const groupOrder=main&&side&&ordered(main)&&ordered(side);
      out.push({theme,density,found,domOrder,columnOrder,groupOrder,flow:layout?getComputedStyle(layout).gridAutoFlow:''});
    }}
    ZM.applyTheme('dark');ZM.applyPalette({});return out;
  },r=>{assert.equal(r.length,6);for(const v of r){assert.ok(v.found&&v.domOrder&&v.columnOrder&&v.groupOrder&&!v.flow.includes('dense'),JSON.stringify(v));}});
  await evaluate("ZM.uiMode='advanced'; ZM.go('dash')");
  if(failures.length)throw Error(failures.join('\n'));
}
