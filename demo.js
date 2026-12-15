"use strict";

const sampleNames = ["Orion","Luna","Atlas","Vega","Sol","Nova"];

// Also used by the index diagram. Default ordering is by document ID.
function sampleDocuments(filtered, renamed = false) {
  const rows = [
    ["007",t.ren,4,27],["018",t.aki,5,19],["042",t.aki,5,3],
    ["057",t.mio,5,8],["068",t.aki,12,1]
  ].map(([id,owner,m,d],i)=>({id,owner,m,d,name:sampleNames[renamed && id==="042"?5:i]}));
  return filtered ? rows.filter(r=>r.owner===t.aki && r.m===5).sort((a,b)=>a.d-b.d) : rows;
}

// Each operation can be explored independently. Reads preserve the last
// displayed name, including when the visitor switches languages.
const documentExample = { scene: "initial", renamed: false };
const documentOperations = {
  save: "Put", open: "Get", search: "Query", rename: "Patch",
  watch: "Watch + Get", conflict: "Apply"
};
const documentCopy = {
  en: {
    label:"Example · Task list", initial:"New task", search:"Find by owner and due date", watch:"Get notified", conflict:"Save an older copy",
    fields:{name:"Task name",owner:"Assigned to",date:"Due date",description:"Description"},
    updated:"Last change", rejected:"Save blocked", description:"Review the materials",
    initialHint:"Aki’s task is to review the materials by May 3.",
    saveHint:"Atlas joins four existing tasks. The list now has five.",
    openHint:"ID 042 opens this task even if its name changes.",
    searchHint:"Aki has two tasks due in May, shown earliest first.",
    renameHint:"Only the name changes, from Atlas to Nova. The ID stays 042.",
    watchHint:"Another window gets a notice, reloads task 042 and shows Nova.",
    conflictHint:"The app checks the last update time. Your 09:00 copy can’t overwrite the 09:03 change."
  },
  ja: {
    label:"操作例 · タスク一覧", initial:"追加するタスク", search:"担当者と期限で探す", watch:"通知を受け取る", conflict:"古い版で保存",
    fields:{name:"タスク名",owner:"担当者",date:"期限",description:"説明"},
    updated:"最終更新", rejected:"上書きを防止", description:"資料を確認する",
    initialHint:"アキさんが5月3日までに資料を確認するタスクです。",
    saveHint:"4件の一覧に「Atlas」が加わり、5件になりました。",
    openHint:"名前が変わっても、ID 042 で同じタスクを開けます。",
    searchHint:"アキさんの担当で期限が5月のタスクは2件。期限が早い順に並びます。",
    renameHint:"「Atlas」から「Nova」に名前だけが変わり、ID は 042 のままです。",
    watchHint:"通知を受けた別の画面がタスク 042 を読み直し、新しい名前「Nova」を表示します。",
    conflictHint:"更新時刻を照合すると、09:00 の古い版で 09:03 の変更を上書きせずに済みます。"
  },
  es: {
    label:"Ejemplo · Lista de tareas", initial:"Nueva tarea", search:"Por responsable y plazo", watch:"Recibir un aviso", conflict:"Guardar una copia anterior",
    fields:{name:"Tarea",owner:"Responsable",date:"Fecha límite",description:"Descripción"},
    updated:"Último cambio", rejected:"Guardado bloqueado", description:"Revisar el material",
    initialHint:"Aki debe revisar el material para el 3 de mayo.",
    saveHint:"Atlas se suma a las cuatro tareas de la lista. Ahora hay cinco.",
    openHint:"El ID 042 abre la misma tarea aunque cambie de nombre.",
    searchHint:"Aki tiene dos tareas que vencen en mayo. La que vence antes aparece primero.",
    renameHint:"Atlas pasa a llamarse Nova. El ID sigue siendo 042.",
    watchHint:"Otra ventana recibe un aviso, vuelve a leer la tarea 042 y muestra Nova.",
    conflictHint:"Al comprobar la hora de actualización, la aplicación impide que la copia de las 09:00 borre el cambio de las 09:03."
  },
  ko: {
    label:"예시 · 작업 목록", initial:"새 작업", search:"담당자와 마감일로 찾기", watch:"알림 받기", conflict:"이전 버전 저장",
    fields:{name:"작업 이름",owner:"담당자",date:"마감일",description:"설명"},
    updated:"마지막 수정", rejected:"덮어쓰기 방지", description:"자료 검토하기",
    initialHint:"아키가 5월 3일까지 자료를 검토하는 작업이에요.",
    saveHint:"기존 작업 네 건에 Atlas가 더해져 다섯 건이 됐어요.",
    openHint:"이름이 바뀌어도 ID 042로 같은 작업을 열 수 있어요.",
    searchHint:"아키가 맡은 5월 마감 작업 두 건이 마감일 순으로 나와요.",
    renameHint:"이름만 Atlas에서 Nova로 바뀌고 ID는 042 그대로예요.",
    watchHint:"다른 화면에서 알림을 받고 042번 작업을 다시 읽어 새 이름인 Nova를 표시해요.",
    conflictHint:"수정 시각을 확인하면 09:00 버전이 09:03에 바뀐 내용을 덮어쓰지 않아요."
  },
  "zh-Hans": {
    label:"操作示例 · 任务列表", initial:"新任务", search:"按负责人和截止日期查找", watch:"接收通知", conflict:"保存旧版本",
    fields:{name:"任务名称",owner:"负责人",date:"截止日期",description:"说明"},
    updated:"最后更新", rejected:"已阻止覆盖", description:"核对资料",
    initialHint:"小秋要在 5 月 3 日前核对资料。",
    saveHint:"原有四项任务，加上 Atlas 后共五项。",
    openHint:"即使改名，用 ID 042 也能打开同一项任务。",
    searchHint:"小秋有两项任务在五月到期，较早到期的排在前面。",
    renameHint:"只把名称从 Atlas 改为 Nova，ID 仍是 042。",
    watchHint:"另一个窗口收到通知，重新读取任务 042，显示新名称 Nova。",
    conflictHint:"核对更新时间，可防止 09:00 的旧版本覆盖 09:03 的修改。"
  },
  "zh-Hant": {
    label:"操作範例 · 任務清單", initial:"新任務", search:"依負責人和截止日期查詢", watch:"接收通知", conflict:"儲存舊版本",
    fields:{name:"任務名稱",owner:"負責人",date:"截止日期",description:"說明"},
    updated:"最後更新", rejected:"已阻止覆寫", description:"核對資料",
    initialHint:"小秋要在 5 月 3 日前核對資料。",
    saveHint:"原有四項任務，加上 Atlas 後共五項。",
    openHint:"即使改名，用 ID 042 也能開啟同一項任務。",
    searchHint:"小秋有兩項任務在五月到期，較早到期的排在前面。",
    renameHint:"只把名稱從 Atlas 改為 Nova，ID 仍是 042。",
    watchHint:"另一個視窗收到通知，重新讀取任務 042，顯示新名稱 Nova。",
    conflictHint:"核對更新時間，可避免 09:00 的舊版本覆寫 09:03 的修改。"
  }
};

