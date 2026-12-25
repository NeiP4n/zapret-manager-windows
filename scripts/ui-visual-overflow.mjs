// Reproduce real icon and guide overflow using the embedded UI, never live services.
import assert from 'node:assert/strict';

export async function runVisualOverflowChecks({rpc,evaluate}) {
  const size=width=>rpc('Emulation.setDeviceMetricsOverride',{width,height:900,deviceScaleFactor:1,mobile:false});
  const failures=[];
  await rpc('Emulation.setEmulatedMedia',{features:[{name:'prefers-reduced-motion',value:'reduce'}]});
  await size(768);
  const icon=await evaluate(`(async()=>{
    ZM.uiMode='advanced';
    document.documentElement.dataset.sidebar='left';
    ZM.applyPalette({...appearanceDefaults('dark'),block_layout:'adaptive',font_size:14});
    await ZM.go('appearance');
    const card=document.querySelector('#icon-designer'), old=card.style.width;
    try {
      card.style.width='310px';
      await new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)));
      return [...card.querySelectorAll('.icon-slot')].map(slot=>{
        const a=slot.querySelector('.icon-slot-preview').getBoundingClientRect(), b=slot.getBoundingClientRect();
        const s=getComputedStyle(slot);
        return {width:a.width,height:a.height,slotWidth:b.width,slotHeight:b.height,
          overflow:Math.max(b.left-a.left,a.right-b.right,b.top-a.top,a.bottom-b.bottom,0),
          padding:[s.paddingTop,s.paddingBottom]};
      });
    } finally {card.style.width=old;}
  })()`);
  try {
    assert.equal(icon.length,3);
    for(const slot of icon) assert.ok(slot.width>0&&slot.height>0&&Math.abs(slot.width-slot.height)<=1&&slot.overflow<=1,JSON.stringify(slot));
    console.log('PASS visual icon-slot bounds '+JSON.stringify(icon));
  } catch(e) {failures.push('icon: '+e.message);console.error('FAIL visual icon-slot bounds '+JSON.stringify(icon));}
  for(const width of [320,1280]){
    await size(width);
    const results=await evaluate(`(async()=>{
      const results=[];
      ZM.uiMode='advanced'; document.documentElement.dataset.sidebar='left';
      for(const theme of ['dark','light'])for(const density of ['adaptive','compact','stretch']){
        const palette={...appearanceDefaults(theme),block_layout:density,font_size:24,line_height:200,letter_spacing:5,media:''};
        ZM.applyTheme(theme); ZM.applyPalette(palette);
        await ZM.go('architecture');
        const page=document.getElementById('page');
        const topics=[...page.querySelectorAll('#codex-arch-index [data-act=archTopic]')];
        const settings=getComputedStyle(document.documentElement);
        const errors=[];
        for(const topic of topics){
          const menu=page.querySelector('.codex-arch-menu');
          if(menu&&getComputedStyle(menu).display!=='none'&&menu.getAttribute('aria-expanded')==='false')menu.click();
          topic.click();
          const lab=page.querySelector('.codex-architecture-example');
          const slider=lab.querySelector('input[type=range]');
          if(slider){slider.value=slider.max;slider.dispatchEvent(new Event('input',{bubbles:true}));}
          else (lab.querySelector('[data-lab]:last-child')||lab.querySelector('[data-option]')).click();
          await new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)));
          const nodes=[page,lab,...lab.querySelectorAll('h3,.codex-lab-display,.codex-lab-answer,.codex-lab-log')];
          const overflow=nodes.filter(e=>e.clientWidth>0&&e.scrollWidth>e.clientWidth+1)
            .map(e=>({node:e.className||e.tagName,width:e.clientWidth,scroll:e.scrollWidth}));
          if(overflow.length)errors.push({chapter:lab.querySelector('h3').textContent,overflow});
        }
        results.push({theme,density,actualTheme:document.documentElement.dataset.theme,actualDensity:document.documentElement.dataset.blockLayout,
          font:settings.getPropertyValue('--font-size').trim(),line:settings.getPropertyValue('--line-height').trim(),
          spacing:settings.getPropertyValue('--letter-spacing').trim(),count:topics.length,errors});
      }
      ZM.applyTheme('dark'); ZM.applyPalette({...appearanceDefaults('dark'),block_layout:'adaptive'});
      return results;
    })()`);
    try{
      assert.equal(results.length,6);
      for(const r of results){assert.equal(r.count,15);assert.equal(r.theme,r.actualTheme);assert.equal(r.density,r.actualDensity);assert.equal(r.font,'24px');assert.equal(r.spacing,'5px');assert.equal(parseFloat(r.line),2);}
      assert.ok(results.every(r=>r.errors.length===0),JSON.stringify(results));
      console.log('PASS visual V-012 max typography '+width+' '+JSON.stringify(results));
    }catch(e){failures.push('V-012 '+width+': '+e.message);console.error('FAIL visual V-012 max typography '+width+' '+JSON.stringify(results));}
  }
  await size(1440);
  if(failures.length)throw Error(failures.join('\n'));
}
