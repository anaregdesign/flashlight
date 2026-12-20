"use strict";
const $ = q => document.querySelector(q);
const labels = {en:"English",ja:"日本語",es:"Español",ko:"한국어","zh-Hans":"简体中文","zh-Hant":"繁體中文"};
const ids = ["flashlight","hitch","tarp","parity","pubsub","architecture"];
const sources = [
  "flashlight/blob/main/docs/query.md",
  "hitch/blob/v0.16.0/docs/specification.md#storage-and-routing",
  "tarp/blob/v0.26.0/README.md",
  "tarp/blob/v0.26.0/docs/format.md#sealed-data-parity",
  "flashlight/blob/main/docs/changes.md#consume-changes"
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
let current, t, stopPlayback;
const state = {gateway:false, layers:false, stopped:0, record:0, lost:0, restored:false,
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
function exampleNote(text) {
  return `<p class="example-note"><b>${home[current].example}</b> ${text}</p>`;
}
function explanation(i,key,heading,demo) {
  const title = t[key+"Title"], detail = t[key+"Detail"];
  return `<details class="explanation" open id="${ids[i]}" style="--tone:${colors[i]}">
    <summary><span>${heading}</span>${title}</summary>
    <div class="walkthrough">
      <div class="prose">
      <p>${t[key+"Intro"]}</p>
      ${key==="m"?exampleNote(t.mBody):`<p>${t[key+"Body"]}</p>`}
      ${key==="h"?`<p class="hint">${t.split}</p>`:""}
      <details id="${ids[i]}-more"><summary>${t[key+"More"]}</summary>
        <p>${detail}</p>${key==="h"?`<p>${t.raft}</p>`:""}${key==="p"?'<div class="equation">1 ⊕ 0 ⊕ 1 = 0</div>':""}<a href="${repository+sources[i]}">${t.more} ${arrow}</a>
      </details>
      ${relatedLessons(i)}
    </div>
    <div class="panel" role="group" aria-label="${t.model} · ${heading}">
      <div class="panelTop"><span>${t.model}</span><i></i><i></i><i></i></div>
      <div id="${ids[i]}-demo">${demo()}</div>
    </div>
    </div>
  </details>`;
}
const status = text => `<p class="status" role="status">${text}</p>`;
function raftDemo() {
  const n = state.stopped;
  const row = (group,range,leader)=>`<tr><th scope="row">${t.shard} ${group}<code>${range}</code></th>`+
    [1,2,3].map(k=>`<td class="${k<=n?"lost":k===leader?"active":""}"><span>${k<=n?"×":k===leader?"◆":"◇"}</span>${k<=n?t.offline:k===leader?t.leader:t.copy}</td>`).join("")+"</tr>";
  return `<div class="demoTitle">${t.quorum} <span>${3-n} / 3</span></div>
    <table><thead><tr><th scope="col">Key</th>${[1,2,3].map(i=>`<th scope="col">Store ${i}</th>`).join("")}</tr></thead>
    <tbody>${row("A","K1–K3",n===0?1:n===1?3:0)}${row("B","K4–K6",n===2?0:2)}</tbody></table>
    <div class="light ${n===2?"danger":""}">${n===2?t.blocked:t.saved}</div>
    <div class="buttons">${action("stop",t.stop,n===2)}${action("restore",t.restore,n===0,"alt")}</div>
    ${status(t.hStatus[n])}`;
}
function diskDemo() {
  const n = state.record;
  const rows = [["K1","v1"],["K2","v1"],["K3","v1"],["K1","v2"]];
  return `<div class="lookup"><b>${t.index}</b><code>K1</code>→<code>${n?"04":"01"}</code></div>
    <div class="demoTitle">${t.data}</div>
    <div class="log ${n===2?"reading":""}">${rows.map(([key,value],k)=>`<div class="record ${k===(n?3:0)?"active":k===3?"empty":""}">
      <code>0${k+1}</code>${k===3&&!n?"···":`<code>${key}</code><span>${value}</span>`}</div>`).join("")}</div>
    <div class="buttons">${action("edit",n===0?t.updateValue:n===1?t.find:t.reset)}</div>${status(t.tStatus[n])}`;
}
function parityDemo() {
  const {lost,restored}=state;
  const bits=[1,0,1], parity=bits.reduce((a,b)=>a^b);
  for(let k=0;k<lost;k++) bits[k]=null;
  if(restored) bits[0]=parity^bits[1]^bits[2];
  return `<div class="demoTitle">${t.parity}<span>3 + 1</span></div>
    <div class="bits">${[...bits,parity].map((b,i)=>`<div class="${i===3||(!i&&restored)?"active":b===null?"lost":""}"><small>${i===3?t.parity:"0"+(i+1)}</small><b>${b??"?"}</b></div>`).join("")}</div>
    <div class="buttons">${action("damage",t.damage,lost===2)}${action("repair",t.repair,lost!==1,"alt")}${action("parityReset",t.reset,!lost&&!restored,"plain")}</div>
    ${status(t.pStatus[restored?3:lost])}`;
}
function pubDemo() {
  const {sent,ack}=state;
  return `<div class="topic ${sent?"active":""}"><code>books / 001</code><b>${sent?"●":"○"} &nbsp;Topic</b></div>
    <div class="fork ${sent?"sending":""}"></div>
    <div class="workers">${t.workers.map((w,i)=>`<div class="${ack[i]?"active":""}"><b>${w}</b><small>${ack[i]?"✓ "+t.done:sent?t.received:t.waiting}</small>${action("ack"+i,t.ack,!sent||ack[i],"alt")}</div>`).join("")}</div>
    <div class="buttons">${action("send",sent?t.reset:t.publish)}</div>
    ${status(t.mStatus[sent?1+ack.filter(Boolean).length:0])}`;
}
const demos = [null,raftDemo,diskDemo,parityDemo,pubDemo];
function routeControls() {
  const mode=state.layers?2:Number(state.read);
  const ui=overview[current];
  const buttons=[ui.save,ui.open,ui.stack].map((label,i)=>
    `<button data-act="route${i}" aria-pressed="${mode===i}">${label}</button>`).join("");
  return `<div class="buttons modes" role="group" aria-label="${t.route}">${buttons}</div>`;
}
function routeDemo() {
  return state.layers?drawStack(t):topology(t,state.read,state.gateway);
}
function bookExample() {
  const [book]=sampleDocuments();
  return `<div class="book-example">
    <div class="json-bar">${icon(0)}<code>books / ${book.id}</code><span>JSON</span></div>
    ${bookJSON(book)}
  </div>`;
}
function routeText() {
  const mode=state.layers?2:Number(state.read);
  return [t.writeSteps,t.readSteps,home[current].types].map((steps,n)=>
    `<ol aria-hidden="${n!==mode}">${steps.map((x,i)=>
      `<li>${n===2?`<b style="color:${tones[i]}">${names[i]}</b> `:""}${x}</li>`).join("")}</ol>`).join("");
}
// Keep the page, contents menu and section markers in the same reading order.
const groups=[
  {id:"overview", links:["start","architecture","scale"]},
  {id:"demo", links:["demo","json","flashlight","schema"]},
  {id:"inside", links:["atomic","uncertain","pubsub","tarp"]},
  {id:"reliability", links:["hitch","wal","parity","backup"]},
  {id:"learn", links:names.map(name=>"learn-"+name.toLowerCase())}
];
function groupIndex(id) {
  return groups.findIndex(group=>group.id===id || group.links.includes(id));
}
function contents(copy,dest) {
  return `<div class="outline">${groups.map(({id,links},i)=>`<div>
      <a class="group-name" href="${dest(id)}"><b>0${i+1}</b> ${copy.groups[i]}</a>
      ${links.map((link,j)=>`<a href="${dest(link)}" data-chapter="${link}">${id==="learn"?names[j]:copy.chapters[link]}</a>`).join("")}
    </div>`).join("")}</div>`;
}
function chapterHead(id,title,intro,exampleText) {
  const copy=home[current], group=groupIndex(id);
  const topic=copy.chapters[id]?`<span>/</span> ${copy.chapters[id]}`:"";
  return `<div class="chapter-head">
    <div class="eyebrow"><b>0${group+1}</b>${copy.groups[group]} ${topic}</div>
    <h2>${title}</h2>${intro?`<p>${intro}</p>`:""}
    ${exampleText?exampleNote(exampleText):""}</div>`;
}
function architecture() {
  const ui=overview[current], copy=home[current];
  return `<section id="architecture" class="chapter" style="--tone:${colors[5]}">
    <div class="walkthrough">
      ${chapterHead("architecture",t.aTitle,t.aIntro)}
      <div class="prose">
        ${routeControls()}
        <div id="steps" aria-live="polite">${routeText()}</div>
        <div id="connection" class="buttons modes" role="group" aria-label="${ui.connection}">
          <button data-act="direct" aria-pressed="${!state.gateway}">Direct</button>
          <button data-act="gateway" aria-pressed="${state.gateway}">Gateway</button>
        </div>
        <p class="hint" id="connection-note" aria-live="polite">${state.gateway?ui.gateway:ui.direct}</p>
        <p>${t.aNote}</p>
        <details id="communication"><summary>${ui.how}</summary>
          <p>${ui.network}</p>
          <a class="source" href="${repository}flashlight/blob/main/docs/hitch.md">${ui.settings} ${arrow}</a>
        </details>
        <details id="helm"><summary>${copy.helmTitle}</summary>
          <p>${copy.helmIntro}</p>
          <a class="source" href="${repository}flashlight/tree/main/deploy/helm/flashlight-hitch">${copy.helmGuide} ${arrow}</a>
        </details>
      </div>
      <div id="architecture-demo" class="route-art">${routeDemo()}</div>
    </div>
  </section>`;
}
function projectRoles(copy) {
  return `<section class="chapter" id="start">
    ${chapterHead("start",copy.rolesTitle,copy.rolesIntro)}
    <div class="projects">${names.map((name,i)=>`<div id="role-${ids[i]}" style="--tone:${tones[i]}">
      <h3><a href="${repository+name.toLowerCase()}">${icon(i)} ${name} ${arrow}</a></h3>
      <strong>${copy.componentTypes[i]}</strong>
      <p>${copy.responsibilities[i]}</p>
      <a class="source" href="#${ids[i]}">${copy.chapters[ids[i]]} ↓</a>
    </div>`).join("")}</div>
  </section>`;
}
function internals(copy) {
  return `<section id="inside" class="chapter">
    ${chapterHead("inside",t.title,t.intro)}
    ${atomicExample()}
    ${uncertainExample()}
    ${explanation(4,"m","Flashlight × Hitch",pubDemo)}
    ${explanation(2,"t",names[2],diskDemo)}
  </section>
  <section id="reliability" class="chapter" style="--tone:${colors[1]}">
    ${chapterHead("reliability",copy.failure)}
    ${explanation(1,"h","Hitch",raftDemo)}
    ${walExample()}
    ${explanation(3,"p","Tarp",parityDemo)}
    <details class="explanation" id="backup">
      <summary><span>Hitch</span>${copy.backup}</summary>
      <div class="prose"><p>${copy.backupBody}</p>
        <a class="source" href="${repository}flashlight/blob/main/docs/operations.md#restore-drill-and-cutover">${copy.restoreGuide} ${arrow}</a>
      </div>
    </details>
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
  return `<section id="learn" class="chapter">
    ${chapterHead("learn",ui.browse)}
    <div class="shelves">${names.map((name,i)=>`<div class="shelf" id="learn-${ids[i]}" style="--tone:${tones[i]}">
      <h3>${icon(i)}${name}</h3>
      ${window.lessons.filter(item=>item.layer===i).map(item=>`<a href="${storyAddress(item.id)}">
        <strong>${item.term}</strong><span>${item.copy[current][0]}</span><b aria-hidden="true">↗</b></a>`).join("")}
    </div>`).join("")}</div>
  </section>`;
}
function relatedLessons(i) {
  const products=[0,1,2,2,0,1,0];
  const shortlist=[["wire","apply"],["mvcc","transaction"],["btree","compaction"],["lru"],["projections"],["journal"],["apply","transaction"]];
  const list=window.lessons.filter(item=>shortlist[i].includes(item.id));
  if(!list.length) return "";
  return `<details class="related" id="${["index","replicas","file","repair","notifications","journal","loan"][i]}-reading" style="--tone:${tones[products[i]]}">
    <summary>${overview[current].more}</summary>
    ${list.map(item=>`<a href="${storyAddress(item.id)}">${item.copy[current][0]} ${arrow}</a>`).join("")}
  </details>`;
}
function readerPage(item,ui) {
  const [headline,definition,illustration,limit]=item.copy[current];
  const idx=window.lessons.indexOf(item);
  const next=window.lessons[idx+1];
  const i=item.layer;
  return `<div id="reading" class="reader" style="--tone:${tones[i]}">
    <a class="return" href="${storyAddress("","learn")}">← ${ui.notes}</a>
    <div class="eyebrow">${icon(i)} ${names[i]} <span> / </span> ${item.term}</div>
    <h1>${headline}</h1>
    <p class="opening">${definition}</p>
    <p>${illustration}</p>
    ${example(item.id)}
    <p>${limit}</p>
    <a class="source" href="${item.source}">${names[i]} · ${t.more} ${arrow}</a>
    <div class="further">
      <a href="${storyAddress("",item.id==="journal"?"wal":ids[i])}"><small>${t.model}</small><b>← ${names[i]}</b></a>
      ${next?`<a href="${storyAddress(next.id)}"><small>${ui.next}</small><b>${next.term} →</b></a>`:`<a href="${storyAddress("","learn")}"><small>Flashlight</small><b>${ui.notes} →</b></a>`}
    </div>
  </div>`;
}
function introPage(copy) {
  return `<div class="lead">
    <div class="eyebrow">${copy.license}</div>
    <h1><span>Flashlight</span></h1>
    <strong class="tagline">${copy.kind}</strong>
    <p>${copy.intro}</p>
    <div class="roles">${names.map((name,i)=>`<a href="#role-${ids[i]}" style="--tone:${tones[i]}">
      <b>${icon(i)}${name}</b><span>${copy.types[i]}</span></a>`).join("")}</div>
    <div class="buttons"><a class="primary" href="#start">${copy.explore} <span aria-hidden="true">↓</span></a>
      <a class="start-link" href="#demo">${copy.tryIt} <span aria-hidden="true">→</span></a></div>
  </div>
  <div class="art">
    <div class="drawing">${productMap(copy)}</div>
    <div class="trace-control" role="group" aria-label="${t.demo}">
      ${names.map((name,i)=>`<button data-trace="${i}" style="--tone:${tones[i]}" aria-label="${name}" title="${name}"></button>`).join("")}
    </div>
    <div id="trace" role="status"></div>
  </div>`;
}
function showTrace(i) {
  state.step=i;
  $(".drawing").dataset.step=i;
  document.querySelectorAll("[data-trace]").forEach((button,n)=>button.setAttribute("aria-pressed",String(i===n)));
  $("#trace").innerHTML=i<0?"":`<b style="color:${tones[i]}">0${i+1}</b> ${t.trace[i]}`;
}
function revealTarget(scroll=false) {
  const el=document.getElementById(location.hash.slice(1));
  if(!el) return;
  for(let parent=el.closest("details");parent;parent=parent.parentElement.closest("details")) {
    parent.open=true;
  }
  if(scroll) el.scrollIntoView({behavior:"instant"});
}
function menu(open) {
  $("#menu").setAttribute("aria-expanded",String(open));
  $("#chapters").hidden=!open;
}
function render() {
  stopPlayback?.();
  current=choice==="auto"?locale(navigator.languages?.length?navigator.languages:[navigator.language||"en"]):choice;
  t=window.translations[current];
  const ui=overview[current], copy=home[current];
  const slug=new URL(location.href).searchParams.get("article");
  const item=window.lessons.find(it=>it.id===slug);
  document.documentElement.lang=current;
  document.title=item?item.copy[current][0]+" · Flashlight":"Flashlight · "+copy.kind;
  document.querySelector('meta[name="description"]').content=item?item.copy[current][1]:copy.kind+" · "+copy.intro;
  $("#skip").textContent=t.skip;
  $("#skip").href=item?"#reading":"#overview";
  $(".brand").setAttribute("href",item?storyAddress().replaceAll("&amp;","&"):"#top");
  lang.innerHTML=Object.entries({auto:t.auto,...labels}).map(([code,name])=>`<option value="${code}">${name}</option>`).join("");
  lang.value=choice;
  lang.setAttribute("aria-label",t.lang);
  $(".picker span").textContent=labels[current];
  $("nav").setAttribute("aria-label",t.nav);
  const dest=id=>item?storyAddress("",id):"#"+id;
  $("#menu").setAttribute("aria-label",t.nav);
  $("#menu span").textContent=t.nav;
  menu(false);
  $(".group-links").innerHTML=groups.map(({id},i)=>
    `<a href="${dest(id)}">${id==="inside"?copy.internalNav:copy.groups[i]}</a>`).join("");
  $("#chapters").innerHTML=contents(copy,dest);
  $(".intro").hidden=!!item;
  if(item){
    $("article").innerHTML=readerPage(item,ui);
  }else{
    const disclosures=[...document.querySelectorAll("details[id]")].map(el=>[el.id,el.open]);
    $(".hero").innerHTML=introPage(copy);
    $("article").innerHTML=`<div id="contents"><h2>${t.nav}</h2>${contents(copy,dest)}</div>`
      +projectRoles(copy)+architecture()+scaleSection()
      +`<section id="demo" class="chapter">${chapterHead("demo",copy.demoTitle,copy.demoIntro,copy.demoExample)}<div id="document-demo">${documentDemo()}</div>
        <details class="prose" id="identity"><summary>${copy.identity}</summary><p>${copy.idBody}</p></details>
        <details class="prose" id="json"><summary>${copy.jsonTitle}</summary>${bookExample()}<p>${copy.jsonBody}</p>${operationList()}
          <a href="${repository}flashlight/blob/main/docs/service-client-release.md#write-and-patch-with-json">Go SDK · ${t.more} ${arrow}</a>
        </details>
      </section>`
      +indexSection()+schemaSection()+internals(copy)+directory(ui);
    for(const [id,open] of disclosures) document.getElementById(id).open=open;
    showScale(serverCount,storeCount);
    showTrace(state.step<0 && !paused?0:state.step);
  }
  $("footer").innerHTML=`<p>${t.summary}</p><div class="bottom"><span>${t.code}</span>${names.map((x,i)=>`<a style="--tone:${tones[i]}" href="${repository+x.toLowerCase()}">${x} ${arrow}</a>`).join("")}<a href="#top">${t.top} ↑</a></div>`;
  motion();
  stopPlayback=observeExamples();
  readingTopic=item?"learn-"+ids[item.layer]:"";
  sections=item?[]:[...document.querySelectorAll("#overview, .chapter, #json, .explanation, .shelf")];
  activeSection="";
  progress();
}
function showRoute(mode) {
  state.read=mode===1;
  state.layers=mode===2;
  document.querySelectorAll("#architecture [data-act^=route]").forEach((b,i)=>b.setAttribute("aria-pressed",String(i===mode)));
  document.querySelectorAll("#steps ol").forEach((list,i)=>list.setAttribute("aria-hidden",String(i!==mode)));
  $("#architecture-demo").innerHTML=routeDemo();
}
function doAction(key) {
  switch(key) {
    case "stop": state.stopped=Math.min(2,state.stopped+1); return 1;
    case "restore": state.stopped=0; return 1;
    case "edit": state.record=(state.record+1)%3; return 2;
    case "damage": state.restored=false; state.lost=Math.min(2,state.lost+1); return 3;
    case "repair": state.restored=state.lost===1; if(state.restored) state.lost=0; return 3;
    case "parityReset": state.lost=0; state.restored=false; return 3;
    case "send": state.sent=!state.sent; state.ack=[false,false]; return 4;
    case "ack0": case "ack1": if(state.sent) state.ack[Number(key.at(-1))]=true; return 4;
  }
}
function updateDemo(key) {
  const i=doAction(key);
  const panel=$("#"+ids[i]+"-demo");
  panel.innerHTML=demos[i]();
  return panel;
}
document.addEventListener("click",event=>{
  const scale=event.target.closest("[data-scale]");
  if(scale) return showScale(Number(scale.dataset.scale),storeCount);
  const stores=event.target.closest("[data-stores]");
  if(stores) return showScale(serverCount,Number(stores.dataset.stores));
  const trace=event.target.closest("[data-trace]");
  if(trace) return showTrace(Number(trace.dataset.trace));
  const btn=event.target.closest("[data-act]");
  if(!btn||btn.disabled) return;
  const key=btn.dataset.act;
  if(key==="direct" || key==="gateway") {
    state.gateway=key==="gateway";
    document.querySelectorAll("#connection button").forEach(b=>b.setAttribute("aria-pressed",String(b===btn)));
    $("#connection-note").textContent=overview[current][key];
    return showRoute(Number(state.read));
  }
  if(key.startsWith("route")) return showRoute(Number(key.at(-1)));
  const panel=updateDemo(key);
  const next=panel.querySelector(`[data-act="${key}"]:enabled`)||panel.querySelector("button:enabled");
  next?.focus({preventScroll:true});
});
$("#menu").onclick=()=>menu($("#menu").getAttribute("aria-expanded")!=="true");
document.addEventListener("keydown",event=>{
  if(event.key==="Escape"&&!$("#chapters").hidden) {
    menu(false);
    $("#menu").focus();
  }
});
$("nav").addEventListener("focusout",event=>{
  if(!event.currentTarget.contains(event.relatedTarget)) menu(false);
});
document.addEventListener("click",event=>{
  if(!event.target.closest("#menu")) menu(false);
  const href=event.target.closest("a")?.getAttribute("href");
  if(href?.startsWith("#")) {
    const el=document.getElementById(href.slice(1));
    if(el?.matches("details")) el.open=true;
  }
});
window.addEventListener("hashchange",()=>revealTarget());
$("#motion").onclick=()=>{
  paused=!paused;
  remember("motion",paused?"off":"on");
  motion();
};
media.addEventListener("change",()=>{
  if(!stored("motion")) {paused=media.matches;motion();}
});
lang.onchange=()=>{
  const anchor=[...document.querySelectorAll("#contents,section.chapter,#json,.explanation,.shelf")].reverse().find(el=>el.getBoundingClientRect().top<innerHeight*.35);
  choice=lang.value;
  remember("language",choice);
  const url=new URL(location.href);
  if(choice==="auto") url.searchParams.delete("lang"); else url.searchParams.set("lang",choice);
  try {history.replaceState(null,"",url);}catch{}
  render();
  if(anchor) document.getElementById(anchor.id)?.scrollIntoView({behavior:"instant"});
};
window.addEventListener("languagechange",()=>{if(choice==="auto") render();});
let sections=[],activeSection="",readingTopic="";
function visibleSection() {
  if(readingTopic) return readingTopic;
  const line=Math.max(100,innerHeight*.32);
  const section=sections.findLast(el=>{
    const rect=el.getBoundingClientRect();
    return rect.top<=line && rect.bottom>line && (!el.id.startsWith("learn-") || rect.width>innerWidth*.5);
  });
  return section?.id || (scrollY+innerHeight>=document.documentElement.scrollHeight-1?"learn":"overview");
}
function progress() {
  const fraction=scrollY/Math.max(1,document.documentElement.scrollHeight-innerHeight);
  $("#progress").style.transform=`scaleX(${Math.max(0,Math.min(1,fraction))})`;
  const id=visibleSection();
  if(id===activeSection) return;
  activeSection=id;
  const group=groupIndex(id);
  document.querySelectorAll(".group-links a").forEach((a,i)=>{
    if(i===group) a.setAttribute("aria-current","location");
    else a.removeAttribute("aria-current");
  });
  document.querySelectorAll("#chapters [data-chapter]").forEach(a=>{
    if(a.dataset.chapter===id) a.setAttribute("aria-current","location");
    else a.removeAttribute("aria-current");
  });
}
window.addEventListener("scroll",progress,{passive:true});
window.addEventListener("resize",progress);
document.addEventListener("toggle",progress,true);
render();
revealTarget(true);
