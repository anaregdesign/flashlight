window.lessons.push(
  {
    "id": "mvcc",
    "layer": 1,
    "term": "MVCC",
    "source": "https://github.com/anaregdesign/hitch/blob/v0.16.0/docs/design/snapshot.md",
    "copy": {
      "ja": [
        "タスク一覧を読み込む途中で、名前が変わったら？",
        "タスク一覧（items）を1ページずつ読み込んでいます。次のページにある ID が 042 のタスクの名前が、途中で「Atlas」から「Nova」に変わりました。最初のページを開いた時点の名前を表示するには、どうすればよいでしょうか？",
        "Hitch は同じキーのデータを複数の版に分け、それぞれが確定した時刻と一緒に保存します。これを多版同時実行制御（MVCC）と呼びます。Hitch SDK で読み始めた時点のデータを参照する「スナップショット」を開くと、次のページでも変更前の「Atlas」を読めます。",
        "このスナップショットの有効期間は最長60秒です。Flashlight の通常の一覧取得では、次のページに新しい変更が反映されることがあります。"
      ],
      "en": [
        "What if a task is renamed while the list loads?",
        "An app loads a task list called items one page at a time. Before it reaches task 042, someone changes the name from Atlas to Nova. How can the app show the name the task had when the first page opened?",
        "Hitch keeps versions of a value under the same key, each with a commit timestamp. This is multiversion concurrency control (MVCC). Open a snapshot in the Hitch SDK before the edit and later pages in that snapshot still show Atlas.",
        "The snapshot lasts up to 60 seconds. With regular Flashlight pagination, a later page can reflect newer edits."
      ],
      "es": [
        "¿Qué pasa si cambia el nombre de una tarea mientras se carga la lista?",
        "Una aplicación carga la lista de tareas items por páginas. Antes de llegar a la tarea 042, alguien le cambia el nombre de Atlas a Nova. ¿Cómo se muestra el nombre que tenía al abrir la primera página?",
        "Hitch conserva varias versiones del valor de una clave y registra cuándo se confirmó cada una. Es el control de concurrencia multiversión (MVCC). Si abres una instantánea con el SDK de Hitch antes del cambio, sus páginas siguientes aún muestran Atlas.",
        "La instantánea dura hasta 60 segundos. Con la paginación habitual de Flashlight, las páginas siguientes pueden reflejar cambios más recientes."
      ],
      "ko": [
        "작업 목록을 불러오는 도중에 이름이 바뀌면요?",
        "앱이 작업 목록(items)을 한 페이지씩 불러오고 있어요. 다음 페이지에 있는 042번 작업 이름이 Atlas에서 Nova로 바뀌었어요. 첫 페이지를 열었을 때의 이름을 어떻게 표시할 수 있을까요?",
        "Hitch는 같은 키에 여러 버전의 값을 보관하고 각각의 변경이 확정된 시각을 기록해요. 이를 다중 버전 동시성 제어(MVCC)라고 해요. 수정 전에 Hitch SDK로 스냅샷을 열어 두면 그 스냅샷의 다음 페이지에서도 Atlas를 읽을 수 있어요.",
        "이 스냅샷은 최대 60초간 유효해요. Flashlight에서 일반적인 방식으로 목록을 조회하면 다음 페이지에 새 변경이 반영될 수 있어요."
      ],
      "zh-Hans": [
        "读取列表时，任务改名了怎么办？",
        "应用正在逐页读取任务列表 items。还没读到 042 号任务，就有人把它的名称从 Atlas 改成了 Nova。怎样才能显示打开第一页时的任务名称？",
        "Hitch 为同一个键保留多个版本的值，并记录各版本的提交时间。这叫多版本并发控制（MVCC）。如果在修改前用 Hitch SDK 打开快照，之后通过这份快照翻页，看到的仍然是 Atlas。",
        "这份快照最长有效 60 秒。使用 Flashlight 的普通分页查询时，后面的页面可能会显示之后的修改。"
      ],
      "zh-Hant": [
        "讀取清單時，任務改名了怎麼辦？",
        "應用程式正在逐頁讀取任務清單 items。還沒讀到 042 號任務，就有人把它的名稱從 Atlas 改成了 Nova。怎樣才能顯示開啟第一頁時的任務名稱？",
        "Hitch 為同一個鍵保留多個版本的值，並記錄各版本的提交時間。這叫多版本並行控制（MVCC）。如果在修改前用 Hitch SDK 開啟快照，之後透過這份快照翻頁，看到的仍是 Atlas。",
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
        "アキさんが担当するタスク（ID 042）の期限を5月3日から6月3日に変更します。担当者と期限で探す索引に古い日付が残ると、5月の検索結果にこのタスクが出続けます。",
        "Hitch はデータをキーの範囲ごとに「シャード」に分けます。ここではタスクのドキュメントを A、同期索引を B に保存しています。Flashlight は両方の変更を1つのトランザクションにまとめます。Hitch SDK はまず A と B に変更案を記録させ、両方の準備が整うと、代表のキーを持つシャードに全体の確定を記録させます。これが二相コミット（2PC）です。",
        "一方のシャードがまだ処理中でも、Hitch は読み出すときにその決定を確認できます。変更するキーがすべて1つのシャードにあれば、一相コミット（1PC）で済みます。"
      ],
      "en": [
        "Can a task’s due date and its search index change together?",
        "Aki is responsible for task 042. Its due date moves from May 3 to June 3. If the index by owner and due date keeps the old date, the task will still appear when Aki searches for May tasks.",
        "Hitch divides data into key ranges called shards. Here, shard A holds the task document and shard B holds the synchronous index. Flashlight groups both edits into one transaction. The Hitch SDK asks each shard to record its proposed changes. Once both are ready, the shard holding the transaction’s primary key records the decision for both. This is two-phase commit (2PC).",
        "Reads can check that single decision while other shards finish their work. If one shard holds all the keys, one-phase commit (1PC) is enough."
      ],
      "es": [
        "¿Se pueden actualizar a la vez la fecha de vencimiento de una tarea y el índice de búsqueda?",
        "Aki es responsable de la tarea 042. Su fecha de vencimiento pasa del 3 de mayo al 3 de junio. Si el índice por responsable y fecha conserva la fecha anterior, Aki seguirá viendo la tarea al buscar las de mayo.",
        "Hitch divide los datos en rangos de claves llamados fragmentos. En este caso, A guarda el documento de la tarea y B el índice síncrono. Flashlight agrupa ambas modificaciones en una transacción. El SDK de Hitch pide a cada fragmento que anote sus cambios provisionales. Cuando ambos están listos, el que contiene la clave principal registra la decisión para los dos. Es la confirmación en dos fases (2PC).",
        "Mientras los demás fragmentos terminan, las lecturas pueden consultar esa decisión. Si todas las claves están en un solo fragmento, basta una fase (1PC)."
      ],
      "ko": [
        "작업 기한과 검색 색인을 동시에 바꿀 수 있나요?",
        "아키가 담당하는 042번 작업의 기한을 5월 3일에서 6월 3일로 바꿔요. 담당자와 기한으로 찾는 색인에 예전 날짜가 남으면 이 작업이 5월 검색 결과에 계속 나와요.",
        "Hitch는 키 범위에 따라 데이터를 샤드라는 단위로 나눠요. 이 예에서는 샤드 A에 작업 문서를, 샤드 B에 동기 색인을 저장해요. Flashlight는 두 변경을 하나의 트랜잭션으로 묶어요. Hitch SDK가 각 샤드에 변경할 내용을 미리 기록하게 해요. 두 샤드가 모두 준비되면 대표 키를 맡은 샤드가 전체의 결정을 기록해요. 이를 2단계 커밋(2PC)이라고 해요.",
        "다른 샤드가 뒷정리를 하는 동안에도 읽을 때 이 결정을 확인할 수 있어요. 모든 키가 한 샤드에 있으면 1단계 커밋(1PC)으로 충분해요."
      ],
      "zh-Hans": [
        "修改任务截止日期时，搜索索引能一起更新吗？",
        "小秋负责的 042 号任务的截止日期从 5 月 3 日改到了 6 月 3 日。如果按负责人和截止日期查询的索引还保留旧日期，小秋搜索 5 月的任务时仍会看到它。",
        "Hitch 按键的范围把数据分成多个分片。这里，分片 A 保存任务文档，分片 B 保存同步索引。Flashlight 把两处修改合成一笔事务。Hitch SDK 先让两个分片分别记下计划做的修改。等双方都准备好，持有事务主键的分片再记录整笔事务的决定。这叫两阶段提交（2PC）。",
        "其他分片还在收尾时，读取操作也能查到这份统一的决定。如果所有键都在同一个分片，一阶段提交（1PC）就够了。"
      ],
      "zh-Hant": [
        "修改任務截止日期時，搜尋索引能一起更新嗎？",
        "小秋負責的 042 號任務的截止日期從 5 月 3 日改到 6 月 3 日。如果依負責人和截止日期查詢的索引還保留舊日期，小秋搜尋 5 月的任務時仍會看到它。",
        "Hitch 依鍵的範圍把資料分成多個分片。這裡，分片 A 儲存任務文件，分片 B 儲存同步索引。Flashlight 把兩處修改合成一筆交易。Hitch SDK 先讓兩個分片分別記下預計要做的修改。等雙方都準備好，持有交易主鍵的分片再記錄整筆交易的決定。這叫兩階段提交（2PC）。",
        "其他分片還在收尾時，讀取操作也能查到這份共同的決定。如果所有鍵都在同一個分片，一階段提交（1PC）就夠了。"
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
        "保存直後に電源が落ちても、なぜドキュメントは残る？",
        "アプリでタスク一覧（items）の 042 番の名前を「Atlas」から「Nova」に変えました。保存完了と表示された直後に、データを保管する Hitch のサーバー（Store）が1台、停電で停止しました。そのサーバーでファイルを管理する Tarp には、まだ「Atlas」と記録されています。どうやって「Nova」を復元するのでしょうか？",
        "データを書き換える前に、何を変えるかを順番にディスクに記録しておくのが WAL（Write-Ahead Log）です。Hitch では Raft Journal がこの役割を担います。ここでは、同じデータのコピーを持つサーバーの集まり（Raft グループ）が1つだけ関わります。過半数が変更を記録し、変更が確定してメモリにも反映されると、Hitch は保存成功を返せます。Tarp はその後でデータファイルを更新できます。",
        "1台の記録だけでは、変更が確定したかどうかはわかりません。再起動時に、Tarp には100番まで反映済みで、Raft では105番まで確定していたとします。Hitch は101〜105番だけを順に反映して Nova を復元します。106番が記録されていても、未確定の間は反映しません。"
      ],
      "en": [
        "Why does a document survive a power cut right after saving?",
        "An app renames task 042 in the items list from Atlas to Nova. Just after the app confirms the save, one of Hitch’s storage servers, called a Store, loses power. The local files managed by Tarp still say Atlas. How can the Store recover Nova?",
        "A Write-Ahead Log (WAL) records proposed changes on disk in order before the database updates the stored data. Hitch uses its Raft Journal for this. For a change within one Raft group, Hitch can report success once a majority has recorded the change, it has committed and it has been applied in memory. Tarp can finish updating the data files later.",
        "An entry in one Store’s journal alone cannot prove a change was committed. Suppose that on restart Tarp reflects changes through 100 and Raft has committed through 105. Hitch replays just entries 101 through 105 in sequence to recover Nova. Even if entry 106 is in the journal, Hitch must verify that Raft committed it before applying it."
      ],
      "es": [
        "¿Cómo sobrevive un documento a un corte de luz justo después de guardarlo?",
        "Una aplicación cambia el nombre de la tarea 042 de la lista items de Atlas a Nova. Justo después de que la aplicación confirme el guardado, uno de los servidores de almacenamiento de Hitch (Store) pierde la corriente. En los archivos locales que gestiona Tarp aún figura Atlas. ¿Cómo se recupera Nova?",
        "Un registro de escritura anticipada (WAL, Write-Ahead Log) anota en disco los cambios propuestos, en orden, antes de actualizar los datos. En Hitch, el Raft Journal cumple esta función. Si el cambio afecta a un solo grupo Raft, Hitch puede responder con éxito una vez que la mayoría lo haya registrado en disco, se haya confirmado y se haya aplicado en memoria. Tarp puede terminar de actualizar los archivos después.",
        "Que un cambio figure en el registro de un Store no demuestra que se haya confirmado. Al reiniciar, Hitch comprueba hasta dónde llegó Tarp y qué cambios confirmó Raft. Si Tarp refleja los cambios hasta el 100 y Raft confirmó hasta el 105, Hitch aplica en orden solo del 101 al 105 para recuperar Nova. Aunque figure el 106, Hitch espera a que se confirme para aplicarlo."
      ],
      "ko": [
        "저장 직후에 전원이 꺼져도 문서가 남는 이유는 뭘까요?",
        "앱에서 작업 목록(items)의 042번 작업 이름을 Atlas에서 Nova로 바꿨어요. 저장 완료 메시지가 뜬 직후 Hitch의 저장 서버(Store) 한 대의 전원이 꺼졌어요. 이 서버에서 Tarp가 관리하는 파일에는 아직 Atlas라고 적혀 있어요. Nova를 어떻게 복구할 수 있을까요?",
        "WAL(Write-Ahead Log)은 저장된 데이터를 바꾸기 전에 어떤 내용을 바꿀지 디스크에 순서대로 기록해 두는 로그예요. Hitch에서는 Raft Journal이 이 역할을 해요. 한 Raft 그룹 안에서 끝나는 변경은 과반수가 디스크에 기록해 확정되고 메모리에도 반영되면 Tarp가 파일을 갱신하기 전에 성공을 알릴 수 있어요.",
        "Store 한 대의 저널에 기록이 있다는 사실만으로는 변경이 확정됐는지 알 수 없어요. 다시 시작할 때 Tarp에 100번까지 반영됐고 Raft가 105번까지 확정했다고 해 볼게요. Hitch는 101번부터 105번까지만 순서대로 적용해 Nova를 복구해요. 106번이 기록돼 있어도 확정되기 전에는 적용하지 않아요."
      ],
      "zh-Hans": [
        "刚保存就断电，文档为什么还在？",
        "应用把任务列表 items 中 042 号任务的名称从 Atlas 改成了 Nova。刚显示保存成功，Hitch 的一台存储服务器（Store）就断电了。这台服务器上由 Tarp 管理的文件里仍然是 Atlas。怎样才能恢复成 Nova？",
        "预写日志（WAL，Write-Ahead Log）会在更新已存储的数据之前，把打算做的修改按顺序记到磁盘上。在 Hitch 中，Raft Journal 承担这项工作。如果只涉及一个 Raft 组，过半数的服务器将修改写入磁盘，修改已提交并在内存中生效，Hitch 就可以回复保存成功。Tarp 可以稍后完成数据文件的更新。",
        "一台 Store 的日志中有记录，并不能证明这条修改已经提交。重启时，Hitch 会检查 Tarp 已经应用到哪一条，以及 Raft 已经确认提交到哪一条。如果 Tarp 已应用到第 100 条，Raft 已提交到第 105 条，Hitch 就按顺序重放第 101 至 105 条，恢复名称 Nova。即使日志中还有第 106 条，也要等确认提交后才会应用。"
      ],
      "zh-Hant": [
        "剛儲存就斷電，文件為什麼還在？",
        "應用程式把任務清單 items 中 042 號任務的名稱從 Atlas 改成了 Nova。剛顯示儲存成功，Hitch 的一台儲存伺服器（Store）就斷電了。這台伺服器上由 Tarp 管理的檔案裡仍然是 Atlas。怎麼才能還原成 Nova？",
        "預寫日誌（WAL，Write-Ahead Log）會在更新已儲存的資料之前，先把預計進行的變更依序記錄到磁碟上。在 Hitch 中，Raft Journal 負責這項工作。如果只涉及一個 Raft 群組，過半數的伺服器將變更寫入磁碟，變更已提交並在記憶體中生效，Hitch 就可以回覆儲存成功。Tarp 可以稍後完成資料檔的更新。",
        "一台 Store 的日誌裡有紀錄，並不能證明這筆變更已經提交。重新啟動時，Hitch 會檢查 Tarp 已套用到哪一筆，以及 Raft 已確認提交到哪一筆。如果 Tarp 已套用到第 100 筆，Raft 已提交到第 105 筆，Hitch 就依序重播第 101 至 105 筆，將名稱還原為 Nova。即使日誌裡還有第 106 筆，也要等到確認提交後才會套用。"
      ]
    }
  }
);
