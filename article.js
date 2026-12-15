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
let current, t, timer;
const state = {layers:false, stopped:0, record:0, lost:0, restored:false,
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
function explanation(i,key,heading,demo,extra="") {
  const title = t[key+"Title"], detail = t[key+"Detail"];
  return `<details class="explanation" id="${ids[i]}" style="--tone:${colors[i]}">
    <summary><span>${heading}</span>${title}</summary>
    <div class="walkthrough">
      <div class="prose">
      <p>${t[key+"Intro"]}</p><p>${t[key+"Body"]}</p>${extra}
      <details id="${ids[i]}-more"><summary>${t[key+"More"]}</summary>
        <p>${detail}</p><a href="${repository+sources[i]}">${t.more} ${arrow}</a>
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
      <code>0${k+1}</code>${k===3&&!n?"···":`<code>${id}</code><span>${sampleNames[i]}</span>`}</div>`).join("")}</div>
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
  return `<div class="topic ${sent?"active":""}"><code>items / 042</code><b>${sent?"●":"○"} &nbsp;Topic</b></div>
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
  return state.layers?drawStack(t):topology(t,state.read);
}
function taskExample() {
  const task=sampleDocuments(false).find(row=>row.id==="042");
  return `<div class="task-example">
    <div class="json-bar">${icon(0)}<code>ID ${task.id}</code><span>JSON</span></div>
    ${taskJSON(task)}
  </div>`;
}
function routeText() {
  const steps=state.layers?overview[current].roles:state.read?t.readSteps:t.writeSteps;
  return steps.map((x,i)=>`<li>${state.layers?`<b style="color:${tones[i]}">${names[i]}</b> `:""}${x}</li>`).join("");
}
const chapters=["overview","architecture","demo","flashlight","schema","inside","reliability","start","learn"];
function eyebrow(n) {
  return `<div class="eyebrow"><b>0${n}</b>${home[current].chapters[n-1]}</div>`;
}
function chapterHead(n,title,intro) {
  return `<div class="chapter-head">${eyebrow(n)}<h2>${title}</h2>${intro?`<p>${intro}</p>`:""}</div>`;
}
function architecture() {
  const ui=overview[current];
  return `<section id="architecture" class="chapter" style="--tone:${colors[5]}">
    ${chapterHead(2,t.aTitle,t.aIntro)}
    <div class="walkthrough">
      <div class="prose">
        ${taskExample()}
        ${routeControls()}
        <ol id="steps" aria-live="polite">${routeText()}</ol>
        <p>${t.aNote}</p>
        <details id="communication"><summary>${ui.how}</summary>
          <p>${ui.network}</p><a class="source" href="#wal">${walCopy[current].title} ↓</a>
        </details>
      </div>
      <div id="architecture-demo" class="route-art">${routeDemo()}</div>
    </div>
  </section>`;
}
function projectChoice(copy) {
  return `<section class="chapter" id="start">
    ${chapterHead(8,copy.why,copy.reason)}
    <div class="projects">${names.map((name,i)=>`<div style="--tone:${tones[i]}">
      <h3>${copy.goals[i]}</h3>
      <a href="${repository+name.toLowerCase()}">${icon(i)} ${name} ${arrow}</a>
      <p>${copy.benefits[i]}</p>
      <a class="source" href="#${ids[i]}">${copy.open} ↑</a>
    </div>`).join("")}</div>
  </section>`;
}
function internals(copy) {
  return `<section id="inside" class="chapter">
    ${chapterHead(6,t.title,t.intro)}
    ${atomicExample()}
    ${explanation(4,"m","Flashlight × Hitch · Pub/Sub",pubDemo)}
    ${explanation(2,"t",names[2],diskDemo)}
  </section>
  <section id="reliability" class="chapter" style="--tone:${colors[1]}">
    ${chapterHead(7,copy.failure,copy.recovery)}
    ${uncertainExample()}
    ${walExample()}
    ${explanation(1,"h","Hitch · Multi-Raft",raftDemo,`<p>${t.raft}</p><p class="hint">${t.split}</p>`)}
    ${explanation(3,"p","Tarp · XOR",parityDemo)}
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
    ${chapterHead(9,ui.browse)}
    <div class="shelves">${names.map((name,i)=>`<div class="shelf" style="--tone:${tones[i]}">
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
      <a href="${storyAddress("",item.id==="journal"?"wal":ids[i])}"><small>${t.model}</small><b>← ${names[i]}</b></a>
      ${next?`<a href="${storyAddress(next.id)}"><small>${ui.next}</small><b>${next.term} →</b></a>`:`<a href="${storyAddress("","learn")}"><small>Flashlight</small><b>${ui.notes} →</b></a>`}
    </div>
  </div>`;
}
function introPage(copy) {
  return `<div class="lead">
    <div class="eyebrow"><b>01</b>${copy.kind}</div>
    <h1><span>Flashlight</span></h1>
    <p>${copy.intro}</p>
    <div class="roles">${names.map((name,i)=>`<a href="#${ids[i]}" style="--tone:${tones[i]}">
      <b>${icon(i)}${name}</b><span>${copy.types[i]}</span></a>`).join("")}</div>
    <div class="buttons"><a class="primary" href="#demo">${copy.tryIt}<span aria-hidden="true">↓</span></a>
      <a class="start-link" href="#start">${copy.chapters[7]} <span aria-hidden="true">→</span></a></div>
  </div>
  <div class="art">
    <div class="drawing">${productMap(copy)}</div>
    <button class="trace-control" data-act="play">${play}${t.demo}</button>
    <div id="trace" role="status"></div>
  </div>`;
}
function showTrace() {
  const i=state.step;
  $(".drawing").dataset.step=i;
  $(".trace-control").innerHTML=play+(i===2?t.replay:t.demo);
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
  $("nav").classList.toggle("expanded",open);
}
function render() {
  clearTimeout(timer);
  current=choice==="auto"?locale(navigator.languages?.length?navigator.languages:[navigator.language||"en"]):choice;
  t=window.translations[current];
  const ui=overview[current], copy=home[current];
  const slug=new URL(location.href).searchParams.get("article");
  const item=window.lessons.find(it=>it.id===slug);
  document.documentElement.lang=current;
  document.title=item?item.copy[current][0]+" · Flashlight":"Flashlight · "+copy.kind;
  document.querySelector('meta[name="description"]').content=item?item.copy[current][1]:copy.intro;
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
  menu(false);
  $("nav").innerHTML=chapters.map((id,i)=>
    `<a href="${dest(id)}" class="${[1,2,3,4,8].includes(i)?"":"menu-only"}"><small>0${i+1}</small>${copy.chapters[i]}</a>`).join("");
  $(".intro").hidden=!!item;
  if(item){
    $("article").innerHTML=readerPage(item,ui);
  }else{
    const opened=[...document.querySelectorAll("details[open]")].map(el=>el.id).filter(Boolean);
    $(".hero").innerHTML=introPage(copy);
    $("article").innerHTML=architecture()
      +`<section id="demo" class="chapter">${chapterHead(3,copy.demoTitle,copy.demoIntro)}<div id="document-demo">${documentDemo()}</div>
        <details class="prose" id="identity"><summary>${copy.identity}</summary><p>${copy.idBody}</p></details>
        <details class="prose" id="json"><summary>${copy.jsonTitle}</summary><p>${copy.jsonBody}</p>
          <a href="${repository}flashlight/blob/main/docs/service-client-release.md#write-and-patch-with-json">Go SDK · ${t.more} ${arrow}</a>
        </details>
      </section>`
      +indexSection()+schemaSection()+internals(copy)+projectChoice(copy)+directory(ui);
    for(const id of opened) document.getElementById(id).open=true;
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
      state.step=-1;
    },4200);
  }
  advance();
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
    case "route0": case "route1": case "route2":
      state.read=key==="route1"; state.layers=key==="route2"; return 5;
  }
}
document.addEventListener("click",event=>{
  const btn=event.target.closest("[data-act]");
  if(!btn||btn.disabled) return;
  const key=btn.dataset.act;
  if(key==="play") return trace();
  const i=doAction(key);
  if(i===undefined) return;
  const panel=$("#"+ids[i]+"-demo");
  panel.innerHTML=i===5?routeDemo():demos[i]();
  if(i===5) {
    btn.parentElement.querySelectorAll("button").forEach(b=>b.setAttribute("aria-pressed",String(b===btn)));
    $("#steps").innerHTML=routeText();
    return;
  }
  const next=panel.querySelector(`[data-act="${key}"]:enabled`)||panel.querySelector("button:enabled");
  next?.focus({preventScroll:true});
});
$("#menu").onclick=()=>menu($("#menu").getAttribute("aria-expanded")!=="true");
document.addEventListener("keydown",event=>{
  if(event.key==="Escape"&&$("nav").classList.contains("expanded")) {
    menu(false);
    $("#menu").focus();
  }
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
  const anchor=[...document.querySelectorAll("section.chapter,.explanation")].reverse().find(el=>el.getBoundingClientRect().top<innerHeight*.35);
  choice=lang.value;
  remember("language",choice);
  const url=new URL(location.href);
  if(choice==="auto") url.searchParams.delete("lang"); else url.searchParams.set("lang",choice);
  try {history.replaceState(null,"",url);}catch{}
  state.step=-1;
  render();
  if(anchor) document.getElementById(anchor.id)?.scrollIntoView({behavior:"instant"});
};
window.addEventListener("languagechange",()=>{if(choice==="auto") render();});
function progress() {
  $("#progress").style.transform=`scaleX(${Math.max(0,Math.min(1,scrollY/Math.max(1,document.documentElement.scrollHeight-innerHeight)))})`;
}
window.addEventListener("scroll",progress,{passive:true});
document.addEventListener("toggle",progress,true);
render();
revealTarget(true);
