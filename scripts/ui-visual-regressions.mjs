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
  await check('V-009 replacing a running job dialog cannot report success early or cancel the job',async()=>{
    const api=ZM.api,toast=ZM.toast;
    const cases=[];
    const waitFor=async(predicate,label)=>{
      const deadline=Date.now()+5000;
      while(!predicate()){
        if(Date.now()>deadline)throw Error('Timed out: '+label);
        await new Promise(r=>setTimeout(r,20));
      }
    };
    for(const failed of [false,true]){
      ZM.uiMode='advanced';await ZM.go('system');
      const job='audit-job-'+(failed?'fail':'ok'), calls=[], notices=[];
      let terminal=false, settled=false, result, pending;
      try{
        ZM.api=async(c,a,o)=>{
          if(c==='audit_job'){calls.push({c});return {job};}
          if(c==='jobs_cancel'){calls.push({c,job:a?.job});return {};}
          if(c==='job_status'){
            calls.push({c,job:a?.job,terminal});
            return {exists:true,running:!terminal,started:'audit-start',failed:terminal&&failed,
              error:terminal&&failed?'audit terminal failure':''};
          }
          if(c==='log_tail'){
            calls.push({c,job:a?.job});
            return {lines:[],state:{exists:true,running:true}};
          }
          return api.call(ZM,c,a,o);
        };
        ZM.toast=function(message,kind){notices.push({message,kind});return toast.call(ZM,message,kind);};
        pending=ZM.call('audit_job',{}, {reload:false,mode:'auto'}).then(value=>{result=value;settled=true;});
        await waitFor(()=>calls.some(c=>c.c==='job_status')&&calls.some(c=>c.c==='log_tail')&&document.querySelector('#modal #jlog'),'initial job dialog/status');
        const initial={active:ZM.activeJobCount,settled,logReads:calls.filter(c=>c.c==='log_tail').length};
        ZM.modal('<h3 id="audit-replacement">Другой диалог</h3><button data-x="no">Отмена</button>');
        const statusAtReplace=calls.filter(c=>c.c==='job_status').length;
        // A *new* authoritative running poll after replacement proves
        // the watcher survives independently of the dismissed log dialog.
        await waitFor(()=>calls.filter(c=>c.c==='job_status').length>statusAtReplace||settled,'running status after replacement');
        const whileRunning={active:ZM.activeJobCount,settled,replaced:!!document.querySelector('#audit-replacement'),
          statusReads:calls.filter(c=>c.c==='job_status').length,logReads:calls.filter(c=>c.c==='log_tail').length};
        terminal=true;
        await waitFor(()=>settled,'terminal status result');
        cases.push({failed,job,initial,whileRunning,result,active:ZM.activeJobCount,
          replacementStillOpen:!!document.querySelector('#audit-replacement'),statusAtReplace,calls,notices});
      }finally{
        // Drain the mocked worker before restoring the fixture API so a
        // failed assertion cannot leak an unfinished watcher into V-010.
        terminal=true;
        if(pending&&!settled)await Promise.race([pending,new Promise(r=>setTimeout(r,6000))]);
        ZM.closeModal();ZM.api=api;ZM.toast=toast;
      }
    }
    return cases;
  },cases=>{
    assert.equal(cases.length,2);
    for(const c of cases){
      assert.equal(c.initial.active,1,JSON.stringify(c));
      assert.equal(c.initial.settled,false,JSON.stringify(c));
      assert.ok(c.initial.logReads>=1,JSON.stringify(c));
      assert.equal(c.whileRunning.active,1,JSON.stringify(c));
      assert.equal(c.whileRunning.settled,false,JSON.stringify(c));
      assert.ok(c.whileRunning.replaced&&c.replacementStillOpen,JSON.stringify(c));
      assert.ok(c.whileRunning.statusReads>c.statusAtReplace,JSON.stringify(c));
      assert.equal(c.whileRunning.logReads,c.initial.logReads,JSON.stringify(c));
      assert.equal(c.calls.filter(x=>x.c==='audit_job').length,1,JSON.stringify(c));
      assert.equal(c.calls.filter(x=>x.c==='jobs_cancel').length,0,JSON.stringify(c));
      assert.ok(c.calls.filter(x=>x.c!=='audit_job').every(x=>x.job===c.job),JSON.stringify(c));
      const statuses=c.calls.filter(x=>x.c==='job_status');
      assert.ok(statuses.length>=3&&!statuses[0].terminal&&!statuses[1].terminal&&statuses.at(-1).terminal,JSON.stringify(c));
      assert.equal(c.active,0,JSON.stringify(c));
      if(c.failed){
        assert.equal(c.result,null,JSON.stringify(c));
        assert.ok(c.notices.some(n=>n.kind==='err'&&n.message==='audit terminal failure'),JSON.stringify(c));
      }else assert.deepEqual(c.result,{job:c.job},JSON.stringify(c));
      assert.ok(!c.notices.some(n=>n.kind==='ok'),JSON.stringify(c));
    }
  });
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
  await size(1440);
  await check('V-011 measured grids keep gaps on the first frame and after navigation',async()=>{
    const result=[];
    for (const mode of ['adaptive','compact','stretch']) {
      ZM.applyPalette({block_layout:mode,font_size:14});
      for (const page of ['dash','zapret','doh','appearance','system']) {
        await ZM.go(page);
        for (let frame=1;frame<=4;frame++) {
          await new Promise(requestAnimationFrame);
          const root=document.getElementById('page');
          for (const grid of [root,...root.querySelectorAll('.zm-cards')]) {
            if (!grid.classList.contains('adaptive-grid')) continue;
            const style=getComputedStyle(grid);
            if (parseFloat(style.rowGap)!==0) result.push({page,mode,frame,gap:style.rowGap});
            const group=Array.from(grid.children).flatMap(n=>n.classList.contains('shared-cards')?[...n.children]:[n]);
            const bottom=new Map();
            let fullBottom;
            for (const item of group.filter(n=>n.matches('.zm-card'))) {
              const r=item.getBoundingClientRect();
              if (!r.width) continue;
              const x=Math.round(r.x), full=r.width>=grid.clientWidth-60;
              const prev=full && bottom.size?Math.max(...bottom.values()):bottom.get(x)??fullBottom;
              if(prev!=null){
                const gap=r.top-prev;
                if (gap<8 || gap>30) result.push({page,mode,frame,gap});
              }
              if(full) {bottom.clear();fullBottom=r.bottom;}
              else bottom.set(x,r.bottom);
            }
          }
        }
      }
    }
    return result;
  },errors=>assert.deepEqual(errors,[]));
  for (const width of [320,1280]) {
    await size(width);
    await check('V-012 every guide chapter has a working local experiment at '+width,async()=>{
      ZM.uiMode='advanced';
      ZM.applyPalette({font_size:innerWidth<400?24:14,line_height:150,block_layout:'adaptive'});
      await ZM.go('architecture');
      const api=ZM.api, calls=[],failures=[];
      ZM.api=async command=>{calls.push(command);return {};};
      try {
        const page=document.getElementById('page');
        const click=selector=>page.querySelector(selector).click();
        const topics=page.querySelectorAll('#codex-arch-index [data-act=archTopic]');
        for (const topic of topics) {
          if (innerWidth<400) click('.codex-arch-menu');
          topic.click();
          const lab=page.querySelector('.codex-architecture-example'), heading=lab.querySelector('h3').textContent;
          const before=lab.innerText;
          const slider=lab.querySelector('input[type=range]');
          if(slider) {
            slider.value=slider.max;
            slider.dispatchEvent(new Event('input',{bubbles:true}));
          } else {
            const control=lab.querySelector('[data-lab]:last-child') || lab.querySelector('[data-option]');
            control.click();
          }
          if(!lab.querySelector('.codex-lab-answer').textContent || lab.innerText===before) failures.push('experiment '+heading);
          for(const node of page.querySelectorAll('[data-act=archNode]')){
            node.click();
            if(node.getAttribute('aria-pressed')!=='true'||!page.querySelector('.codex-architecture-node-info').textContent)
              failures.push('stage '+heading);
          }
          if(page.scrollWidth>page.clientWidth+1 || lab.scrollWidth>lab.clientWidth+1)
            failures.push('overflow '+heading);
          for(const b of page.querySelectorAll('[data-act=archSource]')){
            if(![...page.querySelectorAll('#codex-arch-file-picker option')].some(option=>option.value===b.dataset.id)) failures.push('source '+heading);
          }
        }
        if(innerWidth<400)click('.codex-arch-menu');
        click('#codex-arch-index [data-index="1"]');
        click('[data-option=loss]');
        if(!page.querySelector('.codex-lab-missing')||page.querySelector('.codex-lab-received').textContent.includes('СТРАНИЦА')) failures.push('lost segment');
        click('[data-option=retry]');
        if(page.querySelector('.codex-lab-missing')||!page.querySelector('.codex-lab-received').textContent.includes('СТРАНИЦА')) failures.push('retransmit');
        if(innerWidth<400)click('.codex-arch-menu');
        click('#codex-arch-index [data-index="9"]');
        click('[data-lab="TCP"]');
        if(!page.querySelector('.codex-lab-answer').textContent.includes('пройден')) failures.push('quiz hint');
        click('[data-lab="TLS"]');
        if(!page.querySelector('.codex-lab-answer').textContent.startsWith('Верно')) failures.push('quiz answer');
        click('.codex-arch-map summary');
        click('.codex-arch-map [data-index="7"]');
        if(!page.querySelector('#codex-architecture-content h2').textContent.includes('адрес')) failures.push('map link');
        click('[data-act=archGlossary]');
        const input=page.querySelector('[data-arch-search]');
        input.value='SNI';input.dispatchEvent(new Event('input'));
        if(![...page.querySelectorAll('.codex-architecture-terms div:not([hidden]) dt')].some(n=>n.textContent==='SNI')) failures.push('search');
        input.value='nonexistent-term';input.dispatchEvent(new Event('input'));
        if(page.querySelector('[data-arch-empty]').hidden) failures.push('empty glossary');
        return {count:topics.length,sources:[...page.querySelectorAll('#codex-arch-file-picker option')].filter(o=>o.value).length,calls,failures};
      } finally {ZM.api=api;}
    },r=>{assert.equal(r.count,15);assert.equal(r.sources,19);assert.deepEqual(r.calls,[]);assert.deepEqual(r.failures,[]);});
  }
  if(failures.length)throw Error(failures.join('\n'));
}
