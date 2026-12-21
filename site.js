"use strict";
const $ = q => document.querySelector(q);
const labels = {en:"English",ja:"日本語",es:"Español",ko:"한국어","zh-Hans":"简体中文","zh-Hant":"繁體中文"};
const repository = "https://github.com/anaregdesign/";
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
function revealTarget(scroll=false) {
  const el=document.getElementById(location.hash.slice(1));
  if(!el) return;
  for(let parent=el.closest("details");parent;parent=parent.parentElement.closest("details")) {
    parent.open=true;
  }
  if(scroll) el.scrollIntoView({behavior:"instant"});
}

const symbols = {
  book:'M12 6Q7 3 2 5v14q5-2 10 1 5-3 10-1V5q-5-2-10 1v14',
  search:'M17 10a7 7 0 1 1-14 0 7 7 0 0 1 14 0m-2 5 6 6',
  globe:'M22 12a10 10 0 1 1-20 0 10 10 0 0 1 20 0M2 12h20M12 2c-6 5-6 15 0 20 6-5 6-15 0-20Z',
  more:'M6 9l6 6 6-6', menu:'M3 6h18M3 12h18M3 18h18', close:'m5 5 14 14M5 19 19 5',
  arrow:'M4 12h16m-6-6 6 6-6 6', back:'M20 12H4m6 6-6-6 6-6', up:'M12 21V4m-7 7 7-7 7 7',
  diagonal:'M5 19 19 5M6 5h13v13', down:'M12 3v18m-7-7 7 7 7-7',
  flashlight:'m2 7 10-5 10 5-10 5zM2 12l10 5 10-5M2 17l10 5 10-5',
  flint:'M5 10h14q1 0 1 2v8q0 2-2 2H6q-2 0-2-2v-8q0-2 1-2ZM7 10V7a5 5 0 0 1 10 0v3m-5 5v2',
  whistle:'M2 10 22 2l-8 20-4-8-8-4Zm8 4L22 2',
  hitch:'M9 2h6v6H9ZM2 16h6v6H2Zm14 0h6v6h-6ZM12 8v4m-7 4v-4h14v4',
  tarp:'M21 6a9 4 0 1 1-18 0 9 4 0 0 1 18 0Zm0 0v12a9 4 0 0 1-18 0V6m18 6a9 4 0 0 1-18 0',
  labs:'M8 2h8m-6 0v7L4 19q-1 3 2 3h12q3 0 2-3L14 9V2M7 14h10',
  app:'M2 4h20v16H2Zm0 5h20M6 6.5h.1m3 0h.1'
};
function glyph(key) {
  return `<svg class="glyph" viewBox="0 0 24 24" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><path d="${symbols[key]}"/></svg>`;
}
const projects = ["flashlight","flint","whistle","hitch","tarp"];
const layers = ["flashlight","hitch","tarp","flint","whistle"];
const related = {
  flashlight:["flint","hitch"], flint:["flashlight","whistle"], whistle:["flint","hitch"],
  hitch:["flashlight","whistle","tarp"], tarp:["hitch"]
};
const nameOf=id=>id[0].toUpperCase()+id.slice(1);
const badge=id=>`<span class="badge" data-color="${id}">${glyph(id)}</span>`;
let ui, route=-1;

