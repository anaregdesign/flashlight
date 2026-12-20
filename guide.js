// The home diagram shows one possible path for a write to a single Raft group.
window.lessons = [];
const overview = {
  ja: {
    caption:"保存と検索", save:"保存する", open:"読み出す",
    how:"サーバー同士はどうやって通信する？",
    network:"アプリから保存（Put）や読み出し（Get）の依頼を伝える仕組みが ConnectRPC です。Flashlight は接続用のライブラリ（Hitch SDK）を使います。保存用サーバー同士が変更の順序に合意する仕組みが Raft です。",
    connection:"接続方式", settings:"接続設定と権限",
    direct:"図の Direct では Flashlight の Hitch SDK が各 Store と直接通信します。",
    gateway:"Gateway では SDK の接続先が 1 つに絞られます。Gateway が mTLS で接続元を確認し、各 Store と通信します。データと配信の進捗は Store に残ります。",
    stack:"3層の役割", notes:"技術解説", browse:"技術解説を読む", more:"関連する解説", next:"次の解説"
  },
  en: {
    caption:"Save and search", save:"Save", open:"Read",
    how:"How do the servers communicate?",
    network:"The app calls Put to save a record and Get to read it. The requests travel over ConnectRPC. Flashlight uses a library called the Hitch SDK to contact the storage servers. Those servers use a protocol called Raft to agree on the order of changes.",
    connection:"Connection", settings:"Connections and permissions",
    direct:"In Direct mode, the Hitch SDK in Flashlight contacts each Store itself.",
    gateway:"In Gateway mode, the SDK needs one address. Gateway verifies the client over mTLS and contacts the Stores. Records and delivery progress stay in the Stores.",
    stack:"Three layers", notes:"Guides", browse:"Explore the technology", more:"Related reading", next:"Next article"
  },
  es: {
    caption:"Guardar y buscar", save:"Guardar", open:"Leer",
    how:"¿Cómo se comunican los servidores?",
    network:"La aplicación usa Put para guardar un registro y Get para leerlo. Envía estas peticiones mediante ConnectRPC. Flashlight se conecta a los servidores de almacenamiento con una biblioteca llamada SDK de Hitch. Los servidores usan el protocolo Raft para acordar el orden de los cambios.",
    connection:"Conexión", settings:"Conexiones y permisos",
    direct:"En modo Direct, el SDK de Hitch en Flashlight se comunica con cada Store.",
    gateway:"En modo Gateway, el SDK solo necesita una dirección. Gateway verifica al cliente mediante mTLS y se comunica con los Stores. Los datos y el progreso de las entregas se conservan en los Stores.",
    stack:"Tres capas", notes:"Guías", browse:"Explorar las tecnologías", more:"Para saber más", next:"Siguiente artículo"
  },
  ko: {
    caption:"저장과 검색", save:"저장", open:"읽기",
    how:"서버끼리는 어떻게 통신할까요?",
    network:"앱은 데이터를 저장할 때 Put을, 읽을 때 Get을 사용해요. 이 요청은 ConnectRPC를 통해 전달돼요. Flashlight는 연결용 라이브러리인 Hitch SDK를 이용해 저장 서버에 연결해요. 저장 서버끼리 변경 순서에 합의하는 방식이 Raft예요.",
    connection:"연결 방식", settings:"연결 설정 및 권한",
    direct:"Direct 모드에서는 Flashlight의 Hitch SDK가 각 Store에 직접 연결해요.",
    gateway:"Gateway 모드에서는 SDK에 주소 하나만 필요해요. Gateway가 mTLS로 클라이언트를 확인한 뒤 Store와 통신해요. 데이터와 메시지 전달 진행 상황은 Store에 남아요.",
    stack:"세 계층", notes:"기술 해설", browse:"기술 해설 읽기", more:"관련 글", next:"다음 글"
  },
  "zh-Hans": {
    caption:"保存与查询", save:"保存", open:"读取",
    how:"服务器之间如何通信？",
    network:"应用通过 Put 保存数据，通过 Get 读取记录。请求通过 ConnectRPC 发送。Flashlight 通过名为 Hitch SDK 的程序库连接到存储服务器。存储服务器借助 Raft 协议就修改顺序达成一致。",
    connection:"连接方式", settings:"连接设置与权限",
    direct:"在 Direct 模式下，Flashlight 中的 Hitch SDK 直接连接各个 Store。",
    gateway:"在 Gateway 模式下，SDK 只需要一个地址。Gateway 通过 mTLS 验证客户端身份，然后连接各个 Store。数据和消息投递进度都保存在 Store 中。",
    stack:"三个层次", notes:"技术解读", browse:"深入了解技术", more:"相关阅读", next:"下一篇"
  },
  "zh-Hant": {
    caption:"儲存與查詢", save:"儲存", open:"讀取",
    how:"伺服器之間如何通訊？",
    network:"應用程式用 Put 儲存資料，用 Get 讀取紀錄。請求透過 ConnectRPC 傳送。Flashlight 透過名為 Hitch SDK 的函式庫連線到儲存伺服器。儲存伺服器透過 Raft 協定就變更順序達成共識。",
    connection:"連線方式", settings:"連線設定與權限",
    direct:"在 Direct 模式下，Flashlight 的 Hitch SDK 會直接連線至各個 Store。",
    gateway:"在 Gateway 模式下，SDK 只需要一個位址。Gateway 透過 mTLS 驗證用戶端身分，再連線至各個 Store。資料與訊息傳遞進度都保存在 Store 中。",
    stack:"三個層次", notes:"技術解說", browse:"深入了解技術", more:"延伸閱讀", next:"下一篇"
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
  const front=[164,476].map((x,i)=>`<a href="#role-flashlight" aria-label="Flashlight ${i+1}">
      ${box(x-126,157,252,100,blue,0)}
      <g transform="translate(${x-87} 191)">${doc}</g>
      <text x="${x+16}" y="200" font-size="25" fill="#85f6ff" font-weight="720">Flashlight ${i+1}</text>
      <text x="${x}" y="235" font-size="21" fill="#d0dff6">${i===Number(read)?(read?overview[current].open:overview[current].save):""}</text>
    </a>`).join("");
  const stores=[112,320,528].map((x,i)=>`<g>
    ${box(x-92,363,184,189,violet,1)}
    <a href="#hitch" aria-label="Hitch Store ${i+1}">
      <text x="${x}" y="400" font-size="23" font-weight="700" fill="#ddc4ff">Hitch Store ${i+1}</text>
      <path d="M${x-70} 420h140" stroke="${violet}" opacity=".42"/>
    </a>
    <a href="#tarp" aria-label="Tarp ${i+1}">${database(x)}</a>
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
      <text x="320" y="126" fill="#bdeeff" font-size="20">${read?"Get":"Put"}</text>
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

const examples = {
  ja: {
    wire:["本を指定","受け取りたい項目","貸出状況"],
    apply:["窓口 A が見た更新時刻","窓口 B が貸出を記録","A からの貸出を拒否"],
    projections:["貸出前の冊数","001 を貸し出した直後","集計後の冊数"],
    mvcc:["一覧を開いた時点","貸し出した後","最初のスナップショット"],
    transaction:["A で貸出を準備","B で索引を更新する準備","両方の変更を確定"],
    journal:["ファイルに反映済み","確定済み・再起動時に反映","未確定・反映を保留"],
    btree:["キーの範囲","索引で見つけたキー","ファイルと先頭からの位置"],
    compaction:["古いファイル","必要な記録を移す","索引の参照先を変更"],
    lru:["K1、K2 を読んだ後","K1 をもう一度読んだ後","K3 を読んだ後"]
  },
  en: {
    wire:["Copy to read","Field to include","Availability"],apply:["Version at desk A","Desk B checks it out","Checkout at A declined"],
    projections:["Available before checkout","Just after lending 001","After the count updates"],mvcc:["When the catalog opened","After checkout","Original snapshot"],
    transaction:["Prepare checkout on A","Prepare index update on B","Commit both"],journal:["Already in data files","Committed, replay on restart","Unconfirmed, skip for now"],
    btree:["Key range","Key in leaf","File and offset"],compaction:["Old file","Move the current record","Update the index"],lru:["After reading K1, K2","After rereading K1","After reading K3"]
  },
  es: {
    wire:["Ejemplar","Campo solicitado","Disponibilidad"],apply:["Versión que vio A","B registra el préstamo","Préstamo en A rechazado"],
    projections:["Disponibles antes","Tras prestar el 001","Tras el recuento"],mvcc:["Al abrir el catálogo","Tras el préstamo","Instantánea inicial"],
    transaction:["Preparar el préstamo en A","Preparar el índice en B","Confirmar ambos"],journal:["Ya aplicado","Confirmado, aplicar al reiniciar","Sin confirmar, esperar"],
    btree:["Rango de claves","Clave en la hoja","Archivo y posición"],compaction:["Archivo antiguo","Mover el registro vigente","Actualizar el índice"],lru:["Leer K1 y K2","Volver a leer K1","Leer K3"]
  },
  ko: {
    wire:["도서 지정","요청할 필드","대출 상태"],apply:["창구 A가 본 수정 시각","창구 B의 대출 처리","A의 대출 요청 거절"],
    projections:["대출 전 권수","001번 대출 직후","집계가 끝난 뒤"],mvcc:["목록을 열었을 때","대출 후","처음 연 스냅샷"],
    transaction:["A에서 대출 준비","B에서 색인 변경 준비","두 변경 모두 확정"],journal:["파일에 반영 완료","확정되어 재시작 시 반영","미확정으로 반영 보류"],
    btree:["키 범위","잎의 키","파일과 위치"],compaction:["이전 파일","유효한 기록 이동","색인의 위치 갱신"],lru:["K1, K2 읽기","K1 다시 읽기","K3 읽기"]
  },
  "zh-Hans":{
    wire:["指定图书","请求的字段","借阅状态"],apply:["柜台 A 看到的更新时间","柜台 B 借出","拒绝 A 的借出请求"],
    projections:["借出前的可借册数","刚借出 001","统计更新后"],mvcc:["打开目录时","借出后","最初的快照"],
    transaction:["A 准备借出","B 准备更新索引","两项一起提交"],journal:["已写入数据文件","已提交，重启时重放","未提交，暂不应用"],
    btree:["键的范围","叶节点中的键","文件与偏移量"],compaction:["旧文件","移走有效记录","更新索引指向"],lru:["读取 K1、K2","再读 K1","读取 K3"]
  },
  "zh-Hant":{
    wire:["指定圖書","要求的欄位","借閱狀態"],apply:["櫃台 A 看到的更新時間","櫃台 B 借出","拒絕 A 的借出要求"],
    projections:["借出前的可借冊數","剛借出 001","統計更新後"],mvcc:["開啟目錄時","借出後","最初的快照"],
    transaction:["A 準備借出","B 準備更新索引","兩項一起提交"],journal:["已寫入資料檔","已提交，重新啟動時重播","未提交，暫不套用"],
    btree:["鍵的範圍","葉節點中的鍵","檔案與位移量"],compaction:["舊檔案","移動有效記錄","更新索引指向"],lru:["讀取 K1、K2","再讀 K1","讀取 K3"]
  }
};

// Key-value examples use storage keys directly and need no document data.
function exampleValues(id) {
  switch (id) {
    case "btree": return ["K1 – K3","K2","F3 + 128 B"];
    case "compaction": return ["F1 · K1 (v1), K2","K2 · F1 → F2","K2 → F2"];
    case "lru": return ["K1 · K2","K2 · K1","K1 · K3"];
    case "apply": return ["09:00","09:03","09:00 ≠ 09:03"];
    case "projections": {
      const before = sampleDocuments(true).length;
      const after = sampleDocuments(true,true).length;
      return [before,before,after].map(n=>`Count → ${n}`);
    }
    case "mvcc": return [bookState(true),bookState(false),bookState(true)];
    case "journal": return [true,false,true].map((value,i)=>`${100+i} · ${bookState(value)}`);
    case "transaction": {
      const [copy]=sampleDocuments();
      return [`${copy.id} · true → false`,`${copy.author} · true → false`,"A + B ✓"];
    }
    case "wire": {
      const [copy]=sampleDocuments();
      return [`Get · books / ${copy.id}`,"available",`${copy.available} · ${bookState(copy.available)}`];
    }
  }
}

function example(id) {
  const labels=examples[current][id];
  const values=exampleValues(id);
  if(!labels||!values) return "";
  return `<ol class="sequence">${labels.map((label,i)=>`<li><small>${label}</small><b>${values[i]}</b></li>`).join("")}</ol>`;
}
