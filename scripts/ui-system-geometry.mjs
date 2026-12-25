import assert from 'node:assert/strict';

// Only lay out actual command text. Never copy, run, install, or modify PATH.
export async function checkSystemGeometry({rpc,evaluate}) {
  const prior=await evaluate("({width:innerWidth,height:innerHeight})");
  const results=[];
  for(const width of [320,768,1440]){
    await rpc('Emulation.setDeviceMetricsOverride',{width,height:900,deviceScaleFactor:1,mobile:false});
    const rows=await evaluate(`(async()=>{
      const out=[];
      ZM.uiMode='advanced';
      for(const size of [14,24])for(const layout of ['adaptive','compact','stretch']){
        ZM.applyPalette({...appearanceDefaults('dark'),font_size:size,line_height:size===24?200:150,letter_spacing:size===24?5:0,block_layout:layout});
        await ZM.go('system');
        await new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)));
        const page=document.getElementById('page'),card=page.querySelector('.system-console-card'),box=card.querySelector('.system-console-path-command'),code=box.querySelector('[data-path-command]'),button=box.querySelector('[data-act=consolePathCopy]');
        const commands=[systemConsolePathCommand('','LOCALAPPDATA','Test Programs\\\\'+'a'.repeat(70)),systemConsolePathCommand("C:\\\\Test User's Folder\\\\"+'b'.repeat(90),'','')];
        box.hidden=false;
        for(const command of commands){
          code.textContent=command;
          await new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)));
          const contains=(parent,child)=>{
            const a=parent.getBoundingClientRect(),b=child.getBoundingClientRect();
            return b.width>0&&b.height>0&&b.left>=a.left-1&&b.right<=a.right+1&&b.top>=a.top-1&&b.bottom<=a.bottom+1;
          };
          const mode=page.querySelector('[data-act=uiModeSelect]')?.closest('.zm-card');
          const computer=[...page.querySelectorAll('.zm-card')].find(x=>x.querySelector('h3')?.textContent==='Компьютер');
          out.push({size,layout,length:command.length,width:page.clientWidth,scroll:page.scrollWidth,code:code.clientWidth,codeScroll:code.scrollWidth,
            inside:contains(card,box)&&contains(box,code)&&contains(box,button),
            sameStack:!!mode&&!!computer&&mode.closest('.page-card-stack')===computer.closest('.page-card-stack'),
            text:code.textContent===command,visible:!box.hidden});
        }
      }
      ZM.applyPalette({...appearanceDefaults('dark'),font_size:14});
      return out;
    })()`);
    results.push(...rows.map(x=>({...x,viewport:width})));
  }
  await rpc('Emulation.setDeviceMetricsOverride',{width:prior.width,height:prior.height,deviceScaleFactor:1,mobile:false});
  assert.equal(results.length,36);
  for(const r of results)assert.ok(r.length>200&&r.width>0&&r.scroll<=r.width+1&&r.code>0&&r.codeScroll<=r.code+1&&r.inside&&r.sameStack&&r.text&&r.visible,JSON.stringify(r));
  console.log('PASS system PowerShell geometry 36/36 (mock text only)');
}
