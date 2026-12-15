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
    label:"Document simulator", initial:"New document", search:"Find by owner and month", watch:"Get notified", conflict:"Save an older copy",
    fields:{name:"Name",owner:"Owner",date:"Date",description:"Description"},
    updated:"Last change", rejected:"Save blocked", description:"Sample data for May",
    initialHint:"Save Atlas, then open it again using its ID, 042. You can also try the examples in any order.",
    saveHint:"Atlas now appears in the list. Its ID is 042.",
    openHint:"ID 042 brings back one document, even if someone has changed its name.",
    searchHint:"Aki has two documents dated in May. The May 3 document comes first because the results are in date order.",
    renameHint:"Atlas is now Nova. Its ID, owner, date and description stay the same.",
    watchHint:"With notifications on, a second app hears that 042 changed. It opens 042 and sees the new name, Nova.",
    conflictHint:"You opened the 09:00 copy. Someone else renamed it Nova at 09:03. Checking the time before saving protects their change."
  },
  ja: {
    label:"ドキュメントの操作体験", initial:"新しいドキュメント", search:"担当者と月で探す", watch:"通知を受け取る", conflict:"古い版で保存",
    fields:{name:"名前",owner:"担当者",date:"日付",description:"説明"},
    updated:"最終更新", rejected:"上書きを防止", description:"5月のサンプルデータ",
    initialHint:"「Atlas」を保存して、ID「042」でもう一度開いてみましょう。どの操作からでも試せます。",
    saveHint:"一覧に「Atlas」が加わりました。ID は「042」です。",
    openHint:"ID「042」を指定すると、名前が変わっても同じドキュメントを開けます。",
    searchHint:"アキさんが担当する5月分は2件です。日付順に並ぶので、5月3日の分が先に来ます。",
    renameHint:"名前を「Atlas」から「Nova」に変更しました。ID、担当者、日付、説明はそのままです。",
    watchHint:"通知を有効にした別のアプリに「042 が変わった」と届きます。アプリが 042 を開き直すと、新しい名前「Nova」が表示されます。",
    conflictHint:"あなたが開いたのは 09:00 の版です。09:03 に別の人が名前を「Nova」に変更しました。保存時に更新時刻を照合すると、古い版での上書きを防げます。"
  },
  es: {
    label:"Simulador de documentos", initial:"Documento nuevo", search:"Buscar por responsable y mes", watch:"Recibir un aviso", conflict:"Guardar una copia anterior",
    fields:{name:"Nombre",owner:"Responsable",date:"Fecha",description:"Descripción"},
    updated:"Último cambio", rejected:"Guardado bloqueado", description:"Datos de ejemplo de mayo",
    initialHint:"Guarda Atlas y vuelve a abrirlo con su ID, 042. También puedes probar los ejemplos en cualquier orden.",
    saveHint:"Atlas ya aparece en la lista. Su ID es 042.",
    openHint:"El ID 042 permite abrir el mismo documento aunque alguien le cambie el nombre.",
    searchHint:"Aki tiene dos documentos de mayo. El del 3 de mayo aparece primero porque se ordenan por fecha.",
    renameHint:"Atlas ahora se llama Nova. El ID, la persona responsable, la fecha y la descripción siguen igual.",
    watchHint:"Otra aplicación tiene activados los avisos. Al recibir el aviso de que cambió el documento 042, lo abre y ve el nombre nuevo, Nova.",
    conflictHint:"Abriste la versión de las 09:00. Otra persona cambió el nombre a Nova a las 09:03. Al comparar las horas antes de guardar, se conserva su cambio."
  },
  ko: {
    label:"문서 작업 시뮬레이션", initial:"새 문서", search:"담당자와 월로 찾기", watch:"알림 받기", conflict:"이전 버전 저장",
    fields:{name:"이름",owner:"담당자",date:"날짜",description:"설명"},
    updated:"마지막 수정", rejected:"덮어쓰기 방지", description:"5월 예시 데이터",
    initialHint:"Atlas를 저장하고 ID 042로 다시 열어 보세요. 다른 예시부터 시작해도 돼요.",
    saveHint:"목록에 Atlas가 추가됐어요. ID는 042예요.",
    openHint:"이름이 바뀌어도 ID 042로 같은 문서를 열 수 있어요.",
    searchHint:"아키가 담당하는 5월 문서는 두 건이에요. 날짜순으로 나열해서 5월 3일 문서가 먼저 나와요.",
    renameHint:"이름이 Atlas에서 Nova로 바뀌었어요. ID와 담당자, 날짜, 설명은 그대로예요.",
    watchHint:"알림을 켜 둔 다른 앱에 042번 문서가 바뀌었다는 소식이 도착해요. 앱이 문서를 다시 열면 새 이름인 Nova가 보여요.",
    conflictHint:"09:00 버전을 열어 둔 사이에 다른 사람이 09:03에 이름을 Nova로 바꿨어요. 저장할 때 수정 시각을 비교하면 그 변경 사항을 덮어쓰지 않아요."
  },
  "zh-Hans": {
    label:"文档模拟操作", initial:"新文档", search:"按负责人和月份查找", watch:"接收通知", conflict:"保存旧版本",
    fields:{name:"名称",owner:"负责人",date:"日期",description:"说明"},
    updated:"最后更新", rejected:"已阻止覆盖", description:"五月示例数据",
    initialHint:"保存 Atlas，再用 ID 042 打开它。也可以先体验其他操作。",
    saveHint:"列表里多了 Atlas。它的 ID 是 042。",
    openHint:"即使名称变了，用 ID 042 也能打开同一份文档。",
    searchHint:"小秋负责的五月文档有两份。结果按日期排列，所以 5 月 3 日的那份排在前面。",
    renameHint:"名称从 Atlas 改为 Nova。ID、负责人、日期和说明都没变。",
    watchHint:"另一个应用开启了通知，收到消息得知文档 042 有变化。重新打开这份文档，就能看到新名称 Nova。",
    conflictHint:"你打开的是 09:00 的版本，另一个人在 09:03 把名称改为 Nova。保存时核对更新时间，就能避免覆盖对方的修改。"
  },
  "zh-Hant": {
    label:"文件模擬操作", initial:"新文件", search:"依負責人和月份查詢", watch:"接收通知", conflict:"儲存舊版本",
    fields:{name:"名稱",owner:"負責人",date:"日期",description:"說明"},
    updated:"最後更新", rejected:"已阻止覆寫", description:"五月範例資料",
    initialHint:"儲存 Atlas，再用 ID 042 開啟它。也可以先體驗其他操作。",
    saveHint:"清單裡多了 Atlas。它的 ID 是 042。",
    openHint:"即使名稱改了，用 ID 042 也能開啟同一份文件。",
    searchHint:"小秋負責的五月文件有兩份。結果依日期排列，所以 5 月 3 日的那份排在前面。",
    renameHint:"名稱從 Atlas 改為 Nova。ID、負責人、日期和說明都沒變。",
    watchHint:"另一個應用程式開啟了通知，收到訊息得知文件 042 有變更。重新開啟這份文件，就能看到新名稱 Nova。",
    conflictHint:"你開啟的是 09:00 的版本，另一個人在 09:03 將名稱改成 Nova。儲存時核對更新時間，就能避免覆寫對方的修改。"
  }
};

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
    rename:`${t.change} · 09:03`,
    watch:`✓ ${t.received} · Watch → Get`,
    conflict:`${copy.rejected} · <code>update_time</code> 09:00 ≠ 09:03`
  };
  const label = key=>current==="en" ? `<code>${key}</code>` : `${copy.fields[key]} <code>${key}</code>`;
  return `${path("items / 042")}<div class="doc-fields">
    <div class="doc-marker" data-state="${scene}">${notices[scene]}</div>
    <dl>
      <div><dt>${label("name")}</dt><dd>${scene==="rename"?`<del>${sampleNames[2]}</del> → `:""}<strong>${row.name}</strong></dd></div>
      <div><dt>${label("owner")}</dt><dd>${row.owner}</dd></div>
      <div><dt>${label("date")}</dt><dd>${date.format(new Date(2026,row.m-1,row.d))}</dd></div>
      <div><dt>${label("description")}</dt><dd>${copy.description}</dd></div>
    </dl>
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
