"use strict";

const scaleCopy = {
  ja: {
    title:"クエリ処理とデータ保存を独立に拡張",
    intro:"サーバーを追加して負荷を分散することを、スケールアウト（水平スケール）と呼びます。Flashlight と Hitch は、どちらか一方だけでも、両方同時でも増やせます。",
    query:"クエリエンジン", data:"データプレーン",
    shared:"検索や更新の依頼が増えたら、Flashlight サーバーを増やして処理を分担します。どのサーバーも同じ Hitch のデータを使います。",
    storage:"データ量が増えたら、Hitch の保存用サーバー（Store）を追加します。データを範囲ごとに分け、複製の一部を新しい Store に移します。",
    clients:"アプリ", counts:["1台","2台","3台","4台","5台"],
    stages:["Flashlight 1台がアプリ A・B・C の依頼を処理します。","Flashlight だけを増やし、アプリからの依頼を分担します。","Hitch だけを増やし、データの保存先を分散します。","両方を増やし、依頼の処理とデータの保存をそれぞれ分散します。"],
    copies:"図は再配置後の例です。Store が増えても、データ X と Y はそれぞれ3台に保存します。",
    failure:"Flashlight が1台止まったら？",
    failover:"残りのサーバーが Hitch に接続できれば、新しいリクエストをそちらに振り分けて処理を続けられます。"
  },
  en: {
    title:"Scale queries and storage independently",
    intro:"Horizontal scaling means adding servers to share the load. You can scale out Flashlight, Hitch or both at once.",
    query:"Query engine", data:"Data plane",
    shared:"Add Flashlight servers to handle more search and update requests. They all use the same data in Hitch.",
    storage:"As data grows, add storage servers (Stores) to Hitch. Partition the data into ranges and move some replicas to the new Stores.",
    clients:"Apps", counts:["1","2","3","4","5"],
    stages:["One Flashlight server handles requests from apps A, B and C.","Only Flashlight grows. More servers share the requests.","Only Hitch grows. More Stores share the data.","Both grow. More Flashlight servers share the requests and more Hitch Stores share the data."],
    copies:"Placement after redistribution. X and Y each have copies on three Stores.",
    failure:"What if a Flashlight server stops?",
    failover:"New requests can go to the remaining servers as long as they can still reach Hitch."
  },
  es: {
    title:"Las consultas y el almacenamiento escalan por separado",
    intro:"El escalado horizontal consiste en añadir servidores para repartir la carga. Puedes ampliar Flashlight, Hitch o ambos a la vez.",
    query:"Motor de consultas", data:"Plano de datos",
    shared:"Añade servidores de Flashlight para atender más búsquedas y actualizaciones. Todos acceden a los mismos datos en Hitch.",
    storage:"Cuando crece el volumen de datos, añade servidores de almacenamiento (Stores) a Hitch. Divide los datos por rangos y mueve algunas réplicas a los nuevos Stores.",
    clients:"Aplicaciones", counts:["1","2","3","4","5"],
    stages:["Un servidor de Flashlight atiende a las aplicaciones A, B y C.","Solo crece Flashlight. Más servidores se reparten las solicitudes.","Solo crece Hitch. Los datos se reparten entre más servidores.","Crecen ambos. Flashlight reparte las solicitudes entre más servidores y Hitch distribuye los datos entre más Stores."],
    copies:"Tras la redistribución, X e Y se guardan en tres Stores cada uno.",
    failure:"¿Qué pasa si falla un servidor de Flashlight?",
    failover:"Las nuevas solicitudes pueden dirigirse a los demás servidores siempre que estos puedan acceder a Hitch."
  },
  ko: {
    title:"쿼리 처리와 데이터 저장을 독립적으로 확장",
    intro:"서버를 추가해 부하를 나누는 것을 수평 확장이라고 해요. Flashlight와 Hitch 중 하나만 늘리거나 둘을 동시에 늘릴 수 있어요.",
    query:"쿼리 엔진", data:"데이터 플레인",
    shared:"검색과 업데이트 요청이 많아지면 Flashlight 서버를 늘려 요청을 나눠 처리해요. 모두 Hitch에 있는 같은 데이터를 사용해요.",
    storage:"데이터가 많아지면 Hitch에 저장 서버(Store)를 추가해요. 데이터를 범위별로 나누고 복제본 일부를 새 Store로 옮겨요.",
    clients:"앱", counts:["1대","2대","3대","4대","5대"],
    stages:["Flashlight 서버 한 대가 앱 A, B, C의 요청을 처리해요.","Flashlight만 늘려 여러 서버가 요청을 나눠 처리해요.","Hitch만 늘려 더 많은 Store에 데이터를 나눠 저장해요.","둘 다 늘려 요청 처리와 데이터 저장을 각각 분산해요."],
    copies:"재배치 후에도 데이터 X와 Y는 각각 세 대의 Store에 저장돼요.",
    failure:"Flashlight 서버 한 대가 멈추면?",
    failover:"나머지 서버가 Hitch에 접속할 수 있다면 새 요청을 그쪽으로 보내 계속 처리할 수 있어요."
  },
  "zh-Hans": {
    title:"查询处理与数据存储可以独立扩展",
    intro:"增加服务器来分担负载，叫作水平扩展。可以只扩展 Flashlight 或 Hitch，也可以同时扩展两者。",
    query:"查询引擎", data:"数据平面",
    shared:"查询和更新请求增多时，可以增加 Flashlight 服务器来分担请求。所有服务器都访问 Hitch 中的同一份数据。",
    storage:"数据量增加时，可以为 Hitch 添加存储服务器（Store）。把数据按范围划分，将部分副本移到新的 Store 上。",
    clients:"应用", counts:["1 台","2 台","3 台","4 台","5 台"],
    stages:["一台 Flashlight 服务器处理应用 A、B、C 的请求。","只扩展 Flashlight，多台服务器分担请求。","只扩展 Hitch，数据分布在更多 Store 上。","同时扩展两者，更多 Flashlight 服务器分担请求，更多 Hitch Store 分担存储。"],
    copies:"图中显示的是重新分布后的结果。数据 X 和 Y 各保存在三台 Store 上。",
    failure:"如果一台 Flashlight 服务器停机呢？",
    failover:"只要其余服务器仍能访问 Hitch，就可以把新请求转给它们继续处理。"
  },
  "zh-Hant": {
    title:"查詢處理和資料儲存可以獨立擴充",
    intro:"增加伺服器來分擔負載，稱為水平擴充。可以只擴充 Flashlight 或 Hitch，也可以同時擴充兩者。",
    query:"查詢引擎", data:"資料平面",
    shared:"查詢和更新請求增加時，可以增加 Flashlight 伺服器來分擔請求。所有伺服器都存取 Hitch 中的同一份資料。",
    storage:"資料量增加時，可以為 Hitch 新增儲存伺服器（Store）。將資料按範圍劃分，把部分複本移到新的 Store 上。",
    clients:"應用程式", counts:["1 台","2 台","3 台","4 台","5 台"],
    stages:["一台 Flashlight 伺服器處理應用程式 A、B、C 的請求。","只擴充 Flashlight，讓多台伺服器分擔請求。","只擴充 Hitch，將資料分散到更多 Store 上。","同時擴充兩者，更多 Flashlight 伺服器分擔請求，更多 Hitch Store 分擔儲存。"],
    copies:"圖中顯示重新配置的結果。資料 X 和 Y 各儲存在三台 Store 上。",
    failure:"如果一台 Flashlight 伺服器停機呢？",
    failover:"只要其他伺服器仍能存取 Hitch，就能把新請求轉給它們繼續處理。"
  }
};