// Keep the SDK key (collection and ID) outside the JSON object passed to Put.
// The date is an ISO string. This example indexes owner and date as strings.
function taskJSON(row, highlightName=false) {
  const copy=documentCopy[current];
  const date=new Date(Date.UTC(2026,row.m-1,row.d)).toISOString().slice(0,10);
  const data={name:row.name,owner:row.owner,date,description:copy.description};
  const fields=Object.entries(data);
  const quote=value=>JSON.stringify(value).replaceAll("&","&amp;").replaceAll("<","&lt;");
  const lines=fields.map(([key,value],i)=>{
    const active=highlightName && key==="name";
    return `<span class="json-line${active?" changed":""}" data-label="${copy.fields[key]}">  <span class="json-key">${quote(key)}</span>: <span class="json-value">${quote(value)}</span>${i===fields.length-1?"":","}</span>`;
  });
  return `<pre class="task-json"><code>{\n${lines.join("\n")}\n}</code></pre>`;
}

function documentPreview(copy) {
  const {scene,renamed} = documentExample;
  const date = new Intl.DateTimeFormat(current,{year:"numeric",month:"short",day:"numeric"});
  const rows = sampleDocuments(scene==="search",renamed);
  const path = key=>`<div class="doc-path">${icon(0)}<code>${key}</code></div>`;
  if(scene==="save" || scene==="search") {
    return `${path("items")}<div class="doc-list"><div class="doc-summary">${scene==="search"?t.results:t.all}<code>${rows.length} / 5</code></div>
      <div class="doc-columns"><span>ID</span><span>${copy.fields.name}</span><span>${copy.fields.owner}</span><span>${copy.fields.date}</span></div>
      ${rows.map(({id,name,owner,m,d})=>`<div class="doc-result" ${id==="042"?'data-current="true"':""}>
        <code>${id}</code><b>${name}</b><span>${owner}</span><time>${date.format(new Date(2026,m-1,d))}</time></div>`).join("")}
    </div>`;
  }
  const row = rows.find(r=>r.id==="042");
  const notices = {
    initial:copy.initial,
    open:`${copy.updated} · ${renamed?"09:03":"09:00"}`,
    rename:`${t.change} · ${sampleNames[2]} → ${row.name}`,
    watch:`✓ ${t.received}`,
    conflict:`${copy.rejected} · 09:00 ≠ 09:03`
  };
  return `${path("items / 042")}<div class="doc-fields">
    <div class="doc-marker" data-state="${scene}">${notices[scene]}<b>JSON</b></div>
    ${taskJSON(row,scene==="rename" || scene==="watch" || scene==="conflict")}
  </div>`;
}

