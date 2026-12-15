"use strict";

const schemaCopy={
  ja:{
    title:"本を貸し出すと、何が変わる？",
    intro:"夏目漱石の本4冊を見比べます。001 を貸し出すと、インデックスでは「貸出可能」から「貸出中」のグループに移ります。",
    app:"図書館のアプリ", primary:"ID 順の一覧", index:"著者と貸出状況のインデックス",
    key:"検索の目印", value:"本の情報（抜粋）",
    change:"001 を貸し出す", undo:"001 を返却する",
    before:"夏目漱石の本で借りられるのは 001 と 002 です。",
    after:"001 の ID は変わりません。借りられるのは 002 だけです。",
    more:"物理スキーマとは？",
    detail:"データを探す目印（key）と内容（value）の保存方法を定めたものです。下の例では 01 が蔵書の記録、03 がインデックスのコピーを表します。",
    commit:"貸出時には、元の記録を更新し、インデックスの古い key を削除して新しい key で登録します。Flashlight はこの3つをまとめて確定します。"
  },
  en:{
    title:"What changes when someone borrows a book?",
    intro:"Here are four books by Natsume Sōseki. When a reader borrows copy 001, the index moves it from the available group to the checked-out group.",
    app:"Library app", primary:"Records by ID", index:"Index by author and availability",
    key:"Lookup key", value:"Book details (excerpt)",
    change:"Check out 001", undo:"Return 001",
    before:"Copies 001 and 002 are available to borrow.",
    after:"Copy 001 keeps its ID. Only 002 is still available.",
    more:"What is a physical schema?",
    detail:"It defines how to store a record’s lookup key and the value that holds its contents. Here, 01 identifies a catalog record and 03 its index copy.",
    commit:"At checkout, Flashlight updates the catalog record, removes the old index key and adds the new one. All three changes take effect together."
  },
  es:{
    title:"¿Qué cambia al prestar un libro?",
    intro:"Aquí hay cuatro libros de Natsume Sōseki. Al prestar el ejemplar 001, el índice lo mueve del grupo de disponibles al de prestados.",
    app:"Aplicación de la biblioteca", primary:"Registros por ID", index:"Índice por autor y disponibilidad",
    key:"Clave de búsqueda", value:"Datos del libro (extracto)",
    change:"Prestar el 001", undo:"Devolver el 001",
    before:"Los ejemplares 001 y 002 están disponibles.",
    after:"El ejemplar 001 conserva su ID. Solo queda disponible el 002.",
    more:"¿Qué es un esquema físico?",
    detail:"Define cómo guardar la clave que identifica un registro y el valor que contiene sus datos. Aquí, 01 indica un registro del catálogo y 03 su copia en el índice.",
    commit:"Al prestar el libro, Flashlight actualiza el registro del catálogo, elimina la clave anterior del índice y añade la nueva. Los tres cambios se confirman juntos."
  },
  ko:{
    title:"책을 빌리면 무엇이 달라질까요?",
    intro:"나쓰메 소세키의 책 네 권을 비교해 보세요. 001번 책을 빌리면 인덱스에서 ‘대출 가능’ 그룹을 떠나 ‘대출 중’ 그룹으로 옮겨 가요.",
    app:"도서관 앱", primary:"ID 순 목록", index:"저자와 대출 상태별 인덱스",
    key:"검색 키", value:"도서 정보 일부",
    change:"001번 대출", undo:"001번 반납",
    before:"지금은 001번과 002번 책을 빌릴 수 있어요.",
    after:"001번의 ID는 그대로예요. 이제 002번만 빌릴 수 있어요.",
    more:"물리 스키마란 무엇일까요?",
    detail:"기록을 찾는 키와 그 내용을 담은 값을 저장하는 규칙이에요. 아래에서 01은 도서 기록을, 03은 인덱스의 복사본을 가리켜요.",
    commit:"대출 시 Flashlight는 도서 기록을 갱신하고, 기존 인덱스 키를 삭제하고, 새 키를 추가해요. 세 변경 사항은 한꺼번에 확정돼요."
  },
  "zh-Hans":{
    title:"借出一本书后，什么会改变？",
    intro:"这里有四本夏目漱石的书。借出 001 后，索引会把它从“可借”组移到“已借出”组。",
    app:"图书馆应用", primary:"按 ID 排列的记录", index:"按作者和借阅状态排列的索引",
    key:"查找用的键", value:"图书信息（节选）",
    change:"借出 001", undo:"归还 001",
    before:"目前可以借阅 001 和 002。",
    after:"001 的 ID 不变。现在只有 002 可借。",
    more:"什么是物理模式？",
    detail:"它规定如何存储用来查找记录的键和包含记录内容的值。下例中，01 表示馆藏记录，03 表示索引中的副本。",
    commit:"借出时，Flashlight 更新馆藏记录，删除旧的索引键并添加新键。这三项更改同时生效。"
  },
  "zh-Hant":{
    title:"借出一本書後，什麼會改變？",
    intro:"這裡有四本夏目漱石的書。借出 001 後，索引會將它從「可借」組移到「已借出」組。",
    app:"圖書館應用程式", primary:"依 ID 排列的紀錄", index:"依作者和借閱狀態排列的索引",
    key:"查詢用的鍵", value:"圖書資訊（節錄）",
    change:"借出 001", undo:"歸還 001",
    before:"目前可以借閱 001 和 002。",
    after:"001 的 ID 不變。現在只有 002 可借。",
    more:"什麼是實體綱要？",
    detail:"它規定如何儲存用來查詢紀錄的鍵和包含紀錄內容的值。下例中，01 代表館藏紀錄，03 代表索引中的副本。",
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
    ${chapterHead("schema",c.title,c.intro)}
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
