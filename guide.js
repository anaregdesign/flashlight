// The home diagram shows one possible path for a write to a single Raft group.
window.lessons = [];
const overview = {
  ja: {
    roles:["記事をドキュメントとして扱い、検索用の索引を管理します。","データを分割・複製し、複数のサーバーで変更を確定します。","各 Hitch Store の中で、ディスクへの書き込みと読み出しを担います。"],
    map:"構成図", stack:"3層の役割", notes:"技術解説", browse:"技術解説を読む", more:"関連記事", next:"次の記事",
    description:"ブログは2つの Flashlight のどちらかに接続します。内蔵の Hitch SDK が担当の Store に変更を送り、3つの Store が Raft で合意します。各 Store の中で Tarp がディスクを管理します。"
  },
  en: {
    roles:["Organizes posts as documents and maintains indexes for queries.","Splits and replicates data. Servers agree on which changes to commit.","Reads and writes files on the local disk inside each Hitch Store."],
    map:"Architecture", stack:"Three layers", notes:"Guides", browse:"Explore the technology", more:"Related reading", next:"Next article",
    description:"The blog uses either Flashlight server. Its Hitch SDK sends a change to the responsible Store. Three Stores use Raft to agree on changes, each with Tarp managing its own disk."
  },
  es: {
    roles:["Organiza las entradas en documentos y mantiene los índices de consulta.","Divide y replica los datos. Los servidores acuerdan qué cambios confirmar.","Lee y escribe archivos en el disco local de cada Hitch Store."],
    map:"Arquitectura", stack:"Tres capas", notes:"Guías", browse:"Explorar las tecnologías", more:"Para saber más", next:"Siguiente artículo",
    description:"El blog se conecta a uno de dos servidores Flashlight. El SDK de Hitch envía el cambio al Store responsable. Los tres Stores se ponen de acuerdo con Raft. Tarp gestiona el disco de cada uno."
  },
  ko: {
    roles:["글을 문서로 다루고 검색에 필요한 색인을 관리해요.","데이터를 나누고 복제해요. 여러 서버가 합의해 변경을 확정해요.","각 Hitch Store 안에서 디스크에 파일을 쓰고 읽어요."],
    map:"구성도", stack:"세 계층", notes:"기술 해설", browse:"기술 해설 읽기", more:"관련 글", next:"다음 글",
    description:"블로그가 Flashlight 서버 두 대 중 한 곳에 연결해요. 내장된 Hitch SDK가 담당 Store로 변경을 보내면 세 Store가 Raft로 합의해요. 각 Store의 디스크는 Tarp가 관리해요."
  },
  "zh-Hans": {
    roles:["把文章组织成文档，维护查询所需的索引。","划分并复制数据，由多台服务器达成共识后确认修改。","在每个 Hitch Store 内负责读写本地磁盘上的文件。"],
    map:"架构图", stack:"三个层次", notes:"技术解读", browse:"深入了解技术", more:"相关阅读", next:"下一篇",
    description:"博客连接两台 Flashlight 服务器中的一台。内置的 Hitch SDK 将修改发送给负责的 Store。三个 Store 通过 Raft 达成共识，每个 Store 内的 Tarp 负责管理自己的磁盘。"
  },
  "zh-Hant": {
    roles:["將文章整理成文件，維護查詢所需的索引。","分割並複製資料，由多台伺服器達成共識後確認修改。","在每個 Hitch Store 內負責讀寫本機磁碟上的檔案。"],
    map:"架構圖", stack:"三個層次", notes:"技術解說", browse:"深入了解技術", more:"延伸閱讀", next:"下一篇",
    description:"部落格連上兩台 Flashlight 伺服器的其中一台。內建的 Hitch SDK 將變更傳送給負責的 Store。三個 Store 透過 Raft 達成共識，每個 Store 內的 Tarp 負責管理自己的磁碟。"
  }
};
function topology(t,ui) {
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
      <text x="${x}" y="235" font-size="21" fill="#d0dff6">Hitch SDK</text>
    </a>`).join("");
  const stores=[112,320,528].map((x,i)=>`<g>
    ${box(x-92,363,184,189,violet,1)}
    <a href="#hitch" aria-label="Hitch Store ${i+1}">
      <text x="${x}" y="400" font-size="23" font-weight="700" fill="#ddc4ff">Hitch Store ${i+1}</text>
      <path d="M${x-70} 420h140" stroke="${violet}" opacity=".42"/>
    </a>
    <a href="#tarp" aria-label="Tarp ${i+1}">${database(x)}</a>
  </g>`).join("");
  return `<svg class="network" viewBox="0 0 640 643" xmlns="http://www.w3.org/2000/svg" text-anchor="middle" role="group" aria-label="${ui.description}">
    <defs>
      ${tones.slice(0,2).map((c,i)=>`<linearGradient id="case${i}" x1="0" x2=".48" y1="0" y2="1">
      <stop stop-color="${i?"#482483":"#104572"}"/><stop offset=".62" stop-color="${i?"#1a1236":"#0d1931"}"/><stop offset="1" stop-color="${i?"#28134a":"#112e4b"}"/></linearGradient>`).join("")}
      <linearGradient id="disk">${["#ff92c9","#9d175c","#3c0e3f","#dd3583","#610e5f","#ffa7f2"].map((c,i)=>`<stop offset="${i*.2}" stop-color="${c}"/>`).join("")}</linearGradient>
    </defs>
    <g class="hop hop0">
      ${wire("M320 77V119H184Q164 119 164 139V157",blue)}
      ${wire("M320 119H456Q476 119 476 139V157",blue,false)}
      <rect x="196" y="12" width="248" height="65" rx="32.5" fill="#1c1f38" stroke="#bbd8ff" stroke-width="1.5"/>
      <text x="320" y="53" font-size="23" fill="white" font-weight="620">${t.app}</text>
      <rect x="238" y="100" width="164" height="38" rx="18" fill="#101632" stroke="#385f92"/>
      <text x="320" y="126" fill="#bdeeff" font-size="20">ConnectRPC</text>
      <path d="M157 144l7 10 7-10" fill="none" stroke="#adf6ff" stroke-width="3"/>
      ${front}
    </g>
    <g class="hop hop1">
      ${wire("M164 261V277Q164 296 146 296H129Q112 296 112 313V357",violet)}
      ${wire("M476 261V279Q476 296 459 296H129Q112 296 112 313V357",violet,false)}
      <path d="M105 350l7 10 7-10" fill="none" stroke="#dbb9ff" stroke-width="3"/>
      ${wire("M112 557V578Q112 598 132 598H300Q320 598 320 578V557",violet)}
      ${wire("M112 557V578Q112 598 132 598H508Q528 598 528 578V557",violet)}
      <rect x="264" y="579" width="112" height="38" rx="18" fill="#231442" stroke="#9b72ee"/>
      <text x="320" y="605" font-size="21" font-weight="600" fill="#e6d4ff">Raft</text>
    </g>
    <text class="hop hop1" x="134" y="336" font-size="19" text-anchor="start" fill="#dfd0ff">ConnectRPC</text>
    <g class="storage">${stores}</g>
  </svg>`;
}

const examples = {
  ja: {
    wire:["記事を指定","欲しい項目","届いた項目と管理情報"],
    apply:["編集者が開く","著者が保存","古い時刻で保存を試す"],
    projections:["公開前","記事を公開した直後","集計が追いついたあと"],
    mvcc:["変更前の版","変更後の版","変更前に開いたスナップショット"],
    transaction:["シャード A の準備","シャード B の準備","両方の変更を確定"],
    journal:["反映済み","確定済み","再起動時に再生"],
    btree:["キーの範囲","葉にあるキー","ファイルと位置"],
    compaction:["古いファイル","必要な記録を移す","索引の参照先を変更"],
    lru:["042、057を読む","042をもう一度読む","068を追加する"]
  },
  en: {
    wire:["Request","Field mask","Fields and metadata"], apply:["Editor opens","Author saves","Stale save fails"],
    projections:["Before publishing","Just published","After processing"],mvcc:["Earlier version","New version","Earlier snapshot"],
    transaction:["Prepare shard A","Prepare shard B","Commit both"],journal:["Applied","Committed","Replay at restart"],
    btree:["Key range","Key in leaf","File and offset"],compaction:["Old file","Move the live entry","Redirect the index"],lru:["Read 042, 057","Read 042 again","Add 068"]
  },
  es: {
    wire:["Solicitud","Máscara de campos","Campos y metadatos"],apply:["Se abre la entrada","El autor guarda","Falla el guardado antiguo"],
    projections:["Antes de publicar","Recién publicada","Tras el recuento"],mvcc:["Versión anterior","Versión nueva","Instantánea anterior"],
    transaction:["Preparar fragmento A","Preparar fragmento B","Confirmar ambos"],journal:["Aplicados","Confirmados","Reproducir al reiniciar"],
    btree:["Rango de claves","Clave en la hoja","Archivo y posición"],compaction:["Archivo antiguo","Mover el registro vigente","Actualizar el índice"],lru:["Leer 042 y 057","Volver a leer 042","Añadir 068"]
  },
  ko: {
    wire:["글 지정","필드 마스크","받은 필드와 메타데이터"],apply:["편집자가 열기","글쓴이가 저장","이전 시각으로 저장 실패"],
    projections:["공개 전","공개 직후","집계가 끝난 뒤"],mvcc:["이전 버전","새 버전","이전 시점의 스냅샷"],
    transaction:["샤드 A 준비","샤드 B 준비","두 변경 모두 확정"],journal:["반영 완료","확정 완료","재시작 시 재생"],
    btree:["키 범위","잎의 키","파일과 위치"],compaction:["이전 파일","유효한 기록 이동","색인의 위치 갱신"],lru:["042, 057 읽기","042 다시 읽기","068 추가"]
  },
  "zh-Hans":{
    wire:["指定文章","字段掩码","返回的字段与元数据"],apply:["编辑打开文章","作者保存","用旧时间保存失败"],
    projections:["发布前","刚发布","统计更新后"],mvcc:["旧版本","新版本","修改前的快照"],
    transaction:["分片 A 准备","分片 B 准备","两项一起提交"],journal:["已写入","已提交","重启时重放"],
    btree:["键的范围","叶节点中的键","文件与偏移量"],compaction:["旧文件","移走有效记录","更新索引指向"],lru:["读取 042、057","再读 042","加入 068"]
  },
  "zh-Hant":{
    wire:["指定文章","欄位遮罩","傳回的欄位與中繼資料"],apply:["編輯開啟文章","作者儲存","用舊時間儲存失敗"],
    projections:["發布前","剛發布","統計更新後"],mvcc:["舊版本","新版本","修改前的快照"],
    transaction:["分片 A 準備","分片 B 準備","兩項一起提交"],journal:["已寫入","已提交","重新啟動時重播"],
    btree:["鍵的範圍","葉節點中的鍵","檔案與位移量"],compaction:["舊檔案","移動有效記錄","更新索引指向"],lru:["讀取 042、057","再讀 042","加入 068"]
  }
};
function example(id) {
  const values = {
    wire:["Get · 042","title",`${t.posts[2]} + ID + time`],
    apply:["09:00","09:03","09:00 ≠ 09:03"],
    projections:["Count → 12","Count → 12","Count → 13"],
    mvcc:[t.posts[2],t.posts[5],t.posts[2]],
    transaction:["042 · 05 → 06",`${t.aki} · 05 → 06`,"A + B ✓"],
    journal:["Tarp ≤ 100","Raft ≤ 105","101 … 105"],
    btree:["040 – 049","042","F3 + 128 B"],
    compaction:["F1 · 042, 057","057 · F1 → F2","057 → F2"],
    lru:["042 · 057","057 · 042","042 · 068"]
  };
  const labels=examples[current][id];
  if(!labels||!values[id]) return "";
  return `<ol class="sequence">${labels.map((label,i)=>`<li><small>${label}</small><b>${values[id][i]}</b></li>`).join("")}</ol>`;
}
