'use strict';
const english=document.documentElement.lang==='en';

const language = {
  name: 'ASTARIA',
  extension: 'astr',
};
const one = selector => document.querySelector(selector);
const all = selector => document.querySelectorAll(selector);
document.title = language.name + (english?" · Syntax guide":' · 문법 가이드');
all('[data-name]').forEach(e => e.textContent = language.name);

const panel = one('#play'), editor = one('#editor'), splitter = one('#splitter');
const original = editor.defaultValue;
const terminal = one('output');
let previous = {};
try { previous = JSON.parse(localStorage.getItem('astaria-mirror-pair-v1')) || {}; } catch {}
const drafts = previous.drafts || {};
const draftHistory = Array.isArray(previous.draftHistory) ? previous.draftHistory : [];
const backToDraft=one('#backToDraft');
backToDraft.hidden=!draftHistory.length;
backToDraft.onclick=()=>{
  const prev=draftHistory.pop();
  if(!prev)return;
  if(changed())keepDraft();
  opened='';editor.value=prev.text;modulesChanged=Boolean(prev.changed);
  lastLoaded=prev.base;
  exampleName=prev.name||'';
  backToDraft.hidden=!draftHistory.length;
  sampleName=prev.sample||'';modules=prev.modules||{};updateTestButton();renderFiles();finish(prev.output);
};
function keepDraft(output=inputs().size?'':terminal.textContent){
  draftHistory.push({text:mainText(),changed:modulesChanged,base:lastLoaded,name:exampleName,sample:sampleName,modules,output});
  backToDraft.hidden=false;
}
function save() {
  drafts.compare = {text:mainText()};
  try {
    localStorage.setItem('astaria-mirror-pair-v1', JSON.stringify({
      drafts, draftHistory, lastLoaded, sourceName:exampleName, sample:sampleName, modules, modulesChanged, width: panelPercent, terminalHeight, open: !panel.hidden
    }));
  } catch {}
}
let panelPercent = Number(previous.width) || 39;
function resize(percent = panelPercent) {
  const total = Math.min(window.innerWidth,1320);
  const lower = Math.min(39, 30000 / total);
  const upper = Math.max(50, 100 - 35000 / total);
  if (window.innerWidth > 720) panelPercent = Math.min(upper, Math.max(lower, percent));
  one('#preview').style.setProperty('--ratio', panelPercent / 100);
  splitter.setAttribute('aria-valuemin', Math.round(lower));
  splitter.setAttribute('aria-valuemax', Math.round(upper));
  splitter.setAttribute('aria-valuenow', Math.round(panelPercent));
}
const terminalPane=one('#terminalPane'), terminalSplit=one('#terminalSplit');
let terminalHeight=Number(previous.terminalHeight)||192;
function sizeTerminal(height){
  if(panel.hidden)return;
  const max=Math.max(90,terminalPane.offsetHeight+editor.offsetHeight-110);
  if(height!==undefined)terminalHeight=Math.round(Math.min(max,Math.max(90,height)));
  const actual=Math.min(max,Math.max(90,terminalHeight));
  panel.style.setProperty('--terminal-height',actual+'px');
  terminalSplit.setAttribute('aria-valuemin',90);
  terminalSplit.setAttribute('aria-valuemax',max);
  terminalSplit.setAttribute('aria-valuenow',actual);
  terminalSplit.setAttribute('aria-valuetext',actual+'px');
}
new ResizeObserver(()=>sizeTerminal()).observe(panel);
function bindSplitter(handle,axis,read,apply,keys,step){
  let start,initial;
  handle.onpointerdown=e=>{
    if(e.button!==0||!e.isPrimary)return;
    start=e[axis];
    initial=read();
    handle.setPointerCapture(e.pointerId);
    handle.classList.add('dragging');
  };
  handle.onpointermove=e=>{
    if(handle.hasPointerCapture(e.pointerId))apply(initial+start-e[axis]);
  };
  handle.onlostpointercapture=()=>{
    handle.classList.remove('dragging');
    save();
  };
  handle.onkeydown=e=>{
    if(!keys.includes(e.key))return;
    e.preventDefault();
    apply(read()+(e.key===keys[0]?step:-step));
    save();
  };
}
bindSplitter(splitter,'clientX',()=>panel.getBoundingClientRect().width,
  px=>resize(px*100/Math.min(window.innerWidth,1320)),['ArrowLeft','ArrowRight'],20);
