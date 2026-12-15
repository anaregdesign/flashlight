"use strict";

const schemaCopy={
  ja:{
    title:"物理スキーマとは？",
    intro:"物理スキーマは、データをどう保存するかの決まりです。Flashlight は key と value を組にして保存します。key は記録を区別し、並び順を決めます。value には記録の中身が入ります。",
    example:"蔵書の記録は ID 順です。インデックスでは著者と貸出状況で分け、各グループ内を ID 順に並べます。",
    app:"図書館のアプリ", primary:"ID 順の一覧", index:"著者と貸出状況のインデックス",
    key:"検索の目印", value:"本の情報（抜粋）",
    change:"001 を貸し出す", undo:"001 を返却する",
    before:"夏目漱石の本で借りられるのは 001 と 002 です。",
    after:"インデックスで 001 が「貸出中」に移り、借りられるのは 002 だけです。ID 順の位置は変わりません。",
    more:"貸し出すとどの key が変わる？",
    detail:"key の先頭の 01 は蔵書の記録、03 はインデックスのコピーを表します。この例では、どちらの value にも本の情報を丸ごと保存します。",
    commit:"貸出時には、元の記録を更新し、インデックスの古い key を削除して新しい key で登録します。Flashlight はこの3つをまとめて確定します。"
  },
  en:{
    title:"What is a physical schema?",
    intro:"A physical schema defines how a database stores data. Flashlight stores each record as a key and a value. The key identifies the record and sets its order. The value holds its contents.",
    example:"The catalog lists copies by ID. The index groups them by author and availability, then orders each group by ID.",
    app:"Library app", primary:"Records by ID", index:"Index by author and availability",
    key:"Lookup key", value:"Book details (excerpt)",
    change:"Check out 001", undo:"Return 001",
    before:"Copies 001 and 002 are available to borrow.",
    after:"Copy 001 moves to the checked-out group in the index. Its position by ID stays the same. Only 002 is available.",
    more:"Which key changes at checkout?",
    detail:"Keys starting with 01 identify catalog records. Keys starting with 03 identify their index copies. In this example, each value holds the full book record.",
    commit:"At checkout, Flashlight updates the catalog record, removes the old index key and adds the new one. All three changes take effect together."
  },
  es:{
    title:"¿Qué es un esquema físico?",
    intro:"El esquema físico define cómo se almacenan los datos. Flashlight guarda cada registro como un par de clave y valor. La clave identifica el registro y determina su posición. El valor contiene los datos.",
    example:"El catálogo ordena los ejemplares por ID. El índice los agrupa por autor y disponibilidad y ordena cada grupo por ID.",
    app:"Aplicación de la biblioteca", primary:"Registros por ID", index:"Índice por autor y disponibilidad",
    key:"Clave de búsqueda", value:"Datos del libro (extracto)",
    change:"Prestar el 001", undo:"Devolver el 001",
    before:"Los ejemplares 001 y 002 están disponibles.",
    after:"El 001 pasa al grupo de prestados en el índice y conserva su posición por ID. Solo queda disponible el 002.",
    more:"¿Qué clave cambia al prestar un libro?",
    detail:"Las claves que empiezan por 01 identifican registros del catálogo. Las que empiezan por 03 identifican sus copias en el índice. En este ejemplo, ambos valores contienen la ficha completa.",
    commit:"Al prestar el libro, Flashlight actualiza el registro del catálogo, elimina la clave anterior del índice y añade la nueva. Los tres cambios se confirman juntos."
  },
  ko:{
    title:"물리 스키마란 무엇일까요?",
    intro:"물리 스키마는 데이터를 저장하는 규칙이에요. Flashlight는 각 기록을 키와 값의 쌍으로 저장해요. 키는 기록을 구분하고 순서를 정하며, 값에는 기록의 내용이 들어가요.",
    example:"도서 목록은 ID 순이에요. 인덱스에서는 저자와 대출 상태별로 묶고 각 그룹 안에서 ID 순으로 정렬해요.",
    app:"도서관 앱", primary:"ID 순 목록", index:"저자와 대출 상태별 인덱스",
    key:"검색 키", value:"도서 정보 일부",
    change:"001번 대출", undo:"001번 반납",
    before:"지금은 001번과 002번 책을 빌릴 수 있어요.",
    after:"001번은 인덱스에서 대출 중 그룹으로 옮겨 가지만 ID 순서에서는 제자리예요. 이제 002번만 빌릴 수 있어요.",
    more:"대출할 때 어떤 키가 바뀔까요?",
    detail:"01로 시작하는 키는 도서 기록을, 03으로 시작하는 키는 인덱스의 복사본을 가리켜요. 이 예에서는 두 값 모두 도서 정보 전체를 담고 있어요.",
    commit:"대출 시 Flashlight는 도서 기록을 갱신하고, 기존 인덱스 키를 삭제하고, 새 키를 추가해요. 세 변경 사항은 한꺼번에 확정돼요."
  },
  "zh-Hans":{
    title:"什么是物理模式？",
    intro:"物理模式规定数据如何存储。Flashlight 将每条记录存为一个键值对。键用来标识记录并决定它的排列顺序，值保存记录的内容。",
    example:"馆藏记录按 ID 排列。索引先按作者和借阅状态分组，组内再按 ID 排列。",
    app:"图书馆应用", primary:"按 ID 排列的记录", index:"按作者和借阅状态排列的索引",
    key:"查找用的键", value:"图书信息（节选）",
    change:"借出 001", undo:"归还 001",
    before:"目前可以借阅 001 和 002。",
    after:"001 在索引中移到“已借出”组，在按 ID 排列的列表中位置不变。现在只有 002 可借。",
    more:"借出图书后哪个键会变？",
    detail:"以 01 开头的键代表馆藏记录，以 03 开头的键代表索引中的副本。在这个例子中，两个键对应的值都包含完整的图书信息。",
    commit:"借出时，Flashlight 更新馆藏记录，删除旧的索引键并添加新键。这三项更改同时生效。"
  },
  "zh-Hant":{
    title:"什麼是實體綱要？",
    intro:"實體綱要規定資料的儲存方式。Flashlight 將每筆紀錄存成一組鍵和值。鍵用來識別紀錄並決定排列順序，值儲存紀錄的內容。",
    example:"館藏紀錄依 ID 排列。索引先依作者和借閱狀態分組，組內再依 ID 排列。",
    app:"圖書館應用程式", primary:"依 ID 排列的紀錄", index:"依作者和借閱狀態排列的索引",
    key:"查詢用的鍵", value:"圖書資訊（節錄）",
    change:"借出 001", undo:"歸還 001",
    before:"目前可以借閱 001 和 002。",
    after:"001 在索引中移到「已借出」組，在依 ID 排列的清單中位置不變。現在只有 002 可借。",
    more:"借出圖書後哪個鍵會改變？",
    detail:"以 01 開頭的鍵代表館藏紀錄，以 03 開頭的鍵代表索引中的副本。在這個例子中，兩個鍵對應的值都包含完整的圖書資訊。",
    commit:"借出時，Flashlight 會更新館藏紀錄，刪除舊的索引鍵並新增一個鍵。這三項變更同時生效。"
  }
};

