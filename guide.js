// The home diagram shows one possible path for a write to a single Raft group.
window.lessons = [];
const overview = {
  ja: {
    roles:["アプリからタスクを受け取り、担当者と期限で検索できるようにします。","1台が故障してもタスクを開けるように、同じデータを複数のサーバーに保存します。","各サーバーでタスクの情報をファイルに書き込み、必要に応じて読み出します。"],
    caption:"保存と検索", save:"保存する", open:"開く",
    how:"サーバー同士はどうやって通信する？",
    network:"アプリから保存（Put）や読み出し（Get）の依頼を伝える仕組みが ConnectRPC です。Flashlight は接続用のライブラリ（Hitch SDK）を使います。保存用サーバー同士が変更の順序に合意する仕組みが Raft です。",
    stack:"3層の役割", notes:"技術解説", browse:"技術解説を読む", more:"関連する解説", next:"次の解説"
  },
  en: {
    roles:["Receives the task from the app. It also keeps a list for searches by owner and due date.","Keeps copies on different servers so the task is still available if one server fails.","Writes the task data to a file on each server and reads it back when needed."],
    caption:"Save and search", save:"Save", open:"Open",
    how:"How do the servers communicate?",
    network:"The app calls Put to save a task and Get to open it. The requests travel over ConnectRPC. Flashlight uses a library called the Hitch SDK to contact the storage servers. Those servers use a protocol called Raft to agree on the order of changes.",
    stack:"Three layers", notes:"Guides", browse:"Explore the technology", more:"Related reading", next:"Next article"
  },
  es: {
    roles:["Recibe la tarea de la aplicación y permite buscarla por responsable y fecha límite.","Guarda copias en distintos servidores para poder abrir la tarea aunque falle uno.","Escribe los datos de la tarea en los archivos de cada servidor y los lee cuando hace falta."],
    caption:"Guardar y buscar", save:"Guardar", open:"Abrir",
    how:"¿Cómo se comunican los servidores?",
    network:"La aplicación usa Put para guardar una tarea y Get para abrirla. Envía estas peticiones mediante ConnectRPC. Flashlight se conecta a los servidores de almacenamiento con una biblioteca llamada SDK de Hitch. Los servidores usan el protocolo Raft para acordar el orden de los cambios.",
    stack:"Tres capas", notes:"Guías", browse:"Explorar las tecnologías", more:"Para saber más", next:"Siguiente artículo"
  },
  ko: {
    roles:["앱에서 작업을 받아 담당자와 마감일로 찾을 수 있게 해요.","서버 한 대가 멈춰도 작업을 열 수 있도록 여러 서버에 복사본을 저장해요.","각 서버에서 작업 정보를 파일에 쓰고 필요할 때 읽어요."],
    caption:"저장과 검색", save:"저장", open:"열기",
    how:"서버끼리는 어떻게 통신할까요?",
    network:"앱은 작업을 저장할 때 Put을, 열 때 Get을 사용해요. 이 요청은 ConnectRPC를 통해 전달돼요. Flashlight는 연결용 라이브러리인 Hitch SDK를 이용해 저장 서버에 연결해요. 저장 서버끼리 변경 순서에 합의하는 방식이 Raft예요.",
    stack:"세 계층", notes:"기술 해설", browse:"기술 해설 읽기", more:"관련 글", next:"다음 글"
  },
  "zh-Hans": {
    roles:["接收应用发来的任务，并支持按负责人和截止日期查找。","在多台服务器上保存副本，即使一台故障也能打开任务。","在每台服务器上把任务写入文件，需要时再读取。"],
    caption:"保存与查询", save:"保存", open:"打开",
    how:"服务器之间如何通信？",
    network:"应用用 Put 保存任务，用 Get 打开任务。请求通过 ConnectRPC 发送。Flashlight 通过名为 Hitch SDK 的程序库连接到存储服务器。存储服务器借助 Raft 协议就修改顺序达成一致。",
    stack:"三个层次", notes:"技术解读", browse:"深入了解技术", more:"相关阅读", next:"下一篇"
  },
  "zh-Hant": {
    roles:["接收應用程式送來的任務，並支援依負責人和截止日期查詢。","在多台伺服器上儲存副本，即使一台故障也能開啟任務。","在每台伺服器上把任務寫入檔案，需要時再讀取。"],
    caption:"儲存與查詢", save:"儲存", open:"開啟",
    how:"伺服器之間如何通訊？",
    network:"應用程式用 Put 儲存任務，用 Get 開啟任務。請求透過 ConnectRPC 傳送。Flashlight 透過名為 Hitch SDK 的函式庫連線到儲存伺服器。儲存伺服器透過 Raft 協定就變更順序達成共識。",
    stack:"三個層次", notes:"技術解說", browse:"深入了解技術", more:"延伸閱讀", next:"下一篇"
  }
};
function topology(t,read) {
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
  const front=[164,476].map((x,i)=>`<a href="#flashlight" aria-label="Flashlight ${i+1}">
      ${box(x-126,157,252,100,blue,0)}
      <g transform="translate(${x-87} 191)">${doc}</g>
      <text x="${x+16}" y="200" font-size="25" fill="#85f6ff" font-weight="720">Flashlight ${i+1}</text>
      <text x="${x}" y="235" font-size="21" fill="#d0dff6">${i===Number(read)?(read?overview[current].open:overview[current].save)+" · 042":""}</text>
    </a>`).join("");
  const stores=[112,320,528].map((x,i)=>`<g>
    ${box(x-92,363,184,189,violet,1)}
    <a href="#hitch" aria-label="Hitch Store ${i+1}">
      <text x="${x}" y="400" font-size="23" font-weight="700" fill="#ddc4ff">Hitch Store ${i+1}</text>
      <path d="M${x-70} 420h140" stroke="${violet}" opacity=".42"/>
    </a>
    <a href="#tarp" aria-label="Tarp ${i+1}">${database(x)}</a>
  </g>`).join("");
  return `<svg class="network${read?" read":""}" viewBox="0 0 640 643" xmlns="http://www.w3.org/2000/svg" text-anchor="middle" role="group" aria-label="${(read?t.readSteps:t.writeSteps).join(" ")}">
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
      <text x="320" y="126" fill="#bdeeff" font-size="20">ID 042</text>
      <path d="${read?"M469 153l7-10 7 10":"M157 144l7 10 7-10"}" fill="none" stroke="#adf6ff" stroke-width="3"/>
      ${front}
    </g>
    <g class="hop hop1">
      ${wire("M164 261V277Q164 296 146 296H129Q112 296 112 313V357",violet,!read)}
      ${wire("M476 261V279Q476 296 459 296H129Q112 296 112 313V357",violet,read)}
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
    wire:["タスクを指定","受け取りたい項目","キーと時刻とともに届く名前"],
    apply:["A が読んだ版の更新時刻","B が保存した時刻","A の上書きを拒否"],
    projections:["変更前の有効件数","042 を有効にした直後","集計が終わったあと"],
    mvcc:["一覧を開いたときの名前","変更後の名前","スナップショットで読んだ名前"],
    transaction:["A でタスクの変更を準備","B で索引の変更を準備","両方の変更を確定"],
    journal:["データファイルに反映済み","Raft で確定済み","再起動時に反映する範囲"],
    btree:["キーの範囲","索引で見つけたキー","ファイルと先頭からの位置"],
    compaction:["古いファイル","必要な記録を移す","索引の参照先を変更"],
    lru:["042、057 を読んだ後","042 をもう一度読んだ後","068 を読んだ後"]
  },
  en: {
    wire:["Task to read","Field to include","Name returned with key and timestamps"], apply:["Version A opened","B saves","Flashlight blocks A’s overwrite"],
    projections:["Active tasks before the change","Just after activating 042","After the count updates"],mvcc:["Name on opening the list","New name","Name in the original snapshot"],
    transaction:["Prepare task on A","Prepare index on B","Commit both"],journal:["Written to data files","Committed by Raft","Replay at restart"],
    btree:["Key range","Key in leaf","File and offset"],compaction:["Old file","Move the current record","Update the index"],lru:["After reading 042, 057","After rereading 042","After reading 068"]
  },
  es: {
    wire:["Tarea solicitada","Campo solicitado","Nombre junto con la clave y las fechas"],apply:["Versión que leyó A","B guarda","Se rechaza la copia de A"],
    projections:["Antes de activar","Tras la activación","Tras el recuento"],mvcc:["Versión anterior","Versión nueva","Instantánea anterior"],
    transaction:["Preparar la tarea en A","Preparar el índice en B","Confirmar ambos"],journal:["Aplicados a los datos","Confirmados por Raft","Reproducir al reiniciar"],
    btree:["Rango de claves","Clave en la hoja","Archivo y posición"],compaction:["Archivo antiguo","Mover el registro vigente","Actualizar el índice"],lru:["Leer 042 y 057","Volver a leer 042","Leer 068"]
  },
  ko: {
    wire:["작업 지정","요청할 필드","키와 시각 정보와 함께 받은 이름"],apply:["A가 읽은 버전의 수정 시각","B가 저장한 시각","A의 덮어쓰기 거부"],
    projections:["활성화 전","활성화 직후","집계가 끝난 뒤"],mvcc:["이전 버전","새 버전","이전 시점의 스냅샷"],
    transaction:["A에서 작업 변경 준비","B에서 색인 변경 준비","두 변경 모두 확정"],journal:["파일에 반영 완료","Raft에서 확정 완료","재시작 시 다시 적용"],
    btree:["키 범위","잎의 키","파일과 위치"],compaction:["이전 파일","유효한 기록 이동","색인의 위치 갱신"],lru:["042, 057 읽기","042 다시 읽기","068 읽기"]
  },
  "zh-Hans":{
    wire:["指定任务","请求的字段","与键和时间戳一起返回的名称"],apply:["A 读取的版本","B 保存","拒绝 A 的覆盖请求"],
    projections:["启用前","刚启用","统计更新后"],mvcc:["旧版本","新版本","修改前的快照"],
    transaction:["在 A 准备更新任务","在 B 准备更新索引","两项一起提交"],journal:["已写入数据文件","Raft 已提交","重启时重放"],
    btree:["键的范围","叶节点中的键","文件与偏移量"],compaction:["旧文件","移走有效记录","更新索引指向"],lru:["读取 042、057","再读 042","读取 068"]
  },
  "zh-Hant":{
    wire:["指定任務","要求的欄位","與鍵和時間戳記一起傳回的名稱"],apply:["A 讀取的版本","B 儲存","拒絕 A 的覆寫要求"],
    projections:["啟用前","剛啟用","統計更新後"],mvcc:["舊版本","新版本","修改前的快照"],
    transaction:["在 A 準備更新任務","在 B 準備更新索引","兩項一起提交"],journal:["已寫入資料檔","Raft 已提交","重新啟動時重播"],
    btree:["鍵的範圍","葉節點中的鍵","檔案與位移量"],compaction:["舊檔案","移動有效記錄","更新索引指向"],lru:["讀取 042、057","再讀 042","讀取 068"]
  }
};
function example(id) {
  const day = new Intl.DateTimeFormat(current,{month:"short",day:"numeric"});
  const due = month=>day.format(new Date(2026,month-1,3));
  const values = {
    wire:["Get · items / 042","name",sampleNames[2]],
    apply:["09:00","09:03","09:00 ≠ 09:03"],
    projections:["Count → 12","Count → 12","Count → 13"],
    mvcc:[sampleNames[2],sampleNames[5],sampleNames[2]],
    transaction:[`042 · ${due(5)} → ${due(6)}`,`${t.aki} · ${due(5)} → ${due(6)}`,"A + B ✓"],
    journal:["Tarp ≤ 100","Raft ≤ 105","101 … 105"],
    btree:["040 – 049","042","F3 + 128 B"],
    compaction:["F1 · 042, 057","057 · F1 → F2","057 → F2"],
    lru:["042 · 057","057 · 042","042 · 068"]
  };
  const labels=examples[current][id];
  if(!labels||!values[id]) return "";
  return `<ol class="sequence">${labels.map((label,i)=>`<li><small>${label}</small><b>${values[id][i]}</b></li>`).join("")}</ol>`;
}
