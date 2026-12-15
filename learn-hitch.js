window.lessons.push(
  {
    "id": "mvcc",
    "layer": 1,
    "term": "MVCC",
    "source": "https://github.com/anaregdesign/hitch/blob/v0.16.0/docs/design/snapshot.md",
    "copy": {
      "ja": [
        "タスク一覧を読み込む途中で、名前が変わったら？",
        "タスク一覧（items）を開いた後、次のページにある 042 番の名前が「Atlas」から「Nova」に変わりました。最初の時点の名前を表示するには？",
        "MVCC（多版同時実行制御）は、更新前のデータも読める仕組みです。Hitch は各版とその確定時刻を保存します。Hitch SDK で一覧を開くときに読み取る時点を固定すると、次のページでも「Atlas」と表示されます。",
        "このように時点を固定したデータを「スナップショット」と呼びます。有効期間は最長60秒です。Flashlight の通常の一覧では、次のページに新しい名前が出ることがあります。"
      ],
      "en": [
        "What if a task is renamed while the list loads?",
        "You open the items task list. Before you reach task 042 on the next page, someone renames it from Atlas to Nova. Can you still see the original name?",
        "MVCC (multiversion concurrency control) lets readers see earlier versions. Hitch keeps each version with its commit time. Open a snapshot in the Hitch SDK to fix the time for all pages. You’ll still see Atlas.",
        "The snapshot lasts up to 60 seconds. With regular Flashlight pagination, a later page can reflect newer edits."
      ],
      "es": [
        "¿Qué pasa si cambia el nombre de una tarea mientras se carga la lista?",
        "Abres la lista de tareas items. Antes de llegar a la tarea 042 en la página siguiente, alguien le cambia el nombre de Atlas a Nova. ¿Puedes ver el nombre original?",
        "Con MVCC (control de concurrencia multiversión) puedes leer versiones anteriores. Hitch guarda cada versión con su hora de confirmación. Al abrir una instantánea en el SDK de Hitch, fijas el mismo momento para todas las páginas. Seguirás viendo Atlas.",
        "La instantánea dura hasta 60 segundos. Con la paginación habitual de Flashlight, las páginas siguientes pueden reflejar cambios más recientes."
      ],
      "ko": [
        "작업 목록을 불러오는 도중에 이름이 바뀌면요?",
        "작업 목록(items)을 열었어요. 다음 페이지의 042번 작업 이름이 Atlas에서 Nova로 바뀌었어요. 처음 열었을 때의 이름을 볼 수 있을까요?",
        "MVCC(다중 버전 동시성 제어)는 변경 전의 데이터도 읽을 수 있게 해요. Hitch는 각 버전과 확정 시각을 보관해요. Hitch SDK로 스냅샷을 열면 모든 페이지를 같은 시점 기준으로 읽어서 Atlas가 보여요.",
        "이 스냅샷은 최대 60초간 유효해요. Flashlight에서 일반적인 방식으로 목록을 조회하면 다음 페이지에 새 변경이 반영될 수 있어요."
      ],
      "zh-Hans": [
        "读取列表时，任务改名了怎么办？",
        "打开任务列表 items 后，下一页的 042 号任务从 Atlas 改名为 Nova。还能看到打开列表时的名称吗？",
        "MVCC（多版本并发控制）让你能读到旧版本。Hitch 保存各个版本和各自的提交时间。在 Hitch SDK 中打开快照，各页就按同一时刻读取。下一页仍会显示 Atlas。",
        "这份快照最长有效 60 秒。使用 Flashlight 的普通分页查询时，后面的页面可能会显示之后的修改。"
      ],
      "zh-Hant": [
        "讀取清單時，任務改名了怎麼辦？",
        "開啟任務清單 items 後，下一頁的 042 號任務從 Atlas 改名為 Nova。還能看到開啟清單時的名稱嗎？",
        "MVCC（多版本並行控制）讓你能讀到舊版本。Hitch 儲存各個版本和各自的提交時間。在 Hitch SDK 中開啟快照，各頁就會以同一時間點為準。下一頁仍會顯示 Atlas。",
        "這份快照最長有效 60 秒。使用 Flashlight 的一般分頁查詢時，後面的頁面可能會顯示後來的修改。"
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
        "タスクの期限を変えたら、検索結果も同時に変わる？",
        "アキさんのタスク 042 の期限を5月3日から6月3日に変えます。担当者と期限で探す索引も更新しないと、5月の検索結果に残ります。",
        "Hitch はキーの範囲ごとにデータを分けます。この単位がシャードです。ここでは A にタスク、B に同期索引があります。Flashlight は両方の変更を1つのトランザクションにまとめます。まず A と B が変更案を記録します。両方の準備が整うと、代表のキーを持つ側が全体の確定を記録します。これが二相コミット（2PC）です。",
        "もう一方が作業中でも、読み出すときにその決定を確認できます。すべてのキーが同じシャードにあれば、Hitch SDK は一相コミット（1PC）でまとめて確定できます。"
      ],
      "en": [
        "Can a task’s due date and its search index change together?",
        "Aki’s task 042 moves from May 3 to June 3. The index used to search by owner and due date must change too, or the task will still appear in May.",
        "Hitch splits data into key ranges called shards. A holds the task, B its synchronous index. Flashlight requests one transaction for both. In two-phase commit (2PC), both shards first record their proposed changes. Once both are ready, the shard with the primary key records one decision for both.",
        "Reads can check that decision while the other shard finishes. If one shard holds all the keys, the Hitch SDK can commit in one phase (1PC)."
      ],
      "es": [
        "¿Se pueden actualizar a la vez la fecha de vencimiento de una tarea y el índice de búsqueda?",
        "La tarea 042 de Aki pasa del 3 de mayo al 3 de junio. El índice por responsable y fecha también tiene que cambiar para que la tarea deje de aparecer en mayo.",
        "Hitch divide los datos por rangos de claves llamados fragmentos. A guarda la tarea y B el índice síncrono. Flashlight pide una sola transacción. En la confirmación en dos fases (2PC), ambos anotan sus cambios provisionales. Cuando están listos, el fragmento con la clave principal registra la decisión para los dos.",
        "Las lecturas pueden consultar la decisión mientras el otro fragmento termina. Si todas las claves están en un solo fragmento, el SDK de Hitch puede confirmar en una fase (1PC)."
      ],
      "ko": [
        "작업 기한과 검색 색인을 동시에 바꿀 수 있나요?",
        "아키의 042번 작업 기한을 5월 3일에서 6월 3일로 바꿔요. 담당자와 기한으로 찾는 색인도 갱신해야 5월 검색 결과에서 사라져요.",
        "Hitch는 키 범위에 따라 데이터를 샤드로 나눠요. A에는 작업이, B에는 동기 색인이 있어요. Flashlight가 두 변경을 하나로 묶으면 두 샤드가 먼저 변경할 내용을 기록해요. 둘 다 준비되면 대표 키를 맡은 샤드가 전체의 결정을 기록해요. 이를 2단계 커밋(2PC)이라고 해요.",
        "다른 샤드가 작업 중이어도 읽을 때 이 결정을 확인할 수 있어요. 모든 키가 한 샤드에 있으면 Hitch SDK가 한 단계로 확정해요(1PC)."
      ],
      "zh-Hans": [
        "修改任务截止日期时，搜索索引能一起更新吗？",
        "小秋负责的 042 号任务从 5 月 3 日延期到 6 月 3 日。如果不更新按负责人和截止日期查询的索引，五月的搜索结果里仍会有它。",
        "Hitch 按键的范围划分数据，每块叫一个分片。A 保存任务，B 保存同步索引。Flashlight 把两处修改合成一笔事务。两个分片先记下拟做的修改。双方就绪后，持有主键的分片记录整笔事务的决定。这叫两阶段提交（2PC）。",
        "另一分片还在处理时，读取操作也能查到这个决定。如果所有键都在一个分片，Hitch SDK 可以用一阶段提交（1PC）。"
      ],
      "zh-Hant": [
        "修改任務截止日期時，搜尋索引能一起更新嗎？",
        "小秋負責的 042 號任務從 5 月 3 日延期到 6 月 3 日。如果沒有更新依負責人和截止日期查詢的索引，五月的搜尋結果裡仍會有它。",
        "Hitch 依鍵的範圍劃分資料，每一塊叫做分片。A 儲存任務，B 儲存同步索引。Flashlight 把兩處修改合成一筆交易。兩個分片先記下預計的修改。雙方就緒後，持有主鍵的分片記錄整筆交易的決定。這叫兩階段提交（2PC）。",
        "另一個分片還在處理時，讀取操作也能查到這個決定。如果所有鍵都在同一個分片，Hitch SDK 可以用一階段提交（1PC）。"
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
        "保存直後に停電しても、変更が残るのはなぜ？",
        "タスク一覧（items）の 042 番を「Atlas」から「Nova」に改名しました。保存直後、停電で Hitch のサーバー（Store）が1台停止しました。Tarp が管理するファイルにはまだ「Atlas」とあります。",
        "WAL（Write-Ahead Log）は、データを更新する前に変更内容を順番にディスクに残す記録です。Hitch では Raft Journal がこの役割を担います。今回は同じデータを持つサーバー群（Raft グループ）1組で処理します。過半数が記録し、変更が確定してメモリにも反映されれば、Hitch は Tarp のファイル更新を待たずに成功を返せます。",
        "1台に記録があっても確定したとは限りません。再起動時に Tarp が100番まで反映済みで、Raft が105番まで確定済みなら、Hitch は101〜105番だけを順に反映して「Nova」を復元します。未確定の106番は使いません。"
      ],
      "en": [
        "Why does a saved change survive a power cut?",
        "You rename task 042 in the items list from Atlas to Nova. Just after the save succeeds, one Hitch server (Store) loses power. Its Tarp files still say Atlas.",
        "A Write-Ahead Log (WAL) records changes on disk in order before data files are updated. Hitch uses its Raft Journal for this. Here one Raft group handles the change. A majority of servers logs it, Raft commits it and Hitch applies it in memory. Hitch can then confirm the save before Tarp updates its files.",
        "A log entry alone does not prove a commit. On restart, Tarp has applied entries through 100 and Raft has committed through 105. Hitch replays 101 through 105 to recover Nova. It skips uncommitted entry 106."
      ],
      "es": [
        "¿Cómo se recupera un cambio tras un corte de luz?",
        "Cambias el nombre de la tarea 042 de la lista items de Atlas a Nova. Tras confirmarse el cambio, un servidor de Hitch (Store) pierde la corriente. Sus archivos de Tarp aún dicen Atlas.",
        "Un WAL (Write-Ahead Log) anota los cambios en disco en orden antes de actualizar los datos. Hitch usa el Raft Journal para ello. Aquí interviene un solo grupo Raft. La mayoría de los servidores registra el cambio, Raft lo confirma y Hitch lo aplica en memoria. Hitch ya puede informar del éxito sin esperar a Tarp.",
        "Una anotación por sí sola no prueba que el cambio se haya confirmado. Al reiniciar, Tarp ya refleja los cambios hasta el 100 y Raft ha confirmado hasta el 105. Hitch aplica del 101 al 105 para recuperar Nova. Omite el 106, aún sin confirmar."
      ],
      "ko": [
        "저장 직후에 전원이 꺼져도 문서가 남는 이유는 뭘까요?",
        "작업 목록(items)에서 042번 작업의 이름을 Atlas에서 Nova로 바꿨어요. 저장 직후 Hitch 서버(Store) 한 대의 전원이 꺼졌어요. Tarp 파일에는 아직 Atlas라고 적혀 있어요.",
        "WAL(Write-Ahead Log)은 데이터 파일을 바꾸기 전에 변경 내용을 디스크에 순서대로 기록하는 로그예요. Hitch의 Raft Journal이 이 역할을 해요. 여기서는 한 서버 그룹(Raft 그룹)이 처리해요. 과반수가 기록하고 Raft가 확정한 변경을 메모리에 반영하면 Hitch는 Tarp의 파일 갱신을 기다리지 않고 성공을 알릴 수 있어요.",
        "기록만으로는 확정을 알 수 없어요. 재시작할 때 Tarp에 100번까지 반영됐고 Raft는 105번까지 확정했어요. Hitch는 101~105번만 순서대로 적용해 Nova를 복구해요. 미확정 상태인 106번은 적용하지 않아요."
      ],
      "zh-Hans": [
        "刚保存就断电，文档为什么还在？",
        "任务列表 items 中的 042 号任务从 Atlas 改名为 Nova。刚显示保存成功，一台 Hitch 服务器（Store）就断电了。它的 Tarp 文件里仍是 Atlas。",
        "预写日志（WAL，Write-Ahead Log）在更新数据文件前，先将修改按顺序记到磁盘上。Hitch 的 Raft Journal 就是这样的日志。这里由一组服务器（Raft 组）处理。过半数的服务器记录修改，Raft 提交并在内存中生效后，Hitch 就能回复成功，Tarp 可以稍后更新文件。",
        "有日志不代表已提交。重启时，Tarp 已应用到第 100 条，Raft 已提交到第 105 条。Hitch 按顺序重放第 101 至 105 条，恢复名称 Nova。第 106 条还没提交，暂不应用。"
      ],
      "zh-Hant": [
        "剛儲存就斷電，文件為什麼還在？",
        "任務清單 items 中的 042 號任務從 Atlas 改名為 Nova。剛顯示儲存成功，一台 Hitch 伺服器（Store）就斷電了。它的 Tarp 檔案裡仍是 Atlas。",
        "預寫日誌（WAL，Write-Ahead Log）在更新資料檔前，先將變更依序記到磁碟上。Hitch 的 Raft Journal 就是這樣的日誌。這裡由一組伺服器（Raft 群組）處理。過半數的伺服器記錄變更，Raft 提交並在記憶體中生效後，Hitch 就能回覆成功，Tarp 可以稍後更新檔案。",
        "有日誌紀錄不代表已提交。重新啟動時，Tarp 已套用到第 100 筆，Raft 已提交到第 105 筆。Hitch 依序重播第 101 至 105 筆，還原名稱 Nova。第 106 筆還沒提交，暫不套用。"
      ]
    }
  }
);