// Keep language and in-page anchors shareable without sending searches to a server.
function link(params={},anchor="") {
  const search=new URLSearchParams(params);
  if(choice!=="auto") search.set("lang",choice);
  return "./"+(search.size?"?"+search.toString().replaceAll("&","&amp;"):"")+(anchor?"#"+anchor:"");
}
function projectLink(id) {
  return `<a class="project-link" href="${link({project:id})}">${badge(id)}${nameOf(id)}</a>`;
}
function projectCards() {
  return `<div class="cards">${projects.map(id=>`
    <a data-color="${id}" class="card" id="role-${id}" href="${link({project:id})}">
      ${badge(id)}${glyph("arrow")}<h3>${nameOf(id)}</h3>
      <p>${ui.project[id][1]}</p>
    </a>`).join("")}</div>`;
}
function flowChart() {
  const store=`<div class="store">${projectLink("hitch")}<div>${ui.inside} ${projectLink("tarp")}</div></div>`;
  if(route===-1) {
    return `<div class="whole">
      ${projectLink("flint")}
      <div class="branch" aria-hidden="true"></div>
      <div class="pair">${projectLink("flashlight")}${projectLink("whistle")}</div>
      <div class="branch reverse" aria-hidden="true"></div>
      ${store}
    </div>
    <div class="flow-text"><p>${ui.system}</p>
      <a class="inline" href="${link({article:"outbox"})}">${ui.see}${glyph("arrow")}</a></div>`;
  }
  const end=label=>`<span class="endpoint">${glyph("app")}${label}</span>`;
  const flow=route===2?[end(ui.producer),projectLink("whistle"),end(ui.consumer)]:
    [end(ui.app),...(route===1?[projectLink("flint")]:[]),projectLink("flashlight"),store];
  const article=["apply","oidc","redelivery"][route];
  return `<div class="flowchart" id="flow-${route}">
    ${flow.join(glyph("arrow"))}
    ${route===2?glyph("down")+store:""}
    </div>
    <div class="flow-text"><p>${ui.routes[route][1]}</p>
    <a class="inline" href="${link({article})}">${ui.see}${glyph("arrow")}</a></div>`;
}
function landing() {
  return `<section id="overview"><div class="width hero">
    <div class="lead">
      <div class="kicker">${glyph("book")}${ui.docs}</div>
      <h1>${ui.headline[0]}<br><span>${ui.headline[1]}</span></h1>
      <p>${ui.lead}</p>
      <div class="actions"><a class="cta" href="#map">${ui.start}${glyph("down")}</a>
        <a class="cta secondary" href="${link({view:"learn"})}">${ui.explore}${glyph("arrow")}</a></div>
    </div>
    ${landscape()}
  </div></section>
  <div class="width">
    <section id="projects"><h2>${ui.roles}</h2>${projectCards()}</section>
    <section id="map"><h2>${ui.map}</h2>
      <div class="switcher" role="group" aria-label="${ui.map}"><button data-route="-1" aria-pressed="${route===-1}" aria-controls="diagram">${ui.home}</button>
      ${ui.routes.map(([name],i)=>
        `<button data-route="${i}" aria-pressed="${route===i}" aria-controls="diagram">${name}</button>`).join("")}</div>
      <div id="diagram" aria-live="polite">${flowChart()}</div>
    </section>
    <div class="paths">${["learn","labs"].map(view=>`
      <a class="path" href="${link({view})}">${glyph(view==="labs"?"labs":"book")}<strong>${ui[view]}</strong>${glyph("arrow")}
      <p>${view==="labs"?ui.labIntro:ui.lessons}</p></a>`).join("")}
    </div>
  </div>`;
}
function chapterLinks(i) {
  return groups[i].links.map(anchor=>
    `<a href="${link({lab:groups[i].id},anchor)}">${home[current].chapters[anchor]}</a>`).join("");
}
function labsPage() {
  return `<div class="width inner">
    <h1>${ui.labs}</h1><p class="intro-copy">${ui.labIntro}</p>
    <div class="labs">${groups.map(({id},i)=>`<section>
      <a href="${link({lab:id})}"><span>0${i+1}</span><h2>${ui.groups[i]}</h2>${glyph("arrow")}</a>
      <div class="jump">${chapterLinks(i)}</div></section>`).join("")}</div></div>`;
}
function back(label,params,anchor="") {
  return `<a class="back" href="${link(params,anchor)}">${glyph("back")}${label}</a>`;
}
function labPage(i) {
  const content=[()=>architecture()+scaleSection(),documents,internals,reliability][i](home[current]);
  return `<div class="width inner">
    <div class="lab-bar">${back(ui.labs,{view:"labs"})}<button id="motion"></button></div>
    <h1>${ui.groups[i]}</h1>
    <div class="jump" aria-label="${ui.contents}">${chapterLinks(i)}</div>
    <div class="experiment">${content}</div>
    <div class="lab-bar">${back(ui.labs,{view:"labs"})}
      ${i+1<groups.length?`<a class="inline" href="${link({lab:groups[i+1].id})}">${ui.groups[i+1]}${glyph("arrow")}</a>`:""}
    </div>
  </div>`;
}
function lessonList(id) {
  return `<div class="lesson-list" data-color="${id}">${window.lessons
    .filter(item=>layers[item.layer]===id).map(item=>`
    <a href="${link({article:item.id})}"><span>${item.term}</span>
      <strong>${item.copy[current][0]}</strong>${glyph("arrow")}</a>`).join("")}</div>`;
}
function learnPage(filter) {
  return `<div class="width inner"><h1>${ui.learn}</h1><p class="intro-copy">${ui.lessons}</p>
    <div class="switcher">${["",...projects].map(id=>`
      <a ${id===filter?'aria-current="page"':""} href="${link(id?{view:"learn",topic:id}:{view:"learn"})}">${id?nameOf(id):ui.all}</a>`).join("")}</div>
    ${(filter?[filter]:projects).map(id=>`
      <section class="group" id="learn-${id}"><h2>${projectLink(id)}</h2>${lessonList(id)}</section>`).join("")}
    </div>`;
}
function projectPage(id) {
  const [kind,brief,what,how]=ui.project[id];
  const lab={flashlight:"demo",hitch:"hitch",tarp:"tarp"}[id];
  return `<div class="width inner detail" data-color="${id}">
    ${back(ui.projects,{},"projects")}
    <div class="product-head">
      <div><div class="kicker">${glyph(id)}${kind}</div><h1>${nameOf(id)}</h1>
        <p class="intro-copy">${brief}</p><p>${what}</p></div>
      ${objectArt(id)}
    </div>
    <div class="detail-body">
      <div><h2>${ui.focus}</h2><p>${how}</p>
        <h2>${ui.learn}</h2>${lessonList(id)}
      </div>
      <aside>
        <h3>${ui.related}</h3>${related[id].map(projectLink).join("")}
        <h3>${ui.source}</h3>
        <a class="inline" href="${repository+id}">GitHub · ${nameOf(id)}${glyph("diagonal")}</a>
        ${lab?`<a class="inline" href="${link({lab:groups[groupIndex(lab)].id},lab)}">${ui.labs}${glyph("arrow")}</a>`:""}
      </aside>
    </div></div>`;
}
function sequence(rows) {
  return `<ol class="sequence">${rows.map(([label,value])=>`<li><small>${label}</small><b>${value}</b></li>`).join("")}</ol>`;
}
function articlePage(item) {
  const [heading,answer,illustration,detail]=item.copy[current];
  const id=layers[item.layer], next=window.lessons[window.lessons.indexOf(item)+1];
  return `<article id="reading" class="width inner reader" data-color="${id}">
    ${back(ui.learn,{view:"learn"},"learn-"+id)}
    <div class="byline">${projectLink(id)} <span>${item.term}</span></div>
    <h1>${heading}</h1><p class="intro-copy">${answer}</p>
    <h2>${ui.example}</h2><p>${illustration}</p>${sequence(item.sequence[current])}
    <h2>${ui.focus}</h2><p>${detail}</p>
    <a class="inline" href="${item.source}">${nameOf(id)} · ${t.more} ${glyph("diagonal")}</a>
    <div class="further">
      ${back(nameOf(id),{project:id})}
      ${next?`<a href="${link({article:next.id})}"><small>${ui.next}</small>${next.term} →</a>`:
        `<a href="${link({view:"learn"})}">${ui.learn} →</a>`}
    </div></article>`;
}

