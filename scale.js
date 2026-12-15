"use strict";

const scaleCopy = {
  ja: {
    title:"水平スケールとは？",
    intro:"図書館で3人が同時に本を探しています。サーバーを増やして検索の処理を分担するのが水平スケールです。",
    readers:"蔵書を検索する3人", catalog:"共通の蔵書データ", servers:"Flashlight の台数", counts:["1台","2台","3台"],
    stages:["1台のサーバーが3人分の検索を引き受けます。","2台に増やすと、1台目が A と B、2台目が C の検索を担当できます。","3台で1人ずつ担当します。どのサーバーも Hitch にある同じ蔵書データを検索します。"],
    why:"なぜサーバーを増やせる？",
    shared:"どの Flashlight サーバーも、同じ Hitch に蔵書を問い合わせます。追加したサーバーに蔵書データをコピーする必要はありません。",
    storage:"蔵書が増えたときは、Hitch でデータを範囲ごとに分け、複数の保存用サーバーに配置できます。",
    failure:"Flashlight が1台止まったら？",
    failover:"動いているサーバーに新しい検索を振り分ければ、引き続き本を探せます。保存先の Hitch が利用できることが前提です。"
  },
  en: {
    title:"What is horizontal scaling?",
    intro:"Three readers search a library catalog at the same time. Adding servers to share their requests is called horizontal scaling.",
    readers:"Three readers searching", catalog:"Shared library catalog", servers:"Flashlight servers", counts:["1","2","3"],
    stages:["One server handles all three searches.","With two servers, the first handles A and B while the second handles C.","Each server handles one search. All three look up books in the same catalog in Hitch."],
    why:"Why can we add servers?",
    shared:"Flashlight keeps no book records between requests. Each server can search the same data in Hitch.",
    storage:"As the catalog grows, Hitch can split the data into ranges and place them on multiple storage servers.",
    failure:"What if a Flashlight server stops?",
    failover:"New searches can go to the remaining servers as long as they can still reach the catalog in Hitch."
  },
  es: {
    title:"¿Qué es el escalado horizontal?",
    intro:"Tres personas consultan el catálogo de la biblioteca a la vez. Añadir servidores para repartir las consultas se llama escalado horizontal.",
    readers:"Tres lectores buscan libros", catalog:"Catálogo compartido", servers:"Servidores de Flashlight", counts:["1","2","3"],
    stages:["Un servidor atiende las tres consultas.","El primer servidor atiende a A y B. El segundo atiende a C.","Cada servidor atiende a una persona. Los tres consultan el mismo catálogo en Hitch."],
    why:"¿Por qué podemos añadir servidores?",
    shared:"Flashlight no conserva fichas entre consultas. Todos los servidores acceden a los mismos datos en Hitch.",
    storage:"Cuando crece el catálogo, Hitch puede dividir los datos en rangos y distribuirlos entre varios servidores de almacenamiento.",
    failure:"¿Qué pasa si falla un servidor de Flashlight?",
    failover:"Las nuevas consultas pueden dirigirse a los demás servidores siempre que estos puedan acceder al catálogo en Hitch."
  },
  ko: {
    title:"수평 확장이란?",
    intro:"도서관에서 세 사람이 동시에 책을 찾아요. 서버를 늘려 검색 요청을 나눠 처리하는 것을 수평 확장이라고 해요.",
    readers:"책을 찾는 세 사람", catalog:"공유 도서 목록", servers:"Flashlight 서버 수", counts:["1대","2대","3대"],
    stages:["서버 한 대가 세 사람의 검색을 모두 처리해요.","서버 두 대가 A와 B의 검색, C의 검색을 나눠서 처리해요.","서버마다 한 사람의 검색을 맡아요. 세 서버 모두 Hitch에 있는 같은 도서 목록을 검색해요."],
    why:"서버를 어떻게 늘릴 수 있을까요?",
    shared:"Flashlight는 요청 처리가 끝나면 도서 정보를 따로 보관하지 않아요. 어느 서버든 Hitch의 같은 도서 목록을 볼 수 있어요.",
    storage:"책이 늘어나면 Hitch는 데이터를 범위별로 나눠 여러 저장 서버에 배치할 수 있어요.",
    failure:"Flashlight 서버 한 대가 멈추면?",
    failover:"나머지 서버가 Hitch에 접속할 수 있다면 그쪽으로 새 요청을 보내서 계속 책을 찾을 수 있어요."
  },
  "zh-Hans": {
    title:"什么是水平扩展？",
    intro:"三位读者同时在图书馆查书。增加服务器来分担查询，这就是水平扩展。",
    readers:"三位读者同时查书", catalog:"共享馆藏目录", servers:"Flashlight 服务器数量", counts:["1 台","2 台","3 台"],
    stages:["一台服务器处理三位读者的查询。","增加到两台后，第一台处理 A 和 B 的查询，第二台处理 C 的查询。","每台服务器负责一位读者的查询。三台服务器访问的都是 Hitch 中的同一份馆藏目录。"],
    why:"为什么能增加服务器？",
    shared:"Flashlight 在处理完请求后不保留馆藏记录。无论把查询分给哪台服务器，它都能访问 Hitch 中的同一份数据。",
    storage:"馆藏增加时，Hitch 可以按范围拆分数据，并分布到多台存储服务器上。",
    failure:"如果一台 Flashlight 服务器停机呢？",
    failover:"只要其他服务器能访问 Hitch 中的馆藏目录，就可以把新查询转给它们，继续查书。"
  },
  "zh-Hant": {
    title:"什麼是水平擴充？",
    intro:"三位讀者同時在圖書館查書。增加伺服器來分擔查詢，這就是水平擴充。",
    readers:"三位讀者同時查書", catalog:"共用館藏目錄", servers:"Flashlight 伺服器數量", counts:["1 台","2 台","3 台"],
    stages:["一台伺服器處理三位讀者的查詢。","增加到兩台後，第一台處理 A 和 B 的查詢，第二台處理 C 的查詢。","每台伺服器負責一位讀者的查詢。三台伺服器都查詢 Hitch 裡的同一份館藏目錄。"],
    why:"為什麼可以增加伺服器？",
    shared:"Flashlight 處理完請求後不保留館藏紀錄。不論將查詢分給哪台伺服器，都能存取 Hitch 裡的同一份資料。",
    storage:"館藏增加時，Hitch 可以依範圍分割資料，分散到多台儲存伺服器上。",
    failure:"如果一台 Flashlight 伺服器停機呢？",
    failover:"只要其他伺服器還能存取 Hitch 裡的館藏目錄，就能把新查詢轉給它們，繼續查書。"
  }
};

