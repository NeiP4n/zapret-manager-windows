const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const test = require('node:test');
const vm = require('node:vm');
const plain = x => JSON.parse(JSON.stringify(x));
function fixture(state) {
  const pages = {}, notices = [], commits = [];
  const ctx = vm.createContext({window:{},document:{getElementById:()=>null},
    rtActs:{}, ZM:{page:(name,p)=>pages[name]=p,pages,cur:'simple',toast:s=>notices.push(s)}, commits});
  for(const name of ['route_presets.js','p_simple.js','p_vpn.js'])
    vm.runInContext(fs.readFileSync(path.join(__dirname,'../ui',name),'utf8'),ctx,{filename:name});
  vm.runInContext(`simpleRouteState=${JSON.stringify(state)};vpnBkState=${JSON.stringify(state)};simpleCommit=async next=>{commits.push(next);simpleRouteState=next;return false}`,ctx);
  return {ctx,pages,notices,commits,p:ctx.window.ZMRoutePresets,vpn:()=>plain(vm.runInContext('vpnBkState',ctx))};
}
const oldPath = 'C:\\Игры\\CS2.EXE';
test('moving by basename removes equivalent legacy full path from higher-priority VPN',()=>{
  const state={vpn:[{text:oldPath,on:true}],direct:[],zapret:[]};
  const {p}=fixture(state);
  assert.equal(p.findConflicts(['cs2.exe'],state,'direct').length,1);
  const next=plain(p.moveDomains(state,'direct',['cs2.exe']));
  assert.deepEqual(next,{vpn:[],direct:[{text:'cs2.exe',on:true}],zapret:[]});
  assert.equal(p.classifyTarget(oldPath).bundle,'cs2');
});
test('disabled process path stays disabled after basename move and serializes without stale rule',()=>{
  const state={vpn:[{text:oldPath,on:false}],direct:[],zapret:[]};
  const {p}=fixture(state);
  const result=plain(p.serializeBuckets(p.moveDomains(state,'direct',['CS2.exe'])));
  assert.deepEqual(result,{buckets:{vpn:'',direct:'cs2.exe',zapret:''},off:{vpn:'',direct:'cs2.exe',zapret:''}});
});
test('explicit simple move removes process aliases in other lanes',async()=>{
  const state={vpn:[{text:oldPath,on:true}],direct:[{text:'cs2.exe',on:false}],zapret:[]};
  const f=fixture(state);await f.pages.simple.moveEntry('direct',0,'vpn');
  assert.deepEqual(plain(f.commits[0]),{vpn:[{text:'cs2.exe',on:false}],direct:[],zapret:[]});
});
test('simple direct move cannot add a process to unsupported Zapret lane',async()=>{
  const f=fixture({vpn:[{text:oldPath,on:true}],direct:[],zapret:[]});
  await f.pages.simple.moveEntry('vpn',0,'zapret');assert.equal(f.commits.length,0);assert.equal(f.notices.length,1);
});
test('advanced drag removes aliases and preserves explicit selected state',()=>{
  const f=fixture({vpn:[{text:oldPath,on:true}],direct:[{text:'cs2.exe',on:false}],zapret:[]});
  f.pages.vpn.placeEntry('direct',0,'vpn',0);assert.deepEqual(f.vpn(),{vpn:[{text:'cs2.exe',on:false}],direct:[],zapret:[]});
});
test('advanced picker recognizes full-path alias and does not leave duplicate process',()=>{
  const f=fixture({vpn:[{text:oldPath,on:true}],direct:[],zapret:[]});
  f.pages.vpn.act.vpnAppToggle.call(f.pages.vpn,{dataset:{bucket:'vpn',exe:'cs2.exe'}});
  assert.deepEqual(f.vpn(),{vpn:[],direct:[],zapret:[]});
});
test('advanced picker cannot add process into Zapret lane',()=>{
  const f=fixture({vpn:[],direct:[],zapret:[]});
  f.pages.vpn.act.vpnAppToggle.call(f.pages.vpn,{dataset:{bucket:'zapret',exe:'cs2.exe'}});
  assert.deepEqual(f.vpn(),{vpn:[],direct:[],zapret:[]});assert.equal(f.notices.length,1);
});
test('legacy mixed off aliases show effective active state; explicit toggle disables all',()=>{
  const {p}=fixture({vpn:[],direct:[],zapret:[]});
  const state=p.parseBuckets({vpn:oldPath+'\ncs2.exe\nexample.net'},{vpn:'CS2.exe'});
  assert.deepEqual(plain(state.vpn),[{text:oldPath,on:true},{text:'example.net',on:true}]);
  state.vpn[0].on=false;
  assert.equal(p.serializeBuckets(state).off.vpn,oldPath);
});
test('ordinary domain drag ordering and enabled states remain intact',()=>{
  const {p}=fixture({vpn:[],direct:[],zapret:[]});
  const before={vpn:[{text:'a.example',on:false},{text:'b.example',on:true}],direct:[{text:'c.example',on:true}],zapret:[]};
  assert.deepEqual(plain(p.placeEntry(before,'vpn',0,'vpn',1,true)).vpn,[before.vpn[1],before.vpn[0]]);
  assert.deepEqual(plain(p.placeEntry(before,'vpn',0,'direct',0,true)).direct,[before.direct[0],before.vpn[0]]);
});

test('quoted full paths retain legacy exact off-state and move by basename',()=>{
  const {p}=fixture({vpn:[],direct:[],zapret:[]});
  const quoted='"'+oldPath+'"';
  const state=p.parseBuckets({vpn:quoted+'\ncs2.exe'},{vpn:quoted});
  assert.deepEqual(plain(state.vpn),[{text:quoted,on:true}]);
  const moved=p.moveDomains(state,'direct',['CS2.exe']);
  assert.deepEqual(plain(moved),{vpn:[],direct:[{text:'cs2.exe',on:true}],zapret:[]});
  const f=fixture({vpn:[{text:quoted,on:true}],direct:[],zapret:[]});
  f.pages.vpn.placeEntry('vpn',0,'zapret',null);assert.equal(f.notices.length,1);
});
