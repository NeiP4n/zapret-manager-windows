const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const test = require('node:test');
const source = name => fs.readFileSync(path.join(__dirname, '../ui', name), 'utf8');
function deferred() {
  let resolve, reject;
  const promise = new Promise((a,b) => { resolve=a; reject=b; });
  return { promise, resolve, reject };
}
function fixture() {
  const cl = { toggle(){}, add(){}, remove(){}, contains(){return false;} };
  const mk = () => ({ classList:cl, dataset:{}, innerHTML:'', textContent:'', setAttribute(){}, contains(){return false;}, querySelector(){return null;} });
  const elements = {page:mk(), side:mk(), burger:mk(), title:mk(), topJobs:mk(), ver:mk()};
  const mkProgress = () => {
    const label = mk();
    const live = mk();
    live.querySelector = selector => selector === '.zm-action-progress-label' ? label : null;
    return live;
  };
  const messages = [];
  const ctx = vm.createContext({
    document:{hidden:false,body:{classList:cl,append(node){elements[node.id]=node;}},createElement:mkProgress,getElementById:id=>elements[id]||null,querySelectorAll:()=>[]},
    window:{scrollY:0,scrollTo(){}},
    ZMTheme:{initial:'dark',server:'dark',valid:t=>['dark','light','auto'].includes(t),paint(){}},
    ZMAppIcon:{choices:()=>'',apply(){}},
    setTimeout:()=>1,clearTimeout(){},
  });
  for (const f of ['core.js','p_net.js','p_appearance.js']) vm.runInContext(source(f),ctx,{filename:f});
  const zm = vm.runInContext('ZM',ctx);
  zm.nav=()=>{}; zm.toast=(message)=>messages.push(message); zm.applyTheme=()=>{}; zm.applyPalette=()=>{}; zm.selfChecked=true;
  return {zm,ctx,elements,messages};
}

test('old render rejection cannot replace a different page', async()=>{
  const {zm,elements}=fixture();const old=deferred();
  let mounts=0;
  zm.page('a',{title:'A',render:()=>old.promise,mounted(){mounts++;}});
  zm.page('b',{title:'B',render:async()=>'B current'});
  const first=zm.go('a');await zm.go('b');old.reject(Error('old error'));await first;
  assert.equal(zm.cur,'b');assert.equal(elements.page.innerHTML,'B current');assert.equal(mounts,0);
});
test('A-B-A ignores stale success and stale error; only current render mounts',async()=>{
  for(const reject of [false,true]){
    const {zm,elements}=fixture();const a=deferred(),b=deferred();let count=0,mounts=0;
    zm.page('a',{title:'A',render:()=>++count===1?a.promise:b.promise,mounted(){mounts++;}});
    zm.page('b',{title:'B',render:async()=>'B'});
    const first=zm.go('a');await zm.go('b');const last=zm.go('a');
    b.resolve('new snapshot');await last;
    if(reject)a.reject(Error('old error'));else a.resolve('old snapshot');
    await first;assert.equal(elements.page.innerHTML,'new snapshot');assert.equal(mounts,1);
  }
});
test('overlapping renders of the same visit commit only the newest result',async()=>{
  const {zm,elements}=fixture();const a=deferred(),b=deferred();let count=0;
  zm.page('a',{title:'A',render:()=>++count===1?a.promise:b.promise});zm.cur='a';
  const first=zm.render(),last=zm.render();b.resolve('fresh');await last;a.resolve('stale');await first;
  assert.equal(elements.page.innerHTML,'fresh');
});
test('late auth response cannot replace a new page',async()=>{
  const {zm,ctx,elements}=fixture();const auth=deferred();
  ctx.fetch=()=>auth.promise;
  zm.page('a',{title:'A',render:()=>zm.api('read')});
  zm.page('b',{title:'B',render:async()=>'B'});
  const first=zm.go('a');await zm.go('b');
  auth.resolve({json:async()=>({auth:'1',error:'denied'})});await first;
  assert.equal(elements.page.innerHTML,'B');
});
test('DoH save completion does not redraw Hosts or remove an unsaved editor',async()=>{
  const {zm,elements}=fixture();const action=deferred();
  const orig=zm.call.bind(zm);let op,refreshes=0;
  zm.call=(...args)=>(op=orig(...args));
  const refresh=zm.refresh.bind(zm);zm.refresh=()=>{refreshes++;return refresh();};
  zm.api=async(cmd)=>cmd==='hosts_status'?{items:[],path:'hosts',size:0,lines:0}:cmd==='hosts_file_get'?{content:'original hosts'}:action.promise;
  zm.cur='doh';elements.boot={value:'1.1.1.1'};zm.pages.doh.act.boot();
  await zm.go('hosts');
  const editor={innerHTML:''};elements.hed=editor;await zm.pages.hosts.act.edit();
  assert.match(editor.innerHTML,/original hosts/);editor.innerHTML='UNSAVED HOSTS TEXT';
  action.resolve({ok:true});await op;
  assert.equal(refreshes,0);assert.equal(editor.innerHTML,'UNSAVED HOSTS TEXT');
});
test('operations refresh same visit, but not a later visit or a different page (including jobs)',async()=>{
  for(const job of [false,true]){
    for(const navigate of ['none','other','return']){
      const {zm}=fixture();const d=deferred();let refreshes=0;
      zm.page('a',{title:'A',render:async()=>'A'});
      zm.page('b',{title:'B',render:async()=>'B'});
      zm.refresh=async()=>{refreshes++;};zm.pollDash=async()=>{};
      zm.api=async()=>job?{job:'mock'}:d.promise;zm.watchJobStatus=()=>d.promise;zm.queuedJobDialog=()=>new Promise(()=>{});
      await zm.go('a');const pending=zm.call('mock',{});
      if(navigate!=='none')await zm.go('b');
      if(navigate==='return')await zm.go('a');
      d.resolve(job?{failed:false}:{ok:true});await pending;
      assert.equal(refreshes,navigate==='none'?1:0,job+' '+navigate);
    }
  }
});
test('appearance job conflict updates status, not an unrelated form',()=>{
  const {zm,elements}=fixture();let refreshes=0;zm.refresh=()=>{refreshes++;};
  zm.pollDash=async()=>{};zm.cur='hosts';elements.page.innerHTML='draft';
  zm.processAppearanceJobConflict('appearance',{conflict:{revision:'2',theme:'dark',palette:{}}});
  assert.equal(refreshes,0);assert.equal(elements.page.innerHTML,'draft');
});

