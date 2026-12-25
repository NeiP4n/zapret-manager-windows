// Measure real cards in the mocked embedded UI. Native flow keeps its own
// row gap; only a measured 4px grid may carry the adaptive-grid marker.
import assert from 'node:assert/strict';

export async function runGridFrameChecks({rpc,evaluate}) {
  const cases=[];
  for(const motion of ['reduce','no-preference']) {
    await rpc('Emulation.setEmulatedMedia',{features:[{name:'prefers-reduced-motion',value:motion}]});
    await rpc('Emulation.setDeviceMetricsOverride',{width:1440,height:900,deviceScaleFactor:1,mobile:false});
    const result=await evaluate(`(async()=>{
      ZM.uiMode='advanced';
      const root=document.documentElement;
      root.dataset.sidebar='left';
      const out=[];
      for(const mode of ['adaptive','compact','stretch']){
        ZM.applyPalette({...appearanceDefaults('dark'),block_layout:mode,font_size:14});
        for(const pageId of ['dash','zapret','doh','appearance','system']){
          await ZM.go(pageId);
          const page=document.getElementById('page');
          for(let frame=1;frame<=8;frame++){
            await new Promise(requestAnimationFrame);
            const errors=[],measurements=[];
            const rect=el=>el.getBoundingClientRect();
            const visible=e=>e.getClientRects().length&&rect(e).width>0&&rect(e).height>0;
            const cards=[...page.querySelectorAll('.zm-card')].filter(visible);
            for(let i=0;i<cards.length;i++)for(let j=i+1;j<cards.length;j++){
              if(cards[i].contains(cards[j])||cards[j].contains(cards[i]))continue;
              const a=rect(cards[i]),b=rect(cards[j]);
              if(Math.min(a.right,b.right)-Math.max(a.left,b.left)>3&&Math.min(a.bottom,b.bottom)-Math.max(a.top,b.top)>3)
                errors.push({overlap:[cards[i].querySelector('h3')?.textContent,cards[j].querySelector('h3')?.textContent]});
            }
            const measured=[page,...page.querySelectorAll('.adaptive-grid')].filter(g=>g.classList.contains('adaptive-grid'));
            for(const grid of measured){
              const css=getComputedStyle(grid), label=grid.id||grid.className;
              if(css.display!=='grid'||css.gridAutoRows!=='4px'||parseFloat(css.rowGap)!==0)
                errors.push({marker:label,display:css.display,rows:css.gridAutoRows,gap:css.rowGap});
              const items=[...grid.children].flatMap(e=>getComputedStyle(e).display==='contents'?[...e.children]:[e]).filter(e=>e.matches('.zm-card')&&visible(e));
              if(grid!==page&&!items.length)errors.push({nonCardGroup:label});
              // Each previous visible card in the same column must leave
              // the original 8–30px spacing, never overlap or a giant hole.
              const bottom=new Map();let fullBottom;
              for(const item of items){
                const r=rect(item),x=Math.round(r.x),full=r.width>=grid.clientWidth-60;
                const prev=full&&bottom.size?Math.max(...bottom.values()):bottom.get(x)??fullBottom;
                if(prev!=null){
                  const gap=r.top-prev;
                  measurements.push({label,gap});
                  if(gap<8||gap>30)errors.push({label,gap});
                }
                if(full){bottom.clear();fullBottom=r.bottom;}else bottom.set(x,r.bottom);
              }
            }
            if(pageId==='doh'){
              const native=page.querySelector('.doh-side .zm-cards.c2');
              if(!native)errors.push({missing:'DoH failover controls'});
              else {
                const css=getComputedStyle(native),items=[...native.children].filter(visible);
                if(css.gridAutoRows==='4px'||parseFloat(css.rowGap)<=0||native.classList.contains('adaptive-grid'))
                  errors.push({nativeRows:css.gridAutoRows,nativeGap:css.rowGap,marker:native.className});
                if(items.length===2){
                  const a=rect(items[0]),b=rect(items[1]),gap=b.top-a.bottom;
                  measurements.push({label:'DoH native controls',gap});
                  // Physical coordinates can include the page's subpixel entrance transform;
                  // keep the native CSS gap in the 8–30px contract and compare geometry within one pixel.
                  const expected=parseFloat(css.rowGap);
                  if(expected<8||expected>30||Math.abs(gap-expected)>1)errors.push({nativeGap:gap,expected});
                }else errors.push({nativeCount:items.length});
              }
            }
            out.push({mode,page:pageId,frame,cards:cards.length,measured:measured.length,measurements,errors});
          }
        }
      }
      return out;
    })()`);
    cases.push(...result.map(r=>({...r,motion})));
  }
  await rpc('Emulation.setEmulatedMedia',{features:[{name:'prefers-reduced-motion',value:'reduce'}]});
  const bad=cases.filter(x=>x.errors.length||!x.cards);
  console.log('GRID-FRAMES '+JSON.stringify({count:cases.length,bad:bad.length,measurements:cases.reduce((n,x)=>n+x.measurements.length,0),cases}));
  assert.equal(cases.length,240);
  assert.deepEqual(bad,[],'Grid frames must preserve geometry and distinguish measured/native rows');
}
