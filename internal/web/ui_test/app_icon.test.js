const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const test = require('node:test');
const src = fs.readFileSync(path.join(__dirname, '../ui/app_icon.js'), 'utf8');

function fixture(initial = 'classic') {
  const logo = { children: [], set textContent(value) { this.text = value; this.children = []; }, appendChild(child) { this.children.push(child); } };
  const favicon = { href: 'original-data-uri', getAttribute() { return this.href; }, setAttribute(key, value) { this[key] = value; } };
  const buttons = ['classic','blue','graphite'].map(icon => ({ dataset:{icon}, classList:{toggle(_,selected){this.selected=selected;}}, setAttribute(key,value){this[key]=value;} }));
  const root = { dataset:{appIcon:initial} };
  const startup = {};
  const calls = [];
  let saved = initial, fail = false, release;
  const context = vm.createContext({ document:{
    documentElement:root, getElementById:id=>id==='appLogo'?logo:id==='appFavicon'?favicon:id==='startup-icon'?startup:null, createElement:()=>({}), querySelectorAll:()=>buttons,
  }, ZM:{
    async call(cmd,args){calls.push([cmd,args.id]); if(fail)return null; saved=args.id; return {job:'app_icon'};},
    async api(cmd){calls.push([cmd]);return {app_icon:saved};}, toast(){},
  }});
  vm.runInContext(src,context);
  return {api:vm.runInContext('ZMAppIcon',context),root,logo,favicon,startup,buttons,calls,fail:()=>{fail=true;}};
}
test('saved alternate updates both surfaces; classic restores original',()=>{
  const f=fixture('blue');
  assert.equal(f.logo.children[0].src,'/app-icon/blue.png');
  assert.equal(f.favicon.href,'/app-icon/blue.png');
  assert.equal(f.startup.src,f.favicon.href);
  f.api.apply('graphite');
  assert.equal(f.logo.children[0].src,'/app-icon/graphite.png');
  assert.equal(f.favicon.href,'/app-icon/graphite.png');
  f.api.apply('classic');
  assert.equal(f.logo.children[0].src,'/app-icon/classic.png?accent=%23e99b80');
  assert.equal(f.favicon.href,f.logo.children[0].src);
  f.api.setPalette({accent:'#12ab34'},'dark');
  assert.equal(f.favicon.href,'/app-icon/classic.png?accent=%2312ab34');
});
test('selection uses API, reads committed choice and updates controls',async()=>{
  const f=fixture();
  assert.equal(await f.api.choose('blue'),true);
  assert.deepEqual(f.calls,[['app_icon_set','blue'],['app_icon_get']]);
  assert.equal(f.root.dataset.appIcon,'blue');
  assert.equal(f.buttons[1]['aria-pressed'],'true');
  assert.ok(f.buttons.every(b=>!b.disabled));
  assert.equal(await f.api.choose('../evil'),false);
  assert.equal(f.calls.length,2);
});
test('failed update keeps saved selection',async()=>{
  const f=fixture('graphite');f.fail();
  assert.equal(await f.api.choose('blue'),false);
  assert.equal(f.root.dataset.appIcon,'graphite');
  assert.equal(f.favicon.href,'/app-icon/graphite.png');
});
test('production UI is wired to selector and status',()=>{
  const read=name=>fs.readFileSync(path.join(__dirname,'../ui',name),'utf8');
  assert.match(read('index.html'),/app_icon\.js/);
  assert.match(read('enhancements.js'),/app_icon_custom_set/);
  assert.match(read('p_appearance.js'),/appIconSelect\(b\).*ZMAppIcon\.choose/);
  assert.match(read('core.js'),/ZMAppIcon\.apply\(this\.dash\.app_icon\)/);
});
