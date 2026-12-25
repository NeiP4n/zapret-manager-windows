const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const test = require('node:test');
const settle = () => new Promise(resolve => setImmediate(resolve));
function fixture() {
  let progressNode; const progressText={textContent:''};
  const document={getElementById:id=>id==='zm-action-progress'?progressNode:null,createElement:()=>({hidden:false,setAttribute(){},querySelector:()=>progressText}),body:{append:node=>{progressNode=node;}}};
  const ctx=vm.createContext({ZMTheme:{initial:'dark',server:'dark'},document,setTimeout:()=>1,clearTimeout(){}});
  for(const f of ['core.js','p_net.js'])vm.runInContext(fs.readFileSync(path.join(process.env.AWG_UI_ROOT||path.join(__dirname,'../ui'),f),'utf8'),ctx,{filename:f});
  const zm=vm.runInContext('ZM',ctx), messages=[], calls=[], dialogs=[], watchers=[];
  let finish, refreshed=0;
  zm.cur='awg';zm.navigationEpoch=1;
  zm.api=async(cmd,args)=>{calls.push({cmd,args});return {job:'awg_tunnel'};};
  // Main separates the visual dialog from authoritative job completion.
  zm.queuedJobDialog=(...args)=>{dialogs.push(args);return Promise.resolve();};
  zm.watchJobStatus=(...args)=>{watchers.push(args);return new Promise(resolve=>{finish=resolve;});};
  zm.toast=(message,kind)=>messages.push({message,kind});
  zm.pollDash=async()=>{};zm.refresh=()=>refreshed++;
  const button={dataset:{n:'qa',a:'start'},disabled:false,closest:()=>null};
  return {zm,button,calls,dialogs,watchers,messages,end:state=>finish(state),refreshes:()=>refreshed,progressHidden:()=>progressNode?.hidden};
}
for(const action of ['start','stop'])test(`AWG ${action} waits for terminal job and does not announce success on failure`,async()=>{
  const x=fixture();x.button.dataset.a=action;x.zm.pages.awg.act.tun(x.button);await settle();
  assert.equal(x.calls[0].cmd,'awg_tunnel');assert.equal(x.calls[0].args.action,action);
  assert.equal(x.button.disabled,true);assert.equal(x.dialogs[0][0],'awg_tunnel');assert.equal(x.dialogs[0][2],'auto');assert.equal(x.watchers[0][0],'awg_tunnel');assert.equal(x.progressHidden(),false);assert.equal(x.messages.length,0);
  x.end({exists:true,running:false,failed:true,error:'fake SCM error'});await settle();
  assert.equal(x.messages.length,1);assert.equal(x.messages[0].message,'fake SCM error');assert.equal(x.messages[0].kind,'err');
  assert.equal(x.button.disabled,false);assert.equal(x.progressHidden(),true);assert.equal(x.refreshes(),0);
});
test('AWG successful job does not re-render a page the user left',async()=>{
  const x=fixture();x.zm.pages.awg.act.tun(x.button);await settle();assert.equal(x.button.disabled,true);
  x.zm.cur='dash';x.zm.navigationEpoch++;x.end({exists:true,running:false,failed:false});await settle();
  assert.equal(x.button.disabled,false);assert.equal(x.progressHidden(),true);assert.equal(x.refreshes(),0);assert.equal(x.messages.length,0);
});
