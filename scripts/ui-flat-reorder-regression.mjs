// Display-only ordering in the flat editor, independent from advanced and presets.
import assert from 'node:assert/strict';

export async function checkFlatReorder({evaluate}) {
  const result=await evaluate(`(async()=>{
    const api=ZM.api,call=ZM.call,events=[];
    const values=['vk.com','youtube.com','twitch.tv',...Array.from({length:38},(_,i)=>'own'+i+'.example')];
    const raw={buckets:{vpn:values.join('\x5cn'),direct:'discord.com\x5cnnetflix.com\x5cnkeep.exe',zapret:'youtube.com'},
      buckets_off:{vpn:'youtube.com',direct:'keep.exe',zapret:''}};
    const status={installed:true,...raw,traffic_mode:'vpn',nodes:[],subs:[]};
    // Keep an explicit old scope, including a different advanced order.
    localStorage.setItem(ROUTE_CATEGORY_ORDER_KEY,JSON.stringify({vpn:['video','social','custom'],presets:['video','social']}));
    routeCategoryOrder=JSON.parse(localStorage.getItem(ROUTE_CATEGORY_ORDER_KEY));
    localStorage.removeItem('zm.simple-flat-order.v1');simpleFlatOrder={};simpleFlatClosed.clear();simpleFilterQuery='';simpleFilterRoute='';simpleFlatLimit=40;
    const beforeAdvanced=localStorage.getItem(ROUTE_CATEGORY_ORDER_KEY);
    const errors=[];
    const ordered=()=>[...document.querySelectorAll('#simple-exceptions-rows > [data-flat-category]')];
    const ids=()=>ordered().map(x=>x.dataset.flatCategory);
    const control=(group,dir)=>group?.querySelector(':scope > summary [data-act=simpleFlatMove][data-direction="'+dir+'"]');
    const check=(ok,message)=>{if(!ok)errors.push(message);};
    let categoryOrder,bundleOrder,afterAdvanced;
    try{
      ZM.call=async(cmd)=>{events.push('call:'+cmd);throw Error('reordering must not start a job');};
      ZM.api=async(cmd,args,o)=>{
        if(cmd==='vpn_status')return JSON.parse(JSON.stringify(status));
        if(/save|set|backup|buckets|delete|apply|cancel|generate/.test(cmd)){events.push('api:'+cmd);return {};}
        return api.call(ZM,cmd,args,o);
      };
      ZM.uiMode='simple';await ZM.go('simple');
      const before=JSON.stringify(simpleRouteState),beforeRaw=JSON.stringify(simpleRulesSnapshot(simpleStatus));
      const initial=ids(),first=ordered()[0],second=ordered()[1],last=ordered().at(-1);
      const bundleNodes=()=>[...document.querySelectorAll('[data-flat-category=video] > .zm-flat-group-body > [data-flat-bundle]')];
      const bundleIDs=()=>bundleNodes().map(x=>x.dataset.flatBundle);
      if(!first||!second||!control(first,-1)||!control(first,1))return {errors:['flat category reorder controls missing'],initial};
      check(initial.join(',')==='social,video,custom','expected initial catalog order');
      check(control(first,-1).disabled&&control(last,1).disabled,'category boundary');
      const firstRow=first.querySelector('.zm-flat-rule');
      const select=firstRow.querySelector('select'),initialValue=select.value;
      first.open=false;
      control(first,1).focus();control(first,1).click();
      check(ordered()[0]===second&&ordered()[1]===first&&!first.open&&first.querySelector('.zm-flat-rule')===firstRow&&firstRow.querySelector('select')===select&&select.value===initialValue,'move must preserve actual nodes and closed state');
      check(document.activeElement===control(first,1)||document.activeElement===control(first,-1),'focus lost after move');
      first.open=true;
      const bundles=bundleNodes(),bFirst=bundles[0],bSecond=bundles[1],bRow=bFirst?.querySelector('.zm-flat-rule');
      check(bundleIDs().join(',')==='youtube,twitch','expected initial bundles');
      if(!control(bFirst,1))return {errors:[...errors,'flat bundle reorder controls missing']};
      check(control(bFirst,-1).disabled&&control(bSecond,1).disabled,'bundle boundary');
      control(bFirst,1).focus();control(bFirst,1).click();
      check(bundleNodes()[0]===bSecond&&bundleNodes()[1]===bFirst&&bFirst.querySelector('.zm-flat-rule')===bRow&&bFirst.open,'bundle move lost state');
      check(document.activeElement===control(bFirst,-1),'boundary focus must move to enabled control');
      categoryOrder=ids();bundleOrder=bundleIDs();
      const saved=localStorage.getItem('zm.simple-flat-order.v1');
      check(!!saved,'flat order not persisted');
      // Filtering hides some groups: no reorder while the projection is partial.
      first.open=false;await new Promise(r=>setTimeout(r,30));
      const search=document.getElementById('simple-exceptions-search');
      search.value='youtube';search.dispatchEvent(new Event('input',{bubbles:true}));
      const filtered=[...document.querySelectorAll('[data-act=simpleFlatMove]')];
      check(filtered.length>0&&filtered.every(b=>b.disabled),'filter reorder not disabled');
      check(localStorage.getItem('zm.simple-flat-order.v1')===saved,'filter changed saved order');
      search.value='';search.dispatchEvent(new Event('input',{bubbles:true}));
      check(ids().join(',')===categoryOrder.join(',')&&bundleIDs().join(',')===bundleOrder.join(','),'filter reset lost order');
      check(!document.querySelector('[data-flat-category=social]').open,'filter reset lost collapsed state');
      // The visible batch was ordered without touching hidden catalog groups or row indices.
      const more=document.querySelector('[data-act=simpleFlatMore]');
      check(document.querySelectorAll('.zm-flat-rule').length===40&&!!more,'initial batch');
      more?.click();
      check(document.querySelectorAll('.zm-flat-rule').length===45&&ids().filter(x=>categoryOrder.includes(x)).join(',')===categoryOrder.join(','),'pagination lost order or rows');
      check(bundleIDs().filter(x=>bundleOrder.includes(x)).join(',')===bundleOrder.join(','),'pagination lost bundle order');
      const originalRows=[...document.querySelectorAll('.zm-flat-rule')].every(el=>{
        const i=Number(el.querySelector('[data-i]').dataset.i),bucket=el.dataset.flatRoute;
        return simpleRouteState[bucket]?.[i]?.text===el.dataset.flatKey;
      });
      check(originalRows,'visual move changed original index');
      check(JSON.stringify(simpleRouteState)===before&&JSON.stringify(simpleRulesSnapshot(simpleStatus))===beforeRaw&&events.length===0,'raw routes changed or API write');
      check(localStorage.getItem(ROUTE_CATEGORY_ORDER_KEY)===beforeAdvanced,'advanced storage changed by flat');
      check([...document.querySelectorAll('[data-act=simpleFlatGroupDeleteOpen]')].some(b=>!b.disabled),'group delete disappeared');
      // Advanced keeps its own old per-bucket scope; presets still move real
      // nodes with checkbox state and do not touch the new flat storage.
      ZM.uiMode='advanced';await ZM.go('vpn');
      const adv=()=>[...document.querySelectorAll('[data-vpn-rule-group][data-bucket=vpn]')];
      const advBefore=adv().map(d=>d.dataset.categoryOrderId);
      check(advBefore.length>=2&&advBefore[0]==='video','advanced scope lost');
      const advFirst=adv()[0],advSecond=adv()[1],advMove=advFirst?.querySelector(':scope > summary [data-category-move="1"]');
      advMove?.click();
      check(advMove&&adv()[0]===advSecond&&adv()[1]===advFirst,'advanced reorder broken');
      ZM.uiMode='simple';await ZM.go('simple');
      document.querySelector('[data-act=simplePresetOpen]').click();
      const list=document.querySelector('.zm-preset-list'),a=list?.children[0],b=list?.children[1],choice=a?.querySelector('[data-preset]');
      choice?.click();a?.querySelector('[data-category-move="1"]')?.click();
      check(!!choice&&list.children[0]===b&&list.children[1]===a&&choice.checked&&a.open,'preset move lost choice');
      ZM.closeModal();
      afterAdvanced=localStorage.getItem(ROUTE_CATEGORY_ORDER_KEY);
      check(localStorage.getItem('zm.simple-flat-order.v1')===saved,'advanced/preset changed flat order');
      check(events.length===0,'unexpected write during advanced/preset');
      localStorage.setItem('zm.flat-order-test.expected',JSON.stringify({categoryOrder,bundleOrder,saved,afterAdvanced,raw,status}));
      return {errors,initial,categoryOrder,bundleOrder,advanced:advBefore,writes:events};
    }finally{ZM.api=api;ZM.call=call;ZM.closeModal();}
  })()`);
  assert.deepEqual(result.errors,[],JSON.stringify(result));
  console.log('PASS flat category/bundle visual order '+JSON.stringify(result));
}