// Map section bookmarks from the single-page guide to their new destinations.
function bookmark(anchor) {
  if(anchor==="learn" || anchor.startsWith("learn-")) return {view:"learn"};
  const more=[
    ["communication","helm","server-failure"],
    ["identity","index-cost","physical-schema","index-reading"],
    ["file-reading","notifications-reading","loan-reading"],
    ["repair-reading","journal-reading","replicas-reading"]
  ];
  const base=anchor.replace(/-(more|demo)$/,"");
  const i=groups.findIndex(({links},i)=>links.includes(base)||more[i].includes(anchor));
  if(i!==-1) return {lab:groups[i].id};
  if(["inside","reliability"].includes(anchor)) return {lab:anchor};
  return {};
}
function resolve() {
  const url=new URL(location.href);
  const params=url.searchParams;
  // Give legacy lab/guide fragments a distinct URL so a subsequent link
  // back to the overview always loads the correct document.
  if(!["view","lab","article","project"].some(key=>params.has(key))) {
    const target=bookmark(url.hash.slice(1));
    if(target.lab||target.view) {
      for(const [key,value] of Object.entries(target)) params.set(key,value);
      history.replaceState(null,"",url);
    }
  }
  const item=window.lessons.find(it=>it.id===params.get("article"));
  const project=params.get("project");
  const lab=groups.findIndex(g=>g.id===params.get("lab"));
  const view=params.get("view");
  if(item) return ["learn",item.copy[current][0],articlePage(item),item.copy[current][1]];
  if(projects.includes(project)) return ["projects",nameOf(project),projectPage(project),ui.project[project][1]];
  if(lab>=0) return ["labs",ui.groups[lab],labPage(lab),ui.labIntro];
  if(view==="labs") return ["labs",ui.labs,labsPage(),ui.labIntro];
  if(view==="learn") {
    const topic=params.get("topic");
    return ["learn",ui.learn,learnPage(projects.includes(topic)?topic:""),ui.lessons];
  }
  return ["home",ui.docs,landing(),ui.lead];
}
function menu(open) {
  $("#menu").setAttribute("aria-expanded",String(open));
  $("#nav").classList.toggle("open",open);
}
function render() {
  stopPlayback?.();
  current=choice==="auto"?locale(navigator.languages?.length?navigator.languages:[navigator.language||"en"]):choice;
  ui=guideCopy[current];
  t=window.translations[current];
  document.documentElement.lang=current;
  const [section,title,content,desc]=resolve();
  document.title=title==="Flashlight"?"Flashlight · "+ui.project.flashlight[0]:title+" · Flashlight";
  $('meta[name="description"]').content=desc;
  $("#skip").textContent=t.skip;
  $(".brand").href=link();
  const nav={home:link(),projects:link({},"projects"),learn:link({view:"learn"}),labs:link({view:"labs"})};
  $("#nav").innerHTML=Object.entries(nav).map(([key,url])=>
    `<a href="${url}" ${key===section?'aria-current="page"':""}>${ui[key]}</a>`).join("");
  $("#nav").setAttribute("aria-label",t.nav);
  $("#menu").setAttribute("aria-label",t.nav);
  $("#menu").innerHTML=glyph("menu");
  menu(false);
  $("#search").innerHTML=glyph("search")+`<span>${ui.search}</span><kbd>${/Mac/.test(navigator.platform)?"⌘":"Ctrl"} K</kbd>`;
  $("#search").setAttribute("aria-label",ui.search);
  $("#search-label").innerHTML=glyph("search")+`<span class="sr-only">${ui.prompt}</span>`;
  $("#term").placeholder=ui.prompt;
  $("#close-search").innerHTML=glyph("close");
  $("#close-search").setAttribute("aria-label",ui.close);
  lang.innerHTML=Object.entries({auto:t.auto,...labels}).map(([code,name])=>`<option value="${code}">${name}</option>`).join("");
  lang.value=choice;
  lang.setAttribute("aria-label",t.lang);
  $(".picker span").innerHTML=glyph("globe")+labels[current]+glyph("more");
  $("#motion")?.remove();
  const disclosures=[...document.querySelectorAll("details[id]")].map(el=>[el.id,el.open]);
  $("#main").innerHTML=(section==="home"||section==="projects"?artwork():"")+content;
  markSection();
  for(const [id,open] of disclosures) {
    const detail=document.getElementById(id);
    if(detail) detail.open=open;
  }
  $("footer").innerHTML=`<div class="width"><strong>${t.code}</strong>
    ${projects.map(id=>`<a href="${repository+id}">${nameOf(id)}${glyph("diagonal")}</a>`).join("")}
    <a href="#top">${t.top}${glyph("up")}</a></div>`;
  if($(".experiment")) {
    $("#search").before($("#motion"));
    if($("#scale")) showScale(serverCount,storeCount);
    $("#motion").onclick=()=>{
      paused=!paused;
      remember("motion",paused?"off":"on");
      motion();
    };
    motion();
    stopPlayback=observeExamples();
  }
}
function searchEntries() {
  return [
    ...projects.map(id=>[link({project:id}),nameOf(id),ui.project[id][0],ui.project[id].join(" ")]),
    ...window.lessons.map(item=>[link({article:item.id}),item.copy[current][0],
      nameOf(layers[item.layer])+" · "+item.term,item.copy[current].join(" ")]),
    ...groups.flatMap(({id,links},i)=>links.map(anchor=>[
      link({lab:id},anchor),home[current].chapters[anchor],ui.labs+" · "+ui.groups[i],""
    ]))
  ];
}
function updateResults() {
  const normalize=s=>s.normalize("NFKC").toLowerCase();
  const terms=normalize($("#term").value.trim()).split(/\s+/);
  const entries=searchEntries().filter(([,label,topic,body])=>
    terms.every(term=>normalize([label,topic,body].join(" ")).includes(term)));
  $("#results").innerHTML=entries.map(([href,label,topic])=>
    `<a href="${href}"><small>${topic}</small>${label}${glyph("arrow")}</a>`).join("")||`<p role="status">${ui.empty}</p>`;
  $("#results").scrollTop=0;
}
function search() {
  menu(false);
  $("#term").value="";
  updateResults();
  $("dialog").showModal();
  $("#term").focus();
}
$("#term").oninput=updateResults;
$("#search").onclick=search;
$("#close-search").onclick=()=>$("dialog").close();
$("dialog").addEventListener("click",event=>{
  if(event.target===$("dialog")||event.target.closest("a")) $("dialog").close();
});
$("#menu").onclick=()=>{
  const open=!$("#nav").classList.contains("open");
  menu(open);
  if(open) $("#nav a").focus();
};
document.addEventListener("keydown",event=>{
  // IMEs use Enter, Escape and arrow keys to select or confirm candidates.
  if(event.isComposing || event.keyCode===229) {
    if(event.key==="Escape" && $("dialog").open) event.preventDefault();
    return;
  }
  if((event.metaKey||event.ctrlKey)&&event.key.toLowerCase()==="k") {
    event.preventDefault();
    search();
  }
  if(event.key==="Escape"&&$("#nav").classList.contains("open")) {
    menu(false);
    $("#menu").focus();
  }
  if(!$("dialog").open) return;
  if(event.key==="Escape") {
    event.preventDefault();
    $("dialog").close();
    return;
  }
  if(event.key==="Enter" && event.target===$("#term")) $("#results a")?.click();
  const hits=[$("#term"),...document.querySelectorAll("#results a")];
  const i=hits.indexOf(event.target);
  if(i!==-1 && ["ArrowDown","ArrowUp"].includes(event.key)) {
    event.preventDefault();
    hits[(i+hits.length+(event.key==="ArrowDown"?1:-1))%hits.length].focus();
  }
});
document.addEventListener("focusin",event=>{
  if(!event.target.closest("#nav,#menu")) menu(false);
});
document.addEventListener("click",event=>{
  if(!event.target.closest("#menu")) menu(false);
  const button=event.target.closest("button[data-route]");
  if(button) {
    route=Number(button.dataset.route);
    document.querySelectorAll("button[data-route]").forEach(b=>b.setAttribute("aria-pressed",String(b===button)));
    $("#diagram").innerHTML=flowChart();
  }
  const href=event.target.closest("a")?.getAttribute("href");
  if(!href?.startsWith("#")) return;
  const anchor=href.slice(1);
  const el=document.getElementById(anchor);
  if(el?.matches("details")) el.open=true;
});
function markSection() {
  if(!$("#projects")) return;
  const project=location.hash==="#projects"||location.hash.startsWith("#role-");
  const [overviewLink,projectsLink]=document.querySelectorAll("#nav a");
  (project?overviewLink:projectsLink).removeAttribute("aria-current");
  (project?projectsLink:overviewLink).setAttribute("aria-current","location");
}
function target() {
  markSection();
  const anchor=location.hash.slice(1);
  if(["learn","start","contents"].includes(anchor)) {
    const el=document.getElementById(anchor==="learn"?"main":"projects");
    el?.scrollIntoView({behavior:"instant"});
  } else revealTarget(true);
}
window.addEventListener("hashchange",()=>{
  if(!document.getElementById(location.hash.slice(1))&&Object.keys(bookmark(location.hash.slice(1))).length) render();
  target();
});
media.addEventListener("change",()=>{
  if(!stored("motion")) {paused=media.matches;if($("#motion")) motion();}
});
lang.onchange=()=>{
  const anchor=[...document.querySelectorAll("#projects,#map,.group,section.chapter,.explanation")].reverse().find(el=>el.getBoundingClientRect().top<innerHeight*.32);
  choice=lang.value;
  remember("language",choice);
  const url=new URL(location.href);
  if(choice==="auto") url.searchParams.delete("lang"); else url.searchParams.set("lang",choice);
  history.replaceState(null,"",url);
  render();
  if(anchor) document.getElementById(anchor.id)?.scrollIntoView({behavior:"instant"});
};
window.addEventListener("languagechange",()=>{if(choice==="auto") render();});
render();
target();
