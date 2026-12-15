"use strict";

const documentCopy = {
  en: {
    titles:["I Am a Cat","Botchan","Kokoro","Night on the Galactic Railroad"],
    authors:["Natsume Sōseki","Miyazawa Kenji"],
    fields:{title:"Title",author:"Author",available:"Availability"},
    ready:"Available", out:"Checked out",
    label:"Library catalog", initial:"New copy", search:"Find available books", return:"Return", watch:"Return alert", conflict:"Two borrowers",
    rejected:"Second request declined",
    initialHint:"The library has two copies of I Am a Cat. Each gets its own ID.",
    saveHint:"The library adds copy 001 to the four books already in the catalog.",
    openHint:"Looking up ID 001 opens this copy of I Am a Cat. Copy 005 is already out.",
    searchHint:"Find books by Natsume Sōseki that you can borrow now.",
    checkoutHint:"A reader borrows copy 001. Only the available field changes, from true to false.",
    returnHint:"The reader returns copy 001. It’s available again.",
    watchHint:"Another screen receives a change alert and rereads 001 to confirm its return.",
    conflictHint:"Two readers request 001. The first loan changes the record, so the second request fails its version check."
  },
  ja: {
    titles:["吾輩は猫である","坊っちゃん","こころ","銀河鉄道の夜"],
    authors:["夏目漱石","宮沢賢治"],
    fields:{title:"書名",author:"著者",available:"貸出状況"},
    ready:"貸出可能", out:"貸出中",
    label:"図書館の蔵書", initial:"新しい本", search:"借りられる本を探す", return:"返却する", watch:"返却通知を受け取る", conflict:"2人が同時に借りる",
    rejected:"2人目の貸出を拒否",
    initialHint:"図書館に『吾輩は猫である』が2冊あります。1冊ずつ別の ID を付けます。",
    saveHint:"蔵書4冊に ID 001 の『吾輩は猫である』を加えます。",
    openHint:"ID 001 でこの1冊を開けます。同じ書名の 005 は貸出中です。",
    searchHint:"夏目漱石の本のうち、今借りられるものを探します。",
    checkoutHint:"001 を貸し出すと、貸出状況を表す available だけが false に変わります。",
    returnHint:"001 が返却され、また借りられるようになります。",
    watchHint:"別の画面が変更通知を受け、001 を読み直して返却を確認します。",
    conflictHint:"2人が同時に 001 を希望。1人目の貸出で記録が変わったため、古い記録を見ていた2人目には貸し出せません。"
  },
  es: {
    titles:["Soy un gato","Botchan","Kokoro","El tren nocturno de la Vía Láctea"],
    authors:["Natsume Sōseki","Miyazawa Kenji"],
    fields:{title:"Título",author:"Autor",available:"Estado"},
    ready:"Disponible", out:"Prestado",
    label:"Catálogo de la biblioteca", initial:"Nuevo ejemplar", search:"Buscar disponibles", return:"Devolver", watch:"Aviso de devolución", conflict:"Dos solicitudes",
    rejected:"Segunda solicitud rechazada",
    initialHint:"La biblioteca tiene dos ejemplares de Soy un gato. Cada uno lleva su propio ID.",
    saveHint:"El ejemplar 001 se suma a los cuatro que ya estaban en el catálogo.",
    openHint:"El ID 001 identifica este ejemplar de Soy un gato. El 005 ya está prestado.",
    searchHint:"Buscamos libros de Natsume Sōseki que se puedan pedir prestados ahora.",
    checkoutHint:"Al prestar el ejemplar 001, solo cambia el campo available. Ahora vale false.",
    returnHint:"Al devolver el ejemplar 001, vuelve a estar disponible.",
    watchHint:"Otra pantalla recibe un aviso y vuelve a leer el registro 001 para confirmar la devolución.",
    conflictHint:"Dos personas piden el 001. El primer préstamo cambia la versión y la segunda solicitud se rechaza."
  },
  ko: {
    titles:["나는 고양이로소이다","도련님","마음","은하철도의 밤"],
    authors:["나쓰메 소세키","미야자와 겐지"],
    fields:{title:"책 제목",author:"저자",available:"대출 상태"},
    ready:"대출 가능", out:"대출 중",
    label:"도서관 소장 도서", initial:"새 책", search:"대출 가능한 책 찾기", return:"반납하기", watch:"반납 알림 받기", conflict:"동시에 대출 신청",
    rejected:"두 번째 신청 거절",
    initialHint:"도서관에 『나는 고양이로소이다』가 두 권 있어요. 각 권에 다른 ID를 붙여요.",
    saveHint:"기존 도서 네 권에 001번 책을 추가해요.",
    openHint:"ID 001로 이 책을 열어요. 같은 제목의 005번 책은 대출 중이에요.",
    searchHint:"나쓰메 소세키의 책 중 지금 빌릴 수 있는 책을 찾아요.",
    checkoutHint:"001번 책을 빌리면 대출 가능 여부를 나타내는 available만 false로 바뀌어요.",
    returnHint:"001번 책을 반납하면 다시 빌릴 수 있어요.",
    watchHint:"다른 화면에서 변경 알림을 받고 001번 기록을 다시 읽어 반납을 확인해요.",
    conflictHint:"두 사람이 동시에 001번을 신청해요. 첫 대출로 기록이 바뀌어 이전 버전으로 신청한 두 번째 대출은 거절돼요."
  },
  "zh-Hans": {
    titles:["我是猫","哥儿","心","银河铁道之夜"],
    authors:["夏目漱石","宫泽贤治"],
    fields:{title:"书名",author:"作者",available:"借阅状态"},
    ready:"可借", out:"已借出",
    label:"图书馆藏书", initial:"新书", search:"查找可借的书", return:"还书", watch:"接收还书通知", conflict:"两人同时借书",
    rejected:"第二次借阅申请被拒绝",
    initialHint:"图书馆有两本《我是猫》，每本都有自己的 ID。",
    saveHint:"在原有的四本书中加入编号为 001 的《我是猫》。",
    openHint:"用 ID 001 打开这本《我是猫》的记录。同名的 005 已借出。",
    searchHint:"查找夏目漱石的作品中现在可借的书。",
    checkoutHint:"借出 001 时，只有表示能否借阅的 available 变为 false。",
    returnHint:"归还 001 后，其他读者就能借这本书了。",
    watchHint:"另一个界面收到变更通知，重新读取 001 的记录，确认书已归还。",
    conflictHint:"两人同时申请借阅 001。第一人借走后，记录版本已变，第二人用旧版本提交的申请被拒绝。"
  },
  "zh-Hant": {
    titles:["我是貓","少爺","心","銀河鐵道之夜"],
    authors:["夏目漱石","宮澤賢治"],
    fields:{title:"書名",author:"作者",available:"借閱狀態"},
    ready:"可借", out:"已借出",
    label:"圖書館藏書", initial:"新書", search:"查詢可借的書", return:"還書", watch:"接收還書通知", conflict:"兩人同時借書",
    rejected:"第二筆借閱申請遭拒",
    initialHint:"圖書館有兩本《我是貓》，每本都有自己的 ID。",
    saveHint:"在原有的四本書中加入編號為 001 的《我是貓》。",
    openHint:"用 ID 001 開啟這本《我是貓》的紀錄。同名的 005 已借出。",
    searchHint:"查詢夏目漱石的作品中目前可借的書。",
    checkoutHint:"借出 001 時，只有表示能否借閱的 available 變成 false。",
    returnHint:"歸還 001 後，其他讀者就能借這本書了。",
    watchHint:"另一個畫面收到變更通知，重新讀取 001 的紀錄，確認書已歸還。",
    conflictHint:"兩人同時申請借閱 001。第一人借走後，紀錄版本已變，第二人用舊版本送出的申請遭拒。"
  }
};

