
(()=>{
  const reduced=matchMedia('(prefers-reduced-motion: reduce)');

 // A clock per demo that only runs while the demo is on screen and the tab is visible.
 // speed: 1.2 plays every wait and tween 20% faster. need: how much of el has to be on screen.
 function stage(el,speed=1,need=0){
  let waiters=[],tickers=[],raf=0,t=0,last=0,seen=!('IntersectionObserver' in window),alive=false;
  function frame(now){raf=0;if(!alive||!seen||document.hidden){last=0;return}
   // The next frame is asked for first, so a callback that throws can't stop the clock.
   raf=requestAnimationFrame(frame);
   const dt=(last?Math.min(64,Math.max(0,now-last)):16)*speed;last=now;t+=dt;
   tickers.forEach(f=>f(t,dt));
   const due=waiters.filter(w=>w.at<=t);waiters=waiters.filter(w=>w.at>t);due.forEach(w=>w.go())}
  function kick(){if(!raf&&alive&&seen&&!document.hidden)raf=requestAnimationFrame(frame)}
  if('IntersectionObserver' in window)new IntersectionObserver(e=>{const x=e[e.length-1];seen=x.isIntersecting&&x.intersectionRatio>=need-.01;kick()},{threshold:need}).observe(el);
  document.addEventListener('visibilitychange',kick);
  // stop() drops every pending wait, so a half-played script simply never resumes.
  return{wait:ms=>new Promise(go=>waiters.push({at:t+ms,go})),tick:f=>tickers.push(f),start(){alive=true;kick()},
   stop(){alive=false;waiters=[];tickers=[];cancelAnimationFrame(raf);raf=0;last=0}};
 }

 // 1. The chat: one conversation that keeps scrolling, like a real chat app.
 const chat=(()=>{
  const box=document.getElementById('chat'),feed=document.getElementById('feed'),list=feed.firstElementChild;
  const composer=box.querySelector('.composer'),ctext=box.querySelector('.composer-text'),send=box.querySelector('.send');
  const still=list.innerHTML,placeholder=ctext.textContent;
  const first=[...list.children].map(n=>n.cloneNode(true)),more=[...document.getElementById('chat-more').content.children];
  const clock=stage(box,1.1);let pos=0,played=false;
  function reset(){clock.stop();box.classList.remove('held');composer.classList.remove('has');send.classList.remove('hit');ctext.textContent=placeholder;ctext.scrollTop=0;feed.removeAttribute('tabindex')}
  // A tapped button looks the way the app's does: dimmed. The Link ready card follows it.
  function tapped(){const b=list.querySelector('.press');if(b&&list.querySelector('[data-ready]'))b.classList.add('tapped')}
  function freeze(){reset();box.classList.remove('anim');list.innerHTML=still;tapped();feed.scrollTop=0;feed.tabIndex=0}
  function add(node){node.classList.add('in');list.appendChild(node);
   while(list.children.length>16){const old=list.firstElementChild,h=old.offsetHeight+10;old.remove();pos=Math.max(0,pos-h);feed.scrollTop=pos}
   return node}
  async function say(node){const text=node.textContent;composer.classList.add('has');
   // The composer is a fixed two lines: longer messages scroll inside it.
   for(let i=1;i<=text.length;i+=1){ctext.textContent=text.slice(0,i);ctext.scrollTop=ctext.scrollHeight;await clock.wait(24)}
   await clock.wait(260);send.classList.add('hit');await clock.wait(150);
   send.classList.remove('hit');composer.classList.remove('has');ctext.textContent=placeholder;ctext.scrollTop=0;add(node);await clock.wait(500)}
  // One message failing must not end the conversation: log it and go on to the next.
  const next=src=>step(src).catch(err=>console.error(err));
  async function step(src){const node=src.cloneNode(true);
   if(node.classList.contains('msg-user'))return say(node);
   if(node.classList.contains('msg-ai')){const d=document.createElement('div');d.className='typing-dots in';d.innerHTML='<i></i><i></i><i></i>';list.appendChild(d);await clock.wait(850);d.remove();add(node);await clock.wait(550);return}
   add(node);
   if(node.hasAttribute('data-booked')){node.classList.add('flash');await clock.wait(3400);return}
   if(node.hasAttribute('data-tap')){const b=node.querySelector('.press');await clock.wait(2100);b.classList.add('hit');await clock.wait(280);b.classList.remove('hit');b.classList.add('tapped');await clock.wait(250);return}
   await clock.wait(node.classList.contains('stamp')||node.classList.contains('tapline')?500:1700)}
  async function play(){reset();box.classList.add('anim');list.textContent='';pos=0;feed.scrollTop=0;
   clock.tick((t,dt)=>{const target=feed.scrollHeight-feed.clientHeight;pos+=(target-pos)*(1-Math.exp(-dt/160));if(Math.abs(target-pos)<.5)pos=target;feed.scrollTop=pos});
   // The very first time, the first message is already sent. Every later run types it.
   let sent=0;if(!played){played=true;add(first[0].cloneNode(true));sent=1}
   clock.start();await clock.wait(sent?700:300);
   for(let round=0;;round++){
    if(round){const s=document.createElement('p');s.className='stamp';s.textContent='Thursday, 9:10 AM';await next(s)}
    for(const n of first.slice(round?0:sent))await next(n);
    for(const n of more)await next(n);
    await clock.wait(1200)}}
  function pause(){clock.stop();composer.classList.remove('has');send.classList.remove('hit');ctext.textContent=placeholder;list.querySelectorAll('.typing-dots,.hit').forEach(n=>n.matches('.typing-dots')?n.remove():n.classList.remove('hit'));if(box.classList.contains('anim')){box.classList.add('held');feed.tabIndex=0}}
  return{play,freeze,pause};
 })();

 // 2. Voice: the panel starts small and grows as the words, the card and the link arrive. It plays once,
 // when the panel is well inside the screen, so the page never shrinks or jumps under someone scrolling.
 const voice=(()=>{
  const box=document.getElementById('voicedemo'),wave=document.getElementById('wave');
  const q=s=>box.querySelector(s);
  const bars=Array.from({length:matchMedia('(max-width:520px)').matches?28:44},()=>wave.appendChild(document.createElement('i')));
  const stillSaid=q('.said').innerHTML,stillState=q('.vs').textContent;
  let clock=null,inView=null,run=0;
  const shape=(i,t)=>{const edge=Math.sin(Math.PI*(i+.5)/bars.length);return .1+edge*(.28+.34*Math.abs(Math.sin(i*.71+t*.0061))+.3*Math.abs(Math.sin(i*.23-t*.0043)))};
  let level=0,goal=0;
  const draw=t=>bars.forEach((b,i)=>b.style.transform='scaleY('+Math.max(.08,Math.min(1,.08+(shape(i,t)-.08)*level)).toFixed(3)+')');
  function halt(){run++;if(clock)clock.stop();if(inView){inView.disconnect();inView=null}}
  // The still frame: the whole panel, finished.
  function unfold(sel,name){const step=q(sel);box.classList.add(name);step.style.height=step.firstElementChild.offsetHeight+'px'}
  function freeze(){halt();box.classList.remove('anim','listening','show-card','show-link','said-all');q('.said-box').style.height='';box.querySelectorAll('.v-step').forEach(s=>{s.classList.remove('open');s.style.height=''});
   q('.said').innerHTML=stillSaid;q('.vs').textContent=stillState;q('.replay').hidden=true;const p=q('.press');p.classList.remove('hit');p.classList.add('tapped');level=.9;draw(700)}
  // Back to the small starting panel.
  function ready(){freeze();box.classList.add('anim');q('.said').textContent='';q('.press').classList.remove('tapped');q('.vs').textContent='Tap and talk';level=0;goal=0;draw(0)}
  async function go(){const mine=++run,words=stillSaid.trim().split(/\s+/),said=q('.said'),holder=q('.said-box');
   // A stage per run: stop() drops its pending waits, so an old run can't carry on after a replay.
   // It pauses unless a good part of the panel is on screen.
   clock=stage(box,1.2,.3);const c=clock;
   c.tick((t,dt)=>{level+=(goal-level)*(1-Math.exp(-dt/130));draw(t)});c.start();
   await c.wait(500);
   box.classList.add('listening');q('.vs').textContent='Listening';
   for(let i=0;i<words.length;i++){
    if(i)said.appendChild(document.createTextNode(' '));const s=document.createElement('span');s.textContent=words[i];said.appendChild(s);
    holder.style.height=said.offsetHeight+'px';void s.offsetWidth;s.classList.add('on');
    goal=.65+Math.random()*.35;await c.wait(250);if(/[.,]$/.test(words[i])){goal=.15;await c.wait(330)}}
   goal=0;box.classList.remove('listening');q('.vs').textContent='You said';box.classList.add('said-all');await c.wait(550);
   unfold('.v-card','show-card');await c.wait(2600);q('.v-card').classList.add('open');
   const p=q('.press');p.classList.add('hit');await c.wait(280);p.classList.remove('hit');p.classList.add('tapped');unfold('.v-link','show-link');
   await c.wait(1700);if(mine!==run)return;q('.v-link').classList.add('open');q('.replay').hidden=false;c.stop()}
  function play(){box.classList.add('snap');ready();void box.offsetHeight;box.classList.remove('snap');
   if(!('IntersectionObserver' in window)){go();return}
   // Start only once the small panel is wholly inside the upper four fifths of the screen.
   inView=new IntersectionObserver(e=>{if(!e[e.length-1].isIntersecting||e[e.length-1].intersectionRatio<.99)return;inView.disconnect();inView=null;go()},{rootMargin:'0px 0px -20% 0px',threshold:.99});
   inView.observe(box)}
  box.addEventListener('click',e=>{if(e.target.closest('.replay')){ready();go()}});
  function pause(){if(!box.classList.contains('anim'))return;halt();box.classList.remove('listening');box.querySelectorAll('.said span').forEach(w=>w.classList.add('on'));box.classList.add('said-all');box.querySelectorAll('.v-step').forEach(s=>{const shown=box.classList.contains(s.matches('.v-card')?'show-card':'show-link');if(shown)s.classList.add('open')});if(box.classList.contains('show-card'))q('.replay').hidden=false}
  return{play,freeze,pause};
 })();

 // 3. Personal links: Kendall's pill moves from Opened to Booked (then starts over at Not opened yet).
 const links=(()=>{
  const words={new:['','Not opened yet'],opened:['opened','Opened'],booked:['booked','Booked']};
  let clock=null;
  function set(name){
   const row=document.getElementById('kendall-row'),pill=document.getElementById('kendall-pill');
   row.dataset.state=name;pill.className=('pill '+words[name][0]).trim();pill.querySelector('.lbl').textContent=words[name][1];
   row.classList.remove('won');return{row,pill}}
  function freeze(){if(clock)clock.stop();set('opened')}
  function pause(){if(clock)clock.stop();const pill=document.getElementById('kendall-pill');pill.classList.remove('tick','pop')}
  async function play(){freeze();clock=stage(document.getElementById('kendall-row'),1,.9);clock.start();
   for(;;){
    await clock.wait(2200);
    const{row,pill}=set('booked');void pill.offsetWidth;pill.classList.add('pop','tick');row.classList.add('won');
    await clock.wait(2400);pill.classList.remove('tick');
    await clock.wait(2000);set('new');
    await clock.wait(1700);set('opened')}}
  return{play,freeze,pause};
 })();

 // 4. The booking page: a guest taps Book, picks a day and a time, confirms, and it starts over.
 const booking=(()=>{
  const box=document.getElementById('bookdemo'),all=s=>box.querySelectorAll(s),q=s=>box.querySelector(s);
  let clock=null,month=null;
  // Real dates, from today: the day picked is the first Tuesday at least four days ahead.
  function dates(){
   const now=new Date(),today=new Date(now.getFullYear(),now.getMonth(),now.getDate()),pick=new Date(today);
   pick.setDate(pick.getDate()+4);while(pick.getDay()!==2)pick.setDate(pick.getDate()+1);
   const y=pick.getFullYear(),m=pick.getMonth(),cal=q('.bk-cal'),heads=[...cal.querySelectorAll('em')];
   q('.bk-month b').textContent=pick.toLocaleDateString('en-US',{month:'long',year:'numeric'});
   cal.textContent='';heads.forEach(h=>cal.appendChild(h));
   const add=(text,cls)=>{const open=/av-day/.test(cls),s=document.createElement(open?'button':'span');if(open)s.type='button';s.textContent=text;if(cls)s.className=cls;cal.appendChild(s)};
   month=pick;
   for(let i=0;i<(new Date(y,m,1).getDay()+6)%7;i++)add('');
   for(let d=1,n=new Date(y,m+1,0).getDate();d<=n;d++){
    const day=new Date(y,m,d),open=day>today&&day.getDay()%6!==0;
    add(d,[open?'av-day':'',+day===+today?'today':'',d===pick.getDate()?'bk-picked':''].filter(Boolean).join(' '))}
   const words=pick.toLocaleDateString('en-US',{weekday:'short',month:'short',day:'numeric'});
   all('.bk-short').forEach(e=>e.textContent=words);
   all('.bk-info img').forEach(i=>i.src=q('.pub-host img').src);
  }
  function show(name){all('.bk-view').forEach(v=>v.classList.toggle('on',v.classList.contains(name)))}
  function clear(){all('.hit,.sel').forEach(e=>e.classList.remove('hit','sel'))}
  function meeting(name,length){all('.bk-info b').forEach(e=>e.textContent=name);all('.bk-info span').forEach(e=>e.textContent=length+' · Google Meet')}
  function restore(){clear();dates();meeting('30 Minute Meeting','30 min');all('.bk-time').forEach(e=>e.textContent='10:30 AM')}
  function pause(){if(clock)clock.stop();all('.hit').forEach(e=>e.classList.remove('hit'))}
  function freeze(){pause();restore();show('bk-list')}
  // Someone tapping through it themselves.
  function go(name){show(name);const next=q('.'+name+' button:not(.bk-back)');if(next)next.focus({preventScroll:true})}
  box.addEventListener('click',e=>{
   const b=e.target.closest('button');if(!b)return;
   if(b.matches('.pub-book')){const li=b.closest('li');restore();meeting(li.querySelector('b').textContent,li.querySelector('small').textContent.split(' · ')[0]);go('bk-day')}
   else if(b.matches('.av-day')){all('.bk-cal .sel').forEach(x=>x.classList.remove('sel'));b.classList.add('sel');
    const words=new Date(month.getFullYear(),month.getMonth(),+b.textContent).toLocaleDateString('en-US',{weekday:'short',month:'short',day:'numeric'});
    all('.bk-short').forEach(x=>x.textContent=words);go('bk-times')}
   else if(b.closest('.bk-slots')){all('.bk-slots .sel').forEach(x=>x.classList.remove('sel'));b.classList.add('sel');all('.bk-time').forEach(x=>x.textContent=b.textContent);go('bk-form')}
   else if(b.matches('.bk-confirm'))go('bk-done');
   else if(b.matches('.bk-again')){restore();go('bk-list')}
   else if(b.matches('.bk-back'))go(b.closest('.bk-times')?'bk-day':'bk-times')});
  async function tap(el){el.classList.add('hit');await clock.wait(320);el.classList.remove('hit')}
  async function play(){freeze();clock=stage(box,1,.35);clock.start();
   for(;;){
    restore();show('bk-list');await clock.wait(1900);
    await tap(q('.pub-book'));show('bk-day');await clock.wait(1300);
    const day=q('.bk-picked')||q('.bk-cal .av-day');day.classList.add('sel');await clock.wait(950);
    show('bk-times');await clock.wait(1300);
    q('.bk-pick').classList.add('sel');await clock.wait(900);
    show('bk-form');await clock.wait(1500);
    await tap(q('.bk-confirm'));show('bk-done');await clock.wait(3600)}}
  dates();
  return{play,freeze,pause};
 })();

 // The calendar's asked-for windows draw in the first time they are seen.
 const calSeen='IntersectionObserver' in window?new IntersectionObserver(e=>{if(e[0].isIntersecting)e[0].target.classList.add('seen')},{threshold:.4}):null;

 // Motion only when wanted. Reduced motion gets the whole thing, still.
 function start(){
  const demos=[chat,voice,links,booking],cal=document.getElementById('cal');
  cal.classList.remove('anim','seen');if(calSeen)calSeen.disconnect();
  if(reduced.matches){demos.forEach(d=>d.freeze());return}
  if(calSeen){cal.classList.add('anim');calSeen.observe(cal)}
  demos.forEach(d=>d.play());
 }
 // The demo cards answer a tap. A demo whose control someone uses stops playing and stays as
 // they leave it; after 20 seconds of quiet the looping ones start again. Nothing is sent or booked.
 (()=>{
  const toast=document.createElement('p');toast.className='demo-toast';toast.setAttribute('role','status');toast.setAttribute('aria-live','polite');document.body.appendChild(toast);
  let gone=0;
  function say(words){toast.textContent=words;toast.classList.add('on');clearTimeout(gone);gone=setTimeout(()=>{toast.classList.remove('on');toast.textContent=''},2200)}
  const make=(tag,cls,text)=>{const e=document.createElement(tag);if(cls)e.className=cls;if(text!==undefined)e.textContent=text;return e};
  const act=(cls,name,text)=>{const b=make('button',cls,text);b.type='button';b.dataset.act=name;return b};

  async function copy(text){
   try{await navigator.clipboard.writeText(text);return true}catch(_){}
   const t=make('textarea','offscreen');t.value=text;document.body.appendChild(t);t.select();let ok=false;
   try{ok=document.execCommand('copy')}catch(_){}
   t.remove();return ok}
  async function copied(button,text){
   const ok=await copy(text),label=button.dataset.label||(button.dataset.label=button.textContent);
   button.style.minWidth=button.offsetWidth+'px';button.textContent=ok?'Copied':'Copy failed';say(ok?'Copied: '+text:'Your browser would not copy that.');
   setTimeout(()=>{button.textContent=label},1500)}

  // ── the calendar under a card ──
  const busy={'14':[[11,11.5,'Dana']],'15':[[8,8.5,'Drop-off']],'17':[[8,8.5,'Drop-off'],[11,12,'Design review'],[13.5,14.5,'Dentist']],'18':[[8,8.5,'Drop-off'],[10.5,11,'Standup'],[12,13,'Lunch with Dana']]};
  const windowsOf=card=>[...card.querySelectorAll('.mcp-windows li')].map(li=>{
   const m=li.textContent.match(/(\w{3} (\d+) \w{3}), (\d+):(\d+) (AM|PM) to (\d+):(\d+) (AM|PM)/);
   const at=(h,min,half)=>h%12+(half==='PM'?12:0)+min/60;
   return m&&{day:m[1],date:m[2],from:at(+m[3],+m[4],m[5]),to:at(+m[6],+m[7],m[8])}}).filter(Boolean);
  function block(cls,from,to){const e=make('div',cls);e.style.top=(from-7)/9*100+'%';e.style.height=(to-from)/9*100+'%';return e}
  function drawCalendar(card){
   const cal=make('div','cal'),grid=make('div','cal-grid'),side=make('div','cal-axis-col'),axis=make('div','cal-axis');
   for(let h=7;h<=16;h++){const s=make('span','',(h%12||12)+(h<12?'am':'pm'));s.style.top=(h-7)/9*100+'%';axis.appendChild(s)}
   side.append(make('div','cal-head'),axis);grid.appendChild(side);
   for(const w of windowsOf(card)){
    const col=make('div','cal-col'),day=make('div','cal-day');col.append(make('div','cal-head',w.day),day);
    for(let h=8;h<16;h++){const l=make('div','cal-line');l.style.top=(h-7)/9*100+'%';day.appendChild(l)}
    day.appendChild(block('blk hours',9,15));
    for(const[from,to,name]of busy[w.date]||[]){const e=block(to-from<1?'blk event short':'blk event',from,to);e.appendChild(make('b','',name));day.appendChild(e)}
    day.appendChild(block('blk asked',w.from,w.to));grid.appendChild(col)}
   const legend=document.querySelector('#cal .cal-legend');
   cal.appendChild(grid);if(legend)cal.appendChild(legend.cloneNode(true));
   return cal}
  function holder(card){
   let wrap=card.querySelector(':scope>.cal-wrap');
   if(wrap)return wrap;
   wrap=make('div','cal-wrap');const inner=make('div');wrap.appendChild(inner);
   let cal=card.querySelector(':scope>.cal');
   if(!cal){cal=drawCalendar(card);wrap.hidden=true}
   cal.classList.add('seen');inner.appendChild(cal);card.appendChild(wrap);return wrap}
  const label=(card,open)=>{const b=card.querySelector('[data-act=show-cal]');if(b){b.textContent=open?'Hide my calendar':'Show my calendar';b.setAttribute('aria-expanded',String(open))}};
  function calendar(card,open){
   const wrap=holder(card);
   if(open===undefined)open=wrap.hidden;
   label(card,open);
   if(open===!wrap.hidden)return wrap;
   clearTimeout(wrap.done);
   if(open){wrap.hidden=false;wrap.style.height='0px'}else wrap.style.height=wrap.offsetHeight+'px';
   void wrap.offsetHeight;
   wrap.style.height=(open?wrap.firstElementChild.offsetHeight:0)+'px';
   wrap.done=setTimeout(()=>{wrap.style.height='';wrap.hidden=!open},reduced.matches?0:380);
   return wrap}

  // ── offer card → Link ready, and back ──
  function readyFor(card){
   const step=card.closest('.v-card');if(step)return[card.closest('.voice').querySelector('.v-link')];
   const out=[];
   for(let n=card.nextElementSibling;n;n=n.nextElementSibling){
    if(n.matches('.tapline')){out.push(n);continue}
    if(n.matches('.mcp.ok')){out.push(n);return out}
    break}
   return null}
  function offerFor(ready){
   const voiceBox=ready.closest('.voice');if(voiceBox)return voiceBox.querySelector('.v-card .mcp');
   for(let n=ready.previousElementSibling;n;n=n.previousElementSibling)if(n.querySelector('[data-act=create]'))return n;
   return null}
  function readyCard(name){
   const code=name==='Marcus'?'m4q8tn':'k7x2p9',card=make('div','mcp ok in'),brand=make('span','brand-tag'),url=make('div','mcp-url'),row=make('div','mcp-actions');
   brand.append(make('i'),'BookMeet');
   url.append(make('span','mcp-input','bookmeet.date/i/'+code),act('fb mcp-btn','copy-link','Copy link'));
   row.append(act('fb mcp-btn primary','copy-msg','Copy message'),act('fb mcp-btn','reset','Change'),act('fb mcp-btn','reset','Cancel link'));
   card.append(brand,make('h4','','Link ready for '+name),make('p','mcp-p','It takes one booking.'),url,row,make('p','mcp-muted','Send it to '+name+' yourself; BookMeet does not send it.'));
   return card}
  function create(card,button){
   if(button.classList.contains('tapped'))return say('That link is already made.');
   if(!button.dataset.label)button.dataset.label=button.textContent;
   if(button.textContent==='Allow outside my hours'){button.textContent='Save changes';return say('Outside hours allowed. Now tap Save changes.')}
   button.textContent=button.dataset.label==='Create link'?'Link created':'Saved';button.classList.add('tapped');button.setAttribute('aria-disabled','true');
   const ready=readyFor(card);
   if(!ready){const made=readyCard((card.querySelector('h4').textContent.match(/for (\w+)|Change (\w+)/)||[])[1]||'Kendall');made.dataset.made='1';card.after(made)}
   else if(ready[0].matches('.v-step')){const s=ready[0];s.classList.remove('gone');
    if(s.closest('.voice').classList.contains('anim')){s.closest('.voice').classList.add('show-link');s.style.height=s.firstElementChild.offsetHeight+'px';setTimeout(()=>s.classList.add('open'),reduced.matches?0:1150)}}
   else ready.forEach(n=>{n.classList.remove('gone');n.classList.add('in')});
   say('Link ready. This is a demo, so nothing was made.')}
  function restart(card){
   const button=card.querySelector('[data-act=create]');
   if(button){if(button.dataset.label)button.textContent=button.dataset.label;else if(button.textContent==='Link created')button.textContent='Create link';
    button.classList.remove('tapped','hit');button.removeAttribute('aria-disabled')}
   const ready=readyFor(card);
   if(ready)ready.forEach(n=>{
    if(n.dataset.made)return n.remove();
    if(n.matches('.v-step')){n.classList.remove('open');n.style.height='';n.closest('.voice').classList.remove('show-link');if(!n.closest('.voice').classList.contains('anim'))n.classList.add('gone')}
    else n.classList.add('gone')});
   if(card.querySelector(':scope>.cal-wrap'))calendar(card,false);
   else if(card.querySelector(':scope>.cal'))calendar(card,false);
   if(button)button.focus({preventScroll:true})}

  // ── which demo was used ──
  const players=[[document.getElementById('chat'),chat],[document.getElementById('voicedemo'),voice],[document.getElementById('bookdemo'),booking],[document.querySelector('#control .app'),links]];
  const idle=new Map();
  function hold(target){
   for(const[root,demo]of players){
    if(!root.contains(target))continue;
    demo.pause();clearTimeout(idle.get(root));
    if(demo===voice)return; // it plays once; "Play again" is there
    const wait=()=>idle.set(root,setTimeout(()=>{
     const on=document.activeElement;
     if(root.contains(on)&&on.matches(':focus-visible'))return wait();
     if(!reduced.matches)demo.play()},20000));
    wait()}}
  // Only using a control holds a demo: a click on it, or keyboard focus. A finger that lands
  // on a demo to scroll the page must change nothing, so don't listen for touches or presses.
  document.addEventListener('focusin',e=>{if(e.target.matches(':focus-visible'))hold(e.target)});

  document.addEventListener('click',e=>{
   const button=e.target.closest('button');
   if(!button)return;
   const what=button.dataset.act,card=button.closest('.mcp');
   // The booking page's own buttons carry no data-act; "Play again" must not hold what it
   // starts, and a "demo" button changes nothing, so the demo plays on.
   if(what?what!=='demo':button.closest('#bookdemo'))hold(button);
   if(!what)return;
   if(what==='create')create(card,button);
   else if(what==='show-cal'){const wrap=holder(card),open=wrap.hidden;calendar(card,open);say(open?'Calendar shown.':'Calendar hidden.');
    const feed=card.closest('.feed');if(feed&&open)setTimeout(()=>wrap.scrollIntoView({block:'nearest'}),400)}
   else if(what==='window'){
    const items=[...card.querySelectorAll('[data-act=window]')],i=items.indexOf(button);
    const wrap=calendar(card,true);
    items.forEach((b,j)=>b.setAttribute('aria-pressed',String(i===j)));
    wrap.querySelectorAll('.blk.asked').forEach((b,j)=>b.classList.toggle('pick',i===j));
    say('Marked on the calendar: '+button.firstElementChild.textContent)}
   else if(what==='reset'){const offer=card.querySelector('[data-act=create]')?card:offerFor(card);if(offer){restart(offer);say('Back to the start.')}else say('Demo only.')}
   else if(what==='copy-link'){const url=card&&card.querySelector('.mcp-input');copied(button,url?url.textContent:'bookmeet.date/i/k7x2p9')}
   else if(what==='copy-msg'){const url=card.querySelector('.mcp-input');copied(button,'Here are some times that work: '+url.textContent)}
   else say('Demo only.')});
 })();

 reduced.addEventListener('change',start);
 start();
})();
// Beta signup: check the fields, send them to this site, show the confirmation. Without
// scripts the form posts as it is and the server answers with this page.
(()=>{
 const form=document.getElementById('beta-form'),done=document.getElementById('beta-done');
 if(!form)return;
 form.noValidate=true;
 const fail=document.getElementById('beta-fail'),button=form.querySelector('[type=submit]');
 const checks=[
  ['beta-name',v=>v?'':'Enter your name.'],
  ['beta-email',v=>!v?'Enter your email address.':/^[^\s@]+@[^\s@]+\.[^\s@]{2,}$/.test(v)?'':'Enter an email address like name@example.com.']
 ];
 function mark(id,message){const input=document.getElementById(id),err=document.getElementById(id+'-err');
  err.textContent=message;err.hidden=!message;if(message)input.setAttribute('aria-invalid','true');else input.removeAttribute('aria-invalid')}
 // Once a field has been flagged, clear the message as soon as it is put right.
 form.addEventListener('input',e=>{const c=checks.find(x=>x[0]===e.target.id);if(c&&e.target.hasAttribute('aria-invalid'))mark(c[0],c[1](e.target.value.trim()))});
 form.addEventListener('submit',async e=>{e.preventDefault();let first=null;
  for(const[id,test]of checks){const input=document.getElementById(id),message=test(input.value.trim());mark(id,message);if(message&&!first)first=input}
  if(first){first.focus();return}
  const data=new FormData(form),send={ai:data.getAll('ai')};
  for(const key of['name','email','current_tool','t','hp_extra'])send[key]=data.get(key)||'';
  button.disabled=true;fail.hidden=true;
  try{
   const answer=await fetch('/beta',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(send)});
   const out=await answer.json().catch(()=>({}));
   if(!answer.ok||!out.ok)throw new Error(answer.status===400||answer.status===409?out.error:'');
   form.hidden=true;done.textContent="You're on the list. We'll be in touch as soon as the beta opens.";
   done.focus({preventScroll:true});done.closest('.beta-panel').scrollIntoView({block:'nearest'});
  }catch(err){
   fail.textContent=err.message||"We couldn't save that just now. Try again in a few minutes, or email support@bookmeet.date.";
   fail.hidden=false;button.disabled=false;
  }});
})();
// The app's particle field (branding/js/bookmeet-background.js), inlined and confined to the hero. Still frame for reduced motion; pauses when hidden or scrolled away.
(()=>{
 const zone=document.querySelector('.hero-zone');
 const canvas=document.createElement('canvas');canvas.id='bm-field';canvas.setAttribute('aria-hidden','true');zone.prepend(canvas);
 const ctx=canvas.getContext('2d');if(!ctx)return;
 const reduced=matchMedia('(prefers-reduced-motion: reduce)');
 // Colours come from the theme variables, so the field follows light and dark with the page.
 const dark=matchMedia('(prefers-color-scheme: dark)');let ink={};
 function palette(){const v=getComputedStyle(document.documentElement),g=n=>v.getPropertyValue(n).trim();ink={bg:g('--field-bg'),star:g('--field-star'),line:g('--field-line'),shade:g('--field-shade')}}
 palette();
 let width=0,height=0,raf=0,last=0,start=performance.now(),px=0,py=0,tx=0,ty=0,pointerX=-1000,pointerY=-1000,visible=true;
 const stars=Array.from({length:420},(_,i)=>({x:((i*7919)%997)/997,y:((i*6271)%991)/991,a:.08+((i*13)%13)/100}));
 function resize(){width=zone.clientWidth+40;height=zone.clientHeight+40;const d=Math.min(devicePixelRatio||1,1.5);canvas.width=Math.round(width*d);canvas.height=Math.round(height*d);ctx.setTransform(d,0,0,d,0,0);paint(0)}
 function paint(time){
  px+=(tx-px)*.055;py+=(ty-py)*.055;
  canvas.style.transform='translate3d('+(-px*10).toFixed(2)+'px,'+(-py*7).toFixed(2)+'px,0)';
  ctx.fillStyle=ink.bg;ctx.fillRect(0,0,width,height);
  for(const s of stars){ctx.fillStyle='rgba('+ink.star+','+s.a+')';ctx.fillRect(s.x*width+px*9,s.y*height+py*6,1,1)}
  const mobile=width<741,planes=mobile?30:48,half=Math.max(width*.43,mobile?260:440),depth=half*.33;
  for(let j=0;j<planes;j++){
   const z=(j/(planes-1)-.5)*2,angle=z*.64+.28*Math.sin(z*2.1+time)+time*.08+px*.22;
   const span=half*(1+.14*Math.abs(z)),cy=height*.48+z*height*.70+py*20;
   const corners=[[-span,-depth],[span,-depth],[span,depth],[-span,depth]].map(([x,y])=>[width*.5+x*Math.cos(angle)-y*Math.sin(angle)+px*45,cy+(x*Math.sin(angle)+y*Math.cos(angle))*(.47+py*.025)]);
   for(let k=0;k<4;k++){
    const a=corners[k],b=corners[(k+1)%4],n=Math.min(mobile?78:125,Math.max(10,Math.floor(Math.hypot(b[0]-a[0],b[1]-a[1])/4)));
    for(let q=0;q<n;q++){
     const f=q/n;let x=a[0]+(b[0]-a[0])*f,y=a[1]+(b[1]-a[1])*f;
     const dx=x-pointerX,dy=y-pointerY,dist=Math.hypot(dx,dy),near=Math.max(0,1-dist/200);
     if(dist>1&&near>0){x+=dx/dist*near*14;y+=dy/dist*near*14}
     const quiet=Math.min(1,.48+Math.abs(x-width*.5)/(width*.38));
     const alpha=(.20+.24*(.5+.5*Math.sin(q*.87+j*1.4+time*2))+near*.24)*quiet;
     ctx.fillStyle='rgba('+ink.line+','+alpha+')';const size=near>.1?1.15:.8;ctx.fillRect(x,y,size,size);
    }
   }
  }
  const shade=ctx.createRadialGradient(width*.5,height*.34,0,width*.5,height*.34,width*.54);shade.addColorStop(0,'rgba('+ink.shade+',.34)');shade.addColorStop(1,'rgba('+ink.shade+',0)');ctx.fillStyle=shade;ctx.fillRect(0,0,width,height);
 }
 const may=()=>!document.hidden&&!reduced.matches&&visible;
 function frame(now){raf=0;if(!may())return;if(now-last>40){last=now;paint((now-start)*.00012)}raf=requestAnimationFrame(frame)}
 function resume(){if(may()&&!raf)raf=requestAnimationFrame(frame)}
 function halt(){if(raf){cancelAnimationFrame(raf);raf=0}}
 addEventListener('resize',resize,{passive:true});
 dark.addEventListener('change',()=>{palette();paint(0)});
 if('ResizeObserver' in window)new ResizeObserver(()=>{if(Math.abs(zone.clientHeight+40-height)>2||Math.abs(zone.clientWidth+40-width)>2)resize()}).observe(zone);
 zone.addEventListener('pointermove',e=>{if(reduced.matches||e.pointerType==='touch')return;const r=zone.getBoundingClientRect();tx=((e.clientX-r.left)/r.width-.5)*2;ty=((e.clientY-r.top)/r.height-.5)*2;pointerX=e.clientX-r.left+20;pointerY=e.clientY-r.top+20},{passive:true});
 zone.addEventListener('pointerleave',()=>{tx=0;ty=0;pointerX=-1000;pointerY=-1000});
 document.addEventListener('visibilitychange',()=>{if(document.hidden)halt();else resume()});
 if('IntersectionObserver' in window)new IntersectionObserver(e=>{visible=e[0].isIntersecting;if(visible)resume()}).observe(zone);
 reduced.addEventListener('change',()=>{halt();tx=ty=px=py=0;pointerX=pointerY=-1000;paint(0);resume()});
 resize();resume();
})();