// The three requests stay constant. Only the number of Flashlight servers
// changes. All of them connect to the same Hitch Keyspace.
let serverCount=1;
const searches=["A","B","C"];
const readerX=[100,300,500];
function scaleDiagram(c) {
  return `<svg viewBox="0 0 600 466" class="network scaling" aria-hidden="true" text-anchor="middle" font-weight="600">
    <defs>
      <linearGradient id="server-fill" x2=".4" y2="1"><stop stop-color="#154968"/><stop offset="1" stop-color="#0b1b39"/></linearGradient>
      <linearGradient id="catalog-fill" x2=".8" y2="1"><stop stop-color="#3e2d6d"/><stop offset="1" stop-color="#191935"/></linearGradient>
    </defs>
    <text x="300" y="29" fill="#d1dcf6" font-size="23">${c.readers}</text>
    ${readerX.map((x,i)=>`<g transform="translate(${x} 86)">
      <rect x="-63" y="-31" width="126" height="62" rx="31" stroke="#6d85bd" fill="#161d3a" stroke-width="1.6"/>
      <g fill="none" stroke="#b9d3ff" stroke-width="3.2" stroke-linecap="round">
        <circle cx="-21" cy="-7" r="8"/><path d="M-36 14a15 13 0 0 1 30 0"/>
      </g>
      <text x="19" y="9" fill="#eff5ff" font-size="26">${searches[i]}</text>
    </g>`).join("")}
    <g id="search-lines"></g>
    ${readerX.map((x,i)=>`<g class="search-server">
      <rect x="-88" y="214" width="176" height="98" rx="18" fill="#18618b" opacity=".45"/>
      <rect x="-88" y="208" width="176" height="98" rx="18" stroke="#50e5ff" fill="url(#server-fill)" stroke-width="2"/>
      <text y="246" fill="#81efff" font-size="24">Flashlight ${i+1}</text>
      <path d="M-64 258H64" stroke="#52c5ec" opacity=".45"/>
      <text y="289" fill="white" font-size="23" class="assigned"></text>
    </g>`).join("")}
    <g transform="translate(300 412)">
      <rect x="-260" y="-42" width="520" height="84" rx="19" fill="url(#catalog-fill)" stroke="#b192ff" stroke-width="2"/>
      <g transform="translate(-209 0) scale(.68)" color="#ccbaff">${mark(1)}</g>
      <text x="-123" y="9" font-size="26" fill="#e3d5ff">Hitch</text>
      <path d="M-64 -20V20" stroke="#b492eb"/>
      <text x="93" y="8" font-size="22" fill="#e6ddff">${c.catalog}</text>
    </g>
  </svg>`;
}

