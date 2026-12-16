// Refresh the source files embedded in the read-only architecture viewer.
// Run from the repository root with: node scripts/update-architecture-sources.cjs
const fs = require('fs');
const path = require('path');
const root = path.resolve(__dirname, '..');
const files = {
  status:'internal/web/api.go', rules:'internal/routing/ops.go',
  dns:'internal/doh/doh.go', zapret2:'internal/zapret/zapret2.go',
  video:'internal/byetube/byetube.go', telegram:'internal/tg/tg.go',
  awg:'internal/awg/awg.go', overlay:'internal/routing/overlay_ping.go',
  monitor:'internal/monitor/monitor.go',
  strategy:'internal/zapret/strategy.go', body:'internal/zapret/body.go',
  zapret:'internal/zapret/zapret.go', scope:'internal/zapret/scope.go',
  routing:'internal/routing/engine.go', vpn:'internal/routing/vpn.go',
  process:'internal/osx/proc.go', tester:'internal/zapret/tester.go'
};
const out=path.join(root,'internal/web/architecture_sources');
fs.mkdirSync(out,{recursive:true});
for(const [id,file] of Object.entries(files)) {
  const source=fs.readFileSync(path.join(root,file),'utf8').replace(/\r\n/g,'\n');
  fs.writeFileSync(path.join(out,id+'.txt'),source);
}
