"use strict";
const $ = q => document.querySelector(q);
const labels = {en:"English",ja:"日本語",es:"Español",ko:"한국어","zh-Hans":"简体中文","zh-Hant":"繁體中文"};
const ids = ["flashlight","hitch","tarp","parity","pubsub","architecture"];
const sources = [
  "flashlight/blob/main/docs/query.md",
  "hitch/blob/v0.16.0/docs/specification.md#storage-and-routing",
  "tarp/blob/v0.26.0/README.md",
  "tarp/blob/v0.26.0/docs/format.md#sealed-data-parity",
  "flashlight/blob/main/docs/changes.md#consume-changes",
  "flashlight/blob/main/scripts/check-hitch.sh"
];
const repository = "https://github.com/anaregdesign/";
const colors = [...tones,"#ff9a68","#6df3c7","#8fbaff"];
const media = matchMedia("(prefers-reduced-motion: reduce)");
const lang = $("#lang");
const pref = "flashlight.story.";
function stored(key) {
  try { return localStorage.getItem(pref+key); } catch { return null; }
}
function remember(key,value) {
  try { localStorage.setItem(pref+key,value); } catch { /* Private browser */ }
}
function locale(list) {
  for(const code of list) {
    const key=code.toLowerCase().replaceAll("_","-"), base=key.split("-")[0];
    if(base==="zh") return /-hans\b/.test(key) ? "zh-Hans" : /-(hant|hk|tw|mo)\b/.test(key) ? "zh-Hant" : "zh-Hans";
    if(Object.hasOwn(labels,base)) return base;
  }
  return "en";
}
const query = new URL(location.href).searchParams.get("lang");
const manual = query || stored("language");
let choice = Object.hasOwn(labels,manual) ? manual : "auto";
let paused = stored("motion")===null ? media.matches : stored("motion")==="off";
let current, t, timer;
const state = {layers:false, filtered:false, stopped:0, record:0, lost:0, restored:false,
  sent:false, ack:[false,false], read:false, step:-1};
