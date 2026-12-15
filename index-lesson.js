"use strict";

const indexLesson = {
  en: {
    title:"What is an index?",
    intro:"Like the index in a book, a database index helps you jump to the right entries. This one groups tasks by person, then by due date.",
    byID:"In ID order", byDate:"By person, then due date",
    found:"Atlas and Luna sit together under Aki."
  },
  ja: {
    title:"インデックスとは？",
    intro:"本の巻末の索引のように、探しやすい順に並べた一覧がインデックスです。ここでは担当者ごとにタスクを期限順に並べます。",
    byID:"ID 順", byDate:"担当者ごとの期限順",
    found:"アキさんの欄で「Atlas」と「Luna」が並んでいます。"
  },
  es: {
    title:"¿Qué es un índice?",
    intro:"Como el índice de un libro, este índice permite ir directo a lo que buscas. Agrupa las tareas por responsable y las ordena por fecha límite.",
    byID:"Por ID", byDate:"Por responsable y fecha límite",
    found:"Atlas y Luna aparecen juntas en el grupo de Aki."
  },
  ko: {
    title:"색인(인덱스)이란 무엇일까요?",
    intro:"책의 색인처럼 원하는 항목을 바로 찾도록 정리한 목록이에요. 여기서는 담당자별로 작업을 모아 마감일 순으로 정렬해요.",
    byID:"ID 순", byDate:"담당자별 마감일 순",
    found:"아키가 맡은 Atlas와 Luna가 나란히 있어요."
  },
  "zh-Hans": {
    title:"什么是索引？",
    intro:"索引是一份方便查找的列表，就像书末的关键词表。这里把任务按负责人分组，再按截止日期排列。",
    byID:"按 ID 排列", byDate:"按负责人和截止日期排列",
    found:"Atlas 和 Luna 在小秋的组里排在一起。"
  },
  "zh-Hant": {
    title:"什麼是索引？",
    intro:"索引是一份方便查詢的清單，就像書末的關鍵字表。這裡將任務依負責人分組，再依截止日期排列。",
    byID:"依 ID 排列", byDate:"依負責人和截止日期排列",
    found:"Atlas 和 Luna 在小秋的群組裡排在一起。"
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
    ${chapterHead("flashlight",copy.title,copy.intro)}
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

function showMatches(filtered) {
  const button=document.querySelector("[data-index-toggle]");
  indexFiltered=filtered;
  button.textContent = indexFiltered?t.clear:t.filter;
  document.getElementById("flashlight-demo").innerHTML = indexComparison();
  document.querySelector("#flashlight .lookup-try p").textContent = indexPrompt();
}

document.addEventListener("click",event=>{
  const button = event.target.closest("#flashlight [data-index-toggle]");
  if(!button) return;
  showMatches(!indexFiltered);
});
