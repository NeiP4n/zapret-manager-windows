// Visual and UX regressions against the real embedded UI. All backend calls are mocked.
import assert from 'node:assert/strict';

export async function runVisualRegressions({rpc,evaluate}) {
  const size=width=>rpc('Emulation.setDeviceMetricsOverride',{width,height:900,deviceScaleFactor:1,mobile:false});
  const run=fn=>evaluate('('+fn.toString()+')()');
  const failures=[];
  async function check(id,fn,verify) {
    try{const r=await run(fn);verify(r);console.log('PASS visual '+id);}
    catch(e){failures.push(id+': '+e.message);console.error('FAIL visual '+id+': '+e.message);}
  }
  await rpc('Emulation.setEmulatedMedia',{features:[{name:'prefers-reduced-motion',value:'reduce'}]});
  await size(320);
  await check('V-001 monitor has one opacity control and one settings read',async()=>{
    const api=ZM.api.bind(ZM);let gets=0,writes=[];
    try{
      ZM.uiMode='advanced';
      ZM.api=(c,a,o)=>c==='ping_overlay_get'?(gets++,Promise.resolve({screen:'active',enabled:false,mode:'server',target:'example.com',font:'Segoe UI',size:24,x:500,y:500,opacity:75})):
        c==='ping_overlay_probe'?Promise.resolve({ping_ms:42}):c==='ping_overlay_set'?(writes.push(a),Promise.resolve({})):api(c,a,o);
      await ZM.go('monitor');
      const controls=[...document.querySelectorAll('#ping-opacity')],labels=[...document.querySelectorAll('#ping-opacity-value')];
      const input=controls[0];input.value='45';input.dispatchEvent(new Event('input',{bubbles:true}));
      await new Promise(r=>setTimeout(r,520));
      const result={gets,controls:controls.length,labels:labels.length,label:labels[0]?.textContent,opacity:Number(getComputedStyle(document.getElementById('ping-mark')).opacity),writes:writes.map(x=>x.opacity)};
      await ZM.go('system');return result;
    }finally{ZM.api=api;}
  },r=>{assert.equal(r.controls,1,JSON.stringify(r));assert.equal(r.labels,1);assert.equal(r.gets,1);assert.equal(r.label,'45%');assert.equal(r.opacity,.45);assert.deepEqual(r.writes,[45]);});
  await check('V-002 DoH cards do not overlap during first layout or after settling',async()=>{
    const api=ZM.api.bind(ZM),results=[];
    try{
      const st={installed:true,running:true,mode:'proxy',providers:[{id:'test',title:'Test'}],own:[],adapters:[],stats:{queries:1,cache_hits:0,errors:0}};
      ZM.api=(c,a,o)=>c==='doh_status'?Promise.resolve(st):api(c,a,o);
      ZM.uiMode='advanced';
      const snapshot=()=>{
        const cards=[...document.querySelectorAll('#page .zm-card')],overlap=[];
        for(let i=0;i<cards.length;i++)for(let j=i+1;j<cards.length;j++){
          if(cards[i].contains(cards[j])||cards[j].contains(cards[i]))continue;
          const a=cards[i].getBoundingClientRect(),b=cards[j].getBoundingClientRect();
          if(Math.min(a.right,b.right)-Math.max(a.left,b.left)>3&&Math.min(a.bottom,b.bottom)-Math.max(a.top,b.top)>3)
            overlap.push([cards[i].querySelector('h3')?.textContent,cards[j].querySelector('h3')?.textContent]);
        }
        return overlap;
      };
      for(const density of ['compact','adaptive','stretch']){
        ZM.applyPalette({block_layout:density,font_size:14,line_height:150,letter_spacing:0,media:''});
        await ZM.go('doh');
        const immediate=snapshot();
        await new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)));
        const first=snapshot();
        await new Promise(r=>setTimeout(r,180));
        results.push({density,immediate,first,settled:snapshot()});
      }return results;
    }finally{ZM.api=api;ZM.applyPalette({});}
  },r=>{for(const x of r)assert.ok(!x.immediate.length&&!x.first.length&&!x.settled.length,JSON.stringify(x));});
  await size(1280);
  await check('V-003 dashboard polling preserves shutdown confirmation and focus',async()=>{
    const api=ZM.api.bind(ZM);try{
      ZM.uiMode='advanced';await ZM.go('dash');
      const d={...ZM.dash,host:'service',internet:true},page=ZM.pages.dash;
      document.getElementById('page').innerHTML=page.html(d);
      page.act.shutdownAsk.call(page);
      const cancel=document.querySelector('[data-act=shutdownNo]');cancel.focus();
      page.live(d);await new Promise(r=>setTimeout(r,40));
      const active=document.activeElement?.dataset.act,visible=!!document.querySelector('[data-act=shutdownNo]');
      document.querySelector('[data-act=shutdownNo]')?.click();
      return {visible,active,closed:!document.querySelector('[data-act=shutdownNo]')};
    }finally{ZM.api=api;}
  },r=>{assert.ok(r.visible,JSON.stringify(r));assert.equal(r.active,'shutdownNo');assert.ok(r.closed);});
  await check('V-004 late system update check cannot discard a Hosts draft',async()=>{
    const api=ZM.api.bind(ZM);try{
      await ZM.go('system');let finish;
      ZM.api=(c,a,o)=>c==='self_check'?new Promise(r=>finish=r):c==='hosts_file_get'?Promise.resolve({content:'initial'}):api(c,a,o);
      const b=document.createElement('button');document.getElementById('page').append(b);
      const pending=ZM.pages.system.act.selfchk.call(ZM.pages.system,b);await Promise.resolve();
      await ZM.go('hosts');await ZM.pages.hosts.act.edit.call(ZM.pages.hosts);
      document.getElementById('htext').value='unsaved audit draft';finish({newer:false});
      await pending;await new Promise(r=>setTimeout(r,70));
      return {page:ZM.cur,draft:document.getElementById('htext')?.value??null};
    }finally{ZM.api=api;}
  },r=>{assert.equal(r.page,'hosts');assert.equal(r.draft,'unsaved audit draft',JSON.stringify(r));});
  await check('V-005 delayed editors stay on their original page',async()=>{
    const api=ZM.api.bind(ZM),result=[];
    try{
      for(const [id,act,cmd,data,response] of [
        ['awg','edit','awg_conf_get',{n:'Audit'},{content:'mock conf'}],
        ['system','bkprev','backup_preview',{f:'audit.zip'},{info:{name:'Audit',files:0},diff:[]}]
      ]){
        await ZM.go(id);let finish;
        ZM.api=(c,a,o)=>c===cmd?new Promise(r=>finish=r):api(c,a,o);
        const page=ZM.pages[id],b=document.createElement('button');Object.assign(b.dataset,data);document.getElementById('page').append(b);
        const pending=page.act[act].call(page,b);await Promise.resolve();await ZM.go('hosts');finish(response);await pending;
        result.push({id,page:ZM.cur,modal:document.getElementById('modal').hidden?null:document.querySelector('#modal h3')?.textContent});
        ZM.closeModal();ZM.api=api;
      }return result;
    }finally{ZM.api=api;ZM.closeModal();}
  },r=>{for(const v of r){assert.equal(v.page,'hosts');assert.equal(v.modal,null,JSON.stringify(v));}});
  await check('V-006 Hosts editor cancels an outstanding read on second click',async()=>{
    const api=ZM.api.bind(ZM),pending=[];
    try{
      await ZM.go('hosts');
      ZM.api=(c,a,o)=>c==='hosts_file_get'?new Promise(r=>pending.push(r)):api(c,a,o);
      const page=ZM.pages.hosts,first=page.act.edit.call(page);await Promise.resolve();
      const second=page.act.edit.call(page);await Promise.resolve();
      for(const r of pending)r({content:'stale'});
      await Promise.all([first,second]);
      return {reads:pending.length,open:!!document.getElementById('htext'),loading:!!document.querySelector('#hed .spin')};
    }finally{ZM.api=api;}
  },r=>{assert.equal(r.reads,1,JSON.stringify(r));assert.equal(r.open,false);assert.equal(r.loading,false);});
  await check('V-007 prompt has accessible name and Enter submits only single line',async()=>{
    const pause=ms=>new Promise(r=>setTimeout(r,ms)),out={};
    try{
      const p=ZM.prompt('Название','Укажите название','Test'),input=document.getElementById('pv');
      out.labelled=!!input.getAttribute('aria-label')||!!input.labels?.length||!!input.getAttribute('aria-labelledby')?.split(' ').some(id=>document.getElementById(id)?.textContent);
      input.dispatchEvent(new KeyboardEvent('keydown',{key:'Enter',bubbles:true,cancelable:true}));
      out.single=await Promise.race([p.then(v=>({done:true,v})),pause(80).then(()=>({done:false}))]);
      ZM.closeModal();
      const m=ZM.prompt('Строки','По одной в строке','a',true),area=document.getElementById('pv');
      area.dispatchEvent(new KeyboardEvent('keydown',{key:'Enter',bubbles:true,cancelable:true}));
      out.multi=await Promise.race([m.then(()=>true),pause(60).then(()=>false)]);
      return out;
    }finally{ZM.closeModal();}
  },r=>{assert.ok(r.labelled,JSON.stringify(r));assert.deepEqual(r.single,{done:true,v:'Test'});assert.equal(r.multi,false);});
  await check('V-008 switching custom lists cannot silently discard a draft',async()=>{
    const saved=routeLists;try{
      ZM.uiMode='advanced';await ZM.go('vpn');
      routeLists={lists:[{id:'existing',name:'Existing',entries:['example.com']}],aliases:{}};
      openRouteLists();document.getElementById('rl-name').value='Unsaved';document.getElementById('rl-items').value='audit.example';document.getElementById('rl-route').value='direct';
      const change=()=>{const select=document.getElementById('rl-list');select.value='existing';select.dispatchEvent(new Event('change',{bubbles:true}));};
      change();const confirmed=!!document.querySelector('#modal [data-x=yes]');
      if(confirmed)document.querySelector('#modal [data-x=no]').click();
      await new Promise(r=>setTimeout(r,30));
      const draft={name:document.getElementById('rl-name')?.value,items:document.getElementById('rl-items')?.value,route:document.getElementById('rl-route')?.value,id:document.getElementById('rl-list')?.value};
      if(confirmed){change();document.querySelector('#modal [data-x=yes]')?.click();await new Promise(r=>setTimeout(r,30));}
      return {confirmed,draft,switched:document.getElementById('rl-name')?.value};
    }finally{routeLists=saved;ZM.closeModal();}
  },r=>{assert.ok(r.confirmed,JSON.stringify(r));assert.deepEqual(r.draft,{name:'Unsaved',items:'audit.example',route:'direct',id:''});assert.equal(r.switched,'Existing');});
  await check('V-009 replacing a running job dialog cannot report a successful operation',async()=>{
    const api=ZM.api.bind(ZM);try{
      ZM.uiMode='advanced';await ZM.go('system');let logReads=0;
      ZM.api=(c,a,o)=>c==='audit_job'?Promise.resolve({job:'audit-job'}):c==='log_tail'?(logReads++,Promise.resolve({lines:[],state:{exists:true,running:true}})):api(c,a,o);
      const pending=ZM.call('audit_job',{}, {reload:false,mode:'auto'});
      await new Promise(r=>setTimeout(r,60));
      ZM.modal('<h3>Другой диалог</h3><button data-x="no">Отмена</button>');
      const result=await Promise.race([pending,new Promise(r=>setTimeout(()=>r('pending'),500))]);
      return {logReads,result,active:ZM.activeJobCount};
    }finally{ZM.closeModal();ZM.api=api;}
  },r=>{assert.ok(r.logReads>=1);assert.equal(r.result,null,JSON.stringify(r));assert.equal(r.active,0);});
  await size(320);
  await check('V-010 simple appearance intro wraps at maximum typography in both themes and every layout',async()=>{
    const result=[];
    for(const theme of ['dark','light'])for(const density of ['adaptive','compact','stretch']){
      const palette={...appearanceDefaults(theme),block_layout:density,font_size:24,line_height:200,letter_spacing:5,media:''};
      cancelAppearanceAutosave();appearanceDirty=false;ZM.appearanceDraftDirty=false;
      ZM.appearanceSnapshot={theme,palette,revision:'visual-test'};ZM.palette=palette;ZM.uiMode='simple';
      ZM.applyTheme(theme);ZM.applyPalette(palette);await ZM.go('appearance');
      await new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(()=>requestAnimationFrame(r))));
      const p=document.getElementById('page'),intro=p.querySelector('.zm-simple-page-intro');
      result.push({theme,density,actualTheme:document.documentElement.dataset.theme,actualDensity:document.documentElement.dataset.blockLayout,font:getComputedStyle(document.documentElement).getPropertyValue('--font-size').trim(),width:p.clientWidth,scroll:p.scrollWidth,introWidth:intro.clientWidth,introScroll:intro.scrollWidth});
    }
    return result;
  },r=>{assert.equal(r.length,6);for(const v of r){assert.equal(v.actualTheme,v.theme);assert.equal(v.actualDensity,v.density);assert.equal(v.font,'24px');assert.ok(v.scroll<=v.width+2&&v.introScroll<=v.introWidth+2,JSON.stringify(v));}});
  await evaluate("ZM.closeModal(); ZM.uiMode='advanced'; ZM.applyPalette({}); ZM.applyTheme('dark'); ZM.go('dash')");
  if(failures.length)throw Error(failures.join('\n'));
}
