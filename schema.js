"use strict";

const schemaCopy = {
  ja: {
    title:"1件のデータは、保存するとどう並ぶ？",
    intro:"5件のうち、アキさんが担当する3件だけを見てみましょう。アプリで扱う Atlas は1件ですが、Flashlight は ID 順の一覧にも、担当者と日付で探す索引にも、同じドキュメントを丸ごと保存します。",
    app:"アプリで見る1件", primary:"ID 順", index:"担当者 → 日付 → ID 順",
    key:"並びを決めるキー", value:"保存する内容（抜粋）",
    change:"6月3日に変更", undo:"5月3日に戻す",
    before:"042 は ID 順では 018 の後、日付順では 018 の前です。日付を変更してみましょう。",
    after:"Atlas の日付が6月3日に変わりました。ID 順の位置はそのままで、索引では 018 の後に移りました。アキさんの5月分を探すと、見つかるのは 018 だけです。",
    more:"物理スキーマとは？",
    detail:"ここでは、Flashlight が Hitch に保存するキーと値の組み立て方を指します。下の例はキーを簡略化したものです。先頭の 01 は元のドキュメント、03 は索引の行を表します。",
    commit:"この例の同期索引では、元の行の更新、古い索引行の削除、新しい索引行の追加を一度に確定します。各行の値には、説明や作成・更新時刻も含まれます。"
  },
  en: {
    title:"How does one document fit into two lists?",
    intro:"Of the five documents, let’s look at the three that belong to Aki. The app sees one Atlas document. Flashlight keeps a full copy in the list ordered by ID and another in the index by owner and date.",
    app:"In the app", primary:"By ID", index:"By owner, date and ID",
    key:"Sorting key", value:"Stored document (excerpt)",
    change:"Move to June 3", undo:"Return to May 3",
    before:"042 follows 018 by ID but comes first by date. Try changing the date.",
    after:"Atlas now shows June 3. Its position by ID stays the same, but it moves after 018 in the index. A search for Aki’s May documents now returns only 018.",
    more:"What is a physical schema?",
    detail:"Here, it’s the set of rules Flashlight uses to store documents in Hitch as key-value pairs. In the simplified keys below, 01 at the start marks the original document and 03 marks an index entry.",
    commit:"With this synchronous index, updating the original row, removing the old index entry and writing the new one all commit together. Each value includes the full document, even its description and timestamps."
  },
  es: {
    title:"¿Cómo aparece un documento en dos listas?",
    intro:"De los cinco documentos, veamos solo los tres a cargo de Aki. La aplicación ve un solo documento llamado Atlas. Flashlight guarda una copia completa en la lista por ID y otra en el índice por responsable y fecha.",
    app:"En la aplicación", primary:"Por ID", index:"Por responsable, fecha e ID",
    key:"Clave de ordenación", value:"Documento (extracto)",
    change:"Cambiar al 3 de junio", undo:"Volver al 3 de mayo",
    before:"Por ID, 042 va después de 018. Por fecha, va antes. Prueba a cambiar la fecha.",
    after:"Atlas ahora tiene fecha del 3 de junio. Conserva su posición por ID, pero en el índice pasa detrás de 018. Si buscas los documentos de mayo a cargo de Aki, solo aparece 018.",
    more:"¿Qué es un esquema físico?",
    detail:"Aquí el esquema define cómo guarda Flashlight los documentos en Hitch como pares de clave y valor. En estas claves simplificadas, el prefijo 01 identifica el documento original y el 03, una entrada del índice.",
    commit:"Con este índice síncrono se confirman a la vez la actualización del original, la eliminación de la entrada antigua y la creación de la nueva. Cada valor incluye el documento completo, con su descripción y sus marcas de tiempo."
  },
  ko: {
    title:"문서 하나를 저장하면 어떤 순서로 보일까요?",
    intro:"문서 다섯 개 중 아키가 담당하는 세 개만 살펴볼게요. 앱에서 보는 Atlas 문서는 하나예요. Flashlight는 ID 순으로 정렬한 목록과 담당자와 날짜로 찾는 색인에 각각 문서 전체를 저장해요.",
    app:"앱에서 보는 문서", primary:"ID 순", index:"담당자 → 날짜 → ID 순",
    key:"정렬 기준 키", value:"저장된 문서 일부",
    change:"6월 3일로 변경", undo:"5월 3일로 되돌리기",
    before:"ID 순으로는 042가 018 뒤에 오지만 날짜순으로는 먼저 와요. 날짜를 바꿔 보세요.",
    after:"Atlas의 날짜가 6월 3일로 바뀌었어요. ID 순서는 그대로지만 색인에서는 018 뒤로 옮겨 갔어요. 이제 아키가 담당하는 5월 문서를 검색하면 018만 나와요.",
    more:"물리 스키마란 무엇일까요?",
    detail:"여기서는 Flashlight가 문서를 키와 값의 쌍으로 만들어 Hitch에 저장할 때 따르는 규칙이에요. 아래에는 키를 간단히 표시했어요. 맨 앞의 01은 원본 문서를, 03은 색인 항목을 뜻해요.",
    commit:"이 예시의 동기 색인에서는 원본 수정, 이전 색인 항목 삭제, 새 색인 항목 추가를 한 번에 확정해요. 각 값에는 설명과 생성 및 수정 시각을 포함한 문서 전체가 들어가요."
  },
  "zh-Hans": {
    title:"一份文档存下来，会怎样排列？",
    intro:"在五份文档中，我们只看小秋负责的三份。应用看到的是一份 Atlas 文档。Flashlight 在按 ID 排列的列表和按负责人、日期查询的索引中各保存一份完整的 Atlas 文档。",
    app:"应用中的文档", primary:"按 ID 排列", index:"依次按负责人、日期、ID 排列",
    key:"排序键", value:"存储的文档（节选）",
    change:"改为 6 月 3 日", undo:"改回 5 月 3 日",
    before:"按 ID 排列时，042 在 018 之后。按日期排列时，042 在前面。试着更改日期。",
    after:"Atlas 的日期已改为 6 月 3 日。按 ID 排列时位置不变，在索引中则移到了 018 之后。现在查找小秋负责的五月文档，只会找到 018。",
    more:"什么是物理模式？",
    detail:"在这个例子中，物理模式规定了 Flashlight 如何把文档组织成键值对，存入 Hitch。下面的键经过了简化，开头的 01 表示原文档，03 表示索引项。",
    commit:"在这个同步索引示例中，更新原记录、删除旧索引项和写入新索引项会一起提交。每个键对应的值都包含完整文档，包括说明和创建、更新时间。"
  },
  "zh-Hant": {
    title:"一份文件儲存後，會怎麼排列？",
    intro:"五份文件中，我們只看小秋負責的三份。應用程式看到的是一份 Atlas 文件。Flashlight 在依 ID 排列的清單和依負責人、日期查詢的索引中各儲存一份完整的 Atlas 文件。",
    app:"應用程式中的文件", primary:"依 ID 排列", index:"依負責人、日期、ID 依序排列",
    key:"排序鍵", value:"儲存的文件（節錄）",
    change:"改為 6 月 3 日", undo:"改回 5 月 3 日",
    before:"依 ID 排列時，042 在 018 之後。依日期排列時，042 排在前面。試著變更日期。",
    after:"Atlas 的日期已改為 6 月 3 日。依 ID 排列時位置不變，在索引中則移到了 018 之後。現在查詢小秋負責的五月文件，只會找到 018。",
    more:"什麼是實體綱要？",
    detail:"在這個範例中，實體綱要定義了 Flashlight 如何將文件組成鍵值對，存入 Hitch。下方的鍵已簡化，開頭的 01 代表原始文件，03 代表索引項目。",
    commit:"在這個同步索引範例中，更新原紀錄、刪除舊索引項和寫入新索引項會一併提交。每個鍵對應的值都包含完整文件，包括說明與建立、更新時間。"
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
        <dl>
          <div><dt>${documentCopy[current].fields.name}</dt><dd>${sampleNames[2]}</dd></div>
          <div><dt>${documentCopy[current].fields.owner}</dt><dd>${t.aki}</dd></div>
          <div><dt>${documentCopy[current].fields.date}</dt><dd data-schema-date>${schemaDate()}</dd></div>
        </dl>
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
