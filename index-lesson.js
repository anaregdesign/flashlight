"use strict";

const indexLesson = {
  en: {
    title:"What is an index?",
    intro:"A book’s index lets you jump to a topic without reading every page. A database can keep another list in the order you need. Here, documents with the same owner sit together, sorted by date.",
    byID:"In ID order", byDate:"By owner, then date",
    found:"Flashlight can go straight to Aki’s group and take just the May entries."
  },
  ja: {
    title:"インデックスとは？",
    intro:"本の巻末にある索引（インデックス）で言葉を引けば、最初から全ページを読まずに目的のページを開けます。データベースでも、探し方に合わせて別の一覧を用意できます。ここでは担当者ごとにまとめて、日付順に並べます。",
    byID:"ID 順", byDate:"担当者ごとの日付順",
    found:"アキさんの欄に直接進んで、5月分だけを取り出せます。"
  },
  es: {
    title:"¿Qué es un índice?",
    intro:"El índice al final de un libro permite ir a un tema sin leer todas las páginas. Una base de datos también puede preparar otra lista para facilitar la búsqueda. Aquí se agrupan los documentos por responsable y se ordenan por fecha.",
    byID:"Por ID", byDate:"Por responsable y fecha",
    found:"Flashlight va al grupo de Aki y lee solo los documentos de mayo."
  },
  ko: {
    title:"색인(인덱스)이란 무엇일까요?",
    intro:"책 뒤의 색인에서 단어를 찾으면 모든 쪽을 읽지 않고도 원하는 쪽을 펼칠 수 있어요. 데이터베이스도 검색할 기준에 맞춰 별도의 목록을 만들 수 있어요. 여기서는 담당자별로 문서를 모아 날짜순으로 정리해요.",
    byID:"ID 순", byDate:"담당자별 날짜순",
    found:"아키가 담당하는 부분으로 바로 가서 5월 문서만 가져올 수 있어요."
  },
  "zh-Hans": {
    title:"什么是索引？",
    intro:"在书末的索引里查一个词，就能直接翻到相应的页面。数据库也可以按查找方式提前准备另一份列表。这里先按负责人把文档分组，再按日期排列。",
    byID:"按 ID 排列", byDate:"按负责人和日期排列",
    found:"Flashlight 可以直接找到小秋负责的那一组，只读取五月的文档。"
  },
  "zh-Hant": {
    title:"什麼是索引？",
    intro:"在書末的索引裡查一個詞，就能直接翻到對應的頁面。資料庫也可以依照查詢方式預先準備另一份清單。這裡先依負責人將文件分組，再依日期排列。",
    byID:"依 ID 排列", byDate:"依負責人和日期排列",
    found:"Flashlight 可以直接找到小秋負責的那一組，只讀取五月的文件。"
  }
};

let indexFiltered = false;

function indexComparison() {
  const copy = indexLesson[current];
  const documents = sampleDocuments(false);
  const entries = [...documents].sort((a,b)=>
    a.owner < b.owner ? -1 : a.owner > b.owner ? 1 : a.m-b.m || a.d-b.d
  );
  const matches = entries.filter(row=>row.owner===t.aki && row.m===5);
  const date = new Intl.DateTimeFormat(current,{month:"short",day:"numeric"});
  const {name,owner,date:dateLabel}=documentCopy[current].fields;
  const columns = ["ID",name,owner,dateLabel];
  function view(title, order, rows, positions) {
    return `<div class="lookup-sheet">
      <table>
        <caption>${title}</caption>
        <thead><tr>${positions.map(i=>`<th scope="col">${columns[i]}</th>`).join("")}</tr></thead>
        <tbody>${rows.map(row=>{
          const values = [`<code>${row.id}</code>`, row.name, row.owner, date.format(new Date(2026,row.m-1,row.d))];
          return `<tr ${indexFiltered && matches.includes(row)?'class="lookup-match"':""}>${positions.map(i=>`<td>${values[i]}</td>`).join("")}</tr>`;
        }).join("")}</tbody>
      </table>
      <div class="lookup-count">${order}<code>${rows.length} / ${documents.length}</code></div>
    </div>`;
  }
  return view(t.all,copy.byID,documents,[0,1,2,3])
    +view(indexFiltered?t.results:t.index,copy.byDate,indexFiltered?matches:entries,[2,3,0,1]);
}

function indexPrompt() {
  return indexFiltered ? indexLesson[current].found+" "+t.fAfter : t.fBefore;
}

function indexSection() {
  const copy = indexLesson[current];
  return `<section id="flashlight" class="chapter">
    ${chapterHead(4,copy.title,copy.intro)}
    <div class="lookup-try buttons">
      <button type="button" data-index-toggle aria-controls="flashlight-demo">${indexFiltered?t.clear:t.filter}</button>
      <p role="status">${indexPrompt()}</p>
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

document.addEventListener("click",event=>{
  const button = event.target.closest("#flashlight [data-index-toggle]");
  if(!button) return;
  indexFiltered = !indexFiltered;
  button.textContent = indexFiltered?t.clear:t.filter;
  document.getElementById("flashlight-demo").innerHTML = indexComparison();
  document.querySelector("#flashlight .lookup-try p").textContent = indexPrompt();
});
