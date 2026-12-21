"use strict";
const ids = ["flashlight","hitch","tarp","parity","pubsub","architecture"];
const sources = [
  "flashlight/blob/main/docs/query.md",
  "hitch/blob/v0.18.0/docs/specification.md#storage-and-routing",
  "tarp/blob/v0.26.0/README.md",
  "tarp/blob/v0.26.0/docs/format.md#sealed-data-parity",
  "flashlight/blob/main/docs/changes.md#consume-changes"
];
const colors = [...tones,"#ff9a68","#6df3c7","#8fbaff"];
const state = {gateway:false, layers:false, stopped:0, record:0, lost:0, restored:false,
  sent:false, ack:[false,false], read:false};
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
      ${key==="m"?`<p>${ui.feed}</p>${exampleNote(t.mBody)}`:`<p>${t[key+"Body"]}</p>`}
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
  {id:"overview", links:["architecture","scale"]},
  {id:"demo", links:["demo","json","flashlight","schema"]},
  {id:"inside", links:["atomic","uncertain","pubsub","tarp"]},
  {id:"reliability", links:["hitch","wal","parity","backup"]},
];
function groupIndex(id) {
  return groups.findIndex(group=>group.id===id || group.links.includes(id));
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
function internals() {
  return `<section id="inside" class="chapter">
    ${chapterHead("inside",t.title,t.intro)}
    ${atomicExample()}
    ${uncertainExample()}
    ${explanation(4,"m","Flashlight × Hitch",pubDemo)}
    ${explanation(2,"t",names[2],diskDemo)}
  </section>`;
}
function reliability(copy) {
  return `<section id="reliability" class="chapter" style="--tone:${colors[1]}">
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
function relatedLessons(i) {
  const products=[0,1,2,2,0,1,0];
  const shortlist=[["wire","apply"],["mvcc","transaction"],["btree","compaction"],["lru"],["projections"],["journal"],["apply","transaction"]];
  const list=window.lessons.filter(item=>shortlist[i].includes(item.id));
  if(!list.length) return "";
  return `<details class="related" id="${["index","replicas","file","repair","notifications","journal","loan"][i]}-reading" style="--tone:${tones[products[i]]}">
    <summary>${overview[current].more}</summary>
    ${list.map(item=>`<a href="${link({article:item.id})}">${item.copy[current][0]} ${arrow}</a>`).join("")}
  </details>`;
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

function documents(copy) {
  return `<section id="demo" class="chapter">${chapterHead("demo",copy.demoTitle,copy.demoIntro,copy.demoExample)}<div id="document-demo">${documentDemo()}</div>
        <details class="prose" id="identity"><summary>${copy.identity}</summary><p>${copy.idBody}</p></details>
        <details class="prose" id="json"><summary>${copy.jsonTitle}</summary>${bookExample()}<p>${copy.jsonBody}</p>${operationList()}
          <a href="${repository}flashlight/blob/main/docs/service-client-release.md#write-and-patch-with-json">Go SDK · ${t.more} ${arrow}</a>
        </details>
      </section>` +indexSection()+schemaSection();
}
