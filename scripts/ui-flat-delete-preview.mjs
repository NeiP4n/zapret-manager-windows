import assert from 'node:assert/strict';

export async function checkFlatDeletePreview({rpc,evaluate}) {
  for(const width of [320,768]){
    await rpc('Emulation.setDeviceMetricsOverride',{width,height:900,deviceScaleFactor:1,mobile:false});
    const result=await evaluate('('+async function(){
      const api=ZM.api,call=ZM.call,priorUndo=simpleUndo,priorTxn=simpleRuleTxn;
      const priorQuery=simpleFilterQuery,priorFilter=simpleFilterRoute,priorLimit=simpleFlatLimit;
      const rows=['discord.com','  GATEWAY.Discord.com  ',...Array.from({length:45},(_,i)=>'n'+i+'.discord.com')];
      const retained=['notdiscord.com','discord.com.evil.example','C:\\Apps\\OTHER.EXE','other.exe'];
      const original={vpn:[...rows,...retained].join('\n'),direct:'direct.discord.com',zapret:'zapret.discord.com'};
      const off={vpn:'gateway.discord.com\nn44.discord.com',direct:'direct.discord.com',zapret:''};
      const wanted={vpn:retained.join('\n'),direct:original.direct,zapret:original.zapret};
      const wantedOff={vpn:'',direct:off.direct,zapret:''};
      let st={installed:true,enabled:true,running:true,ready:true,nodes:[{bad:false}],buckets:{...original},buckets_off:{...off},subs:[],traffic_mode:'vpn'};
      const writes=[],events=[];
      const wait=async predicate=>{for(let i=0;i<80;i++){if(predicate())return true;await new Promise(r=>setTimeout(r,25));}return false;};
      const selector=s=>document.querySelector('#modal '+s);
      const open=scope=>{
        document.querySelector('[data-act=simpleFlatGroupDeleteOpen][data-group-type=bundle][data-group-id=discord]').click();
        selector('[data-act=simpleFlatGroupDeleteApply][data-scope='+scope+']')?.click();
        return selector('.zm-flat-delete-preview');
      };
      const read=preview=>[...preview.querySelectorAll('[data-delete-preview-row]')].map(e=>({bucket:e.dataset.route,raw:e.querySelector('code').textContent,on:e.dataset.state==='active'}));
      const expected=rows.map((raw,i)=>({bucket:'vpn',raw,on:i!==1&&i!==46}));
      const eq=(a,b)=>JSON.stringify(a)===JSON.stringify(b);
      try {
        ZM.api=(c,a,o)=>{if(c==='vpn_status'){events.push(c);return Promise.resolve(st);}if(c==='backup_create')throw Error('duplicate client group backup');return api.call(ZM,c,a,o);};
        ZM.call=async(c,a)=>{if(c!=='vpn_buckets')throw Error('unexpected command '+c);events.push(c);writes.push(JSON.parse(JSON.stringify(a)));st={...st,buckets:a.buckets,buckets_off:a.off};return {job:a.group_edit.kind==='delete'?'preview-delete':'preview-undo'};};
        simpleUndo=null;simpleRuleTxn=null;simpleFilterQuery='';simpleFilterRoute='';simpleFlatLimit=40;simpleFlatClosed.clear();
        ZM.uiMode='simple';await ZM.go('simple');simplePaintFlat();events.length=0;
        if(document.querySelectorAll('.zm-flat-rule').length!==40)return 'not paginated';
        let preview=open('vpn');if(!preview)return 'no actual confirmation preview';
        if(!eq(read(preview),expected))return {wrongRows:read(preview)};
        if(preview.scrollHeight<=preview.clientHeight||preview.scrollWidth>preview.clientWidth+1||preview.tabIndex!==0)return 'preview not bounded/focusable';
        const dialog=selector('.zm-dialog'),rect=dialog.getBoundingClientRect();
        if(rect.left<0||rect.right>innerWidth+1||dialog.scrollWidth>dialog.clientWidth+1)return {overflow:rect.toJSON(),width:innerWidth};
        preview.scrollTop=preview.scrollHeight;if(preview.scrollTop<=0)return 'cannot scroll to last row';
        selector('[data-x=no]').click();
        if(!await wait(()=>!simpleFlatGroupDraft)||writes.length||events.length)return 'cancel mutated';
        preview=open('all');
        if(!preview||!eq(read(preview),[...expected,{bucket:'direct',raw:original.direct,on:false},{bucket:'zapret',raw:original.zapret,on:true}]))return 'all route preview mismatch';
        selector('[data-x=no]').click();
        if(!await wait(()=>!simpleFlatGroupDraft)||writes.length||events.length)return 'all cancel mutated';
        preview=open('vpn');if(!preview||!eq(read(preview),expected))return 'reopened preview mismatch';
        selector('[data-x=yes]').click();
        if(!await wait(()=>!simpleApplying&&writes.length===1))return 'delete incomplete';
        if(!eq(writes[0].expected,{buckets:original,off})||!eq(writes[0].group_edit,{kind:'delete',receipt:''})||!eq(st.buckets,wanted)||!eq(st.buckets_off,wantedOff)||events.join(',')!=='vpn_status,vpn_buckets,vpn_status')return {writes,events,st};
        document.querySelector('[data-act=simpleUndo]')?.click();
        if(!await wait(()=>!simpleApplying&&writes.length===2))return 'undo incomplete';
        if(!eq(writes[1].expected,{buckets:wanted,off:wantedOff})||!eq(writes[1].group_edit,{kind:'restore',receipt:'preview-delete'})||!eq(st.buckets,original)||!eq(st.buckets_off,off))return {writes,st};
        return true;
      }finally{
        ZM.closeModal();ZM.api=api;ZM.call=call;simpleUndo=priorUndo;simpleRuleTxn=priorTxn;
        simpleFilterQuery=priorQuery;simpleFilterRoute=priorFilter;simpleFlatLimit=priorLimit;
      }
    }+')()');
    assert.equal(result,true,'exact delete preview '+width+': '+JSON.stringify(result));
    console.log('PASS exact delete preview '+width+'px: 47 scoped / 49 all rows, cancel, CAS, undo');
  }
  await rpc('Emulation.setDeviceMetricsOverride',{width:768,height:900,deviceScaleFactor:1,mobile:false});
}
