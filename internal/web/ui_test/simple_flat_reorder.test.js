const assert=require('node:assert/strict');
const fs=require('node:fs');
const path=require('node:path');
const vm=require('node:vm');
const test=require('node:test');
const copy=x=>JSON.parse(JSON.stringify(x));

function fixture(saved){
  const ctx=vm.createContext({window:{},ZM:{page(){}},esc:String,routeDisplayName:String,document:{},localStorage:{
    getItem:key=>key==='zm.simple-flat-order.v1'?JSON.stringify(saved):null,
    setItem(){throw Error('pure ordering must not save');}
  }});
  for(const name of ['route_presets.js','p_simple.js'])vm.runInContext(fs.readFileSync(path.join(__dirname,'../ui',name),'utf8'),ctx,{filename:name});
  return expr=>copy(vm.runInContext(expr,ctx));
}
test('flat storage validates scope, wrong bundle IDs and duplicate category IDs',()=>{
  const read=fixture(JSON.parse('{"categories":["unknown","video","video","social",9],"bundle:video":["vk","twitch","youtube","twitch"],"bad":["video"],"__proto__":["video"],"vpn":["video"]}'));
  const storage=read('simpleFlatOrder');
  assert.deepEqual(Object.keys(storage).sort(),['bundle:video','categories']);
  assert.deepEqual(storage.categories.slice(0,2),['video','social']);
  assert.equal(storage.categories.filter(x=>x==='video').length,1);
  assert.ok(!storage.categories.includes('unknown'));
  assert.deepEqual(storage['bundle:video'].slice(0,2),['twitch','youtube']);
  assert.ok(!storage['bundle:video'].includes('vk'));
});
test('flat swaps visible category endpoints without relocating hidden catalog IDs or writing storage',()=>{
  const read=fixture({});
  const old=read("simpleFlatOrderFor('categories')");
  const next=read("simpleFlatSwappedOrder('categories','social','messaging')");
  assert.equal(next[old.indexOf('social')],'messaging');
  assert.equal(next[old.indexOf('messaging')],'social');
  for(const [i,id] of old.entries())if(!['social','messaging'].includes(id))assert.equal(next[i],id);
  assert.deepEqual(read("simpleFlatOrderFor('categories')"),old);
});
test('bundle scopes are independent and invalid swaps reject without mutation',()=>{
  const read=fixture({'bundle:video':['twitch','youtube']});
  assert.deepEqual(read("simpleFlatOrderFor('bundle:video')").slice(0,2),['twitch','youtube']);
  assert.equal(read("simpleFlatOrderFor('bundle:social')")[0],'vk');
  assert.equal(read("simpleFlatSwappedOrder('bundle:video','youtube','vk')"),null);
  assert.equal(read("simpleFlatSwappedOrder('__proto__','video','social')"),null);
});
