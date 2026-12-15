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
    initialHint:"The app already has four tasks. Add a fifth called Atlas. Aki needs to review the materials by May 3.",
    saveHint:"The task list now has five entries. The app saved Atlas with ID 042. Try opening it by ID.",
    openHint:"ID 042 opens the same task in the items collection even if someone changes its name.",
    searchHint:"Of the five tasks, two are assigned to Aki and due in May. The app shows the May 3 deadline before May 19.",
    renameHint:"The task is now called Nova. Its ID is still 042. Aki still needs to review the materials by May 3.",
    watchHint:"Another window is listening for changes. It receives a notice about task 042, opens the task again and shows its new name, Nova.",
    conflictHint:"You opened the task at 09:00. Someone renamed it Nova at 09:03. The app checks the last change time when saving, so your older copy can’t undo their change."
  },
  ja: {
    label:"操作例 · タスク一覧", initial:"追加するタスク", search:"担当者と期限で探す", watch:"通知を受け取る", conflict:"古い版で保存",
    fields:{name:"タスク名",owner:"担当者",date:"期限",description:"説明"},
    updated:"最終更新", rejected:"上書きを防止", description:"資料を確認する",
    initialHint:"一覧にはすでに4件のタスクがあります。「タスクを保存」を押して「Atlas」を追加してみましょう。",
    saveHint:"「Atlas」が加わり、タスクは全部で5件になりました。次は ID「042」でこのタスクを開いてみましょう。",
    openHint:"タスク一覧（items）で ID「042」を指定すると、名前が変わっても同じタスクを開けます。",
    searchHint:"5件のうち、アキさんが担当し、期限が5月のタスクは2件です。期限が早い5月3日の分から順に表示します。",
    renameHint:"変わったのは name の行だけです。ID も担当者も期限もそのままです。",
    watchHint:"変更通知を有効にした別の画面に「タスク 042 が変わった」と届きます。アプリがこのタスクを読み直すと、新しい名前「Nova」が表示されます。",
    conflictHint:"あなたがタスクを開いたのは 09:00 です。09:03 に別の人が「Nova」に改名しました。保存時に最終更新時刻を確かめると、古い画面からの上書きを防げます。"
  },
  es: {
    label:"Ejemplo · Lista de tareas", initial:"Nueva tarea", search:"Buscar por responsable y plazo", watch:"Recibir un aviso", conflict:"Guardar una copia anterior",
    fields:{name:"Tarea",owner:"Responsable",date:"Fecha límite",description:"Descripción"},
    updated:"Último cambio", rejected:"Guardado bloqueado", description:"Revisar el material",
    initialHint:"La lista ya tiene cuatro tareas. Añade una quinta llamada Atlas. Aki tiene que revisar el material para el 3 de mayo.",
    saveHint:"Al guardar Atlas, la lista pasa de cuatro a cinco tareas. Prueba a abrir Atlas con su ID, 042.",
    openHint:"En la lista de tareas (items), el ID 042 permite abrir la misma tarea aunque alguien le cambie el nombre.",
    searchHint:"De las cinco tareas, dos están a cargo de Aki y vencen en mayo. La que vence el día 3 aparece antes que la del 19.",
    renameHint:"La tarea Atlas ahora se llama Nova. Conserva el ID 042 y Aki sigue teniendo que revisar el material para el 3 de mayo.",
    watchHint:"Otra ventana tiene activados los avisos. Al recibir el aviso de que cambió la tarea 042, la vuelve a abrir y muestra el nuevo nombre, Nova.",
    conflictHint:"Abriste la tarea a las 09:00. Otra persona le cambió el nombre a Nova a las 09:03. Al comparar las horas antes de guardar, se conserva su cambio."
  },
  ko: {
    label:"예시 · 작업 목록", initial:"새 작업", search:"담당자와 마감일으로 찾기", watch:"알림 받기", conflict:"이전 버전 저장",
    fields:{name:"작업 이름",owner:"담당자",date:"마감일",description:"설명"},
    updated:"마지막 수정", rejected:"덮어쓰기 방지", description:"자료 검토하기",
    initialHint:"목록에는 이미 작업이 네 건 있어요. 아키가 5월 3일까지 자료를 검토하는 작업을 Atlas라는 이름으로 추가해 보세요.",
    saveHint:"Atlas를 추가해 작업이 모두 다섯 건이 됐어요. 이제 ID 042로 이 작업을 열어 보세요.",
    openHint:"작업 목록(items)에서 ID 042를 지정하면 이름이 바뀌어도 같은 작업을 열 수 있어요.",
    searchHint:"다섯 건 중에서 아키가 담당하고 마감일이 5월인 작업은 두 건이에요. 마감일이 5월 3일인 작업이 19일인 작업보다 먼저 나와요.",
    renameHint:"작업 이름이 Atlas에서 Nova로 바뀌었어요. ID는 그대로 042예요. 아키가 5월 3일까지 자료를 검토하는 일도 그대로예요.",
    watchHint:"알림을 켜 둔 다른 화면에 042번 작업이 바뀌었다는 소식이 도착해요. 앱이 작업을 다시 읽으면 새 이름인 Nova가 보여요.",
    conflictHint:"09:00에 작업을 열어 둔 사이에 다른 사람이 09:03에 이름을 Nova로 바꿨어요. 저장할 때 수정 시각을 비교하면 그 변경 사항을 덮어쓰지 않아요."
  },
  "zh-Hans": {
    label:"操作示例 · 任务列表", initial:"新任务", search:"按负责人和截止日期查找", watch:"接收通知", conflict:"保存旧版本",
    fields:{name:"任务名称",owner:"负责人",date:"截止日期",description:"说明"},
    updated:"最后更新", rejected:"已阻止覆盖", description:"核对资料",
    initialHint:"列表里已有四项任务。请添加第五项任务 Atlas，内容是让小秋在 5 月 3 日前核对资料。",
    saveHint:"添加 Atlas 后，列表里共有五项任务。试试用 ID 042 打开这项任务。",
    openHint:"在任务列表（items）中，即使名称变了，用 ID 042 也能打开同一项任务。",
    searchHint:"五项任务中，小秋负责且在五月到期的有两项。按截止日期排列，5 月 3 日到期的任务排在 19 日到期的任务之前。",
    renameHint:"任务名称从 Atlas 改为 Nova，ID 仍为 042。小秋仍需在 5 月 3 日前核对资料。",
    watchHint:"另一个窗口开启了通知，收到消息得知任务 042 有变化。重新读取这项任务，就能看到新名称 Nova。",
    conflictHint:"你在 09:00 打开了任务，另一个人在 09:03 把名称改为 Nova。保存时核对更新时间，就能避免覆盖对方的修改。"
  },
  "zh-Hant": {
    label:"操作範例 · 任務清單", initial:"新任務", search:"依負責人和截止日期查詢", watch:"接收通知", conflict:"儲存舊版本",
    fields:{name:"任務名稱",owner:"負責人",date:"截止日期",description:"說明"},
    updated:"最後更新", rejected:"已阻止覆寫", description:"核對資料",
    initialHint:"清單裡已有四項任務。請加入第五項任務 Atlas，內容是讓小秋在 5 月 3 日前核對資料。",
    saveHint:"加入 Atlas 後，清單裡共有五項任務。試試用 ID 042 開啟這項任務。",
    openHint:"在任務清單（items）中，即使名稱改了，用 ID 042 也能開啟同一項任務。",
    searchHint:"五項任務中，小秋負責且在五月到期的有兩項。依截止日期排列，5 月 3 日到期的任務排在 19 日到期的任務之前。",
    renameHint:"任務名稱從 Atlas 改為 Nova，ID 仍為 042。小秋仍需在 5 月 3 日前核對資料。",
    watchHint:"另一個視窗開啟了通知，收到訊息得知任務 042 有變更。重新讀取這項任務，就能看到新名稱 Nova。",
    conflictHint:"你在 09:00 開啟了任務，另一個人在 09:03 將名稱改成 Nova。儲存時核對更新時間，就能避免覆寫對方的修改。"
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
    watch:`✓ ${t.received} · Watch → Get`,
    conflict:`${copy.rejected} · <code>update_time</code> 09:00 ≠ 09:03`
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

function documentDemo() {
  const copy = documentCopy[current];
  const labels = {save:t.write,open:t.read,search:copy.search,rename:t.change,watch:copy.watch,conflict:copy.conflict};
  return `<div class="doc-shell">
    <div class="doc-bar"><span>${copy.label}</span>
      <button type="button" data-doc="initial"><span aria-hidden="true">↺</span> ${t.reset}</button>
    </div>
    <div class="doc-body">
      <div class="doc-actions" role="group" aria-label="${copy.label}">
        ${Object.entries(documentOperations).map(([key,api])=>`<button type="button" data-doc="${key}" aria-pressed="${key===documentExample.scene}">
          ${labels[key]}<code>${api}</code></button>`).join("")}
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

document.addEventListener("click", event=>{
  const button = event.target.closest("#document-demo [data-doc]");
  if(!button) return;
  const root = document.getElementById("document-demo");
  const scene = button.dataset.doc;
  documentExample.scene = scene;
  if(scene==="initial" || scene==="save") documentExample.renamed = false;
  if(scene==="rename" || scene==="watch" || scene==="conflict") documentExample.renamed = true;
  root.querySelectorAll(".doc-actions button").forEach(b=>{
    b.setAttribute("aria-pressed", String(b===button));
  });
  const copy = documentCopy[current];
  root.querySelector(".doc-preview").innerHTML = documentPreview(copy);
  root.querySelector(".doc-trace").dataset.route = documentRoute(scene);
  root.querySelector(".doc-feedback p").textContent = copy[scene+"Hint"];
});
