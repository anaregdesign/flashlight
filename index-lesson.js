"use strict";

const indexLesson={
  en:{
    title:"What is an index?",
    intro:"A book’s index takes you straight to the right pages. This library index groups books by author and availability, so you can go straight to the copies you can borrow.",
    byID:"By ID", byAuthor:"By author and availability"
  },
  ja:{
    title:"インデックスとは？",
    intro:"本の巻末の索引を使うと、読みたいページをすぐに開けます。蔵書のインデックスも同じです。著者ごとに貸出状況で分けておくと、借りられる本をまとめて探せます。",
    byID:"ID 順", byAuthor:"著者と貸出状況で分類"
  },
  es:{
    title:"¿Qué es un índice?",
    intro:"El índice de un libro te lleva a la página que buscas. Aquí agrupamos los ejemplares por autor y disponibilidad para encontrar enseguida los que puedes pedir prestados.",
    byID:"Por ID", byAuthor:"Por autor y disponibilidad"
  },
  ko:{
    title:"인덱스란 무엇일까요?",
    intro:"책 뒤의 색인으로 원하는 쪽을 바로 찾을 수 있어요. 도서관에서도 저자별로 책을 모아 대출 상태에 따라 나누면 빌릴 수 있는 책만 바로 찾을 수 있어요.",
    byID:"ID 순", byAuthor:"저자와 대출 상태별"
  },
  "zh-Hans":{
    title:"什么是索引？",
    intro:"用书末的索引可以直接翻到需要的那一页。图书馆的索引按作者和借阅状态分组，能直接找到某位作者目前可借的书。",
    byID:"按 ID 排列", byAuthor:"按作者和借阅状态分组"
  },
  "zh-Hant":{
    title:"什麼是索引？",
    intro:"用書末的索引就能直接翻到想看的那一頁。圖書館的索引依作者和借閱狀態分組，能直接找到某位作者目前可借的書。",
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
    ${chapterHead("flashlight",copy.title,copy.intro)}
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
