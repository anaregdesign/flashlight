// The home diagram shows one possible path for a write to a single Raft group.
window.lessons = [];
const overview = {
  ja: {
    save:"保存する", open:"読み出す",
    how:"サーバー同士はどうやって通信する？",
    network:"アプリから保存（Apply 内の Put）や読み出し（Get）の依頼を伝える仕組みが ConnectRPC です。Flashlight は接続用のライブラリ（Hitch SDK）を使います。保存用サーバー同士が変更の順序に合意する仕組みが Raft です。",
    connection:"接続方式", settings:"接続設定と権限",
    direct:"図の Direct では Flashlight の Hitch SDK が各 Store と直接通信します。",
    gateway:"Gateway では SDK の接続先が 1 つに絞られます。Gateway が mTLS で接続元を確認し、各 Store と通信します。データと配信の進捗は Store に残ります。",
    stack:"3層の役割", more:"関連する解説"
  },
  en: {
    save:"Save", open:"Read",
    how:"How do the servers communicate?",
    network:"The app calls Apply with a Put operation to save a record and Get to read it. The requests travel over ConnectRPC. Flashlight uses a library called the Hitch SDK to contact the storage servers. Those servers use a protocol called Raft to agree on the order of changes.",
    connection:"Connection", settings:"Connections and permissions",
    direct:"In Direct mode, the Hitch SDK in Flashlight contacts each Store itself.",
    gateway:"In Gateway mode, the SDK needs one address. Gateway verifies the client over mTLS and contacts the Stores. Records and delivery progress stay in the Stores.",
    stack:"Three layers", more:"Related reading"
  },
  es: {
    save:"Guardar", open:"Leer",
    how:"¿Cómo se comunican los servidores?",
    network:"La aplicación usa Apply con una operación Put para guardar un registro y Get para leerlo. Envía estas peticiones mediante ConnectRPC. Flashlight se conecta a los servidores de almacenamiento con una biblioteca llamada SDK de Hitch. Los servidores usan el protocolo Raft para acordar el orden de los cambios.",
    connection:"Conexión", settings:"Conexiones y permisos",
    direct:"En modo Direct, el SDK de Hitch en Flashlight se comunica con cada Store.",
    gateway:"En modo Gateway, el SDK solo necesita una dirección. Gateway verifica al cliente mediante mTLS y se comunica con los Stores. Los datos y el progreso de las entregas se conservan en los Stores.",
    stack:"Tres capas", more:"Para saber más"
  },
  ko: {
    save:"저장", open:"읽기",
    how:"서버끼리는 어떻게 통신할까요?",
    network:"앱은 데이터를 저장할 때 Apply의 Put을, 읽을 때 Get을 사용해요. 이 요청은 ConnectRPC를 통해 전달돼요. Flashlight는 연결용 라이브러리인 Hitch SDK를 이용해 저장 서버에 연결해요. 저장 서버끼리 변경 순서에 합의하는 방식이 Raft예요.",
    connection:"연결 방식", settings:"연결 설정 및 권한",
    direct:"Direct 모드에서는 Flashlight의 Hitch SDK가 각 Store에 직접 연결해요.",
    gateway:"Gateway 모드에서는 SDK에 주소 하나만 필요해요. Gateway가 mTLS로 클라이언트를 확인한 뒤 Store와 통신해요. 데이터와 메시지 전달 진행 상황은 Store에 남아요.",
    stack:"세 계층", more:"관련 글"
  },
  "zh-Hans": {
    save:"保存", open:"读取",
    how:"服务器之间如何通信？",
    network:"应用通过 Apply 中的 Put 保存数据，通过 Get 读取记录。请求通过 ConnectRPC 发送。Flashlight 通过名为 Hitch SDK 的程序库连接到存储服务器。存储服务器借助 Raft 协议就修改顺序达成一致。",
    connection:"连接方式", settings:"连接设置与权限",
    direct:"在 Direct 模式下，Flashlight 中的 Hitch SDK 直接连接各个 Store。",
    gateway:"在 Gateway 模式下，SDK 只需要一个地址。Gateway 通过 mTLS 验证客户端身份，然后连接各个 Store。数据和消息投递进度都保存在 Store 中。",
    stack:"三个层次", more:"相关阅读"
  },
  "zh-Hant": {
    save:"儲存", open:"讀取",
    how:"伺服器之間如何通訊？",
    network:"應用程式用 Apply 中的 Put 儲存資料，用 Get 讀取紀錄。請求透過 ConnectRPC 傳送。Flashlight 透過名為 Hitch SDK 的函式庫連線到儲存伺服器。儲存伺服器透過 Raft 協定就變更順序達成共識。",
    connection:"連線方式", settings:"連線設定與權限",
    direct:"在 Direct 模式下，Flashlight 的 Hitch SDK 會直接連線至各個 Store。",
    gateway:"在 Gateway 模式下，SDK 只需要一個位址。Gateway 透過 mTLS 驗證用戶端身分，再連線至各個 Store。資料與訊息傳遞進度都保存在 Store 中。",
    stack:"三個層次", more:"延伸閱讀"
  }
};
function topology(t,read,gateway) {
  const [blue,violet,pink]=tones;
  const wire=(d,c,on=true)=>`<path d="${d}" stroke="${c}" opacity="${on?.67:.4}" stroke-width="2" fill="none"/>
    ${on?`<path class="packet" d="${d}" fill="none" stroke="${c}" stroke-width="4" stroke-linecap="round" pathLength="100" stroke-dasharray="7 93"/>`:""}`;
  const doc=`<g transform="translate(0 0) scale(.53)" color="${blue}">${mark(0)}</g>`;
  const box=(x,y,w,h,c,i)=>`<rect x="${x}" y="${y+6}" width="${w}" height="${h}" rx="19" fill="${c}" opacity=".22"/>
    <rect x="${x}" y="${y}" width="${w}" height="${h}" rx="19" fill="url(#case${i})" stroke="${c}" stroke-width="1.7"/>
    <path d="M${x+20} ${y+1}h${w-40}" stroke="${c}" opacity=".75" stroke-width="2.5" stroke-linecap="round"/>`;
  const database=(x)=>`<g transform="translate(${x},0)">
    <path d="M-43 457V488c0 19 86 19 86 0v-31" fill="url(#disk)" stroke="${pink}" stroke-width="2"/>
    <path d="M-43 472c0 19 86 19 86 0" fill="none" stroke="${pink}" stroke-width="1.6"/>
    <ellipse cy="457" rx="43" ry="14" fill="#4e1547" stroke="${pink}" stroke-width="2"/>
    <ellipse cy="457" rx="33" ry="9" fill="#ff67ae" opacity=".22"/>
    <ellipse cy="457" rx="11" ry="3.5" fill="#ffd7e7"/>
    <path d="M-23 492h3m6 1h3" stroke="white" stroke-width="3.5" stroke-linecap="round"/>
    <text y="531" fill="#ff94c3" font-size="24" font-weight="700">Tarp</text></g>`;
  const front=[164,476].map((x,i)=>`<a href="${link({},"role-flashlight")}" aria-label="Flashlight ${i+1}">
      ${box(x-126,157,252,100,blue,0)}
      <g transform="translate(${x-87} 191)">${doc}</g>
      <text x="${x+16}" y="200" font-size="25" fill="#85f6ff" font-weight="720">Flashlight ${i+1}</text>
      <text x="${x}" y="235" font-size="21" fill="#d0dff6">${i===Number(read)?(read?overview[current].open:overview[current].save):""}</text>
    </a>`).join("");
  const stores=[112,320,528].map((x,i)=>`<g>
    ${box(x-92,363,184,189,violet,1)}
    <a href="${link({lab:"reliability"},"hitch")}" aria-label="Hitch Store ${i+1}">
      <text x="${x}" y="400" font-size="23" font-weight="700" fill="#ddc4ff">Hitch Store ${i+1}</text>
      <path d="M${x-70} 420h140" stroke="${violet}" opacity=".42"/>
    </a>
    <a href="${link({lab:"inside"},"tarp")}" aria-label="Tarp ${i+1}">${database(x)}</a>
  </g>`).join("");
  return `<svg class="network${read?" read":""}" viewBox="0 0 640 643" xmlns="http://www.w3.org/2000/svg" text-anchor="middle" role="group" aria-label="${(read?t.readSteps:t.writeSteps).join(" ")} ${gateway?overview[current].gateway:overview[current].direct}">
    <defs>
      ${tones.slice(0,2).map((c,i)=>`<linearGradient id="case${i}" x1="0" x2=".48" y1="0" y2="1">
      <stop stop-color="${i?"#482483":"#104572"}"/><stop offset=".62" stop-color="${i?"#1a1236":"#0d1931"}"/><stop offset="1" stop-color="${i?"#28134a":"#112e4b"}"/></linearGradient>`).join("")}
      <linearGradient id="disk">${["#ff92c9","#9d175c","#3c0e3f","#dd3583","#610e5f","#ffa7f2"].map((c,i)=>`<stop offset="${i*.2}" stop-color="${c}"/>`).join("")}</linearGradient>
    </defs>
    <g class="hop hop0">
      ${wire("M320 77V119H184Q164 119 164 139V157",blue,!read)}
      ${wire("M320 77V119H456Q476 119 476 139V157",blue,read)}
      <rect x="196" y="12" width="248" height="65" rx="32.5" fill="#1c1f38" stroke="#bbd8ff" stroke-width="1.5"/>
      <text x="320" y="53" font-size="23" fill="white" font-weight="620">${t.app}</text>
      <rect x="238" y="100" width="164" height="38" rx="18" fill="#101632" stroke="#385f92"/>
      <text x="320" y="126" fill="#bdeeff" font-size="20">${read?"Get":"Apply · Put"}</text>
      <path d="${read?"M469 153l7-10 7 10":"M157 144l7 10 7-10"}" fill="none" stroke="#adf6ff" stroke-width="3"/>
      ${front}
    </g>
    <g class="hop hop1">
      ${gateway?`
        ${wire("M164 261V286Q164 298 176 298H210",violet,!read)}
        ${wire("M476 261V286Q476 298 464 298H430",violet,read)}
        ${wire("M320 324V329Q320 339 308 339H124Q112 339 112 351V357",violet)}
        <rect x="210" y="274" width="220" height="50" rx="18" fill="#231442" stroke="#9b72ee" stroke-width="2"/>
        <text x="320" y="307" font-size="24" font-weight="650" fill="#e6d4ff">Hitch Gateway</text>`:`
        ${wire("M164 261V277Q164 296 146 296H129Q112 296 112 313V357",violet,!read)}
        ${wire("M476 261V279Q476 296 459 296H129Q112 296 112 313V357",violet,read)}`}
      <path d="${read?"M105 358l7-10 7 10":"M105 350l7 10 7-10"}" fill="none" stroke="#dbb9ff" stroke-width="3"/>
      ${wire("M112 557V578Q112 598 132 598H300Q320 598 320 578V557",violet,!read)}
      ${wire("M112 557V578Q112 598 132 598H508Q528 598 528 578V557",violet,!read)}
      <rect x="264" y="579" width="112" height="38" rx="18" fill="#231442" stroke="#9b72ee"/>
      <text x="320" y="605" font-size="21" font-weight="600" fill="#e6d4ff">${t.copy}</text>
    </g>
    <g class="storage">${stores}</g>
  </svg>`;
}