const arrow = '<span aria-hidden="true">↗</span>';
const play = '<svg viewBox="0 0 20 20" aria-hidden="true"><path d="M5 2.5 17 10 5 17.5Z" fill="currentColor"/></svg>';
const pause = '<svg viewBox="0 0 20 20" aria-hidden="true"><path d="M6.5 3v14m7-14v14" stroke="currentColor" stroke-width="3.4"/></svg>';
function motion() {
  document.documentElement.classList.toggle("still",paused);
  const button = $("#motion");
  button.innerHTML = paused ? play : pause;
  button.title = paused ? t.resume : t.pause;
  button.setAttribute("aria-label",button.title);
  window.dispatchEvent(new Event("motionchange"));
}
function action(key,text,disabled=false,style="") {
  return `<button class="${style}" data-act="${key}" ${disabled?"disabled":""}>${text}</button>`;
}
function section(i,key,heading,demo,extra="") {
  const title = t[key+"Title"], detail = t[key+"Detail"];
  return `<section id="${ids[i]}" style="--tone:${colors[i]}" aria-labelledby="title${i}">
    <div class="prose">
      <div class="eyebrow"><b>0${i+1}</b>${heading}</div>
      <h2 id="title${i}">${title}</h2>
      <p>${t[key+"Intro"]}</p><p>${t[key+"Body"]}</p>${extra}
      <details><summary>${t[key+"More"]}</summary>
        <p>${detail}</p><a href="${repository+sources[i]}">${t.more} ${arrow}</a>
      </details>
      ${otherPosts(i)}
    </div>
    <div class="panel" role="group" aria-label="${t.model} · ${heading}">
      <div class="panelTop"><span>${t.model}</span><i></i><i></i><i></i></div>
      <div id="${ids[i]}-demo">${demo()}</div>
    </div>
  </section>`;
}
const status = text => `<p class="status" role="status">${text}</p>`;
function indexDemo() {
  const on = state.filtered;
  const articles = [
    ["007",t.ren,4,27],["018",t.aki,5,19],["042",t.aki,5,3],["057",t.mio,5,8],["068",t.aki,12,1]
  ].map(([id,author,m,d],i)=>({id,author,m,d,title:t.posts[i]}));
  const found = on ? articles.filter(a=>a.author===t.aki && a.m===5).sort((a,b)=>a.d-b.d) : articles;
  const date = new Intl.DateTimeFormat(current,{month:"short",day:"numeric"});
  return `<div class="demoTitle">${on?t.results:t.all}<span>${found.length} / 5</span></div>
    <div class="posts ${on?"filtered":""}">${found.map(a=>`<div class="post"><code>${a.id}</code><b>${a.title}</b><span>${a.author}</span><time>${date.format(new Date(2026,a.m-1,a.d))}</time></div>`).join("")}</div>
    <div class="buttons">${action("filter",on?t.clear:t.filter)}</div>${status(on?t.fAfter:t.fBefore)}`;
}
function raftDemo() {
  const n = state.stopped;
  const row = (group,range,leader)=>`<tr><th scope="row">${t.shard} ${group}<code>${range}</code></th>`+
    [1,2,3].map(k=>`<td class="${k<=n?"lost":k===leader?"active":""}"><span>${k<=n?"×":k===leader?"◆":"◇"}</span>${k<=n?t.offline:k===leader?t.leader:t.copy}</td>`).join("")+"</tr>";
  return `<div class="demoTitle">${t.quorum} <span>${3-n} / 3</span></div>
    <table><thead><tr><th>Raft</th>${[1,2,3].map(i=>`<th scope="col">Store ${i}</th>`).join("")}</tr></thead>
    <tbody>${row("A","000–049",n===0?1:n===1?3:0)}${row("B","050–099",n===2?0:2)}</tbody></table>
    <div class="light ${n===2?"danger":""}">${n===2?t.blocked:t.saved}</div>
    <div class="buttons">${action("stop",t.stop,n===2)}${action("restore",t.restore,n===0,"alt")}</div>
    ${status(t.hStatus[n])}`;
}
function diskDemo() {
  const n = state.record;
  const rows = [[2,"042"],[3,"057"],[4,"068"],[5,"042"]];
  return `<div class="lookup"><b>${t.index}</b><code>042</code>→<code>${n?"04":"01"}</code></div>
    <div class="demoTitle">${t.data}</div>
    <div class="log ${n===2?"reading":""}">${rows.map(([i,id],k)=>`<div class="record ${k===(n?3:0)?"active":k===3?"empty":""}">
      <code>0${k+1}</code>${k===3&&!n?"···":`<code>${id}</code><span>${t.posts[i]}</span>`}</div>`).join("")}</div>
    <div class="buttons">${action("edit",n===0?t.change:n===1?t.find:t.reset)}</div>${status(t.tStatus[n])}`;
}
function parityDemo() {
  const {lost,restored}=state;
  const bits=[1,0,1], parity=bits.reduce((a,b)=>a^b);
  for(let k=0;k<lost;k++) bits[k]=null;
  if(restored) bits[0]=parity^bits[1]^bits[2];
  return `<div class="demoTitle">XOR<span>3 + 1</span></div>
    <div class="bits">${[...bits,parity].map((b,i)=>`<div class="${i===3||(!i&&restored)?"active":b===null?"lost":""}"><small>${i===3?t.parity:"0"+(i+1)}</small><b>${b??"?"}</b></div>`).join("")}</div>
    <div class="equation">${bits.map(b=>b??"?").join(" ⊕ ")} = ${parity}</div>
    <div class="buttons">${action("damage",t.damage,lost===2)}${action("repair",t.repair,lost!==1,"alt")}${action("parityReset",t.reset,!lost&&!restored,"plain")}</div>
    ${status(t.pStatus[restored?3:lost])}`;
}
function pubDemo() {
  const {sent,ack}=state;
  return `<div class="topic ${sent?"active":""}"><code>posts / 042</code><b>${sent?"●":"○"} &nbsp;Topic</b></div>
    <div class="fork ${sent?"sending":""}"></div>
    <div class="workers">${t.workers.map((w,i)=>`<div class="${ack[i]?"active":""}"><b>${w}</b><small>${ack[i]?"✓ "+t.done:sent?t.received:t.waiting}</small>${action("ack"+i,t.ack,!sent||ack[i],"alt")}</div>`).join("")}</div>
    <div class="buttons">${action("send",sent?t.reset:t.publish)}</div>
    ${status(t.mStatus[sent?1+ack.filter(Boolean).length:0])}`;
}
const demos = [indexDemo,raftDemo,diskDemo,parityDemo,pubDemo];
function routeDemo() {
  const read=state.read;
  const flow=(from,to)=>`<svg class="links" viewBox="0 0 600 54" preserveAspectRatio="none" aria-hidden="true">${to.map((x,i)=>`<path class="${i===(read&&to.length===2?1:0)?"signal":""}" d="M${from} 0C${from} 30 ${x} 24 ${x} 54"/>`).join("")}</svg>`;
  return `<div class="buttons modes">${[t.write,t.read].map((x,i)=>`<button data-act="route${i}" aria-pressed="${read===Boolean(i)}">${x}</button>`).join("")}</div>
    <div class="route ${read?"reverse":""}">
      <div class="client">${t.app} <code>042</code></div>
      ${flow(300,[150,450])}
      <div class="nodes">${[1,2].map(i=>`<div class="${i===(read?2:1)?"lit":""}">${icon(0)}<b>Flashlight ${i}</b><small>Hitch SDK</small></div>`).join("")}</div>
      ${flow(read?450:150,[100,300,500])}
      <div class="nodes stores">${[1,2,3].map(i=>`<div class="${read&&i!==1?"":"lit"}"><b>Store ${i}</b><small>${icon(2)}Tarp</small></div>`).join("")}</div>
      ${read?"":'<svg class="links replica" viewBox="0 0 600 60" preserveAspectRatio="none" aria-hidden="true"><path class="signal" d="M100 0v14q0 8 8 8H292q8 0 8-8V0M100 0v38q0 8 8 8H492q8 0 8-8V0"/></svg>'}
    </div>`;
}
function routeText() {
  return (state.read?t.readSteps:t.writeSteps).map(x=>`<li>${x}</li>`).join("");
}
function architecture() {
  return `<section id="architecture" style="--tone:${colors[5]}" aria-labelledby="title5">
    <div class="prose"><div class="eyebrow"><b>06</b>${t.setup}</div>
      <h2 id="title5">${t.aTitle}</h2><p>${t.aIntro}</p>
      <ol id="steps" aria-live="polite">${routeText()}</ol>
      <p>${t.aNote}</p><a class="source" href="${repository+sources[5]}">${t.source} ${arrow}</a>${otherPosts(5)}
    </div>
    <div class="panel"><div class="panelTop"><span>${t.route}</span><i></i><i></i><i></i></div><div id="architecture-demo">${routeDemo()}</div></div>
  </section>`;
}
// URLs keep a manually selected language. Browser-default links follow the visitor's locale.
function storyAddress(id="",anchor="") {
  const parts = [];
  if(id) parts.push("article="+id);
  if(choice!=="auto") parts.push("lang="+choice);
  return "./"+(parts.length?"?"+parts.join("&amp;"):"")+(anchor?"#"+anchor:"");
}
function directory(ui) {
  return `<section id="learn" aria-labelledby="library-heading">
    <div class="eyebrow"><b>07</b>${ui.notes} · ${window.lessons.length}</div>
    <h2 id="library-heading">${ui.browse}</h2>
    <div class="shelves">${names.map((name,i)=>`<div class="shelf" style="--tone:${tones[i]}">
      <h3>${icon(i)}${name}</h3>
      ${window.lessons.filter(item=>item.layer===i).map(item=>`<a href="${storyAddress(item.id)}">
        <strong>${item.term}</strong><span>${item.copy[current][0]}</span><b aria-hidden="true">↗</b></a>`).join("")}
    </div>`).join("")}</div>
  </section>`;
}
function otherPosts(i) {
  const products=[0,1,2,2,0,1];
  const shortlist=[["wire","apply"],["mvcc","transaction"],["btree","compaction"],["lru"],["projections"],["journal"]];
  const list=window.lessons.filter(item=>shortlist[i].includes(item.id));
  if(!list.length) return "";
  return `<div class="related" style="--tone:${tones[products[i]]}"><span>${overview[current].more}</span>${list.map(item=>`<a href="${storyAddress(item.id)}">${item.term} ${arrow}</a>`).join("")}</div>`;
}
function readerPage(item,ui) {
  const [headline,problem,method,limit]=item.copy[current];
  const idx=window.lessons.indexOf(item);
  const next=window.lessons[idx+1];
  const i=item.layer;
  return `<div id="reading" class="reader" style="--tone:${tones[i]}">
    <a class="return" href="${storyAddress("","learn")}">← ${ui.notes}</a>
    <div class="eyebrow">${icon(i)} ${names[i]} <span> / </span> ${item.term}</div>
    <h1>${headline}</h1>
    <p class="opening">${problem}</p>
    ${example(item.id)}
    <p>${method}</p>
    <p>${limit}</p>
    <a class="source" href="${item.source}">${names[i]} · ${t.more} ${arrow}</a>
    <div class="further">
      <a href="${storyAddress("",ids[i])}"><small>${t.model}</small><b>← ${names[i]}</b></a>
      ${next?`<a href="${storyAddress(next.id)}"><small>${ui.next}</small><b>${next.term} →</b></a>`:`<a href="${storyAddress("","learn")}"><small>Flashlight</small><b>${ui.notes} →</b></a>`}
    </div>
  </div>`;
}
function introPage(ui) {
  return `<div class="lead">
    <div class="eyebrow"><i></i>${t.guide}</div>
    <h1>${t.headline[0]}<br><span>${t.headline[1]}</span></h1>
    <p>${t.intro}</p>
    <div class="roles">${names.map((name,i)=>`<a href="#${ids[i]}" style="--tone:${tones[i]}">
      <b>${icon(i)}${name}</b><span>${ui.roles[i]}</span></a>`).join("")}</div>
    <div class="buttons"><a class="primary" href="#flashlight">${t.explore}<span aria-hidden="true">↓</span></a>
      <button class="alt" id="demo" data-act="play"></button>
      <a href="#learn" class="mini-nav">${ui.notes} ↓</a></div>
    <div id="trace" role="status"></div></div>
    <div class="art">
      <div class="choose-map" role="group" aria-label="${t.model}">
        <button data-act="map" aria-pressed="${!state.layers}">${ui.map}</button>
        <button data-act="layers" aria-pressed="${state.layers}">${ui.stack}</button>
      </div>
      <div class="drawing">${state.layers?drawStack(t):topology(t,ui)}</div>
      <a class="exampleLink" href="#architecture">${t.setup} · ${t.write} / ${t.read} ↓</a>
    </div>`;
}
function showTrace() {
  const i = state.step;
  $(".drawing").dataset.step=i;
  if(state.layers) {
    $(".stack").classList.toggle("playing",i>=0);
    document.querySelectorAll(".layer").forEach(el=>el.classList.toggle("highlight",el.classList.contains("l"+i)));
  }
  $("#demo").innerHTML = play+(i===2?t.replay:t.demo);
  $("#trace").innerHTML = i<0?"":`<b style="color:${tones[i]}">0${i+1}</b> ${t.trace[i]}`;
}
function render() {
  clearTimeout(timer);
  current=choice==="auto"?locale(navigator.languages?.length?navigator.languages:[navigator.language||"en"]):choice;
  t=window.translations[current];
  const ui=overview[current];
  const slug=new URL(location.href).searchParams.get("article");
  const item=window.lessons.find(it=>it.id===slug);
  document.documentElement.lang=current;
  document.title=(item?item.copy[current][0]:t.title)+" · Flashlight";
  document.querySelector('meta[name="description"]').content=item?item.copy[current][1]:t.intro.replace("\n"," ");
  $("#skip").textContent=t.skip;
  $("#skip").href=item?"#reading":"#flashlight";
  $(".brand").setAttribute("href",item?storyAddress().replaceAll("&amp;","&"):"#top");
  lang.innerHTML=Object.entries({auto:t.auto,...labels}).map(([code,name])=>`<option value="${code}">${name}</option>`).join("");
  lang.value=choice;
  lang.setAttribute("aria-label",t.lang);
  $(".picker span").textContent=labels[current];
  $("nav").setAttribute("aria-label",t.nav);
  const dest=id=>item?storyAddress("",id):"#"+id;
  $("nav").innerHTML=[...names,t.parity,"Pub/Sub",t.setup,ui.notes].map((x,i)=>`<a href="${dest(ids[i]||"learn")}" style="--tone:${colors[i]||tones[0]}">${x}</a>`).join("");
  $(".intro").hidden=!!item;
  if(item){
    $("article").innerHTML=readerPage(item,ui);
  }else{
    $(".hero").innerHTML=introPage(ui);
    $("article").innerHTML=section(0,"f",names[0],indexDemo)
      +section(1,"h","Hitch · Multi-Raft",raftDemo,`<p>${t.raft}</p><p class="hint">${t.split}</p>`)
      +section(2,"t","Tarp",diskDemo)+section(3,"p","Tarp · XOR",parityDemo)
      +section(4,"m","Flashlight × Hitch · Pub/Sub",pubDemo)+architecture()+directory(ui);
    showTrace();
  }
  $("footer").innerHTML=`<p>${t.summary}</p><div class="bottom"><span>${t.code}</span>${names.map((x,i)=>`<a style="--tone:${tones[i]}" href="${repository+x.toLowerCase()}">${x} ${arrow}</a>`).join("")}<a href="#top">${t.top} ↑</a></div>`;
  motion();
  progress();
}
function trace() {
  clearTimeout(timer);
  state.step=0;
  function advance() {
    showTrace();
    if(state.step<2) timer=setTimeout(()=>{state.step++;advance();},2300);
    else timer=setTimeout(()=>{
      $(".drawing").dataset.step=-1;
      if(state.layers) $(".stack").classList.toggle("playing",false);
      state.step=-1;
    },4200);
  }
  advance();
}
function doAction(key) {
  switch(key) {
    case "filter": state.filtered=!state.filtered; return 0;
    case "stop": state.stopped=Math.min(2,state.stopped+1); return 1;
    case "restore": state.stopped=0; return 1;
    case "edit": state.record=(state.record+1)%3; return 2;
    case "damage": state.restored=false; state.lost=Math.min(2,state.lost+1); return 3;
    case "repair": state.restored=state.lost===1; if(state.restored) state.lost=0; return 3;
    case "parityReset": state.lost=0; state.restored=false; return 3;
    case "send": state.sent=!state.sent; state.ack=[false,false]; return 4;
    case "ack0": case "ack1": if(state.sent) state.ack[Number(key.at(-1))]=true; return 4;
    case "route0": case "route1": state.read=key==="route1"; return 5;
  }
}
document.addEventListener("click",event=>{
  const btn=event.target.closest("[data-act]");
  if(!btn||btn.disabled) return;
  const key=btn.dataset.act;
  if(key==="play") return trace();
  if(key==="map"||key==="layers"){
    state.layers=key==="layers";
    document.querySelectorAll(".choose-map button").forEach(button=>{
      button.setAttribute("aria-pressed",String(button===btn));
    });
    $(".drawing").innerHTML=state.layers?drawStack(t):topology(t,overview[current]);
    showTrace();
    return;
  }
  const i=doAction(key), panel=$("#"+ids[i]+"-demo");
  panel.innerHTML=i===5?routeDemo():demos[i]();
  if(i===5) $("#steps").innerHTML=routeText();
  const next=panel.querySelector(`[data-act="${key}"]:enabled`)||panel.querySelector("button:enabled");
  next?.focus({preventScroll:true});
});
$("#motion").onclick=()=>{
  paused=!paused;
  remember("motion",paused?"off":"on");
  motion();
};
media.addEventListener("change",()=>{
  if(!stored("motion")) {paused=media.matches;motion();}
});
lang.onchange=()=>{
  const anchor=[...document.querySelectorAll("section")].reverse().find(el=>el.getBoundingClientRect().top<innerHeight*.35);
  choice=lang.value;
  remember("language",choice);
  const url=new URL(location.href);
  if(choice==="auto") url.searchParams.delete("lang"); else url.searchParams.set("lang",choice);
  try {history.replaceState(null,"",url);}catch{}
  state.step=-1;
  render();
  if(anchor) $("#"+anchor.id).scrollIntoView({behavior:"instant"});
};
window.addEventListener("languagechange",()=>{if(choice==="auto") render();});
function progress() {
  $("#progress").style.transform=`scaleX(${Math.max(0,Math.min(1,scrollY/Math.max(1,document.documentElement.scrollHeight-innerHeight)))})`;
}
window.addEventListener("scroll",progress,{passive:true});
render();
