'use strict';
// DevHub posts. Every page reads the same community/<language>/posts/<id>.json files.
const devhub=(()=>{
  const en=document.documentElement.lang==='en', lang=en?'en':'ko';
  const board=en?'posts-en.html':'posts.html';
  const escape=s=>s.replace(/&/g,'&amp;').replace(/</g,'&lt;').replace(/>/g,'&gt;');
  const cache=new Map();
  function load(id){
    if(!cache.has(id))cache.set(id,fetch('community/'+lang+'/posts/'+id+'.json').then(r=>{
      if(!r.ok)throw Error('HTTP '+r.status);
      return r.json();
    }).catch(e=>{cache.delete(id);throw e})); // The next try asks again.
    return cache.get(id);
  }
  // "bold" lists the emphasized phrases in the order they appear in the plain body.
  function mark(post){
    let out='',at=0;
    for(const phrase of post.bold||[]){
      const next=post.body.indexOf(phrase,at);
      if(next<0)continue;
      out+=post.body.slice(at,next)+'\u0001'+phrase+'\u0002';
      at=next+phrase.length;
    }
    return out+post.body.slice(at);
  }
  const inline=s=>escape(s).replace(/`([^`\n]+)`/g,'<code>$1</code>')
    .replace(/\u0001/g,'<strong>').replace(/\u0002/g,'</strong>').replace(/\n */g,'<br>');
  function render(text){
    const html=[];
    let list=0;
    const close=()=>{if(list)html.push('</ol>');list=0};
    for(const block of text.split(/\n\n+/)){
      const fence=block.match(/^```\n([\s\S]*)\n```$/);
      if(fence){close();html.push('<pre><code>'+escape(fence[1])+'</code></pre>');continue}
      if(block==='***'){close();html.push('<hr>');continue}
      if(/^\d+\. /.test(block)){
        for(const item of block.split(/\n(?=\d+\. )/)){
          const [,n,body]=item.match(/^(\d+)\. ([\s\S]*)$/);
          if(Number(n)!==list+1||!list){close();html.push('<ol start="'+n+'">')}
          list=Number(n);
          html.push('<li>'+inline(body)+'</li>');
        }
        continue;
      }
      close();
      if(block)html.push('<p class="desc">'+inline(block)+'</p>');
    }
    close();
    return html.join('\n');
  }
  // ASTARIA reads quoted lines, so each line gets a ">" in front.
  const quote=text=>text.split('\n').map(l=>l?'> '+l:'>').join('\n');
  function copyButton(text){
    const b=document.createElement('button'),label=en?'Copy as quotation':'인용문으로 복사';
    b.type='button';b.className='quoteCopy';b.textContent=label;
    b.onclick=async()=>{
      try{await navigator.clipboard.writeText(quote(text))}
      catch{prompt(en?'Copy this text':'복사할 내용',quote(text));return}
      b.textContent=en?'Copied':'복사했습니다';
      setTimeout(()=>b.textContent=label,1200);
    };
    return b;
  }
  async function card(box){
    const id=box.dataset.post;
    let post;
    try{post=await load(id)}catch{return}
    const count=Number(box.dataset.paragraphs)||0;
    const cut=s=>count?s.split('\n\n').slice(0,count).join('\n\n'):s;
    const head=document.createElement(box.hasAttribute('data-fold')?'summary':'div');
    head.className='postHead';
    head.innerHTML='<strong>#'+id+' · '+escape(post.author)+'</strong>';
    const body=document.createElement('div');
    body.className='postBody';body.innerHTML=render(cut(mark(post)));
    const foot=document.createElement('div');
    foot.className='postFoot';
    const link=document.createElement('a');
    link.href=board+'#'+id;link.target='_blank';link.rel='noopener';link.textContent=en?'View on DevHub ↗':'게시판에서 보기 ↗';
    foot.append(copyButton(cut(post.body)),link);
    if(box.hasAttribute('data-fold')){
      const fold=document.createElement('details');
      fold.append(head,body);box.replaceChildren(fold,foot);
    }else box.replaceChildren(head,body,foot);
  }
  return {en,load,mark,render,inline,escape,card,quote};
})();

document.querySelectorAll('.post[data-post]').forEach(devhub.card);

// The board itself: a list, and one post at #<id>.
const boardMain=document.querySelector('#board');
if(boardMain){
  const {en,load,mark,render,inline,escape}=devhub;
  const comments=n=>en?n+(n===1?' comment':' comments'):'댓글 '+n;
  const views=n=>en?n+' views':'조회 '+n;
  const notice=en?'notice':'공지';
  const day=d=>{
    const [m,n]=d.split('-').map(Number);
    return en?['Jan','Feb','Mar','Apr','May','Jun','Jul','Aug','Sep','Oct','Nov','Dec'][m-1]+' '+n:d.replace('-','.');
  };
  let ids=null;
  async function show(){
    const id=location.hash.slice(1);
    try{
      ids??=(await fetch('community/posts.json').then(r=>r.json())).map(String).sort((a,b)=>b-a);
      const one=ids.includes(id);
      const posts=await Promise.all((one?[id]:ids).map(load));
      if(id!==location.hash.slice(1))return;
      boardMain.replaceChildren();
      document.title=(one?posts[0].title+' · ':'')+'DevHub';
      document.querySelector('#other').href=document.querySelector('#other').dataset.href+(one?'#'+id:'');
      if(one){
        const p=posts[0],article=document.createElement('article');
        const by=q=>'<strong>'+escape(q.author)+'</strong><time>'+day(q.date)+' '+q.time+'</time>';
        article.innerHTML='<div class="postTop"><h2>'+escape(p.title)+'</h2><p class="meta">'+by(p)+'<span>'+
          [...p.tags.filter(t=>t!==notice),views(p.views),'#'+p.id].map(escape).join(' · ')+'</span></p></div><div class="postText">'+render(mark(p))+'</div>';
        if(p.comments.length){
          const list=document.createElement('section');
          list.className='comments';
          list.innerHTML='<h3>'+comments(p.comments.length)+'</h3>'+p.comments.map(c=>
            '<div'+(c.reply?' class="reply"':'')+'><p class="meta">'+by(c)+'</p><p class="desc">'+inline(c.text)+'</p></div>').join('');
          article.append(list);
        }
        const up=document.createElement('a');
        up.className='up';up.href='#';up.textContent=en?'← All posts':'← 목록으로';
        article.append(up);
        boardMain.append(article);
      }else{
        const isNotice=p=>p.tags.includes(notice);
        const list=document.createElement('table');
        const head=en?['Title','Author','Date','Views']:['제목','글쓴이','날짜','조회'];
        list.innerHTML='<thead><tr>'+head.map(h=>'<th scope="col">'+h+'</th>').join('')+'</tr></thead><tbody>'+
          [...posts.filter(isNotice),...posts.filter(p=>!isNotice(p))].map(p=>{
            const n=p.comments.length;
            return '<tr'+(isNotice(p)?' class="notice"':'')+'><td>'+(isNotice(p)?'<b>'+(en?'Notice':'공지')+'</b>':'')+
              '<a href="#'+p.id+'">'+escape(p.title.replace(/^\[(?:공지|Notice)\] /,''))+'</a>'+
              (n?'<i aria-label="'+comments(n)+'">['+n+']</i>':'')+'</td><td>'+escape(p.author)+'</td><td>'+day(p.date)+'</td><td>'+p.views+'</td></tr>';
          }).join('')+'</tbody>';
        boardMain.append(list);
      }
      scrollTo(0,0);
    }catch(e){boardMain.textContent=(en?'Could not load the posts. ':'게시글을 불러오지 못했습니다. ')+e.message}
  }
  addEventListener('hashchange',show);
  show();
}