function scaleSection() {
  const c=scaleCopy[current];
  return `<section class="chapter" id="scale">
    <div class="walkthrough">
      ${chapterHead("scale",c.title,c.intro)}
      <div id="scale-demo">
        <div class="scale-controls">
          <span>${c.servers}</span>
          <div role="group" aria-label="${c.servers}">${c.counts.map((text,i)=>
            `<button type="button" data-scale="${i+1}">${text}</button>`).join("")}</div>
        </div>
        ${scaleDiagram(c)}
        <p role="status">${c.stages.map(s=>`<span>${s}</span>`).join("")}</p>
      </div>
      <div class="prose">
        <h3>${c.why}</h3>
        <p>${c.shared}</p><p>${c.storage}</p>
        <details id="server-failure">
          <summary>${c.failure}</summary>
          <p>${c.failover}</p>
          <a class="source" href="#hitch">${t.hTitle} ↓</a>
        </details>
        <a class="source" href="#architecture">${t.aTitle} ↓</a>
      </div>
    </div>
  </section>`;
}
function showScale(count) {
  serverCount=count;
  const xs=count===1?[300]:count===2?[180,420]:readerX;
  const assignment=count===1?[0,0,0]:count===2?[0,0,1]:[0,1,2];
  const path=(d,color)=>`<path d="${d}" stroke="${color}" stroke-width="2" fill="none" opacity=".5"/>
    <path class="packet" d="${d}" fill="none" stroke="${color}" pathLength="100" stroke-width="5" stroke-dasharray="12 88" stroke-linecap="round"/>`;
  $("#search-lines").innerHTML=readerX.map((x,i)=>{
    const end=xs[assignment[i]];
    return path(`M${x} 118 C${x} 173 ${end} 153 ${end} 207`,tones[0]);
  }).join("")+xs.map(x=>path(`M${x} 310 V369`,tones[1])).join("");
  document.querySelectorAll(".search-server").forEach((el,i)=>{
    el.style.transform=`translateX(${xs[i]??readerX[i]}px)`;
    el.style.opacity=String(i<count?1:0);
    el.querySelector(".assigned").textContent=searches.filter((_,j)=>assignment[j]===i).join(" · ");
  });
  document.querySelectorAll("[data-scale]").forEach((button,i)=>button.setAttribute("aria-pressed",String(i===count-1)));
  document.querySelectorAll('#scale [role="status"] span').forEach((s,i)=>s.setAttribute("aria-hidden",String(i!==count-1)));
}
