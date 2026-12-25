const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const test = require('node:test');
const plain = x => JSON.parse(JSON.stringify(x));
const copy = plain;
const lanes = (vpn='',direct='',zapret='') => ({vpn,direct,zapret});
function fixture(buckets,buckets_off=lanes(),opts={}) {
  const pages={},events=[],notices=[],writes=[],confirms=[],focus=[];
  let backend={buckets:copy(buckets),buckets_off:copy(buckets_off),traffic_mode:'vpn'};
  const ZM={page:(name,p)=>pages[name]=p,pages,cur:'simple',navigationEpoch:1,
    toast:(message,kind)=>notices.push({message,kind}),closeModal(){},markActionFeedback(){},
    beginActionProgress:()=>({set(){},end(){}}),
    confirm:async(...args)=>{confirms.push(args);if(opts.onConfirm)opts.onConfirm(backend);return !opts.cancel;},
    api:async(cmd,args)=>{events.push(cmd);if(cmd==='vpn_status')return copy(backend);if(cmd==='backup_create'){assert.equal(args.scope,'simple-rules');return opts.backupFail?{}:{ok:true,file:'fixture.json'};}throw Error(cmd);},
    call:async(cmd,args,options)=>{events.push(cmd);assert.equal(cmd,'vpn_buckets');writes.push({args:plain(args),options});assert.deepEqual(plain(args.expected),{buckets:backend.buckets,off:backend.buckets_off});if(!opts.readbackMismatch)backend={...backend,buckets:copy(args.buckets),buckets_off:copy(args.off)};return {job:'fixture-job'};},
  };
  const ctx=vm.createContext({window:{},ZM,esc:String,Event:class{constructor(type){this.type=type;}},document:{getElementById:()=>null,querySelector:()=>null,querySelectorAll:()=>[]}});
  for(const name of ['route_presets.js','p_simple.js'])vm.runInContext(fs.readFileSync(path.join(__dirname,'../ui',name),'utf8'),ctx,{filename:name});
  ctx.routeKey=x=>ctx.window.ZMRoutePresets.normalizeDomain(x);
  vm.runInContext(`simpleStatus=${JSON.stringify(backend)};simpleRouteState=ZMRoutePresets.parseBuckets(simpleStatus.buckets,simpleStatus.buckets_off);`,ctx);
  pages.simple.focusEntry=(...args)=>{focus.push(args);return true;};
  return {ctx,events,notices,writes,confirms,focus,backend:()=>copy(backend),undo:()=>plain(vm.runInContext('simpleUndo',ctx)),txn:()=>plain(vm.runInContext('simpleRuleTxn',ctx)),
    move:async(from,index,to)=>{const el={dataset:{bucket:from,i:String(index)},value:to,dispatchEvent:e=>assert.equal(e.type,'input')};await pages.simple.act.simpleFlatChange.call(pages.simple,el);assert.equal(el.value,from);}};
}
const oldPath = 'C:\\Apps\\GAME.EXE';
test('flat explicit alias move removes stale VPN path and keeps selected disabled state',async()=>{
  const before=lanes(oldPath+'\nother.example','game.exe','keep.example'),off=lanes('other.example','game.exe','');
  const f=fixture(before,off);await f.move('direct',0,'vpn');
  assert.deepEqual(f.events,['vpn_status','backup_create','vpn_buckets','vpn_status']);
  assert.equal(f.writes.length,1);const a=f.writes[0].args;
  assert.deepEqual(a.expected,{buckets:before,off});
  assert.deepEqual(a.buckets,lanes('other.example\ngame.exe','','keep.example'));
  assert.deepEqual(a.off,lanes('other.example\ngame.exe'));
  assert.equal(f.confirms.length,1);assert.match(f.confirms[0][1],/выключенным/);
  assert.deepEqual(f.undo().previous,{buckets:before,off});assert.equal(f.txn().storage,'confirmed');assert.equal(f.txn().runtime,'applied');
  assert.deepEqual(f.focus,[['vpn','game.exe']]);
});
test('flat explicit alias move preserves enabled selected row and removes lower-priority old alias',async()=>{
  const f=fixture(lanes(oldPath,'game.exe'),lanes('','game.exe'));await f.move('vpn',0,'direct');
  assert.deepEqual(f.writes[0].args.buckets,lanes('',oldPath));assert.deepEqual(f.writes[0].args.off,lanes());
});
test('flat move supports quoted duplicates projected from exact legacy snapshot',async()=>{
  const before=lanes('"'+oldPath+'"\ngame.exe','GAME.EXE'),off=lanes('game.exe','GAME.EXE');
  const f=fixture(before,off);await f.move('direct',0,'vpn');
  assert.equal(f.writes.length,1);assert.deepEqual(f.writes[0].args.expected,{buckets:before,off});assert.deepEqual(f.writes[0].args.buckets,lanes('GAME.EXE'));assert.deepEqual(f.writes[0].args.off,lanes('GAME.EXE'));
});
test('flat confirm cancellation never backs up or writes',async()=>{
  const f=fixture(lanes(oldPath,'game.exe'),lanes('','game.exe'),{cancel:true});await f.move('direct',0,'vpn');assert.deepEqual(f.events,[]);assert.equal(f.writes.length,0);
});
test('flat move stops before backup if rules change during confirmation',async()=>{
  const f=fixture(lanes(oldPath,'game.exe'),lanes('','game.exe'),{onConfirm:st=>{st.buckets.vpn+='\nnew.example';}});await f.move('direct',0,'vpn');assert.deepEqual(f.events,['vpn_status']);assert.equal(f.writes.length,0);assert.equal(f.txn().storage,'not-written');
});
test('flat move stops before write if backup not confirmed',async()=>{
  const f=fixture(lanes(oldPath,'game.exe'),lanes('','game.exe'),{backupFail:true});await f.move('direct',0,'vpn');assert.deepEqual(f.events,['vpn_status','backup_create']);assert.equal(f.writes.length,0);assert.equal(f.txn().storage,'not-written');
});
test('flat move does not claim applied if readback differs',async()=>{
  const f=fixture(lanes(oldPath,'game.exe'),lanes('','game.exe'),{readbackMismatch:true});await f.move('direct',0,'vpn');assert.equal(f.writes.length,1);assert.equal(f.txn().storage,'different');assert.equal(f.txn().runtime,'unknown');assert.equal(f.undo(),null);assert.deepEqual(f.focus,[]);
});
test('flat process cannot be moved into Zapret even by direct handler invocation',async()=>{
  const f=fixture(lanes(oldPath));await f.move('vpn',0,'zapret');assert.equal(f.confirms.length,0);assert.equal(f.writes.length,0);
});
test('flat ordinary duplicate domain preserves existing no-op policy',async()=>{
  const f=fixture(lanes('example.net','example.net'));await f.move('direct',0,'vpn');assert.equal(f.writes.length,0);assert.match(f.notices.at(-1).message,/уже есть/);
});
