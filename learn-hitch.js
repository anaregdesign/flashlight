window.lessons.push(
  {
    "id": "mvcc",
    "layer": 1,
    "term": "MVCC",
    "source": "https://github.com/anaregdesign/hitch/blob/v0.16.0/docs/design/snapshot.md",
    "copy": {
      "ja": [
        "MVCC とは？",
        "MVCC（多版同時実行制御）は、更新中でも同じ時点のデータを読み続けられる仕組みです。Hitch は同じキーの複数の版を、それぞれの確定時刻と一緒に保存します。",
        "ある時点のデータを読み取る仕組みをスナップショットと呼びます。蔵書 001 の貸出前に開いたスナップショットでは、貸出後に読み直しても「貸出可能」と表示されます。",
        "Hitch SDK で開くスナップショットの有効期間は最長60秒です。Flashlight の通常の一覧取得はページ間で時点を固定しないため、次のページに変更が反映されることがあります。"
      ],
      "en": [
        "What is MVCC?",
        "Multiversion concurrency control (MVCC) lets readers keep a consistent view as data changes. Hitch stores multiple versions of each key’s value with their commit times.",
        "A snapshot fixes the time of a read. Open one while copy 001 is available. After checkout, reading that same snapshot still shows the earlier status.",
        "A snapshot opened through the Hitch SDK lasts up to 60 seconds. Ordinary Flashlight list requests do not share a snapshot across pages, so later pages can reflect newer changes."
      ],
      "es": [
        "¿Qué es MVCC?",
        "El control de concurrencia multiversión (MVCC) permite leer los datos de un mismo momento mientras se actualizan. Hitch guarda varias versiones del valor de cada clave con sus horas de confirmación.",
        "Una instantánea fija el momento de lectura. Si la abres cuando el ejemplar 001 está disponible y la consultas tras el préstamo, aún verás el estado anterior.",
        "Las instantáneas del SDK de Hitch duran hasta 60 segundos. Las páginas de una lista normal de Flashlight no comparten una instantánea. Las siguientes pueden mostrar cambios recientes."
      ],
      "ko": [
        "MVCC란 무엇일까요?",
        "MVCC(다중 버전 동시성 제어)는 데이터가 바뀌어도 같은 시점의 값을 계속 읽을 수 있게 해요. Hitch는 키마다 여러 버전의 값과 각각의 확정 시각을 보관해요.",
        "스냅샷은 읽을 시점을 고정해요. 001번 책을 빌려주기 전에 연 스냅샷을 대출 후에 다시 읽어도 대출 가능으로 나와요.",
        "Hitch SDK로 연 스냅샷은 최대 60초간 유효해요. Flashlight의 일반 목록 조회는 페이지 간에 스냅샷을 공유하지 않아 다음 페이지에 새 변경이 반영될 수 있어요."
      ],
      "zh-Hans": [
        "什么是 MVCC？",
        "多版本并发控制（MVCC）让你在数据更新时仍能读取同一时刻的数据。Hitch 为每个键保存多个版本的值和各自的提交时间。",
        "快照固定了读取的时间点。001 号书还可借时打开快照。借出后再读同一份快照，仍会看到之前的可借状态。",
        "通过 Hitch SDK 打开的快照最长有效 60 秒。Flashlight 的普通列表查询不跨页共享快照，后面的页面可能显示新的修改。"
      ],
      "zh-Hant": [
        "什麼是 MVCC？",
        "多版本並行控制（MVCC）讓你在資料更新時仍能讀取同一時間點的資料。Hitch 為每個鍵儲存多個版本的值和各自的提交時間。",
        "快照固定了讀取的時間點。在 001 號書還可借時開啟快照。借出後再讀同一份快照，仍會看到之前的可借狀態。",
        "透過 Hitch SDK 開啟的快照最長有效 60 秒。Flashlight 的一般清單查詢不會跨頁共用快照，後面的頁面可能顯示新的變更。"
      ]
    }
  },
  {
    "id": "transaction",
    "layer": 1,
    "term": "1PC · 2PC",
    "source": "https://github.com/anaregdesign/hitch/blob/v0.16.0/docs/design/atomic-commit.md",
    "copy": {
      "ja": [
        "1PC と 2PC の違いは？",
        "Hitch はキーの範囲ごとにデータを分けます。この単位がシャードです。複数の変更を一緒に確定する処理をトランザクションと呼びます。1つのシャードで済む場合、Hitch SDK は一段階で確定します（1PC）。",
        "図書館で蔵書番号 001 の本を貸し出します。蔵書の記録がシャード A に、検索用のインデックスがシャード B にある場合、両方が変更案を記録し、準備が整うと全体を確定します。これが二相コミット（2PC）です。",
        "2PC では、代表に選んだキーを持つシャードが全体の決定を記録します。ほかのシャードで処理が残っていても、Hitch は読み出すときにその決定を確認できます。"
      ],
      "en": [
        "How do one-phase and two-phase commit differ?",
        "Hitch divides keys into ranges called shards. A transaction makes several changes take effect together. If all keys are on one shard, the Hitch SDK can commit in one phase (1PC).",
        "For a checkout, Flashlight must update copy 001 on shard A and its synchronous search index on B. Both shards first record their proposed changes. Once both are ready, one decision commits both changes. This is two-phase commit (2PC).",
        "In 2PC, the shard holding the transaction’s primary key records the decision. Reads can check that decision while other shards finish their work."
      ],
      "es": [
        "¿En qué se diferencian 1PC y 2PC?",
        "Hitch divide las claves en rangos llamados fragmentos. Una transacción permite que varios cambios surtan efecto juntos. Si todas las claves están en un solo fragmento, el SDK de Hitch puede confirmar en una fase (1PC).",
        "Para prestar el ejemplar 001, Flashlight actualiza la ficha en A y su índice síncrono en B. Ambos anotan los cambios propuestos. Cuando los dos están listos, una sola decisión confirma ambos cambios. Es la confirmación en dos fases (2PC).",
        "En 2PC, el fragmento que guarda la clave principal de la transacción registra la decisión. Las lecturas pueden consultarla mientras los demás fragmentos terminan."
      ],
      "ko": [
        "1PC와 2PC는 어떻게 다를까요?",
        "Hitch는 키 범위에 따라 데이터를 샤드로 나눠요. 여러 변경을 한꺼번에 확정하는 단위가 트랜잭션이에요. 모든 키가 한 샤드에 있으면 Hitch SDK가 한 단계로 확정해요(1PC).",
        "001번을 대출할 때 Flashlight는 A의 도서 기록과 B의 동기 검색 색인을 함께 바꿔요. 두 샤드가 먼저 변경할 내용을 기록해요. 둘 다 준비되면 한 번의 결정으로 함께 확정해요. 이것이 2단계 커밋(2PC)이에요.",
        "2PC에서는 대표 키를 맡은 샤드가 트랜잭션 전체의 결정을 기록해요. 다른 샤드가 아직 처리 중이어도 데이터를 읽을 때 이 결정을 확인할 수 있어요."
      ],
      "zh-Hans": [
        "1PC 和 2PC 有什么区别？",
        "Hitch 按键的范围把数据分成多个分片。事务让多项修改一起生效。所有键都在同一个分片时，Hitch SDK 可以用一阶段提交（1PC）。",
        "借出 001 号书时，Flashlight 同时更新分片 A 的图书记录和 B 的同步索引。两个分片先记下拟做的修改。双方就绪后，再统一确认两处修改。这叫两阶段提交（2PC）。",
        "在 2PC 中，持有事务主键的分片记录最终决定。即使其他分片还在处理，读取时也能查到这个决定。"
      ],
      "zh-Hant": [
        "1PC 和 2PC 有什麼區別？",
        "Hitch 依鍵的範圍把資料分成多個分片。交易讓多項修改一起生效。所有鍵都在同一個分片時，Hitch SDK 可以用一階段提交（1PC）。",
        "借出 001 號書時，Flashlight 同時更新分片 A 的圖書紀錄和 B 的同步索引。兩個分片先記下預計的修改。雙方就緒後，再一起確認兩處修改。這叫兩階段提交（2PC）。",
        "在 2PC 中，持有交易主鍵的分片記錄最終決定。即使其他分片還在處理，讀取時也能查到這個決定。"
      ]
    }
  },
  {
    "id": "journal",
    "layer": 1,
    "term": "WAL · Raft Journal",
    "source": "https://github.com/anaregdesign/hitch/blob/v0.16.0/docs/design/journal.md#reopen-and-checkpoint",
    "copy": {
      "ja": [
        "WAL と Raft Journal による復旧",
        "WAL（Write-Ahead Log）は、データファイルを更新する前に変更内容を順番にディスクに残す仕組みです。Hitch は Raft Journal に記録した変更を使って、停電後にデータを復元できます。",
        "蔵書 001 の貸出直後に停電しました。Tarp のファイルには記録 100 の「貸出可能」まで反映されています。Hitch は確定済みの記録 101 を再生して「貸出中」に戻します。未確定の記録 102（返却）は反映しません。",
        "1台の記録だけでは確定とは限りません。複製を持つサーバー群（Raft グループ）が1組なら、過半数が記録し、変更が確定してメモリにも反映されると、Hitch は Tarp のファイル更新を待たずに成功を返せます。"
      ],
      "en": [
        "Recovery with a WAL and the Raft Journal",
        "A Write-Ahead Log (WAL) records changes on disk in order before the data files are updated. Hitch uses its Raft Journal as a WAL so it can recover after a power cut.",
        "Power fails after checkout of copy 001. Tarp’s files reflect entry 100 (available). Hitch replays committed entry 101 (checked out). It skips entry 102, a return that is still unconfirmed.",
        "A local entry alone does not prove a commit. For one group of replicas (a Raft group), a majority must record the change. Once committed and applied in memory, Hitch can report success before Tarp updates its files."
      ],
      "es": [
        "Recuperación con WAL y Raft Journal",
        "Un registro de escritura anticipada (WAL, Write-Ahead Log) anota los cambios en disco en orden antes de actualizar los datos. Hitch usa su Raft Journal como WAL para recuperarse tras un corte de luz.",
        "Tras prestar el ejemplar 001 se corta la luz. Los archivos de Tarp reflejan la entrada 100 (disponible). Hitch aplica la entrada confirmada 101 (prestado). Omite la devolución de la entrada 102, todavía sin confirmar.",
        "Un registro local no prueba que el cambio se haya confirmado. En un solo grupo de réplicas (grupo Raft), la mayoría debe registrarlo. Tras confirmarlo y aplicarlo en memoria, Hitch puede avisar del éxito sin esperar a que Tarp actualice los archivos."
      ],
      "ko": [
        "WAL과 Raft Journal을 이용한 복구",
        "WAL(Write-Ahead Log)은 데이터 파일을 갱신하기 전에 변경 내용을 디스크에 순서대로 기록해요. Hitch에서는 Raft Journal이 이 역할을 해서 정전 후에도 복구할 수 있어요.",
        "001번 책을 빌려준 직후 정전이 됐어요. Tarp 파일에는 100번 기록(대출 가능)까지 반영돼 있어요. Hitch는 확정된 101번을 다시 적용해 대출 중으로 복구해요. 아직 확정되지 않은 102번 반납은 적용하지 않아요.",
        "한 서버의 기록만으로는 확정 여부를 알 수 없어요. 복제본을 가진 서버 그룹(Raft 그룹) 하나가 처리할 때는 과반수가 기록해야 해요. 변경을 확정해 메모리에도 반영하면 Hitch는 Tarp의 파일 갱신 전에 성공을 알릴 수 있어요."
      ],
      "zh-Hans": [
        "借助 WAL 和 Raft Journal 恢复数据",
        "预写日志（WAL，Write-Ahead Log）会在更新数据文件前，先把修改依次写到磁盘上。Hitch 用 Raft Journal 保存这份日志，以便断电后恢复数据。",
        "001 号书借出后停电了。Tarp 文件中只记录到第 100 条（可借）。重启时，Hitch 重放已提交的第 101 条，恢复为已借出。第 102 条还书操作尚未提交，暂不应用。",
        "一台服务器的日志不能证明修改已经提交。只涉及一组副本（Raft 组）时，过半数的服务器必须记下修改。提交并在内存中生效后，Hitch 就能回复成功，Tarp 可以稍后更新文件。"
      ],
      "zh-Hant": [
        "透過 WAL 和 Raft Journal 還原資料",
        "預寫日誌（WAL，Write-Ahead Log）會在更新資料檔前，先把變更依序寫到磁碟上。Hitch 用 Raft Journal 保存這份日誌，以便斷電後還原資料。",
        "001 號書借出後停電了。Tarp 檔案只記錄到第 100 筆（可借）。重新啟動時，Hitch 重播已提交的第 101 筆，還原為已借出。第 102 筆還書操作尚未提交，暫不套用。",
        "一台伺服器的日誌不能證明變更已經提交。只涉及一組副本（Raft 群組）時，過半數的伺服器必須記下變更。提交並在記憶體中生效後，Hitch 就能回覆成功，Tarp 可以稍後更新檔案。"
      ]
    }
  }
);