// Query servers and Stores vary independently. Each data range has three replicas.
let serverCount=1, storeCount=3;
const clients=["A","B","C"];
const clientX=[100,300,500];
function scaleDiagram(c) {
  return `<svg viewBox="0 0 600 526" class="network scaling" aria-hidden="true" text-anchor="middle" font-weight="600">
    <defs>
      <linearGradient id="server-fill" x2=".4" y2="1"><stop stop-color="#154968"/><stop offset="1" stop-color="#0b1b39"/></linearGradient>
      <linearGradient id="shared-fill" x2=".8" y2="1"><stop stop-color="#3e2d6d"/><stop offset="1" stop-color="#191935"/></linearGradient>
    </defs>
    <text x="300" y="29" fill="#d1dcf6" font-size="23">${c.clients}</text>
    ${clientX.map((x,i)=>`<g transform="translate(${x} 86)">
      <rect x="-63" y="-31" width="126" height="62" rx="31" stroke="#6d85bd" fill="#161d3a" stroke-width="1.6"/>
      <g fill="none" stroke="#b9d3ff" stroke-width="3.2" stroke-linecap="round">
        <rect x="-38" y="-15" width="34" height="23" rx="4"/><path d="M-21 8v7m-10 0h20"/>
      </g>
      <text x="19" y="9" fill="#eff5ff" font-size="26">${clients[i]}</text>
    </g>`).join("")}
    <g id="search-lines"></g>
    ${clientX.map((x,i)=>`<g class="search-server">
      <rect x="-88" y="214" width="176" height="98" rx="18" fill="#18618b" opacity=".45"/>
      <rect x="-88" y="208" width="176" height="98" rx="18" stroke="#50e5ff" fill="url(#server-fill)" stroke-width="2"/>
      <text y="246" fill="#81efff" font-size="24">Flashlight ${i+1}</text>
      <path d="M-64 258H64" stroke="#52c5ec" opacity=".45"/>
      <text y="289" fill="white" font-size="23" class="assigned"></text>
    </g>`).join("")}
    <g transform="translate(300 373)">
      <rect x="-293" y="-23" width="586" height="46" rx="16" fill="url(#shared-fill)" stroke="#b192ff" stroke-width="2"/>
      <g transform="translate(-48 0) scale(.48)" color="#ccbaff">${mark(1)}</g>
      <text x="15" y="8" font-size="25" fill="#e3d5ff">Hitch</text>
    </g>
    <g id="store-row"></g>
  </svg>`;
}