function appearanceFixture() {
  const f=fixture(), {zm,ctx,elements}=f;
  let backend={revision:'1',theme:'dark',palette:{accent:'#111111',radius:14}};
  const writes=[];
  const status=()=>({sys:{version:'test'},ui_mode:'advanced',theme:backend.theme,theme_palette:backend.palette,appearance_revision:backend.revision});
  let responseGate=null;
  ctx.fetch=async(url,opts)=>{
    const cmd=url.split('/').pop();
    if(cmd==='status')return {json:async()=>status()};
    if(cmd==='style_preset_list')return {json:async()=>({items:[],appearance:backend})};
    assert.equal(cmd,'ui_appearance_set');
    const sent=JSON.parse(opts.body);writes.push(sent);
    if(sent.expectedRevision!==backend.revision)return {json:async()=>({error:'conflict',conflict:backend})};
    backend={revision:String(BigInt(backend.revision)+1n),theme:sent.theme,palette:sent.palette};
    if(responseGate){const g=responseGate;responseGate=null;await g.promise;}
    return {json:async()=>({appearance:backend})};
  };
  return {...f,writes,get backend(){return backend;},external(patch){backend={...backend,revision:String(BigInt(backend.revision)+1n),palette:{...backend.palette,...patch}};},
    holdResponse(){responseGate=deferred();return responseGate;},
    async open(){await zm.pollDash();await zm.go('appearance');elements.appearanceRadius={value:'14'};},
    editRadius(n){elements.appearanceRadius.value=String(n);zm.pages.appearance.preview(true);},
    save(){return zm.pages.appearance.act.save.call(zm.pages.appearance,false);},
    get draft(){return vm.runInContext('JSON.parse(JSON.stringify(appearanceDraft))',ctx);},
    get base(){return vm.runInContext('appearanceBaseRevision',ctx);},
    get dirty(){return vm.runInContext('appearanceDirty',ctx);}
  };
}
test('dirty appearance draft keeps original revision after poll and rejects conflict; reload is explicit',async()=>{
  const f=appearanceFixture();await f.open();f.editRadius(18);
  f.external({accent:'#222222'});await f.zm.pollDash();
  assert.equal(f.zm.appearanceRevision,'2');assert.equal(f.base,'1');assert.equal(f.draft.accent,'#111111');
  await f.save();assert.equal(f.writes[0].expectedRevision,'1');assert.equal(f.backend.palette.accent,'#222222');assert.equal(f.dirty,true);
  await f.save();assert.equal(f.writes[1].expectedRevision,'1');assert.equal(f.backend.revision,'2');
  f.zm.confirm=async()=>false;await f.zm.pages.appearance.act.reloadSaved.call(f.zm.pages.appearance);assert.equal(f.dirty,true);
  f.zm.confirm=async()=>true;await f.zm.pages.appearance.act.reloadSaved.call(f.zm.pages.appearance);
  assert.equal(f.dirty,false);assert.equal(f.base,'2');assert.equal(f.draft.accent,'#222222');
  f.editRadius(20);await f.save();assert.equal(f.backend.palette.accent,'#222222');assert.equal(f.backend.palette.radius,20);
});
test('clean form adopts a full snapshot before the next edit; own consecutive saves advance base',async()=>{
  const f=appearanceFixture();await f.open();f.external({accent:'#333333'});await f.zm.pollDash();
  assert.equal(f.base,'2');assert.equal(f.draft.accent,'#333333');
  f.editRadius(18);await f.save();f.editRadius(20);await f.save();
  assert.deepEqual(f.writes.map(w=>w.expectedRevision),['2','3']);
  assert.equal(f.backend.palette.accent,'#333333');assert.equal(f.backend.palette.radius,20);
});
test('edit during save keeps own commit revision, not a later client snapshot',async()=>{
  const f=appearanceFixture();await f.open();f.editRadius(18);
  const gate=f.holdResponse(),pending=f.save();
  // mock fetch commits synchronously before waiting for its response.
  assert.equal(f.backend.revision,'2');
  f.editRadius(20);f.external({accent:'#444444'});gate.resolve();await pending;
  assert.equal(f.base,'2');assert.equal(f.zm.appearanceRevision,'3');assert.equal(f.dirty,true);
  await f.save();assert.equal(f.writes[1].expectedRevision,'2');assert.equal(f.backend.palette.accent,'#444444');
});
