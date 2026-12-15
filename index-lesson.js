"use strict";

const indexLesson={
  en:{
    title:"What is an index?",
    intro:"An index is a list arranged in advance by the fields you search. It lets the database go straight to matching entries without checking every record.",
    example:"The library groups books by author and then by availability. You can look up one author’s available books together.",
    byID:"By ID", byAuthor:"By author and availability"
  },
  ja:{
    title:"インデックスとは？",
    intro:"インデックスは、よく検索する項目でデータをあらかじめ並べた一覧です。全件を順に調べずに、条件に合う範囲を直接探せます。",
    example:"蔵書を著者ごとにまとめ、さらに貸出状況で分けると、好きな著者の本で今借りられるものがひと目でわかります。",
    byID:"ID 順", byAuthor:"著者と貸出状況で分類"
  },
  es:{
    title:"¿Qué es un índice?",
    intro:"Un índice es una lista ordenada de antemano por los campos que usas al buscar. Permite ir directamente a las coincidencias sin revisar cada registro.",
    example:"La biblioteca agrupa los libros por autor y luego por disponibilidad. Así puedes ver juntos los ejemplares disponibles de un autor.",
    byID:"Por ID", byAuthor:"Por autor y disponibilidad"
  },
  ko:{
    title:"인덱스란 무엇일까요?",
    intro:"인덱스는 자주 검색하는 항목을 기준으로 데이터를 미리 정렬한 목록이에요. 전체를 하나씩 살피지 않고 조건에 맞는 구간을 바로 찾을 수 있어요.",
    example:"도서관에서 책을 저자별로 모은 뒤 대출 상태에 따라 나누면 원하는 저자의 책 중 지금 빌릴 수 있는 책을 한눈에 볼 수 있어요.",
    byID:"ID 순", byAuthor:"저자와 대출 상태별"
  },
  "zh-Hans":{
    title:"什么是索引？",
    intro:"索引是按常用的查询字段预先排好序的列表。数据库可以直接找到符合条件的范围，省去逐条检查的步骤。",
    example:"图书馆先按作者、再按借阅状态给图书分组。这样就能直接找到某位作者目前可借的书。",
    byID:"按 ID 排列", byAuthor:"按作者和借阅状态分组"
  },
  "zh-Hant":{
    title:"什麼是索引？",
    intro:"索引是依常用的查詢欄位預先排好順序的清單。資料庫能直接找到符合條件的範圍，省去逐筆檢查的步驟。",
    example:"圖書館先依作者、再依借閱狀態將圖書分組。這樣就能直接找到某位作者目前可借的書。",
    byID:"依 ID 排列", byAuthor:"依作者和借閱狀態分組"
  }
};

let indexFiltered=false;

function indexComparison() {
  const copy=indexLesson[current];
  const books=sampleDocuments();
  const entries=[...books].sort(byAuthorAndAvailability);
  const matches=sampleDocuments(true);
  const {title,author,available}=documentCopy[current].fields;
  const columns=["ID · "+title,author,available];
  const caption=libraryCaption({all:t.index,results:t.results},indexFiltered?"results":"all");
  function view(heading,order,rows,positions) {
    return `<div class="lookup-sheet">
      <table>
        <caption>${heading}</caption>
        <thead><tr>${positions.map(i=>`<th scope="col">${columns[i]}</th>`).join("")}</tr></thead>
        <tbody>${rows.map(row=>{
          const values=[`<code>${row.id}</code><small>${row.title}</small>`,row.author,bookState(row.available)];
          const selected=indexFiltered && matches.some(book=>book.id===row.id);
          return `<tr${selected?' class="lookup-match"':""}>${positions.map(i=>`<td>${values[i]}</td>`).join("")}</tr>`;
        }).join("")}</tbody>
      </table>
      <div class="lookup-count">${order}<code>${rows.length} / ${books.length}</code></div>
    </div>`;
  }
  return view(t.all,copy.byID,books,[0,1,2])
    +view(`<span class="library-caption">${caption}</span>`,copy.byAuthor,indexFiltered?matches:entries,[1,2,0]);
}

function indexPrompt(button=false) {
  const labels=button?{all:t.filter,results:t.clear}:{all:t.fBefore,results:t.fAfter};
  return libraryCaption(labels,indexFiltered?"results":"all");
}

function indexSection() {
  const copy=indexLesson[current];
  return `<section id="flashlight" class="chapter">
    ${chapterHead("flashlight",copy.title,copy.intro,copy.example)}
    <div class="lookup-try buttons">
      <button type="button" class="library-caption" data-index-toggle aria-controls="flashlight-demo">${indexPrompt(true)}</button>
      <p class="library-caption" role="status">${indexPrompt()}</p>
    </div>
    <div id="flashlight-demo">${indexComparison()}</div>
    <details class="prose" id="index-cost">
      <summary>${t.fMore}</summary>
      <p>${t.fDetail}</p>
      <a href="${repository+sources[0]}">${t.more} ${arrow}</a>
    </details>
    ${relatedLessons(0)}
  </section>`;
}

function showMatches(filtered) {
  indexFiltered=filtered;
  document.querySelector("[data-index-toggle]").innerHTML=indexPrompt(true);
  document.getElementById("flashlight-demo").innerHTML=indexComparison();
  document.querySelector("#flashlight .lookup-try p").innerHTML=indexPrompt();
}

document.addEventListener("click",event=>{
  if(event.target.closest("#flashlight [data-index-toggle]")) showMatches(!indexFiltered);
});