bindSplitter(terminalSplit,'clientY',()=>terminalPane.offsetHeight,
  sizeTerminal,['ArrowUp','ArrowDown'],20);
window.addEventListener('resize', () => resize());
function show(on) {
  panel.hidden = !on;
  if(on)sizeTerminal();
  one('#toggle').setAttribute('aria-expanded', String(on));
  save();
}
const mast=one('.mast');
new ResizeObserver(()=>document.documentElement.style.setProperty('--mast',mast.offsetHeight+'px')).observe(mast);
const related=[[2,13],[3,5],[4,6],[3,5],[4,7],[3,5],[8,9],[7,12],[7,10],[9,13],[7,10],[8,13],[1,9],[1,10]];
const pad=n=>String(n).padStart(2,'0');
const paths={
 copy:'M8 8h12v13H8z M15 5V3H4v13h1',
 save:'M12 3v12m-5-5 5 5 5-5M4 16v5h16v-5',
 link:'M10 13a5 5 0 0 0 7 0l3-3a5 5 0 0 0-7-7l-2 2M14 11a5 5 0 0 0-7 0l-3 3a5 5 0 0 0 7 7l2-2',
 run:'M6 4l13 8-13 8z',done:'M4 12l5 5L20 6'
};
function icon(type){
  return '<svg aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="'+paths[type]+'"/></svg>';
}
function labelIcon(b,type,label){
  b.title=label;
  b.setAttribute('aria-label',label);
  b.innerHTML=icon(type);
}
async function copyText(b,text,type){
  try{await navigator.clipboard.writeText(text)}
  catch{
    const input=document.createElement('textarea');
    input.value=text;input.style='position:fixed;opacity:0';document.body.append(input);input.select();
    const ok=document.execCommand('copy');input.remove();
    if(!ok){prompt((english?"Copy this text":'복사할 내용'),text);return}
  }
  b.innerHTML=icon('done');
  setTimeout(()=>b.innerHTML=icon(type),1200);
}
function anchor(label,hash){
  const a=document.createElement('a');a.href='#'+hash;a.textContent=label;return a;
}
function permalink(title,hash){
  const b=document.createElement('button');
  b.className='permalink';
  labelIcon(b,'link',(english?"Copy link":'링크 복사'));
  b.onclick=()=>copyText(b,location.href.split('#')[0]+'#'+hash,'link');
  const row=document.createElement('div');
  row.className='headingRow';
  title.before(row);row.append(title,b);
}
const reference=Array.from(all('#docs article'));
const lessons=Array.from(all('#learn article'));
const lessonLinks=Array.from(all('#learn-index a'));
const refLinks=Array.from(all('#docs-index a'));
function setupReaders(){
  const ua=navigator.userAgentData?.platform||navigator.platform;
  const os=/^win/i.test(ua)?'windows':/^mac/i.test(ua)&&navigator.maxTouchPoints<2?'mac':/^linux/i.test(ua)&&!/android/i.test(navigator.userAgent)?'linux':'';
  const row=one('[data-os="'+os+'"]');
  if(row){
    row.parentNode.prepend(row);row.classList.add('current');
    if(os!=='windows')one('[data-command="windows"]').before(one('[data-command="unix"]'),one('[data-mac-note]'));
  }
  reference.forEach((article,i)=>{
    const hash='docs/'+pad(i+1);
    const more=document.createElement('div');more.className='related';more.textContent=(english?"Related":'관련 항목');
    for(const n of related[i])more.append(anchor(refLinks[n-1].querySelector('span').textContent,'docs/'+pad(n)));
    article.append(more);
    permalink(article.querySelector('h2'),hash);
    article.querySelectorAll('h3').forEach((title,j)=>{
      const section=title.dataset.section||String(j+1);
      title.id=article.id+'-'+section;
      permalink(title,hash+'/'+section);
    });
  });
  const search=document.createElement('input');
  search.type='search';search.placeholder=(english?"Search syntax or keywords":'구문 또는 키워드 검색');search.setAttribute('aria-label',search.placeholder);
  const empty=document.createElement('span');empty.className='empty';empty.textContent=(english?"No results":'검색 결과 없음');empty.hidden=true;
  one('#docs-index').prepend(search);one('#docs-index').append(empty);
  const tags=refLinks.map(a=>a.querySelector('em').textContent.toLowerCase().split(/ · |, /));
  const texts=reference.map((article,i)=>[refLinks[i].textContent.toLowerCase(),article.textContent.toLowerCase()]);
  search.oninput=()=>{
    search.parentElement.scrollTop=0;
    const q=search.value.trim().toLowerCase();
    const exact=english&&tags.some(tag=>tag.includes(q));
    refLinks.forEach((a,i)=>a.hidden=exact?!tags[i].includes(q):!texts[i].some(t=>t.includes(q)));
    empty.hidden=refLinks.some(a=>!a.hidden);
  };
  search.onkeydown=e=>{if(e.key==='Enter'&&!e.isComposing)refLinks.find(a=>!a.hidden)?.click()};
  for(const a of refLinks)a.addEventListener('click',()=>{
    search.value='';search.oninput();
  });
  all('.indexToggle').forEach(button=>{
    button.onclick=()=>button.setAttribute('aria-expanded',String(button.getAttribute('aria-expanded')!=='true'));
  });
  setupExamples();
}
const generatedFiles=new Map(); // Files that prompts have written: the text, and the prompt it is by.
const fileList=one('#fileList');
let sampleName='', exampleName='', lastPlace=null;
let modules={}; // Files that the open example refers to, by name.
let opened='', heldMain='', modulesChanged=false; // The module in the editor, if any, and the main file meanwhile.
const mainText=()=>opened?heldMain:editor.value;
const changed=()=>modulesChanged||mainText()!==lastLoaded;
function openFile(name){
  if(name===opened)return;
  if(!opened)heldMain=editor.value;
  opened=name;
  editor.value=name?modules[name]:heldMain;
  editor.scrollTop=0;
  updateTestButton();renderFiles();
}
function downloadText(name,value){
  const a=document.createElement('a');
  a.href=URL.createObjectURL(new Blob([value],{type:'text/plain;charset=utf-8'}));
  a.download=name;a.click();setTimeout(()=>URL.revokeObjectURL(a.href),30000);
}
function inputs(){
  const files=new Map();
  if(sampleName){
    const sample=Array.from(all('[data-text-file]')).find(e=>e.dataset.textFile===sampleName);
    if(sample)files.set(sampleName,sample.querySelector('pre').textContent);
  }
  for(const name in modules)files.set(name,modules[name]);
  return files;
}
function renderFiles(){
  fileList.replaceChildren();
  function chip(name,content,output){
    const item=document.createElement('span'),get=document.createElement('button');
    item.className='fileChip';
    get.textContent=(output?(english?"Output ":'결과 '):'')+name+' ↓';get.title=name+(english?" download":' 다운로드');
    get.onclick=()=>downloadText(name,content);
    item.append(get);
    const remove=document.createElement('button');
    remove.textContent='×';remove.ariaLabel=name+(english?" remove":' 제거');
    remove.onclick=()=>{
      if(output)generatedFiles.delete(name);
      else sampleName='';
      renderFiles();sizeTerminal();
    };
    item.append(remove);fileList.append(item);
  }
  function fileTab(name,module){
    const item=document.createElement('span'),open=document.createElement('button');
    item.className='fileChip';open.textContent=name;
    open.title=name+(english?" open":' 열기');
    open.setAttribute('aria-pressed',String(opened===module));
    open.onclick=()=>{openFile(module);editor.focus({preventScroll:true})};
    item.append(open);fileList.append(item);
    if(!module)return;
    const get=document.createElement('button'),remove=document.createElement('button');
    get.textContent='↓';get.title=get.ariaLabel=name+(english?" download":' 다운로드');
    get.onclick=()=>downloadText(name,modules[name]);
    remove.textContent='×';remove.ariaLabel=name+(english?" remove":' 제거');
    remove.onclick=()=>{
      if(opened===name)openFile('');
      const {[name]:gone,...rest}=modules;modules=rest;modulesChanged=true;
      renderFiles();sizeTerminal();save();
    };
    item.append(get,remove);
  }
  if(Object.keys(modules).length)fileTab(exampleName||'main.astr','');
  for(const name in modules)fileTab(name,name);
  for(const [name,value] of inputs())if(!(name in modules))chip(name,value,false);
  for(const [name,{text}] of generatedFiles)chip(name,text,true);
  fileList.hidden=!fileList.childElementCount;
}
function updateTestButton(){
  one('#testCode').hidden=!/^\s*(?:## Examples\s*$|Examples:)/m.test(editor.value);
}
// A placeholder such as "(Redis post)" stands for the whole post.
async function filledCode(block){
  const pre=block.querySelector('pre').cloneNode(true);
  for(const e of pre.querySelectorAll('[data-post-text]'))e.textContent=devhub.quote((await devhub.load(e.dataset.postText)).body);
  return pre.textContent;
}
function setupExamples(){
  const getCode=block=>block.querySelector('pre').textContent;
  function runner(block,name){
    const run=document.createElement('button'),test=block.hasAttribute('data-test');
    run.dataset.try='';run.title=test?(english?"Test in playground":'플레이그라운드에서 예시 검사'):(english?"Run in playground":'플레이그라운드에서 실행');
    run.innerHTML=icon('run')+(test?(english?"Test":'검사'):(english?"Run":'실행'));
    run.onclick=async()=>{
      let code,files={};
      try{
        code=await filledCode(block);
        for(const file of (block.dataset.files||'').split(' ').filter(Boolean)){
          const source=[...(block.closest('.fullFiles')||block.closest('article')).querySelectorAll('.snippet')].find(e=>e.querySelector('strong')?.textContent===file);
          files[file]=await filledCode(source)+'\n';
        }
      }catch(e){show(true);finish(String(e.message||e));return}
      if(modulesChanged||mainText()!==lastLoaded&&mainText()!==code)keepDraft();
      opened='';modulesChanged=false;
      finish('');
      const place=block.closest('article');
      if(place!==lastPlace)generatedFiles.clear(); // Written files stay within a chapter.
      lastPlace=place;
      editor.value=lastLoaded=code;
      exampleName=name;
      sampleName=block.dataset.input||'';
      modules=files;
      updateTestButton();renderFiles();
      show(true);panel.scrollTop=0;editor.scrollTop=0;
      runProgram(run,test);
    };
    return run;
  }
  for(const block of all('.snippet')){
    if(block.classList.contains('fragment')){
      const copy=block.querySelector('[data-copy-code]');
      labelIcon(copy,'copy',(english?"Copy":'복사'));
      copy.onclick=()=>copyText(copy,block.querySelector('pre').textContent,'copy');
      continue;
    }
    const name=block.querySelector('strong').textContent;
    const copy=block.querySelector('[data-copy-code]'),saveFile=block.querySelector('[data-save-code]');
    if(copy){
      labelIcon(copy,'copy',(english?"Copy":'복사'));
      copy.onclick=async()=>copyText(copy,block.closest('.fullCode')?await filledCode(block).catch(()=>getCode(block)):getCode(block),'copy');
    }
    if(saveFile){
      labelIcon(saveFile,'save',(english?"Save file":'파일 저장'));
      saveFile.onclick=()=>downloadText(saveFile.dataset.saveCode,getCode(block)+(name.endsWith('.txt')?'':'\n'));
    }
    if(!(block.closest('#docs article')||block.hasAttribute('data-run'))||!(name==='ASTARIA'||name.endsWith('.astr')))continue;
    if(block.hasAttribute('data-local')){
      const badge=document.createElement('span');badge.className='kind';badge.textContent=(english?"Run locally":'로컬 실행');
      block.querySelector('strong').append(badge);
      continue;
    }
    copy.parentElement.prepend(runner(block,name));
  }
  // The complete code of a chapter stays folded; its first file, or each of its steps, runs with the others beside it.
  all('.fullCode').forEach((box,i)=>{
    const head=document.createElement('div'),toggle=document.createElement('button'),files=document.createElement('div'),actions=document.createElement('div');
    const first=box.querySelector('.snippet');
    head.className='topline';toggle.className='fullToggle';files.className='fullFiles';actions.className='snippet';
    toggle.textContent=english?'Complete prompt for this chapter':'이 챕터의 전체 프롬프트';
    files.append(...box.children);files.id='full-code-'+i;files.hidden=true;
    toggle.setAttribute('aria-controls',files.id);toggle.setAttribute('aria-expanded','false');
    toggle.onclick=()=>{files.hidden=!files.hidden;toggle.setAttribute('aria-expanded',String(!files.hidden))};
    const steps=box.dataset.steps?[...files.querySelectorAll('.snippet[data-run]')]:[first];
    for(const step of steps){
      const file=step.querySelector('strong').textContent,run=runner(step,file);
      if(steps.length>1)run.innerHTML=icon('run')+file;
      actions.append(run);
    }
    head.append(toggle,actions);box.append(head,files);
  });
  for(const pre of all('.reader pre,.tableScroll'))pre.tabIndex=0;
}
const offsets=()=>mast.offsetHeight;
function markChapter(){
  const reader=one('.reader:not([hidden])');
  if(!reader)return;
  const current=reader.querySelector('article:not([hidden])');
  const link=reader.querySelector('.chapterIndex a[href="#'+current.id.replace('-','/')+'"]');
  const prev=reader.querySelector('.chapterIndex [aria-current]');
  if(!link)return;
  if(prev)prev.removeAttribute('aria-current');
  link.setAttribute('aria-current','location');
  const index=link.parentElement;
  if(index.scrollHeight>index.clientHeight){
    const y=link.getBoundingClientRect().top-index.getBoundingClientRect().top;
    if(y<40||y+link.offsetHeight>index.clientHeight)index.scrollTop+=y-index.clientHeight/2;
  }
}
function chapterPage(id,n){
  const tutorial=id!=='docs';
  const chapters=tutorial?lessons:reference;
  const links=tutorial?lessonLinks:refLinks;
  const section=document.getElementById(id);
  chapters.forEach((ch,i)=>ch.hidden=i!==n-1);
  const count=document.createElement('small');
  const label=i=>links[i-1].querySelector('small').textContent;
  count.textContent=label(n)+' / '+label(chapters.length);
  const pager=section.querySelector('.pager');
  const title=i=>links[i-1].querySelector('span').textContent, key=i=>chapters[i-1].id.split('-')[1];
  pager.replaceChildren();
  if(n>1)pager.append(anchor('← '+title(n-1),id+'/'+key(n-1)));
  pager.append(count);
  if(n<chapters.length)pager.append(anchor(title(n+1)+' →',id+'/'+key(n+1)));
  else if(tutorial)pager.append(anchor((english?"Syntax guide →":'문법 가이드 →'),'docs'));
  return title(n);
}
let lastRoute='',lastLoaded=original;
const positions=new Map();
history.scrollRestoration='manual';
one('#locale').onclick=save;
function page(restore=false){
  one('#locale').href=(english?'./':'en.html')+location.hash;
  const [requested,part,sub]=location.hash.slice(1).split('/');
  const id=['learn','docs','download'].includes(requested)?requested:'home';
  const items=id==='docs'?reference:lessons;
  const chapter=Math.max(1,items.findIndex(e=>e.id===id+'-'+part)+1);
  lastRoute=location.hash||'#home';
  all('main > section').forEach(e=>e.hidden=e.id!==id);
  all('nav button').forEach(b=>{
    if(b.dataset.page===id)b.setAttribute('aria-current','page');
    else b.removeAttribute('aria-current');
  });
  all('.indexToggle').forEach(b=>b.setAttribute('aria-expanded','false'));
  if(id==='learn')lastLesson=lastRoute;
  if(id==='docs')lastDocs=lastRoute;
  const title=id==='learn'||id==='docs'?chapterPage(id,chapter):one('nav [aria-current]').textContent;
  const heading=id==='docs'&&sub?document.getElementById('docs-'+pad(chapter)+'-'+sub):null;
  document.title=title+' · ASTARIA';
  const toggle=one('#docs .indexToggle');
  const top=heading?heading.getBoundingClientRect().top+scrollY-offsets()-toggle.offsetHeight-16:0;
  const y=restore&&positions.has(lastRoute)?positions.get(lastRoute):top;
  window.scrollTo(0,y);
  markChapter();
}
window.addEventListener('scroll',()=>{
  if(lastRoute)positions.set(lastRoute,scrollY);
},{passive:true});
function visit(hash,restore=false){
  positions.set(lastRoute,scrollY);
  if(location.hash!==hash)history.pushState(null,'',hash);
  page(restore);
}
document.addEventListener('click',e=>{
  const a=e.target.closest('a[href^="#"]');
  if(!a||e.metaKey||e.ctrlKey||e.shiftKey||e.altKey)return;
  e.preventDefault();
  visit(a.hash);
});
let lastLesson='#learn',lastDocs='#docs';
all('[data-page]').forEach(b=>b.onclick=()=>{
  const inNav=!!b.closest('nav'),pageName=b.dataset.page;
  if(location.hash.startsWith('#learn'))lastLesson=location.hash;
  if(location.hash.startsWith('#docs'))lastDocs=location.hash;
  const hash=inNav&&pageName==='learn'?lastLesson:inNav&&pageName==='docs'?lastDocs:'#'+pageName;
  visit(hash,inNav&&hash!==lastRoute);
});
window.addEventListener('popstate',()=>page(true));
window.addEventListener('hashchange',()=>{if(lastRoute!==(location.hash||'#home'))page(true)});
window.addEventListener('load',()=>page(true));

lastLoaded=previous.lastLoaded??original;
const saved = drafts.compare?.text;
exampleName=previous.sourceName||'';
editor.value = saved ?? original;
terminal.textContent = (english?"Ready":'실행 준비 완료');
sampleName=previous.sample||'';modules=previous.modules||{};modulesChanged=Boolean(previous.modulesChanged);updateTestButton();renderFiles();
editor.oninput = () => {
  if(opened){modules={...modules,[opened]:editor.value};modulesChanged=true}
  updateTestButton();finish('');
};
editor.addEventListener('keydown',e=>{
  if(e.key!=='Tab'||e.shiftKey||e.ctrlKey||e.altKey||e.metaKey||e.isComposing)return;
  const pos=editor.selectionStart;
  const start=pos===0?0:editor.value.lastIndexOf('\n',pos-1)+1;
  if(editor.selectionEnd!==pos||editor.value.slice(start,pos).trim())return;
  e.preventDefault();
  editor.setRangeText('\t',pos,pos,'end');
  editor.dispatchEvent(new Event('input',{bubbles:true}));
});
one('#toggle').onclick = () => show(panel.hidden);
one('#close').onclick = () => { show(false); one('#toggle').focus({preventScroll:true}); };
all('[data-open]').forEach(b => b.onclick = () => { show(true); });
one('#clear').onclick=()=>{
  if(changed()&&(modulesChanged||mainText().trim()))keepDraft();
  opened='';modulesChanged=false;
  editor.value=lastLoaded='';
  exampleName=sampleName='';modules={};
  generatedFiles.clear();updateTestButton();renderFiles();
  finish((english?"Ready":'실행 준비 완료'));
  sizeTerminal();editor.focus();
};

const runButton=one('#run'), stdin=one('#stdin');
let worker=null, timer=null, exampleButton=null, exampleLabel='';
function finish(message){
  clearTimeout(timer);
  worker?.terminate();
  worker=null;
  if(exampleButton){
    exampleButton.innerHTML=exampleLabel;
    exampleButton=null;
  }
  stdin.hidden=true;
  runButton.textContent=(english?"▷ Run":'▷ 실행');
  terminal.textContent=message;
  terminalPane.scrollTop=0;
  save();
}
function armTimeout(){
  clearTimeout(timer);
  timer=setTimeout(()=>finish((english?"Execution timed out.":'실행 시간 제한을 초과했습니다.')),[mainText(),...Object.values(modules)].some(t=>t.includes('http.get'))?90000:10000);
}
stdin.onkeydown=e=>{
  if(e.isComposing||!worker)return;
  const eof=e.ctrlKey && e.key==='d';
  if(e.key!=='Enter'&&!eof)return;
  e.preventDefault();
  worker.postMessage(eof?null:stdin.value);
  stdin.hidden=true;
  armTimeout();
};
runButton.onclick=()=>worker?finish((english?"Stopped":'실행 중단')):runProgram();
one('#testCode').onclick=()=>runProgram(null,true);
// An example keeps its file name in messages only while it is unchanged,
// except that the file name of a Given document is also its task name,
// and that an example with modules shows its file name beside theirs.
const sourceName=()=>exampleName.endsWith('.astr')&&(Object.keys(modules).length||mainText()===lastLoaded||/^\s*Given /m.test(mainText()))?exampleName:'main.astr';
// The conversation writes into the documents, so the editor shows what they say
// now. What was there before stays one click away.
function takeDocuments(main,documents,first){
  if(!documents.length)return;
  if(first)keepDraft('');
  let text=mainText();
  for(const [name,value] of documents)
    if(name in modules){modules={...modules,[name]:value};modulesChanged=true}
    else if(name===main)text=value;
  heldMain=text;
  editor.value=opened?modules[opened]:text;
  updateTestButton();save();
}
function runProgram(button=null,test=false){
  finish('');
  const name=test&&opened||sourceName();
  for(const [file,{by}] of generatedFiles)if(by===name)generatedFiles.delete(file); // The next prompt can still read them.
  renderFiles();sizeTerminal();
  exampleButton=button;exampleLabel=button?.innerHTML;
  let drafted=false, asked=false;
  if(button)button.textContent=(english?"Running…":'실행 중…');
  try{
    worker=new Worker('./worker.js?v=1.0.0&lang='+(english?'en':'ko'));
    worker.onerror=e=>finish(e.message||(english?"Could not load the runtime.":'실행기를 불러올 수 없습니다.'));
    worker.onmessage=({data})=>{
      takeDocuments(name,data.documents,!drafted);
      drafted||=data.documents.length>0;
      for(const [file,text] of data.files)generatedFiles.set(file,{text,by:name});
      if('result' in data){
        renderFiles();sizeTerminal();finish(data.result);
        if(asked)terminalPane.scrollTop=terminalPane.scrollHeight;
        return;
      }
      asked=true;
      clearTimeout(timer);
      terminal.textContent=data.input;
      stdin.value='';
      stdin.hidden=false;
      stdin.focus({preventScroll:true});
      terminalPane.scrollTop=terminalPane.scrollHeight;
    };
    terminal.textContent=(english?"Running…":'실행 중…');
    runButton.textContent=(english?"■ Stop":'■ 중지');
    armTimeout();
    worker.postMessage({name,test,files:[...new Map([...Array.from(generatedFiles,([file,{text}])=>[file,text]),...inputs(),[name,test?editor.value:mainText()]])]});
  }catch(err){finish(String(err))}

};
resize();
show(Boolean(previous.open));
setupReaders();
page();
