const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const test = require('node:test');
const source = name => fs.readFileSync(path.join(__dirname, '../ui', name), 'utf8');

function fixture() {
  const classes = new Set(), attrs = new Map(), elements = {};
  const root = {
    classList: { toggle(k, on) { on ? classes.add(k) : classes.delete(k); } },
    getAttribute: k => attrs.get(k) || null,
    setAttribute: (k,v) => attrs.set(k,v),
    removeAttribute: k => attrs.delete(k),
  };
  const ctx = vm.createContext({
    document: { documentElement: root, getElementById: k => elements[k] || null, querySelectorAll: () => [] },
    window: {}, localStorage: {setItem(){}}, setTimeout: () => 1, clearTimeout(){},
    ZMAppIcon: {choices:()=>''}, esc: s=>String(s), card: (name, html)=>html,
    field: (name, html)=>html, btn: ()=>'', badge: ()=>'',
  });
  vm.runInContext(source('theme.js'), ctx);
  const theme = vm.runInContext('ZMTheme',ctx);
  let snapshot = {revision:'3',theme:'dark',palette:{compact:true,media:'png'}};
  const calls = [], messages = [];
  const zm = {
    cur:'appearance', pages:{}, navigationEpoch:1, appearanceSnapshot:snapshot, palette:snapshot.palette,
    appearanceRevision:'3', theme:'dark', serverTheme:'dark',
    page(id,p) {this.pages[id]=p;},
    applyPalette(p) { theme.applyCompact(p); },
    applyTheme(t) { theme.paint(t); },
    toast(message) {messages.push(message);},
    adoptAppearance(s) {this.appearanceSnapshot=s; this.appearanceRevision=s.revision;},
    confirm: async()=>true,
    async api(cmd,args) {
      if(cmd==='style_preset_list') return {items:[]};
      if(cmd==='status') return {appearance_revision:snapshot.revision,theme:snapshot.theme,theme_palette:snapshot.palette};
      assert.equal(cmd,'ui_appearance_set');
      calls.push(JSON.parse(JSON.stringify(args)));
      if(args.expectedRevision!==snapshot.revision) {
        const e=Error('conflict');e.conflict=snapshot;this.adoptAppearance(snapshot);throw e;
      }
      snapshot={revision:String(BigInt(snapshot.revision)+1n),theme:args.theme,palette:JSON.parse(JSON.stringify(args.palette))};
      this.adoptAppearance(snapshot);
      return {appearance:snapshot};
    },
  };
  ctx.ZM=zm;
  vm.runInContext(source('p_appearance.js'),ctx);
  const page=zm.pages.appearance;
  vm.runInContext('loadAppearanceDraft(ZM.appearanceSnapshot)',ctx);
  return {theme, classes, page, zm, calls, messages, elements, ctx,
    remote(s) {snapshot=s;zm.adoptAppearance(s);},
    draft() {return vm.runInContext('({revision:appearanceBaseRevision,dirty:appearanceDirty,theme:appearanceTheme,palette:appearanceDraft})',ctx);}};
}
function luminance(hex) {
  const values=[1,3,5].map(i=>parseInt(hex.slice(i,i+2),16)/255).map(v=>v<=0.04045?v/12.92:((v+0.055)/1.055)**2.4);
  return .2126*values[0]+.7152*values[1]+.0722*values[2];
}
function contrast(a,b) {const x=luminance(a),y=luminance(b);return (Math.max(x,y)+.05)/(Math.min(x,y)+.05);}
test('generated light/dark palettes have valid colors, safe contrast and supported options',()=>{
  const {theme}=fixture();
  let state=12345678, seen=new Set(), modes=new Set();
  const random=()=>{state=(Math.imul(state,1664525)+1013904223)>>>0;return state/2**32;};
  for(let i=0;i<1000;i++){
    const s=theme.randomAppearance({compact:true,media:'webm',media_opacity:55},random),p=s.palette;
    seen.add(p.accent);modes.add(s.theme);
    for(const k of ['background','panel','sidebar','text','muted','accent','border']) assert.match(p[k],/^#[0-9a-f]{6}$/);
    for(const k of ['background','panel','sidebar']) for(const fg of ['text','muted','accent']) assert.ok(contrast(p[k],p[fg])>=4.5,JSON.stringify({k,fg,p}));
    const rgb=[1,3,5].map(j=>parseInt(p.accent.slice(j,j+2),16)/255);
    const on=.2126*rgb[0]+.7152*rgb[1]+.0722*rgb[2]>.62?'#211e1b':'#fffaf4';
    assert.ok(contrast(p.accent,on)>=4.5,JSON.stringify({on,p}));
    assert.ok([8,12,16,20].includes(p.radius));
    assert.ok(['flat','glow','gradient'].includes(p.backdrop));
    assert.ok(['system','serif','mono'].includes(p.font));
    assert.ok(['left','right','top','bottom'].includes(p.sidebar_position));
    assert.equal(p.media,'webm');assert.equal(p.media_opacity,55);assert.equal(p.compact,true);
  }
  assert.equal(modes.size,2);assert.ok(seen.size>50);
});
test('compact class follows palette, old palettes default to normal',()=>{
  const {theme,classes}=fixture();
  theme.applyCompact({compact:true});assert.ok(classes.has('zm-compact'));
  theme.applyCompact({compact:false});assert.ok(!classes.has('zm-compact'));
  theme.applyCompact({compact:true});theme.applyCompact({});assert.ok(!classes.has('zm-compact'));
});
test('random style commits one concrete palette and keeps compact/media',async()=>{
  const f=fixture();
  await f.page.act.randomStyle.call(f.page);
  assert.equal(f.calls.length,1);assert.equal(f.calls[0].expectedRevision,'3');
  assert.equal(f.calls[0].palette.compact,true);assert.equal(f.calls[0].palette.media,'png');
  assert.equal(f.draft().dirty,false);assert.equal(f.draft().revision,'4');
  assert.ok(f.classes.has('zm-compact'));
  assert.equal(f.draft().palette.accent,f.calls[0].palette.accent);
  await f.page.render();assert.equal(f.draft().palette.accent,f.calls[0].palette.accent);
});
test('stale random draft cannot overwrite newer tab and reload accepts its compact state',async()=>{
  const f=fixture();
  f.remote({revision:'4',theme:'light',palette:{compact:false,accent:'#123456'}});
  await f.page.act.randomStyle.call(f.page);
  assert.equal(f.calls.length,1);assert.equal(f.calls[0].expectedRevision,'3');
  assert.equal(f.draft().revision,'3');assert.equal(f.draft().dirty,true);
  assert.equal(f.zm.appearanceSnapshot.palette.accent,'#123456');
  assert.ok(f.messages.some(s=>s.includes('другой вкладке')));
  await f.page.act.reloadSaved.call(f.page);
  assert.equal(f.draft().revision,'4');assert.equal(f.draft().dirty,false);
  assert.equal(f.draft().palette.compact,false);assert.ok(!f.classes.has('zm-compact'));
});
test('compact checkbox saves false without resetting other colors',async()=>{
  const f=fixture();f.elements['appearance-compact']={checked:false};
  f.page.preview(true);
  await f.page.act.save.call(f.page,false);
  assert.equal(f.calls[0].palette.compact,false);assert.equal(f.calls[0].palette.media,'png');
  assert.ok(!f.classes.has('zm-compact'));
});