function storeDiagram(count) {
  // X stays on Stores 1–3. Y moves one replica at a time to the new Stores.
  const spacing=600/count;
  const width=Math.min(spacing-12,158);
  return Array.from({length:count},(_,i)=>{
    const hasX=i<3, hasY=i>=count-3;
    const replica=(x,label,color)=>`<rect x="${x-20}" y="45" width="40" height="33" rx="8" fill="${color}" fill-opacity=".18"/>
      <text x="${x}" y="70" font-size="24" fill="${color}">${label}</text>`;
    return `<g class="scale-store" transform="translate(${spacing*(i+.5)} 430)">
      <path d="M0 -34V0" stroke="#b192ff" stroke-width="2.5"/>
      <rect x="${-width/2}" width="${width}" height="89" rx="14" fill="url(#shared-fill)" stroke="#ac89ff" stroke-width="2"/>
      <text y="32" font-size="22" fill="#eadfff">Store ${i+1}</text>
      ${hasX?replica(hasY?-23:0,"X","#84efff"):""}
      ${hasY?replica(hasX?23:0,"Y","#ff9fcf"):""}
    </g>`;
  }).join("");
}

function scaleSection() {
  const c=scaleCopy[current];
  const controls=(name,role,attr,start,color)=>`<div class="scale-controls" style="--tone:${color}">
      <b>${name}</b>
      <div role="group" aria-label="${name} · ${role}">${c.counts.slice(start-1,start+2).map((text,i)=>
        `<button type="button" data-${attr}="${i+start}">${text}</button>`).join("")}</div>
    </div>`;
  return `<section class="chapter" id="scale">
    <div class="walkthrough">
      ${chapterHead("scale",c.title,c.intro)}
      <div id="scale-demo">
        ${controls("Flashlight",c.query,"scale",1,tones[0])}
        ${controls("Hitch Store",c.data,"stores",3,tones[1])}
        ${scaleDiagram(c)}
        <p role="status">${c.stages.map(s=>`<span>${s}</span>`).join("")}</p>
        <p class="placement">${c.copies}</p>
      </div>
      <div class="prose">
        <h3 style="color:${tones[0]}">Flashlight · ${c.query}</h3>
        <p>${c.shared}</p>
        <h3 style="color:${tones[1]}">Hitch · ${c.data}</h3>
        <p>${c.storage}</p>
        <details id="server-failure">
          <summary>${c.failure}</summary>
          <p>${c.failover}</p>
          <a class="source" href="${link({lab:"reliability"},"hitch")}">${t.hTitle} ↓</a>
        </details>
        <a class="source" href="${link({lab:"demo"},"demo")}">${home[current].demoTitle} ↓</a>
      </div>
    </div>
  </section>`;
}
// The captions compare the same four cases for automatic and manual changes.
const scaleExamples=[[1,3],[3,3],[1,5],[3,5]];
function scaleStage() {
  if(storeCount===3) return serverCount===1?0:1;
  return serverCount===1?2:3;
}
function advanceScale() {
  const next=(scaleStage()+1)%scaleExamples.length;
  showScale(...scaleExamples[next]);
}
function showScale(count,stores) {
  storeCount=stores;
  serverCount=count;
  const xs=count===1?[300]:count===2?[180,420]:clientX;
  const assignment=count===1?[0,0,0]:count===2?[0,0,1]:[0,1,2];
  const path=(d,color)=>`<path d="${d}" stroke="${color}" stroke-width="2" fill="none" opacity=".5"/>
    <path class="packet" d="${d}" fill="none" stroke="${color}" pathLength="100" stroke-width="5" stroke-dasharray="12 88" stroke-linecap="round"/>`;
  $("#search-lines").innerHTML=clientX.map((x,i)=>{
    const end=xs[assignment[i]];
    return path(`M${x} 118 C${x} 173 ${end} 153 ${end} 207`,tones[0]);
  }).join("")+xs.map(x=>path(`M${x} 310 V350`,tones[1])).join("");
  document.querySelectorAll(".search-server").forEach((el,i)=>{
    el.style.transform=`translateX(${xs[i]??clientX[i]}px)`;
    el.style.opacity=String(i<count?1:0);
    el.querySelector(".assigned").textContent=clients.filter((_,j)=>assignment[j]===i).join(" · ");
  });
  $("#store-row").innerHTML=storeDiagram(stores);
  document.querySelectorAll("[data-scale]").forEach(b=>b.setAttribute("aria-pressed",String(Number(b.dataset.scale)===count)));
  document.querySelectorAll("[data-stores]").forEach(b=>b.setAttribute("aria-pressed",String(Number(b.dataset.stores)===stores)));
  const stage=scaleStage();
  document.querySelectorAll('#scale [role="status"] span').forEach((s,i)=>s.setAttribute("aria-hidden",String(i!==stage)));
}
