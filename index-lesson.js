"use strict";

const indexLesson = {
  en: {
    title:"What is an index?",
    intro:"A book’s index lets you jump to a topic without reading every page. A task app can use the same idea. Flashlight keeps a second list of the same five tasks, grouped by the person responsible and ordered by due date.",
    byID:"In ID order", byDate:"By person, then due date",
    found:"Look under Aki and take only the tasks due in May. Atlas and Luna sit together."
  },
  ja: {
    title:"インデックスとは？",
    intro:"本の巻末の索引（インデックス）で言葉を引くと、目的のページをすぐに開けます。タスクを探すときも同じです。ここでは、5件のタスクを担当者ごとにまとめ、期限が早い順に並べた一覧を別に用意します。",
    byID:"ID 順", byDate:"担当者ごとの期限順",
    found:"アキさんの欄で期限が5月のところを見ると、「Atlas」と「Luna」が並んでいます。"
  },
  es: {
    title:"¿Qué es un índice?",
    intro:"El índice al final de un libro permite ir a un tema sin leer todas las páginas. Una aplicación de tareas puede hacer algo parecido. Flashlight mantiene otra lista con las mismas cinco tareas, agrupadas por responsable y ordenadas por fecha límite.",
    byID:"Por ID", byDate:"Por responsable y fecha límite",
    found:"En el grupo de Aki, las dos tareas que vencen en mayo, Atlas y Luna, aparecen juntas."
  },
  ko: {
    title:"색인(인덱스)이란 무엇일까요?",
    intro:"책 뒤의 색인에서 단어를 찾으면 모든 쪽을 읽지 않고도 원하는 쪽을 펼칠 수 있어요. 작업을 찾을 때도 같은 방법을 써요. 여기서는 작업 다섯 건을 담당자별로 모아 기한이 빠른 순으로 정리한 목록을 따로 만들어요.",
    byID:"ID 순", byDate:"담당자별 기한 순",
    found:"아키가 맡은 작업 중 기한이 5월인 Atlas와 Luna가 나란히 있어요."
  },
  "zh-Hans": {
    title:"什么是索引？",
    intro:"在书末的索引里查一个词，就能直接翻到相应的页面。查找任务也可以用这个办法。这里把同样的五项任务另列一份清单，先按负责人分组，再按截止日期从早到晚排列。",
    byID:"按 ID 排列", byDate:"按负责人和截止日期排列",
    found:"在小秋负责的那一组里，五月到期的 Atlas 和 Luna 排在一起。"
  },
  "zh-Hant": {
    title:"什麼是索引？",
    intro:"在書末的索引裡查一個詞，就能直接翻到對應的頁面。查詢任務也可以用這個方法。這裡把同樣的五項任務另列一份清單，先依負責人分組，再依截止日期從早到晚排列。",
    byID:"依 ID 排列", byDate:"依負責人和截止日期排列",
    found:"在小秋負責的那一組裡，五月到期的 Atlas 和 Luna 排在一起。"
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
