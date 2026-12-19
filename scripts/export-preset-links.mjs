
import { readFile, writeFile } from 'node:fs/promises';
import vm from 'node:vm';
const ctx={};ctx.window=ctx;
vm.runInNewContext(await readFile('internal/web/ui/route_presets.js','utf8'),ctx);
const p=ctx.ZMRoutePresets;
const catalog=['# Zapret Manager: адреса готовых наборов','',
  'Все адреса, записанные в каталоге этой сборки. Служебные адреса не всегда открываются как страницы и не представляют собой полный список серверов каждой игры. Ничего из этого списка не включается автоматически.',''];
let items=0,links=0;
for(const group of Object.values(p.groups)){
  catalog.push('## '+group.title,'');
  for(const id of group.bundles){
    items++;
    const b=p.bundles[id], linkInfo=p.bundleLinks(id), map=new Map(linkInfo.addresses.map(x=>[x.host,x.url]));
    catalog.push('### '+b.title,'','Основной сайт: ['+linkInfo.home+']('+linkInfo.home+').','');
    for(const section of p.bundleSections(id)){
      const rendered=section.entries.map(e=>{
        const link=map.get(e.text);
        if(link&&!e.app)links++;
        return (link&&!e.app?'['+e.text+']('+link+')':e.text)+(e.role?' ('+e.role+')':'');
      });
      catalog.push('- **'+section.title+':** '+rendered.join(', ')+'.');
    }
    const source=p.trustedSources[id];
    if(source)catalog.push('- [Документация сервиса]('+source+').');
    catalog.push('');
  }
}
if(items!==Object.keys(p.bundles).length||links<items)throw Error('catalog is incomplete');
await writeFile('evidence/Zapret-Manager-links.md',catalog.join('\n'),'utf8');
console.log(JSON.stringify({items,links}));
