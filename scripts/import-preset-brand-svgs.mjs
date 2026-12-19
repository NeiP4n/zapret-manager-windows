
import { readFile, mkdir, writeFile } from 'node:fs/promises';
import { gunzipSync } from 'node:zlib';
const parse = async file => {
  const b=gunzipSync(await readFile(file)), entries=new Map();
  for(let i=0;i+512<=b.length;){
    const name=b.subarray(i,i+100).toString().split('\0')[0];
    if(!name)break;
    const size=parseInt(b.subarray(i+124,i+136).toString().replace(/\0/g,'').trim(),8);
    if(!Number.isSafeInteger(size)||i+512+size>b.length)throw Error('tar size');
    if(/^package\/(?:icons\/[a-z0-9-]+\.svg|icons\.json)$/.test(name))entries.set(name,b.subarray(i+512,i+512+size).toString());
    i+=512+Math.ceil(size/512)*512;
  }
  return entries;
};
const simple=await parse('evidence/simple-icons.tgz'), lobe=await parse('evidence/lobe.tgz'), logos=JSON.parse((await parse('evidence/logos.tgz')).get('package/icons.json'));
const core=await readFile('internal/web/ui/route_presets.js','utf8');
const ids=[...core.matchAll(/^\s{4}([a-z0-9]+): \{ id:/gm)].map(x=>x[1]);
const useSimple={lol:'leagueoflegends',gog:'gogdotcom',itchio:'itchdotio',eaapp:'ea',ubisoftconnect:'ubisoft',arenaai:'lmarena',lastfm:'lastdotfm',vkmusic:'vk',internetarchive:'internetarchive',applemusic:'applemusic',youtubemusic:'youtubemusic',gemini:'googlegemini',mistral:'mistralai',epic:'epicgames',cs2:'counterstrike',gdrive:'googledrive',proton:'protonmail'};
const useLobe={poe:'poe',pi:'pi',notebooklm:'notebooklm',runway:'runway',midjourney:'midjourney',elevenlabs:'elevenlabs',suno:'suno',udio:'udio',recraft:'recraft',cursor:'cursor',replit:'replit',lovable:'lovable',krea:'krea',v0:'v0',chatgpt:'openai',copilot:'copilot-color',grok:'grok',muse:'muse'};
const useLogos={linkedin:'linkedin-icon',slack:'slack-icon',onedrive:'microsoft-onedrive'};
const palette={applemusic:'#cf3153',youtubemusic:'#d81525',vkmusic:'#0077ff',tidal:'#222633',bandcamp:'#307d91',lastfm:'#b01925',kick:'#287711',vimeo:'#2080a8',modrinth:'#168350',curseforge:'#bd3c21',stackoverflow:'#ae4a06',vk:'#0077ff',youtube:'#d81525',chatgpt:'#166953',claude:'#b2593e',gemini:'#405ccb',discord:'#5865f2',telegram:'#087cae',spotify:'#138245',twitch:'#772ce8',netflix:'#ce1422',github:'#232735',reddit:'#d64019',notion:'#161719',signal:'#345fea',deepseek:'#3859df',qwen:'#533ccb',whatsapp:'#15804a',facebook:'#1877f2',instagram:'#b13674',tiktok:'#201b2b',proton:'#644ac4',docker:'#156bc6'};
const written={};const dir='internal/web/ui/preset-brands';
await mkdir(dir,{recursive:true});
for(const id of ids){
  const slug=useSimple[id]||id;
  let svg, source, hint;
  if(useLobe[id]){
    hint=useLobe[id];svg=lobe.get('package/icons/'+hint+'.svg');source='Lobe Icons 1.107.0';
    if(svg)svg=svg.replaceAll('currentColor',palette[id]||'#222633');
  } else if(useLogos[id]){
    hint=useLogos[id];const icon=logos.icons[hint];
    if(icon)svg='<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 '+(icon.width||logos.width||24)+' '+(icon.height||logos.height||24)+'">'+icon.body+'</svg>';
    source='SVG Logos via Iconify 1.2.21';
  } else {
    hint=slug;source='Simple Icons 16.41.0';
    const raw=simple.get('package/icons/'+slug+'.svg');
    const d=raw?.match(/<path d="([A-Za-z0-9 ,.+\-]+)"/)?.[1];
    if(d)svg='<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="'+(palette[id]||'#282b3c')+'" d="'+d+'"/></svg>';
  }
  if(!svg)continue;
  if(/<\s*(script|foreignObject|iframe|image|link|animate)\b|<!DOCTYPE|\son[a-z]+\s*=|(?:href|src)\s*=\s*['"](?!#)|url\(\s*(?!#)/i.test(svg))throw Error('unapproved SVG markup '+id);
  await writeFile(dir+'/'+id+'.svg',svg);
  written[id]=source+' / '+hint;
}
await writeFile(dir+'/SOURCES.md','# Icons used for service identification\n\nSnapshots downloaded from npm with SHA-512 integrity verification. Trademarks belong to the respective owners; logos identify services and do not imply endorsement. Package terms and individual trademark guidelines are separate.\n\n'+Object.entries(written).map(([id,src])=>'- '+id+': '+src).join('\n')+'\n\nOther cards use an original SVG monogram, not an official logo.\n');
await writeFile('evidence/preset-brand-ids.json',JSON.stringify(Object.keys(written)));
console.log(JSON.stringify({total:ids.length,logos:Object.keys(written).length,unavailable:ids.filter(x=>!Object.hasOwn(written,x))}));
