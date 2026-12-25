import test from 'node:test';
import assert from 'node:assert/strict';
import {createDiagnosticRunner} from './browser-diagnostic-runner.mjs';

test('strict mode preserves the first failed hard assertion',async()=>{
  const runner=createDiagnosticRunner({log:()=>{}});
  const failure=Error('guide missing');
  await assert.rejects(runner.run('guide',()=>{throw failure;}),error=>error===failure);
});

test('diagnostic collects hard and visual failures, executes later gates, and rejects',async()=>{
  const lines=[],seen=[];
  const runner=createDiagnosticRunner({collect:true,log:m=>lines.push(m)});
  const run=async(label,ok)=>runner.run(label,async()=>{
    seen.push(label);
    assert.ok(ok,label+' raw failure');
  });
  assert.equal((await run('guide 320',false)).ok,false);
  assert.equal((await run('guide 768',true)).ok,true);
  assert.equal((await run('installed matrix',true)).ok,true);
  assert.equal((await run('visual suite',false)).ok,false);
  assert.deepEqual(seen,['guide 320','guide 768','installed matrix','visual suite']);
  assert.equal(lines.length,2);
  assert.throws(()=>runner.finish(),/guide 320.*raw failure[\s\S]*visual suite.*raw failure/);
});

test('diagnostic all-green finishes successfully',async()=>{
  const runner=createDiagnosticRunner({collect:true,log:()=>{}});
  assert.deepEqual(await runner.run('gate',()=>42),{ok:true,value:42});
  assert.doesNotThrow(()=>runner.finish());
});