// One document per physical copy, even when two copies share a title.
function sampleDocuments(filtered=false, checkedOut=false) {
  const {titles,authors}=documentCopy[current];
  const rows=[
    {id:"001",title:titles[0],author:authors[0],available:!checkedOut},
    {id:"002",title:titles[1],author:authors[0],available:true},
    {id:"003",title:titles[2],author:authors[0],available:false},
    {id:"004",title:titles[3],author:authors[1],available:true},
    {id:"005",title:titles[0],author:authors[0],available:false}
  ];
  return filtered?rows.filter(row=>row.author===rows[0].author && row.available):rows;
}

function bookState(available) {
  const c=documentCopy[current];
  return available?c.ready:c.out;
}

// Both the lookup and storage diagrams use the same composite key order.
function byAuthorAndAvailability(a,b) {
  if(a.author!==b.author) return a.author<b.author?-1:1;
  return Number(a.available)-Number(b.available) || a.id.localeCompare(b.id);
}

// Keep the collection and ID outside the JSON object sent to Put.
function bookJSON(row, highlight=false) {
  const {title,author,available}=row;
  const fields=documentCopy[current].fields;
  const quote=value=>JSON.stringify(value).replaceAll("&","&amp;").replaceAll("<","&lt;");
  const lines=Object.entries({title,author,available}).map(([key,value])=>{
    const flag=key==="available";
    const label=flag?bookState(value):fields[key];
    return `<span class="json-line${flag && highlight?" changed":""}" data-label="${label}">  <span class="json-key">${quote(key)}</span>: <span class="json-value${flag?" json-bool":""}">${quote(value)}</span>${flag?"":","}</span>`;
  });
  return `<pre class="book-json"><code>{\n${lines.join("\n")}\n}</code></pre>`;
}

