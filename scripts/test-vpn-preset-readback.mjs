import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import vm from 'node:vm';
const js=await readFile(new URL('../internal/web/ui/route_lists.js',import.meta.url),'utf8');
const fields=['vpn','direct','zapret'];
const blank=()=>Object.fromEntries(fields.map(k=>[k,'']));
const saved=(vpn='',off='')=>({buckets:{...blank(),vpn},buckets_off:{...blank(),vpn:off}});
const old=saved('existing.test','existing.test');
const next=saved('existing.test\nadded.test','existing.test');
const signature=st=>st && fields.every(k=>typeof st.buckets?.[k]==='string'&&typeof st.buckets_off?.[k]==='string')?
 JSON.stringify(fields.flatMap(k=>[st.buckets[k],st.buckets_off[k]])):null;

for(const kind of ['confirmed','rejected','malformed','newer-draft','navigated','ambiguous','success','no-op']){
 const writes=[],reads=[],toasts=[],paint=[],progress=[];
 const onDisk=kind==='rejected'?old:kind==='malformed'?{buckets:next.buckets,buckets_off:{}}:next;
 const page={act:{},st:kind==='no-op'?next:old,paintStatus(st){this.st=st;paint.push(st);}};
 const zm={cur:'vpn',navigationEpoch:1,pages:{vpn:page,simple:{act:{}}},
 beginActionProgress(){return {set(t){progress.push(t)},end(){}}},
 toast(message,level){toasts.push([message,level])},
 async api(method){reads.push(method);if(kind==='newer-draft'){vm.runInContext("vpnBkState=newer;vpnBkDirty=true",ctx);}return onDisk;},
 async call(method,payload,opts){writes.push([method,payload]);if(kind==='success')return {job:'routing'};
  if(kind==='navigated'){zm.cur='appearance';zm.navigationEpoch++;}
  if(kind==='ambiguous')return null;
  if((await opts.onFailure?.({failed:true,error:'DNS fixture error'}))===true)return {job:'routing',recovered:true};
  zm.toast('DNS fixture error','err');return null;},
 async refresh(){progress.push('refresh');}
 };
 const ctx=vm.createContext({ZM:zm,document:{addEventListener(){}},localStorage:{getItem(){return null}},vpnBkState:old,vpnBkDirty:true,newer:saved('newer.test'),
   ZMRoutePresets:{serializeBuckets:st=>({buckets:st.buckets,off:st.buckets_off})},vpnBucketsKey:p=>signature({buckets:p.buckets,buckets_off:p.off}),
   vpnBucketsStatusKey:signature,vpnBkPayload:()=>({buckets:ctx.vpnBkState.buckets,off:ctx.vpnBkState.buckets_off}),next});
 vm.runInContext(js,ctx);
 const result=await vm.runInContext('saveSharedRouteState(next,"fixture")',ctx);
 assert.equal(writes.length,1,kind+': no mutation replay');
 assert.equal(result,kind==='success',kind+': not applied unless successful job');
 if(['confirmed','ambiguous','newer-draft'].includes(kind)){
  assert.deepEqual(reads,['vpn_status'],kind+': one read-only verification');
  assert.equal(paint[0]?.buckets.vpn,next.buckets.vpn,kind+': live status adopted without reload');
  assert.ok(toasts.some(([message])=>/Правила сохранены/.test(message)),kind+': storage acknowledged');
  if(kind==='confirmed')assert.ok(toasts.some(([message])=>/DNS fixture error/.test(message)),kind+': terminal error preserved');
 }
 if(kind==='newer-draft'){assert.equal(ctx.vpnBkDirty,true);assert.equal(ctx.vpnBkState.buckets.vpn,'newer.test');}
 if(kind==='confirmed')assert.equal(ctx.vpnBkDirty,false);
 if(['rejected','malformed','navigated','no-op'].includes(kind)){
  assert.equal(paint.length,0,kind+': do not paint unverified rules');
  assert.equal(toasts.some(([message])=>/Правила сохранены/.test(message)),false);
 }
 if(kind==='navigated'||kind==='no-op')assert.deepEqual(reads,[]);
}
console.log('PASS 8 preset write/readback cases: applied, saved-only DNS error, uncertain, mismatch, malformed, no-op, later draft and navigation');
