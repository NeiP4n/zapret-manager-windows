// Resources is a standalone reference, not a page-guide dialog.
// Check the actual embedded HTML; never navigate any external link.
import assert from 'node:assert/strict';

export async function checkResources({evaluate,width,compact}) {
  const result=await evaluate(`(async()=>{
    const api=ZM.api,call=ZM.call,openWindow=window.open,fetcher=window.fetch;
    const calls=[];
    try{
      ZM.api=async(cmd)=>{calls.push('api:'+cmd);return {};};
      ZM.call=async(cmd)=>{calls.push('call:'+cmd);return null;};
      window.open=()=>{calls.push('window.open');return null;};
      window.fetch=async()=>{calls.push('fetch');return new Response('{}',{status:200});};
      ZM.uiMode='advanced';
      await ZM.go('resources');
      document.documentElement.classList.toggle('zm-compact',${JSON.stringify(compact)});
      await new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)));
      const page=document.getElementById('page');
      const groups=[...page.querySelectorAll('[data-resource-group]')];
      const links=[...page.querySelectorAll('a[href]')];
      const pageBox=page.getBoundingClientRect();
      const groupRects=groups.map(g=>g.getBoundingClientRect());
      const overlaps=groupRects.some((a,i)=>groupRects.slice(i+1).some(b=>Math.min(a.right,b.right)-Math.max(a.left,b.left)>1&&Math.min(a.bottom,b.bottom)-Math.max(a.top,b.top)>1));
      const visible=e=>e.getClientRects().length>0&&e.getBoundingClientRect().width>0&&getComputedStyle(e).visibility!=='hidden';
      const contains=(parent,child)=>{
        const a=parent.getBoundingClientRect(),b=child.getBoundingClientRect();
        return b.left>=a.left-1&&b.right<=a.right+1&&b.top>=a.top-1&&b.bottom<=a.bottom+1;
      };
      return {page:ZM.cur,viewport:innerWidth,compact:document.documentElement.classList.contains('zm-compact'),
        hiddenGuide:document.getElementById('guide-open').hidden,
        openGuide:document.getElementById('page-guide').open,
        current:document.getElementById('resourcesLink')?.getAttribute('aria-current'),
        intro:page.querySelector('.resources-intro')?.textContent,
        groups:groups.map(g=>({title:g.querySelector('h3')?.textContent,visible:visible(g),count:g.querySelectorAll('a').length,
          width:g.clientWidth,scroll:g.scrollWidth,// Vertical content may extend into the scrollable area; reject
          // off-screen horizontal overflow or unreachable bottom content.
          inside:(()=>{const b=g.getBoundingClientRect();return b.left>=pageBox.left-1&&b.right<=pageBox.right+1&&b.top>=pageBox.top-1&&b.bottom<=pageBox.top+page.scrollHeight+1&&b.bottom+scrollY<=document.documentElement.scrollHeight+1;})(),
          linksInside:[...g.querySelectorAll('a')].every(a=>visible(a)&&contains(g,a))})),
        links:links.map(a=>({href:a.getAttribute('href'),target:a.target,rel:a.rel,download:a.hasAttribute('download'),visible:visible(a)})),
        actions:page.querySelectorAll('button,form,[data-act],[data-chg],a[download]').length,
        width:page.clientWidth,scroll:page.scrollWidth,documentWidth:document.documentElement.scrollWidth,overlaps,calls};
    }finally{
      ZM.api=api;ZM.call=call;window.open=openWindow;window.fetch=fetcher;
    }
  })()`);
  const expectedGroups=[
    ['Linux и другие Unix-системы',2],['Windows',2],['Роутеры и OpenWrt',3],
    ['Другие инструменты',1],['VPN и прокси-клиенты',4]
  ];
  const expectedLinks=[
    'bol-van/zapret','bol-van/zapret2','bol-van/zapret-win-bundle','ValdikSS/GoodbyeDPI',
    'StressOzz/Zapret-Manager','remittor/zapret-openwrt','openwrt/openwrt','WireGuard/wireguard-tools',
    'Happ-proxy/happ-desktop','hiddify/hiddify-app','clash-verge-rev/clash-verge-rev','amnezia-vpn/amnezia-client'
  ];
  assert.equal(result.page,'resources');
  assert.equal(result.viewport,width);
  assert.equal(result.compact,compact);
  assert.ok(result.hiddenGuide&&!result.openGuide&&result.current==='page',JSON.stringify(result));
  assert.match(result.intro,/ничего не скачивают и не устанавливают/);
  assert.deepEqual(result.groups.map(g=>[g.title,g.count]),expectedGroups);
  assert.deepEqual(result.links.map(a=>a.href),expectedLinks.map(id=>'https://github.com/'+id));
  for(const a of result.links){
    assert.equal(a.target,'_blank');
    assert.ok(a.rel.split(/\s+/).includes('noopener')&&a.rel.split(/\s+/).includes('noreferrer')&&a.visible&&!a.download,JSON.stringify(a));
  }
  for(const g of result.groups)assert.ok(g.visible&&g.inside&&g.linksInside&&g.width>0&&g.scroll<=g.width+1,JSON.stringify(g));
  assert.ok(result.width>0&&result.scroll<=result.width+1&&result.documentWidth<=width+1,JSON.stringify(result));
  assert.equal(result.overlaps,false,JSON.stringify(result));
  assert.equal(result.actions,0);
  assert.deepEqual(result.calls,[]);
  console.log('PASS resources '+width+' compact='+compact+' groups='+result.groups.length+' links='+result.links.length+' API='+result.calls.length+' geometry='+result.width+'/'+result.scroll);
}