export async function checkFlatReload({evaluate}) {
  const result=await evaluate(`(async()=>{
    clearInterval(ZM.timer);
    const expected=JSON.parse(localStorage.getItem('zm.flat-order-test.expected')||'null');
    if(!expected)return {errors:['missing saved flat order']};
    const original=ZM.api,errors=[];
    try{
      ZM.api=(cmd,args,o)=>cmd==='vpn_status'?Promise.resolve(JSON.parse(JSON.stringify(expected.status))):original.call(ZM,cmd,args,o);
      ZM.uiMode='simple';await ZM.go('simple');
      const ids=[...document.querySelectorAll('#simple-exceptions-rows > [data-flat-category]')].map(e=>e.dataset.flatCategory);
      const bundles=[...document.querySelectorAll('[data-flat-category=video] > .zm-flat-group-body > [data-flat-bundle]')].map(e=>e.dataset.flatBundle);
      if(ids.join(',')!==expected.categoryOrder.join(','))errors.push('category order not restored after reload');
      if(bundles.join(',')!==expected.bundleOrder.join(','))errors.push('bundle order not restored after reload');
      if(localStorage.getItem('zm.simple-flat-order.v1')!==expected.saved)errors.push('flat storage changed');
      if(localStorage.getItem(ROUTE_CATEGORY_ORDER_KEY)!==expected.afterAdvanced||JSON.stringify(routeCategoryOrder)!==JSON.stringify(JSON.parse(expected.afterAdvanced)))errors.push('advanced/preset scope changed');
      if(JSON.stringify(simpleRulesSnapshot(simpleStatus))!==JSON.stringify({buckets:expected.raw.buckets,off:expected.raw.buckets_off}))errors.push('raw routes changed after reload');
      return {errors,ids,bundles};
    }finally{
      ZM.api=original;
      localStorage.removeItem('zm.flat-order-test.expected');localStorage.removeItem('zm.simple-flat-order.v1');localStorage.removeItem(ROUTE_CATEGORY_ORDER_KEY);
      routeCategoryOrder={};if(typeof simpleFlatOrder!=='undefined')simpleFlatOrder={};
    }
  })()`);
  assert.deepEqual(result.errors,[],JSON.stringify(result));
  console.log('PASS flat category/bundle order reload '+JSON.stringify(result));
}

