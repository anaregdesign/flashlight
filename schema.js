"use strict";

const schemaCopy = {
  ja: {
    title:"期限が変わると、並び順はどうなる？",
    intro:"アキさんのタスク3件を、ID 順の一覧と期限順のインデックスで見比べます。",
    app:"アプリのタスク", primary:"ID 順の一覧", index:"担当者ごとの期限順",
    key:"並び順の目印", value:"タスクの内容（抜粋）",
    change:"6月3日に延ばす", undo:"5月3日に戻す",
    before:"5月に期限を迎えるのは「Atlas」と「Luna」です。",
    after:"「Atlas」は期限順で「Luna」の後に移ります。ID 順は変わりません。",
    more:"物理スキーマとは？",
    detail:"データの目印（キー）と内容（値）をどう保存するかの決まりです。下のキーの先頭が 01 なら元のタスク、03 ならインデックスのコピーです。",
    commit:"この例では、タスクとコピーを一緒に更新します。どちらにも説明や更新時刻を含む全データが入ります。"
  },
  en: {
    title:"What moves when a deadline changes?",
    intro:"Here are Aki’s three tasks in two orders. One list uses the ID. The index uses the due date.",
    app:"Task in the app", primary:"List by ID", index:"By person, then due date",
    key:"Sort key", value:"Task details (excerpt)",
    change:"Move to June 3", undo:"Back to May 3",
    before:"Atlas and Luna are both due in May.",
    after:"Atlas now follows Luna by due date. The ID order stays the same.",
    more:"What is a physical schema?",
    detail:"It defines how to store the key that identifies a record and the value that holds its details. Here, keys start with 01 for the task and 03 for its index copy.",
    commit:"In this example, Flashlight updates both copies together. Each holds the full task, including its description and timestamps."
  },
  es: {
    title:"¿Qué cambia al ampliar el plazo?",
    intro:"Las tres tareas de Aki aparecen en dos órdenes. La lista usa el ID y el índice, la fecha límite.",
    app:"Tarea en la aplicación", primary:"Lista por ID", index:"Por responsable y fecha límite",
    key:"Clave de orden", value:"Datos de la tarea (extracto)",
    change:"Aplazar al 3 de junio", undo:"Volver al 3 de mayo",
    before:"Atlas y Luna vencen en mayo.",
    after:"Atlas pasa detrás de Luna por fecha límite. El orden por ID se mantiene.",
    more:"¿Qué es un esquema físico?",
    detail:"Define cómo guardar la clave que identifica cada registro y el valor que contiene sus datos. Aquí, 01 indica la tarea original y 03, su copia en el índice.",
    commit:"En este ejemplo, Flashlight actualiza ambas copias a la vez. Las dos incluyen la descripción y las marcas de tiempo."
  },
  ko: {
    title:"마감일이 바뀌면 순서는 어떻게 될까요?",
    intro:"아키가 맡은 작업 세 건을 ID 순 목록과 마감일 순 색인에서 비교해요.",
    app:"앱에서 보는 작업", primary:"ID 순 목록", index:"담당자별 마감일 순",
    key:"정렬 기준", value:"작업 내용 일부",
    change:"6월 3일로 연장", undo:"5월 3일로 복원",
    before:"5월에 마감하는 작업은 Atlas와 Luna예요.",
    after:"마감일 순으로는 Atlas가 Luna 뒤로 이동해요. ID 순서는 그대로예요.",
    more:"물리 스키마란 무엇일까요?",
    detail:"데이터를 찾는 기준인 키와 내용을 담은 값을 저장하는 규칙이에요. 아래 키의 첫 부분이 01이면 원본 작업, 03이면 색인의 복사본이에요.",
    commit:"이 예에서는 원본과 복사본을 함께 갱신해요. 양쪽 모두 설명과 수정 시각을 포함한 작업 전체를 저장해요."
  },
  "zh-Hans": {
    title:"任务延期后，顺序怎么变？",
    intro:"小秋的三项任务在列表中按 ID 排列，在索引中按截止日期排列。",
    app:"应用中的任务", primary:"按 ID 排列的列表", index:"按负责人和截止日期排列",
    key:"排序依据", value:"任务内容（节选）",
    change:"延期至 6 月 3 日", undo:"改回 5 月 3 日",
    before:"Atlas 和 Luna 都在五月到期。",
    after:"按截止日期排序时，Atlas 移到 Luna 之后。按 ID 排列的顺序不变。",
    more:"什么是物理模式？",
    detail:"它规定如何存储用于查找记录的键和记录内容的值。下面以 01 开头的键代表原任务，以 03 开头的键代表索引副本。",
    commit:"这里原任务和副本一起更新。两者都保存完整的任务信息，包括说明和更新时间。"
  },
  "zh-Hant": {
    title:"任務延期後，順序怎麼變？",
    intro:"小秋的三項任務在清單中依 ID 排列，在索引中依截止日期排列。",
    app:"應用程式中的任務", primary:"依 ID 排列的清單", index:"依負責人和截止日期排列",
    key:"排序依據", value:"任務內容（節錄）",
    change:"延期至 6 月 3 日", undo:"改回 5 月 3 日",
    before:"Atlas 和 Luna 都在五月到期。",
    after:"依截止日期排序時，Atlas 移到 Luna 之後。依 ID 排列的順序不變。",
    more:"什麼是實體綱要？",
    detail:"它規定如何儲存用來查詢紀錄的鍵和紀錄內容的值。下方以 01 開頭的鍵代表原始任務，以 03 開頭的鍵代表索引副本。",
    commit:"這裡原始任務和副本一起更新。兩者都儲存完整的任務資訊，包括說明和更新時間。"
  }
};

