"use strict";

const schemaCopy = {
  ja: {
    title:"タスクの期限を変えると、検索結果はどう変わる？",
    intro:"アキさんが担当する3件のタスクのうち、「Atlas」（ID 042）の期限を延ばしてみましょう。アプリでは1件のタスクですが、Flashlight は ID で探すための一覧と、担当者と期限で探すためのインデックスの両方に同じ内容を保存しています。",
    app:"アプリのタスク", primary:"ID 順の一覧", index:"担当者ごとの期限順",
    key:"並びを決める情報", value:"タスクの内容（抜粋）",
    change:"期限を6月3日に延ばす", undo:"期限を5月3日に戻す",
    before:"期限が5月のタスクは、3日までの「Atlas」と19日までの「Luna」です。期限を変えると、どちらの一覧で順番が変わるでしょうか？",
    after:"「Atlas」の期限を6月3日に延ばすと、ID 順では位置が変わらず、期限順では「Luna」の後に移ります。期限が5月のタスクは「Luna」だけになります。",
    more:"保存の仕方を決める「物理スキーマ」とは？",
    detail:"Flashlight がタスクの情報を Hitch に保存するとき、何を目印（キー）にして、どんな内容（値）を記録するかを決めたものです。下の簡略図では、先頭の 01 は元のタスク、03 はインデックスのコピーを示します。",
    commit:"この例では、元のタスクの更新、古い期限のコピーの削除、新しい期限のコピーの追加をまとめて確定します。こうして、どちらの一覧でも同じ期限が見られます。どちらにも説明や作成・更新時刻を含むすべての情報が入ります。"
  },
  en: {
    title:"What if a task’s deadline changes?",
    intro:"Aki has three tasks. Try extending the deadline for Atlas (ID 042). The app shows one task, but Flashlight stores its full details in two places. One list lets the app look up a task by ID. The other is an index for finding tasks by person and due date.",
    app:"Task in the app", primary:"List by ID", index:"By person, then due date",
    key:"What sets the order", value:"Task details (excerpt)",
    change:"Extend deadline to June 3", undo:"Restore May 3 deadline",
    before:"Two tasks are due in May. Atlas is due May 3 and Luna is due May 19. Which list will change order if you extend the deadline for Atlas?",
    after:"Atlas is due June 3. It keeps its place by ID but moves after Luna in the index. Only Luna is still due in May.",
    more:"What is a physical schema?",
    detail:"The schema defines how Flashlight stores each task in Hitch, including the key used to find it and the value holding its details. The simplified keys below start with 01 for the original task and 03 for its copy in the index.",
    commit:"In this example, Flashlight updates the task, removes the old index entry and adds the new one in a single transaction. Both lists show the same deadline. Both include the full document, including its description and timestamps."
  },
  es: {
    title:"¿Qué pasa si cambia el plazo de una tarea?",
    intro:"Aki tiene tres tareas. Prueba a ampliar el plazo de Atlas (ID 042). La aplicación muestra una sola tarea, pero Flashlight guarda todos sus datos en dos lugares. Una lista permite buscar por ID. La otra es un índice para buscar por responsable y fecha límite.",
    app:"Tarea en la aplicación", primary:"Lista por ID", index:"Por responsable y fecha límite",
    key:"Criterio de orden", value:"Datos de la tarea (extracto)",
    change:"Ampliar el plazo al 3 de junio", undo:"Volver al 3 de mayo",
    before:"Dos tareas vencen en mayo. Atlas vence el día 3 y Luna el 19. ¿En qué lista cambiará el orden si amplías el plazo de Atlas?",
    after:"Atlas vence el 3 de junio. Conserva su posición por ID, pero en el índice pasa detrás de Luna. Solo Luna sigue venciendo en mayo.",
    more:"¿Qué es un esquema físico?",
    detail:"El esquema define cómo guarda Flashlight cada tarea en Hitch, con una clave para buscarla y un valor con sus datos. En estas claves simplificadas, el prefijo 01 identifica la tarea original y el 03, su copia en el índice.",
    commit:"En este ejemplo, Flashlight actualiza la tarea, elimina la entrada antigua del índice y añade la nueva en una sola operación. Ambas listas muestran el mismo plazo e incluyen el documento completo, con su descripción y sus marcas de tiempo."
  },
  ko: {
    title:"작업 기한을 바꾸면 검색 결과가 어떻게 달라질까요?",
    intro:"아키가 맡은 작업 세 건 중 Atlas(ID 042)의 기한을 연장해 보세요. 앱에는 작업 하나로 보이지만 Flashlight는 ID로 찾는 목록과 담당자와 기한으로 찾는 색인에 각각 작업 내용 전체를 저장해요.",
    app:"앱에서 보는 작업", primary:"ID 순 목록", index:"담당자별 기한 순",
    key:"정렬 기준", value:"작업 내용 일부",
    change:"기한을 6월 3일로 연장", undo:"기한을 5월 3일로 복원",
    before:"기한이 5월인 작업은 3일까지인 Atlas와 19일까지인 Luna예요. Atlas의 기한을 연장하면 어느 목록에서 순서가 바뀔까요?",
    after:"Atlas의 기한이 6월 3일로 바뀌었어요. ID 순서는 그대로지만 색인에서는 Luna 뒤로 옮겨 갔어요. 이제 기한이 5월인 작업은 Luna뿐이에요.",
    more:"물리 스키마란 무엇일까요?",
    detail:"Flashlight가 작업을 Hitch에 저장할 때 무엇을 기준으로 찾을지(키), 어떤 내용을 기록할지(값)를 정한 규칙이에요. 아래는 키를 간단히 표시한 예예요. 맨 앞의 01은 원래 작업을, 03은 색인에 있는 복사본을 뜻해요.",
    commit:"이 예시에서는 작업 수정, 이전 색인 항목 삭제, 새 색인 항목 추가를 한 번에 확정해요. 그래서 두 목록에 같은 기한이 표시돼요. 두 목록 모두 설명과 생성 및 수정 시각을 포함한 문서 전체를 저장해요."
  },
  "zh-Hans": {
    title:"任务延期后，搜索结果会怎么变？",
    intro:"小秋负责三项任务。试着延长 Atlas（ID 042）的期限。应用里只有一项 Atlas 任务，Flashlight 却把它的完整信息存了两份。一份在按 ID 排列的列表中，另一份在按负责人和截止日期查找任务的索引中。",
    app:"应用中的任务", primary:"按 ID 排列的列表", index:"按负责人和截止日期排列",
    key:"排序依据", value:"任务内容（节选）",
    change:"延期至 6 月 3 日", undo:"改回 5 月 3 日",
    before:"五月到期的任务有两项。Atlas 在 3 日到期，Luna 在 19 日到期。把 Atlas 延期后，哪个列表的顺序会改变？",
    after:"Atlas 的截止日期改为 6 月 3 日。它在按 ID 排列的列表中位置不变，在索引中移到了 Luna 之后。现在只有 Luna 在五月到期。",
    more:"什么是物理模式？",
    detail:"物理模式规定了 Flashlight 如何把任务保存到 Hitch，包括用什么来查找任务（键），以及记录哪些内容（值）。下面的键经过了简化，开头的 01 表示原任务，03 表示索引中的副本。",
    commit:"在这个例子中，修改任务、删除旧索引项和添加新索引项会一起提交。两份列表显示相同的截止日期，都保存了完整文档，包括说明和创建、更新时间。"
  },
  "zh-Hant": {
    title:"任務延期後，查詢結果會怎麼變？",
    intro:"小秋負責三項任務。試著延長 Atlas（ID 042）的期限。應用程式裡只有一項 Atlas 任務，Flashlight 卻把它的完整資訊存了兩份。一份在依 ID 排列的清單中，另一份在依負責人和截止日期查詢任務的索引中。",
    app:"應用程式中的任務", primary:"依 ID 排列的清單", index:"依負責人和截止日期排列",
    key:"排序依據", value:"任務內容（節錄）",
    change:"延期至 6 月 3 日", undo:"改回 5 月 3 日",
    before:"五月到期的任務有兩項。Atlas 在 3 日到期，Luna 在 19 日到期。把 Atlas 延期後，哪份清單的順序會改變？",
    after:"Atlas 的截止日期改為 6 月 3 日。它在依 ID 排列的清單中位置不變，在索引中移到了 Luna 之後。現在只有 Luna 在五月到期。",
    more:"什麼是實體綱要？",
    detail:"實體綱要定義了 Flashlight 如何將任務儲存到 Hitch，包括用什麼來查詢任務（鍵），以及記錄哪些內容（值）。下方的鍵已簡化，開頭的 01 代表原始任務，03 代表索引中的副本。",
    commit:"在這個範例中，修改任務、刪除舊索引項目和新增索引項目會一併提交。兩份清單顯示相同的截止日期，都儲存了完整文件，包括說明與建立、更新時間。"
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
    ${chapterHead(5,c.title,c.intro)}
    <div class="schema-data">
      <div class="schema-origin">
        <div><span>${c.app}</span><code>items / 042</code></div>
        <div class="schema-patch"><span>${documentCopy[current].fields.date} · Patch</span>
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

document.addEventListener("click",event=>{
  const button=event.target.closest("#schema [data-schema-change]");
  if(!button) return;
  schemaMoved=!schemaMoved;
  const root=document.getElementById("schema");
  const c=schemaCopy[current];
  button.textContent=schemaMoved?c.undo:c.change;
  root.querySelectorAll("[data-schema-date]").forEach(node=>node.textContent=schemaDate());
  root.querySelector("#schema-lists").innerHTML=schemaRows(c);
  root.querySelector('[role="status"]').textContent=schemaMoved?c.after:c.before;
});