let schemaCheckedOut=false;

function schemaRows(c) {
  const books=sampleDocuments(false,schemaCheckedOut);
  const rows=books.filter(row=>row.author===books[0].author);
  const list=(heading,items,indexed)=>`<div class="schema-list">
    <h3>${heading}</h3>
    <div class="schema-pair schema-label"><span>${c.key}</span><span>${c.value}</span></div>
    <ol>${items.map(book=>{
      const key=indexed?`${book.author} / <b>${book.available}</b>`:"books";
      return `<li class="schema-pair"${book.id==="001"?' data-item="001"':""}>
        <span class="schema-key">${key} / <code>${book.id}</code></span>
        <span><strong>${book.title}</strong><small>${bookState(book.available)}</small></span>
      </li>`;
    }).join("")}</ol>
  </div>`;
  return list(c.primary,rows,false)+list(c.index,[...rows].sort(byAuthorAndAvailability),true);
}

function schemaCaption(c,button=false) {
  const labels=button?{out:c.undo,ready:c.change}:{out:c.after,ready:c.before};
  return libraryCaption(labels,schemaCheckedOut?"out":"ready");
}

function schemaSection() {
  const c=schemaCopy[current];
  const book=sampleDocuments(false,schemaCheckedOut)[0];
  return `<section id="schema" class="chapter">
    ${chapterHead("schema",c.title,c.intro,c.example)}
    <div class="schema-data">
      <div class="schema-origin">
        <div><span>${c.app}</span><code>books / 001</code></div>
        <div class="schema-patch"><span>${documentCopy[current].fields.available} · JSON</span>
          <code>{ "available": <b data-schema-available>${book.available}</b> }</code>
        </div>
        <div class="buttons"><button type="button" class="library-caption" aria-controls="schema-lists" data-schema-change>${schemaCaption(c,true)}</button></div>
      </div>
      <svg class="schema-link" viewBox="0 0 100 40" preserveAspectRatio="none" aria-hidden="true">
        <path d="M50 0V15 Q50 20 49 20H26Q25 20 25 25V40 M50 15Q50 20 51 20H74Q75 20 75 25V40" />
      </svg>
      <div id="schema-lists">${schemaRows(c)}</div>
      <p role="status" class="library-caption">${schemaCaption(c)}</p>
    </div>
    <details id="physical-schema">
      <summary>${c.more}</summary>
      <p>${c.detail}</p>
      <div class="schema-keys">
        <code>01 · books · 001</code>
        <code>03 · books · by_author_available · ${book.author} · <span data-schema-available>${book.available}</span> · 001</code>
      </div>
      <p>${c.commit}</p>
      <a class="source" href="${repository}flashlight/blob/main/docs/database-design.md#3-go-architecture-and-persistence">${t.more} ${arrow}</a>
    </details>
  </section>`;
}

function showCheckout(checkedOut) {
  schemaCheckedOut=checkedOut;
  const root=document.getElementById("schema");
  const c=schemaCopy[current];
  root.querySelector("[data-schema-change]").innerHTML=schemaCaption(c,true);
  root.querySelectorAll("[data-schema-available]").forEach(node=>node.textContent=String(!checkedOut));
  root.querySelector("#schema-lists").innerHTML=schemaRows(c);
  root.querySelector('[role="status"]').innerHTML=schemaCaption(c);
}

document.addEventListener("click",event=>{
  if(event.target.closest("#schema [data-schema-change]")) showCheckout(!schemaCheckedOut);
});
