'use strict';
// Tokenize source into text nodes so source text can never become HTML.
const SourceHighlight=(()=>{
  const keywords=new Set('break case chan const continue default defer else fallthrough for func go goto if import interface map package range return select struct switch type var'.split(' '));
  const types=new Set('bool byte complex64 complex128 error float32 float64 int int8 int16 int32 int64 rune string uint uint8 uint16 uint32 uint64 uintptr any comparable'.split(' '));
  const literals=new Set(['true','false','nil','iota']);
  function render(pre,source){
    const code=document.createElement('code'),frag=document.createDocumentFragment();
    const tokens=/\/\/[^\n]*|\/\*[\s\S]*?\*\/|"(?:\\[\s\S]|[^"\\])*"|'(?:\\[\s\S]|[^'\\])*'|\x60[^\x60]*\x60|\b(?:0x[\da-fA-F]+|\d+(?:\.\d+)?(?:e[+-]?\d+)?)\b|[A-Za-z_]\w*/g;
    let end=0,m;
    while((m=tokens.exec(source))){
      if(m.index>end)frag.append(document.createTextNode(source.slice(end,m.index)));
      const t=m[0];let kind='';
      if(t.startsWith('//')||t.startsWith('/*'))kind='comment';
      else if(['"',"'","\x60"].includes(t[0]))kind='string';
      else if(/^\d/.test(t)||literals.has(t))kind='literal';
      else if(keywords.has(t))kind='keyword';
      else if(types.has(t))kind='type';
      else if(/^\s*\(/.test(source.slice(tokens.lastIndex,tokens.lastIndex+40)))kind='function';
      if(kind){const span=document.createElement('span');span.className='syntax-'+kind;span.textContent=t;frag.append(span);}
      else frag.append(document.createTextNode(t));
      end=tokens.lastIndex;
    }
    frag.append(document.createTextNode(source.slice(end)));
    code.append(frag);pre.replaceChildren(code);pre.classList.add('source-highlight');
  }
  return {render};
})();
