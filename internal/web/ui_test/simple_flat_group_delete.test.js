const assert=require('node:assert/strict');
const fs=require('node:fs');
const path=require('node:path');
const vm=require('node:vm');
const test=require('node:test');
const copy=x=>JSON.parse(JSON.stringify(x));
const lanes=(vpn='',direct='',zapret='')=>({vpn,direct,zapret});
const base=lanes('YouTube.com\nC:\\Apps\\GAME.EXE\ngame.exe\ndiscord.com\ngooglevideo.com','ytimg.com\nkeep.example','youtube.com');
const baseOff=lanes('game.exe\ngooglevideo.com','ytimg.com');
function fixture(opts={}){
  const events=[],writes=[],confirms=[],modals=[],pages={};
  let backend={buckets:copy(opts.buckets||base),buckets_off:copy(opts.off||baseOff),traffic_mode:'vpn'};
  let dialog;
  const ZM={
    page:(name,p)=>pages[name]=p,pages,cur:'simple',navigationEpoch:1,
    modal:html=>{modals.push(html);dialog={isConnected:true,contains:b=>b.dialog===dialog,closest:()=>({hidden:false,inert:false})};return dialog;},
    closeModal(){if(dialog)dialog.isConnected=false;},
    confirm:async(...a)=>{confirms.push(a);if(opts.onConfirm)opts.onConfirm(backend);return !opts.cancel;},
    toast(){},markActionFeedback(){},beginActionProgress:()=>({set(){},end(){}}),
    api:async(cmd)=>{events.push(cmd);assert.equal(cmd,'vpn_status','group transaction must not create duplicate frontend backup');return copy(backend);},
    call:async(cmd,args)=>{
      events.push(cmd);assert.equal(cmd,'vpn_buckets');writes.push(copy(args));
      assert.deepEqual(copy(args.expected),{buckets:backend.buckets,off:backend.buckets_off});
      assert.ok(args.group_edit.kind==='delete'||args.group_edit.kind==='restore');
      events.push('backend-verified-backup');
      if(opts.backupFail)return null;
      if(opts.readbackMismatch)return {job:'fixture-delete'};
      backend={...backend,buckets:copy(args.buckets),buckets_off:copy(args.off)};
      return {job:args.group_edit.kind==='delete'?'fixture-delete':'fixture-undo'};
    }
  };
  const ctx=vm.createContext({window:{},ZM,esc:String,routeDisplayName:String,document:{getElementById:()=>null,querySelector:()=>null,querySelectorAll:()=>[]}});
  for(const name of ['route_presets.js','p_simple.js'])vm.runInContext(fs.readFileSync(path.join(__dirname,'../ui',name),'utf8'),ctx,{filename:name});
  ctx.routeKey=x=>ctx.window.ZMRoutePresets.normalizeDomain(x);
  vm.runInContext('simpleStatus='+JSON.stringify(backend)+';simpleRouteState=ZMRoutePresets.parseBuckets(simpleStatus.buckets,simpleStatus.buckets_off);',ctx);
  const act=pages.simple.act;
  return {ctx,events,writes,confirms,modals,backend:()=>copy(backend),
    plan:(type,id,scope)=>copy(vm.runInContext('simpleFlatGroupPlan('+JSON.stringify(type)+','+JSON.stringify(id)+',simpleRulesSnapshot(simpleStatus),'+JSON.stringify(scope)+')',ctx)),
    html:()=>vm.runInContext('simpleFlatRules()',ctx),
    open:(type='category',id='video')=>act.simpleFlatGroupDeleteOpen.call(pages.simple,{dataset:{groupType:type,groupId:id}}),
    apply:scope=>act.simpleFlatGroupDeleteApply.call(pages.simple,{dataset:{scope},dialog}),
    undo:()=>act.simpleUndo.call(pages.simple),state:()=>copy(vm.runInContext('simpleUndo',ctx)),
    close:()=>ZM.closeModal(),navigate:()=>{ZM.navigationEpoch++;},filter:q=>vm.runInContext('simpleFilterQuery='+JSON.stringify(q),ctx)};
}
test('real flat group header exposes deletion and disables it with filter',()=>{
  const f=fixture();assert.match(f.html(),/data-act="simpleFlatGroupDeleteOpen"/);
  f.filter('youtube');assert.match(f.html(),/aria-label="Удалить группу Видео и стримы" disabled/);
  f.open();assert.equal(f.modals.length,0);
});
test('whole raw group includes hidden batch and correct per-route active/off counts',()=>{
  const more=Array.from({length:50},()=> 'youtube.com').join('\n');
  const f=fixture({buckets:lanes(more+'\nkeep.example','ytimg.com','googlevideo.com'),off:lanes('youtube.com','ytimg.com')});
  const p=f.plan('category','video','all');
  assert.equal(p.removed,52);
  assert.deepEqual(p.counts,{vpn:{active:0,off:50,total:50},direct:{active:0,off:1,total:1},zapret:{active:1,off:0,total:1}});
  assert.deepEqual(p.target.buckets,lanes('keep.example'));
});
test('per-bucket choice preserves unrelated aliases and other route groups, one bound transaction, exact undo',async()=>{
  const f=fixture();f.open();
  assert.match(f.modals[0],/Через VPN: 1 активных, 1 выключенных/);
  assert.match(f.modals[0],/Все маршруты · 4/);
  await f.apply('vpn');
  assert.deepEqual(f.events,['vpn_status','vpn_buckets','backend-verified-backup','vpn_status']);
  assert.deepEqual(f.writes[0].expected,{buckets:base,off:baseOff});
  assert.deepEqual(f.writes[0].group_edit,{kind:'delete',receipt:''});
  const expected=lanes('C:\\Apps\\GAME.EXE\ngame.exe\ndiscord.com','ytimg.com\nkeep.example','youtube.com');
  const off=lanes('game.exe','ytimg.com');
  assert.deepEqual(f.writes[0].buckets,expected);assert.deepEqual(f.writes[0].off,off);
  assert.equal(f.state().groupReceipt,'fixture-delete');assert.equal(f.confirms.length,1);
  await f.undo();
  assert.deepEqual(f.writes[1].group_edit,{kind:'restore',receipt:'fixture-delete'});
  assert.deepEqual(f.writes[1].expected,{buckets:expected,off});
  assert.deepEqual(f.writes[1].buckets,base);assert.deepEqual(f.writes[1].off,baseOff);
  assert.equal(f.state(),null);
});
test('all routes is explicit and bundle delete keeps other categories',async()=>{
  const f=fixture();f.open('bundle','youtube');await f.apply('all');
  assert.deepEqual(f.writes[0].buckets,lanes('C:\\Apps\\GAME.EXE\ngame.exe\ndiscord.com','keep.example'));
  assert.deepEqual(f.writes[0].off,lanes('game.exe'));
  assert.match(f.confirms[0][1],/Всего 4/);
});
test('cancel, closed modal, unknown scope and filter never issue backup/write',async()=>{
  for(const mode of ['cancel','closed','invalid','filter','navigate']){
    const f=fixture({cancel:mode==='cancel'});f.open();
    if(mode==='closed')f.close();
    if(mode==='filter')f.filter('youtube');
    if(mode==='navigate')f.navigate();
    await f.apply(mode==='invalid'?'unknown':'vpn');
    assert.deepEqual(f.events,[],mode);assert.equal(f.writes.length,0,mode);
  }
});
test('stale during confirm rejected before backend group transaction',async()=>{
  const f=fixture({onConfirm:st=>{st.buckets.Direct='ignore';st.buckets.direct+='\nnew.example';}});f.open();await f.apply('vpn');
  assert.equal(f.writes.length,0);assert.deepEqual(f.events,['vpn_status']);
});
test('backup failure or mismatching readback never grants a group undo receipt',async()=>{
  for(const mode of ['backupFail','readbackMismatch']){
    const f=fixture({[mode]:true});f.open();await f.apply('vpn');
    assert.equal(f.state(),null,mode);
  }
});