// Show the same three items in both orders. All share one owner, so the
// secondary order within this slice is calendar date followed by ID.
let schemaMoved = false;
function schemaRows(c) {
  const rows = sampleDocuments(false).filter(row=>row.owner===t.aki);
  if(schemaMoved) rows.find(row=>row.id==="042").m=6;
  const sorted = [...rows].sort((a,b)=>a.m-b.m || a.d-b.d || a.id.localeCompare(b.id));
  const dates = new Intl.DateTimeFormat(current,{month:"short",day:"numeric"});
  const list = (heading,items,indexed)=>`<div class="schema-list">
    <h3>${heading}</h3>
    <div class="schema-pair schema-label"><span>${c.key}</span><span>${c.value}</span></div>
    <ol>${items.map(row=>{
      const date=dates.format(new Date(2026,row.m-1,row.d));
      return `<li class="schema-pair" ${row.id==="042"?'data-item="042"':""}>
        <span class="schema-key">${indexed?row.owner+" / "+date:"items"} / ${row.id}</span>
        <span><strong>${row.name}</strong> · ${row.owner} · ${date}</span>
      </li>`;
    }).join("")}</ol>
  </div>`;
  return list(c.primary,rows,false)+list(c.index,sorted,true);
}

function schemaDate() {
  return schemaMoved?"2026-06-03":"2026-05-03";
}

function schemaSection() {
  const c=schemaCopy[current];
  return `<section id="schema" class="chapter">
    ${chapterHead("schema",c.title,c.intro)}
    <div class="schema-data">
      <div class="schema-origin">
        <div><span>${c.app}</span><code>items / 042</code></div>
        <div class="schema-patch"><span>${documentCopy[current].fields.date} · JSON</span>
          <code>{ "date": "<b data-schema-date>${schemaDate()}</b>" }</code>
        </div>
        <div class="buttons"><button type="button" aria-controls="schema-lists" data-schema-change>${schemaMoved?c.undo:c.change}</button></div>
      </div>
      <svg class="schema-link" viewBox="0 0 100 40" preserveAspectRatio="none" aria-hidden="true">
        <path d="M50 0V15 Q50 20 49 20H26Q25 20 25 25V40 M50 15Q50 20 51 20H74Q75 20 75 25V40" />
      </svg>
      <div id="schema-lists">${schemaRows(c)}</div>
      <p role="status">${schemaMoved?c.after:c.before}</p>
    </div>
    <details id="physical-schema">
      <summary>${c.more}</summary>
      <p>${c.detail}</p>
      <div class="schema-keys">
        <code>01 · items · 042</code>
        <code>03 · items · by_owner_date · ${t.aki} · <span data-schema-date>${schemaDate()}</span> · 042</code>
      </div>
      <p>${c.commit}</p>
      <a class="source" href="${repository}flashlight/blob/main/docs/database-design.md#3-go-architecture-and-persistence">${t.more} ${arrow}</a>
    </details>
  </section>`;
}

function showDeadline(moved) {
  const button=document.querySelector("#schema [data-schema-change]");
  schemaMoved=moved;
  const root=document.getElementById("schema");
  const c=schemaCopy[current];
  button.textContent=schemaMoved?c.undo:c.change;
  root.querySelectorAll("[data-schema-date]").forEach(node=>node.textContent=schemaDate());
  root.querySelector("#schema-lists").innerHTML=schemaRows(c);
  root.querySelector('[role="status"]').textContent=schemaMoved?c.after:c.before;
}

document.addEventListener("click",event=>{
  const button=event.target.closest("#schema [data-schema-change]");
  if(!button) return;
  showDeadline(!schemaMoved);
});