// Writes include eventual local persistence. The read examples illustrate
// a Hitch memory hit, so no local file read needs to be highlighted.
function documentRoute(scene) {
  if(scene==="initial") return "idle";
  return scene==="save" || scene==="rename" ? "write" : "read";
}

function operationLabels() {
  const copy=documentCopy[current];
  return {save:t.write,open:t.read,search:copy.search,rename:t.change,watch:copy.watch,conflict:copy.conflict};
}

function operationList() {
  const labels=operationLabels();
  return `<dl class="operation-list">${Object.entries(documentOperations).map(([key,api])=>
    `<dt><code>${api}</code></dt><dd>${labels[key]}</dd>`).join("")}</dl>`;
}

function documentDemo() {
  const copy=documentCopy[current];
  const labels=operationLabels();
  return `<div class="doc-shell">
    <div class="doc-bar"><span>${copy.label}</span>
      <button type="button" data-doc="initial"><span aria-hidden="true">↺</span> ${t.reset}</button>
    </div>
    <div class="doc-body">
      <div class="doc-actions" role="group" aria-label="${copy.label}">
        ${Object.keys(documentOperations).map(key=>`<button type="button" data-doc="${key}" aria-pressed="${key===documentExample.scene}">
          ${labels[key]}</button>`).join("")}
      </div>
      <div class="doc-preview">${documentPreview(copy)}</div>
    </div>
    <div class="doc-feedback">
      <div class="doc-trace" aria-hidden="true" data-route="${documentRoute(documentExample.scene)}">${names.map((name,i)=>
        `<span style="--layer:${tones[i]}">${icon(i)}${name}</span>`).join("")}</div>
      <p role="status">${copy[documentExample.scene+"Hint"]}</p>
    </div>
  </div>`;
}

function showDocument(scene) {
  const root=document.getElementById("document-demo");
  documentExample.scene = scene;
  if(scene==="initial" || scene==="save") documentExample.renamed = false;
  if(scene==="rename" || scene==="watch" || scene==="conflict") documentExample.renamed = true;
  root.querySelectorAll(".doc-actions button").forEach(b=>{
    b.setAttribute("aria-pressed", String(b.dataset.doc===scene));
  });
  const copy = documentCopy[current];
  root.querySelector(".doc-preview").innerHTML = documentPreview(copy);
  root.querySelector(".doc-trace").dataset.route = documentRoute(scene);
  root.querySelector(".doc-feedback p").textContent = copy[scene+"Hint"];
}

document.addEventListener("click", event=>{
  const button = event.target.closest("#document-demo [data-doc]");
  if(!button) return;
  showDocument(button.dataset.doc);
});