export async function checkFlatKeyboardAndGeometry({rpc,evaluate}) {
  await rpc('Emulation.setDeviceMetricsOverride',{width:768,height:900,deviceScaleFactor:1,mobile:false});
  const initial=await evaluate("(async()=>{const e=JSON.parse(localStorage.getItem('zm.flat-order-test.expected'));const api=ZM.api;ZM.api=(c,a,o)=>c==='vpn_status'?Promise.resolve(JSON.parse(JSON.stringify(e.status))):api.call(ZM,c,a,o);try{ZM.uiMode='simple';await ZM.go('simple');const groups=[...document.querySelectorAll('#simple-exceptions-rows > [data-flat-category]')];groups[0].querySelector(':scope > summary [data-act=simpleFlatMove][data-direction=\"1\"]').focus();return groups.map(g=>g.dataset.flatCategory);}finally{ZM.api=api;}})()");
  const key=async(key,code,vk)=>{
    await rpc('Input.dispatchKeyEvent',{type:'keyDown',key,code,text:key==='Enter'?'\r':key,unmodifiedText:key==='Enter'?'\r':key,windowsVirtualKeyCode:vk,nativeVirtualKeyCode:vk});
    await rpc('Input.dispatchKeyEvent',{type:'keyUp',key,code,windowsVirtualKeyCode:vk,nativeVirtualKeyCode:vk});
  };
  await key('Enter','Enter',13);
  const moved=await evaluate("(()=>[...document.querySelectorAll('#simple-exceptions-rows > [data-flat-category]')].map(g=>g.dataset.flatCategory))()");
  assert.deepEqual(moved,[initial[1],initial[0],...initial.slice(2)]);
  await evaluate("document.querySelectorAll('#simple-exceptions-rows > [data-flat-category]')[1].querySelector(':scope > summary [data-act=simpleFlatMove][data-direction=\"-1\"]').focus()");
  await key(' ','Space',32);
  assert.deepEqual(await evaluate("(()=>[...document.querySelectorAll('#simple-exceptions-rows > [data-flat-category]')].map(g=>g.dataset.flatCategory))()"),initial);
  for(const width of [320,768]){
    await rpc('Emulation.setDeviceMetricsOverride',{width,height:900,deviceScaleFactor:1,mobile:false});
    const result=await evaluate(`(async()=>{
      const out=[];
      for(const size of [14,24]){
        ZM.applyPalette({...appearanceDefaults('dark'),font_size:size,line_height:size===24?200:150,letter_spacing:size===24?5:0});
        await new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(()=>requestAnimationFrame(r))));
        const groups=[...document.querySelectorAll('[data-flat-order-scope]')].filter(g=>g.getClientRects().length);
        const errors=[],right=[];
        for(const g of groups){
          const s=g.querySelector(':scope > summary'),r=s.getBoundingClientRect();
          if(!s.clientWidth||s.scrollWidth>s.clientWidth+1)errors.push({key:g.dataset.flatDisclosure,width:s.clientWidth,scroll:s.scrollWidth});
          const buttons=[...s.querySelectorAll('button')],rr=buttons.map(b=>b.getBoundingClientRect());
          if(buttons.length!==3||rr.some(b=>b.width<=0||b.left<r.left-1||b.right>r.right+1||b.top<r.top-1||b.bottom>r.bottom+1))errors.push({key:g.dataset.flatDisclosure,buttons:rr.map(b=>b.toJSON())});
          if(g.dataset.flatOrderScope==='categories')right.push(s.querySelector('.zm-flat-group-count').getBoundingClientRect().right);
        }
        if(right.length>1&&Math.max(...right)-Math.min(...right)>1)errors.push({counterAlignment:right});
        out.push({size,groups:groups.length,errors});
      }
      ZM.applyPalette({...appearanceDefaults('dark'),font_size:14});
      return out;
    })()`);
    assert.ok(result.every(v=>v.groups>=3&&!v.errors.length),JSON.stringify({width,result}));
    console.log('PASS flat reorder controls geometry '+width+' '+JSON.stringify(result));
  }
  console.log('PASS flat reorder Enter/Space keyboard activation');
}