// Reads keep the last loan state. The other actions illustrate independent
// scenarios so that any one can also be selected directly.
const documentExample={scene:"initial",checkedOut:false};
const documentOperations={
  save:"Put", open:"Get", search:"Query", checkout:"Patch", return:"Patch",
  watch:"Watch + Get", conflict:"Apply"
};

function documentPreview(copy) {
  const {scene,checkedOut}=documentExample;
  const rows=sampleDocuments(false,checkedOut);
  const row=rows[0];
  const search=scene==="search";
  const listing=scene==="save" || search;
  const matches=search?sampleDocuments(true,checkedOut):rows;
  const summary=libraryCaption({all:t.all,search:t.results},search?"search":"all");
  const notices={
    initial:copy.initial, open:bookState(row.available),
    checkout:copy.ready+" → "+copy.out, return:copy.out+" → "+copy.ready,
    watch:"✓ "+t.received+" · "+copy.ready, conflict:copy.rejected
  };
  const fields=copy.fields;
  return `<div class="doc-path">${icon(0)}<code>${listing?"books":"books / 001"}</code></div>
    <div class="doc-pages">
      <div class="doc-fields" aria-hidden="${listing}">
        <div class="doc-marker" data-state="${scene}">${notices[scene]||""}<b>JSON</b></div>
        ${bookJSON(row,["checkout","return","watch","conflict"].includes(scene))}
      </div>
      <div class="doc-list" aria-hidden="${!listing}">
        <div class="doc-summary"><span class="library-caption">${summary}</span><code>${matches.length} / ${rows.length}</code></div>
        <div class="doc-columns"><span>ID</span><span>${fields.title}</span><span>${fields.author}</span><span>${fields.available}</span></div>
        ${rows.map(book=>`<div class="doc-result" aria-hidden="${!matches.some(match=>match.id===book.id)}" ${book.id==="001"?'data-current="true"':""}>
          <code>${book.id}</code><b>${book.title}</b><span>${book.author}</span>
          <span data-available="${book.available}">${bookState(book.available)}</span></div>`).join("")}
      </div>
    </div>`;
}

function documentRoute(scene) {
  if(scene==="initial") return "idle";
  return ["save","checkout","return"].includes(scene)?"write":"read";
}

function operationLabels() {
  const c=documentCopy[current];
  return {save:t.write,open:t.read,search:c.search,checkout:t.change,return:c.return,watch:c.watch,conflict:c.conflict};
}

function operationList() {
  const labels=operationLabels();
  return `<dl class="operation-list">${Object.entries(documentOperations).map(([key,api])=>
    `<dt><code>${api}</code></dt><dd>${labels[key]}</dd>`).join("")}</dl>`;
}

// Stack alternate captions in one grid cell so autoplay never moves controls
// when a translation needs another line. Only the selected text is exposed.
function libraryCaption(options,active) {
  return Object.entries(options).map(([key,text])=>
    `<span aria-hidden="${key!==active}">${text}</span>`).join("");
}

function documentHint() {
  const c=documentCopy[current];
  const scenes=["initial",...Object.keys(documentOperations)];
  return libraryCaption(Object.fromEntries(scenes.map(key=>[key,c[key+"Hint"]])),documentExample.scene);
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
      <p class="library-caption" role="status">${documentHint()}</p>
    </div>
  </div>`;
}

function showDocument(scene) {
  const root=document.getElementById("document-demo");
  documentExample.scene=scene;
  if(scene!=="open" && scene!=="search") documentExample.checkedOut=scene==="checkout" || scene==="conflict";
  root.querySelectorAll(".doc-actions button").forEach(b=>{
    b.setAttribute("aria-pressed",String(b.dataset.doc===scene));
  });
  root.querySelector(".doc-preview").innerHTML=documentPreview(documentCopy[current]);
  root.querySelector(".doc-trace").dataset.route=documentRoute(scene);
  root.querySelector(".doc-feedback p").innerHTML=documentHint();
}

document.addEventListener("click",event=>{
  const button=event.target.closest("#document-demo [data-doc]");
  if(button) showDocument(button.dataset.doc);
});
