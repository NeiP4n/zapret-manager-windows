import { createRequire } from 'node:module';
import { readFile, mkdir } from 'node:fs/promises';
import { resolve } from 'node:path';
import { pathToFileURL } from 'node:url';
import assert from 'node:assert/strict';
const { chromium } = createRequire(import.meta.url)(process.env.PLAYWRIGHT_CORE || 'playwright-core');
const existing = await readFile(new URL('./test-console-split-actions-browser.mjs', import.meta.url), 'utf8');
const fixture = existing.slice(existing.indexOf('function fixture()'), existing.indexOf('const dir = await mkdtemp')).trim();
assert(fixture.startsWith('function fixture()') && fixture.endsWith('}'));
function astraFixture() {
  const prior = window.fetch;
  const live = window.astraBrowserFixture === true;
  window.__pathState = { available:true, installed:false, in_path:false };
  window.__pathRequests = [];
  window.calls = [];
  window.scenario = 'success';
  let state;
  let desktop = {settings:{},running:false,installed:true,vpn:true};
  window.desktopCalls = [];
  const reply = data => new Response(JSON.stringify(data), {status:200, headers:{'Content-Type':'application/json'}});
  window.fetch = async (url, opts) => {
    const cmd = String(url).split('/').pop();
    const args = JSON.parse(opts?.body || '{}');
    if (cmd === 'astra_desktop_status') return reply(desktop);
    if (cmd === 'astra_desktop_set') {
      window.desktopCalls.push(args);
      desktop = args.scope === 'off' ? {settings:{},running:false} :
        {settings:{scope:args.scope,apps:args.apps.split('\n'),tcp_only:args.tcp_only,solo:args.solo,udp:args.udp,quic_vpn:args.quic_vpn},running:true,programs:['app.exe'],exit:args.solo?'DIRECT':'VPN',vpn:!args.solo||args.quic_vpn,
          metrics:{active:1,opened:3,fragmented:2,sent:200,received:10000,failed:0,udp_sent:40,udp_received:39,udp_active:1,udp_opened:2}};
      return reply({ok:true});
    }
    if (cmd === 'system_status') return reply({ ...(await (await prior(url,opts)).json()), astra_revision:'2026.12.19' });
    if (['astra_check','jobs_cancel','console_cli_install','console_path_install'].includes(cmd)) window.calls.push({cmd,args});
    if (live && window.scenario === 'success' && ['astra_check','log_tail','job_status'].includes(cmd)) {
      return window.sendDiagnostic(url, opts);
    }
    if (cmd === 'astra_check') {
      state = { exists:true, running:window.scenario === 'cancel', failed:window.scenario === 'failure', job:cmd };
      if (state.failed) state.error = 'Тестовый отказ TLS';
      return reply({job:cmd});
    }
    if (cmd === 'jobs_cancel') {
      state = {...state,running:false,failed:true,error:'Проверка ASTRA отменена.'};
      return reply({ok:true});
    }
    if (cmd === 'job_status' && args.job === 'astra_check') return reply(state);
    if (cmd === 'log_tail' && args.job === 'astra_check') return reply({lines:args.from ? [] : ['==> ASTRA'],state});
    return prior(url,opts);
  };
}
const browser = await chromium.launch({headless:true, executablePath:process.env.CHROMIUM, args:['--disable-background-networking']});
const errors = [];
try {
  const page = await browser.newPage({ viewport:{width:1366,height:850}, reducedMotion:'reduce' });
  page.setDefaultTimeout(5000);
  const origin = process.env.ZM_BROWSER_TEST_ORIGIN;
  if (origin) assert(/^http:\/\/127\.0\.0\.1:\d+$/.test(origin));
  await page.route(/^https?:/, route => origin && new URL(route.request().url()).origin === origin ? route.continue() : route.abort());
  page.on('pageerror', e => errors.push(e.message));
  await page.addInitScript({content:'window.__ZM_TEST_CLI_UNLOCKED=true;window.sendDiagnostic=window.fetch.bind(window);window.astraBrowserFixture='+Boolean(origin)+';('+fixture+')();('+astraFixture.toString()+')();'});
  await page.goto(origin || pathToFileURL(resolve('internal/web/ui/index.html')).href,{waitUntil:'networkidle'});
  await page.waitForFunction(()=>typeof ZM!=='undefined' && !!ZM.cur);
  await page.evaluate(async () => {clearInterval(ZM.timer); ZM.uiMode='advanced'; ZM.nav(); await ZM.go('system');});
  await page.waitForSelector('#astra-use',{state:'attached'});

  const card = page.locator('.zm-card').filter({has:page.locator('#astra-use')});
  const toggle = page.locator('#astra-use');
  assert(await toggle.isChecked());
  assert.match(await card.textContent(), /2026\.12\.19/);
  const check = page.getByRole('button',{name:'Проверить ASTRA'});
  const close = page.locator('#modal [data-x=close]');
  const dir = process.argv[2];
  if (dir) await mkdir(dir,{recursive:true});
  for (const [scenario,text] of [['success','проверка пройдена'],['failure','Тестовый отказ TLS'],['cancel','Проверка ASTRA отменена.']]) {
    await page.evaluate(s=>window.scenario=s,scenario);
    await check.click();
    if (scenario==='cancel') await page.locator('#modal [data-x=cancel]').click();
    await page.waitForFunction(t=>document.getElementById('astra-check-result').textContent.includes(t),text);
    await page.waitForFunction(()=>document.querySelector('#modal [data-x=close]')?.textContent==='Закрыть');
    if (origin && scenario==='success') assert.match(await page.locator('#jlog').textContent(),/сертификат подтверждены/);
    await close.click();
    assert(await check.isEnabled());
    if (dir && scenario==='success') await card.screenshot({path:resolve(dir,'astra-card.png')});
    console.log('PASS',scenario);
  }
  await page.locator('#astra-use + i').click();
  assert.equal(await toggle.isChecked(),false);
  await page.locator('[data-act=consoleCLIInstall]').click();
  await page.getByRole('button',{name:'Установить',exact:true}).click();
  await page.waitForFunction(()=>window.__pathRequests.length===1);
  const calls=await page.evaluate(()=>window.calls);
  assert.deepEqual(calls,[
    ...Array.from({length:3},()=>({cmd:'astra_check',args:{}})),
    {cmd:'jobs_cancel',args:{job:'astra_check'}},
    {cmd:'console_cli_install',args:{confirm:true,astra:false,scope:'machine'}}
  ]);
  console.log('PASS explicit standard HTTPS, no other installation actions');
  for (const [width,mode] of [[1366,'advanced'],[860,'simple'],[390,'simple']]) {
    await page.setViewportSize({width,height:850});
    await page.evaluate(async ui=>{ZM.uiMode=ui; ZM.nav(); await ZM.go('system');},mode);
    await check.waitFor({state:'visible'});
    assert.equal(await toggle.isChecked(),false);
    assert(await card.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
    if (dir) await card.screenshot({path:resolve(dir,'astra-'+width+'.png')});
    console.log('PASS',width,mode);
  }
  const traffic = page.locator('.astra-traffic');
  const beta = traffic.locator('h3 .astra-beta');
  assert.equal(await beta.innerText(), 'BETA');
  assert(await beta.isVisible());
  await page.locator('[data-act=astraList]').click();
  await page.locator('#astra-program + button').click();
  await page.getByRole('option',{name:'app.exe',exact:true}).click();
  assert.equal(await page.inputValue('#astra-apps'),'app.exe');
  await page.locator('#astra-tcp + i').click();
  await page.locator('[data-act=astraApply]').click();
  await page.locator('#modal [data-x=no]').click();
  assert.equal(await page.evaluate(()=>window.desktopCalls.length),0);
  await page.locator('[data-act=astraApply]').click();
  await page.locator('#modal [data-x=yes]').click();
  await page.locator('[data-act=astraOff]').waitFor();
  assert.match(await traffic.textContent(),/Выход через VPN/);
  assert.match(await traffic.textContent(),/Сейчас через ASTRA · app\.exe/);
  await page.locator('[data-act=astraRefresh]').click();
  for (const width of [390,860,1366]) {
    await page.setViewportSize({width,height:900});
    assert(await traffic.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
    assert(await beta.isVisible());
    if (dir) await traffic.screenshot({path:resolve(dir,'desktop-'+width+'.png')});
  }
  await page.locator('#astra-scope + button').click();
  await page.getByRole('option',{name:'Все приложения',exact:true}).click();
  assert(await page.locator('#astra-programs').isHidden());
  await page.locator('#astra-scope + button').click();
  await page.getByRole('option',{name:'Только ASTRA · весь ПК'}).click();
  assert(await page.locator('#astra-solo-info').isVisible());
  assert(await page.locator('#astra-udp').isChecked());
  await page.locator('#astra-tcp + i').click();
  await page.locator('[data-act=astraApply]').click();
  assert.match(await page.locator('#modal').textContent(),/без VPN и Zapret/);
  await page.locator('#modal [data-x=yes]').click();
  await page.locator('#astra-state').getByText('Без VPN и Zapret',{exact:true}).waitFor();
  assert.match(await traffic.textContent(),/40 \/ 39 пакетов/);
  for (const width of [390,860,1366]) {
    await page.setViewportSize({width,height:950});
    assert(await traffic.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
    if (dir) await traffic.screenshot({path:resolve(dir,'standalone-'+width+'.png')});
  }
  await page.locator('#astra-tcp + i').click();
  await page.locator('#astra-scope + button').click();
  await page.getByRole('option',{name:'ASTRA + VPN для UDP 443'}).click();
  assert(await page.locator('#astra-options').isHidden());
  assert(await page.locator('#astra-quic-info').isVisible());
  await page.locator('[data-act=astraApply]').click();
  assert.match(await page.locator('#modal').textContent(),/UDP 443 через ASTRA и VPN/);
  await page.locator('#modal [data-x=yes]').click();
  await page.locator('#astra-state').getByText('TCP напрямую · UDP 443 через VPN').waitFor();
  assert.equal(await page.inputValue('#astra-scope'),'quic');
  for (const width of [390,860,1366]) {
    await page.setViewportSize({width,height:950});
    assert(await traffic.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
    if (dir) await traffic.screenshot({path:resolve(dir,'quic-'+width+'.png')});
  }
  await page.locator('[data-act=astraOff]').click();
  await page.locator('#modal [data-x=yes]').click();
  await page.locator('[data-act=astraOff]').waitFor({state:'detached'});
  assert.deepEqual(await page.evaluate(()=>window.desktopCalls),[
    {scope:'apps',apps:'app.exe',tcp_only:true,udp:false,solo:false,confirm:true},
    {scope:'all',apps:'',tcp_only:false,udp:true,solo:true,confirm:true},
    {scope:'all',apps:'',tcp_only:false,udp:true,solo:true,quic_vpn:true,confirm:true},
    {scope:'off',apps:'',tcp_only:false,udp:false,solo:false,confirm:true}
  ]);
  console.log('PASS desktop selection, cancellation, confirmation, metrics, rollback and layout');
  assert.deepEqual(errors,[]);
} finally { await browser.close(); }
