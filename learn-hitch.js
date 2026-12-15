window.lessons.push(
  {
    "id": "mvcc",
    "layer": 1,
    "term": "MVCC",
    "source": "https://github.com/anaregdesign/hitch/blob/v0.16.0/docs/design/snapshot.md",
    "copy": {
      "ja": [
        "一覧を読み込む途中で、ドキュメントが変わったら？",
        "アプリケーションが一覧を読み込む途中で、items/042 の名前が「Atlas」から「Nova」に変わりました。読み始めた時点の一覧を作るには、どちらの名前を表示すればよいでしょう？",
        "Hitch は同じキーに対し、確定時刻の異なる複数の版を保ちます。これが多版同時実行制御（MVCC）です。変更前に Hitch SDK でスナップショットを開いておくと、後のページでも「Atlas」を読めます。",
        "このスナップショットの有効期間は最長60秒です。Flashlight の通常の一覧取得では、次のページに新しい変更が反映されることがあります。"
      ],
      "en": [
        "What if a document changes halfway through a list?",
        "As the application loads a list page by page, the name of items/042 changes from Atlas to Nova. Which name belongs in a list as it stood when you started?",
        "Hitch keeps versions of a value under the same key, each with a commit timestamp. This is multiversion concurrency control (MVCC). Open a snapshot in the Hitch SDK before the edit and later pages in that snapshot still show Atlas.",
        "The snapshot lasts up to 60 seconds. With regular Flashlight pagination, a later page can reflect newer edits."
      ],
      "es": [
        "¿Y si cambia un documento a mitad de la lista?",
        "Mientras la aplicación carga la lista por páginas, el nombre de items/042 cambia de Atlas a Nova. ¿Qué nombre corresponde a la lista tal como estaba al empezar?",
        "Hitch conserva varias versiones del valor de una clave y registra cuándo se confirmó cada una. Es el control de concurrencia multiversión (MVCC). Si abres una instantánea con el SDK de Hitch antes del cambio, sus páginas siguientes aún muestran Atlas.",
        "La instantánea dura hasta 60 segundos. Con la paginación habitual de Flashlight, las páginas siguientes pueden reflejar cambios más recientes."
      ],
      "ko": [
        "목록을 읽는 도중에 문서가 바뀌면요?",
        "앱이 문서 목록을 한 페이지씩 가져오는 사이에 items/042의 이름이 Atlas에서 Nova로 바뀌었어요. 처음 읽기 시작한 시점의 목록에는 어떤 이름을 넣어야 할까요?",
        "Hitch는 같은 키에 여러 버전의 값을 보관하고 각각의 변경이 확정된 시각을 기록해요. 이를 다중 버전 동시성 제어(MVCC)라고 해요. 수정 전에 Hitch SDK로 스냅샷을 열어 두면 그 스냅샷의 다음 페이지에서도 Atlas를 읽을 수 있어요.",
        "이 스냅샷은 최대 60초간 유효해요. Flashlight에서 일반적인 방식으로 목록을 조회하면 다음 페이지에 새 변경이 반영될 수 있어요."
      ],
      "zh-Hans": [
        "列表读到一半，文档改了怎么办？",
        "应用正在逐页读取文档列表，items/042 的名称从 Atlas 改成了 Nova。要还原开始读取时的列表，该显示哪个名称？",
        "Hitch 为同一个键保留多个版本的值，并记录各版本的提交时间。这叫多版本并发控制（MVCC）。如果在修改前用 Hitch SDK 打开快照，之后通过这份快照翻页，看到的仍然是 Atlas。",
        "这份快照最长有效 60 秒。使用 Flashlight 的普通分页查询时，后面的页面可能会显示之后的修改。"
      ],
      "zh-Hant": [
        "清單讀到一半，文件改了怎麼辦？",
        "應用程式正在逐頁讀取文件清單，items/042 的名稱從 Atlas 改成了 Nova。要還原開始讀取時的清單，該顯示哪個名稱？",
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
        "ドキュメントと索引が別のシャードにあっても、一緒に更新できる？",
        "アキさんが担当する items/042 の日付を5月から6月に変更します。ドキュメントを更新しても、担当者別の索引に古い日付が残ると、5月の一覧に出続けてしまいます。",
        "Flashlight は両方の変更を1件にまとめます。Hitch SDK はまず各シャードに変更案を記録させます。すべての準備が整うと、代表のキーを持つシャードで全体の確定を記録します。これが二相コミット（2PC）です。",
        "ほかのシャードで後処理が残っていても、読むときにその決定を確認できます。1つのシャードに収まる場合は一相コミット（1PC）で済みます。"
      ],
      "en": [
        "Can a document and its index change together across shards?",
        "Change the date of Aki’s document items/042 from May to June. If the index by owner and date keeps the old date, the application will still find the document in May.",
        "Flashlight groups the edits into one transaction. When it spans shards, the Hitch SDK first asks every participating shard to record its proposed changes. Once all are ready, the shard holding the primary key records a decision for the whole transaction. This is two-phase commit (2PC).",
        "Reads can check that single decision while other shards finish their work. If one shard holds all the keys, one-phase commit (1PC) is enough."
      ],
      "es": [
        "¿Se pueden actualizar juntos el documento y el índice en distintos fragmentos?",
        "El documento items/042 está a cargo de Aki. Cambiamos su fecha de mayo a junio. Si el índice por responsable y fecha conserva el valor anterior, el documento seguirá en la lista de mayo.",
        "Flashlight agrupa los cambios en una transacción. Si abarca varios fragmentos, el SDK de Hitch pide a cada uno que registre sus cambios provisionales. Cuando todos están listos, el fragmento que contiene la clave principal registra la decisión para el conjunto. Es la confirmación en dos fases (2PC).",
        "Mientras los demás fragmentos terminan, las lecturas pueden consultar esa decisión. Si todas las claves están en un solo fragmento, basta una fase (1PC)."
      ],
      "ko": [
        "문서와 색인이 다른 샤드에 있어도 함께 고칠 수 있나요?",
        "아키가 담당하는 items/042의 날짜를 5월에서 6월로 바꿔요. 담당자별 색인에 예전 날짜가 남으면 이 문서가 계속 5월 목록에 나타나요.",
        "Flashlight는 두 변경을 하나의 트랜잭션으로 묶어요. 여러 샤드에 걸치면 Hitch SDK가 먼저 각 샤드에 변경할 내용을 임시로 기록하게 해요. 모두 준비되면 대표 키를 맡은 샤드가 전체의 결정을 기록해요. 이를 2단계 커밋(2PC)이라고 해요.",
        "다른 샤드가 뒷정리를 하는 동안에도 읽을 때 이 결정을 확인할 수 있어요. 모든 키가 한 샤드에 있으면 1단계 커밋(1PC)으로 충분해요."
      ],
      "zh-Hans": [
        "文档和索引在不同分片，也能一起修改吗？",
        "把小秋负责的文档 items/042 的日期从 5 月改到 6 月。如果按负责人和日期排列的索引还保留旧日期，应用仍会在 5 月的列表里找到它。",
        "Flashlight 把两处修改合成一笔事务。涉及多个分片时，Hitch SDK 先让每个相关分片记下拟做的修改。等大家都准备好，负责这笔事务主键的分片再记录整笔事务的决定。这叫两阶段提交（2PC）。",
        "其他分片还在收尾时，读取操作也能查到这份统一的决定。如果所有键都在同一个分片，一阶段提交（1PC）就够了。"
      ],
      "zh-Hant": [
        "文件和索引在不同分片，也能一起修改嗎？",
        "把小秋負責的文件 items/042 的日期從 5 月改到 6 月。如果依負責人和日期排列的索引還保留舊日期，應用程式仍會在 5 月的清單裡找到它。",
        "Flashlight 把兩處修改合成一筆交易。涉及多個分片時，Hitch SDK 先讓每個相關分片記下預計要做的修改。等大家都準備好，負責這筆交易主鍵的分片再記錄整筆交易的決定。這叫兩階段提交（2PC）。",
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
        "アプリが items/042 の名前を Atlas から Nova に変更し、保存完了の応答を受け取りました。直後に1台の Store の電源が落ちました。その Store の Tarp に残っている名前はまだ Atlas です。どうすれば Nova に戻せるでしょうか？",
        "データを書き換える前に、何を変えるかを順番にディスクに記録しておくのが WAL（Write-Ahead Log）です。Hitch では Raft Journal がこの役割を担います。1つの Raft グループで完結する変更なら、過半数が記録して変更が確定し、メモリにも反映されると、Tarp のファイルへの反映を待たずに成功を返せます。",
        "1台の記録だけでは、変更が確定したかどうかはわかりません。再起動時に、Tarp には100番まで反映済みで、Raft では105番まで確定していたとします。Hitch は101〜105番だけを順に反映して Nova を復元します。106番が記録されていても、未確定の間は反映しません。"
      ],
      "en": [
        "Why does a document survive a power cut right after saving?",
        "The app renames items/042 from Atlas to Nova. Just after the app receives confirmation, one Store loses power. Its Tarp files still say Atlas. How can the Store recover Nova?",
        "A Write-Ahead Log (WAL) records proposed changes on disk in order before the database updates the stored data. Hitch uses its Raft Journal for this. For a change within one Raft group, Hitch can report success once a majority has recorded the change, it has committed and it has been applied in memory. Tarp can finish updating the data files later.",
        "An entry in one Store’s journal alone cannot prove a change was committed. Suppose that on restart Tarp reflects changes through 100 and Raft has committed through 105. Hitch replays just entries 101 through 105 in sequence to recover Nova. Even if entry 106 is in the journal, Hitch must verify that Raft committed it before applying it."
      ],
      "es": [
        "¿Cómo sobrevive un documento a un corte de luz justo después de guardarlo?",
        "La aplicación cambia el nombre de items/042 de Atlas a Nova. Justo después de recibir la confirmación, un Store se queda sin corriente. En sus archivos de Tarp aún figura Atlas. ¿Cómo puede recuperar Nova?",
        "Un registro de escritura anticipada (WAL, Write-Ahead Log) anota en disco los cambios propuestos, en orden, antes de actualizar los datos. En Hitch, el Raft Journal cumple esta función. Si el cambio afecta a un solo grupo Raft, Hitch puede responder con éxito una vez que la mayoría lo haya registrado en disco, se haya confirmado y se haya aplicado en memoria. Tarp puede terminar de actualizar los archivos después.",
        "Que un cambio figure en el registro de un Store no demuestra que se haya confirmado. Al reiniciar, Hitch comprueba hasta dónde llegó Tarp y qué cambios confirmó Raft. Si Tarp refleja los cambios hasta el 100 y Raft confirmó hasta el 105, Hitch aplica en orden solo del 101 al 105 para recuperar Nova. Aunque figure el 106, Hitch espera a que se confirme para aplicarlo."
      ],
      "ko": [
        "저장 직후에 전원이 꺼져도 문서가 남는 이유는 뭘까요?",
        "앱이 items/042의 이름을 Atlas에서 Nova로 바꿨어요. 저장 완료 응답을 받은 직후 Store 한 대의 전원이 꺼졌어요. 이 Store의 Tarp 파일에는 아직 Atlas라고 적혀 있어요. Nova를 어떻게 복구할 수 있을까요?",
        "WAL(Write-Ahead Log)은 저장된 데이터를 바꾸기 전에 어떤 내용을 바꿀지 디스크에 순서대로 기록해 두는 로그예요. Hitch에서는 Raft Journal이 이 역할을 해요. 한 Raft 그룹 안에서 끝나는 변경은 과반수가 디스크에 기록해 확정되고 메모리에도 반영되면 Tarp가 파일을 갱신하기 전에 성공을 알릴 수 있어요.",
        "Store 한 대의 저널에 기록이 있다는 사실만으로는 변경이 확정됐는지 알 수 없어요. 다시 시작할 때 Tarp에 100번까지 반영됐고 Raft가 105번까지 확정했다고 해 볼게요. Hitch는 101번부터 105번까지만 순서대로 적용해 Nova를 복구해요. 106번이 기록돼 있어도 확정되기 전에는 적용하지 않아요."
      ],
      "zh-Hans": [
        "刚保存就断电，文档为什么还在？",
        "应用把 items/042 的名称从 Atlas 改成了 Nova。刚收到保存成功的回复，一台 Store 就断电了。这台 Store 的 Tarp 文件里仍然是 Atlas。怎样才能恢复成 Nova？",
        "预写日志（WAL，Write-Ahead Log）会在更新已存储的数据之前，把打算做的修改按顺序记到磁盘上。在 Hitch 中，Raft Journal 承担这项工作。如果只涉及一个 Raft 组，过半数的服务器将修改写入磁盘，修改已提交并在内存中生效，Hitch 就可以回复保存成功。Tarp 可以稍后完成数据文件的更新。",
        "一台 Store 的日志中有记录，并不能证明这条修改已经提交。重启时，Hitch 会检查 Tarp 已经应用到哪一条，以及 Raft 已经确认提交到哪一条。如果 Tarp 已应用到第 100 条，Raft 已提交到第 105 条，Hitch 就按顺序重放第 101 至 105 条，恢复名称 Nova。即使日志中还有第 106 条，也要等确认提交后才会应用。"
      ],
      "zh-Hant": [
        "剛儲存就斷電，文件為什麼還在？",
        "應用程式把 items/042 的名稱從 Atlas 改成了 Nova。剛收到儲存成功的回覆，一台 Store 就斷電了。這台 Store 的 Tarp 檔案裡仍然是 Atlas。怎麼才能還原成 Nova？",
        "預寫日誌（WAL，Write-Ahead Log）會在更新已儲存的資料之前，先把預計進行的變更依序記錄到磁碟上。在 Hitch 中，Raft Journal 負責這項工作。如果只涉及一個 Raft 群組，過半數的伺服器將變更寫入磁碟，變更已提交並在記憶體中生效，Hitch 就可以回覆儲存成功。Tarp 可以稍後完成資料檔的更新。",
        "一台 Store 的日誌裡有紀錄，並不能證明這筆變更已經提交。重新啟動時，Hitch 會檢查 Tarp 已套用到哪一筆，以及 Raft 已確認提交到哪一筆。如果 Tarp 已套用到第 100 筆，Raft 已提交到第 105 筆，Hitch 就依序重播第 101 至 105 筆，將名稱還原為 Nova。即使日誌裡還有第 106 筆，也要等到確認提交後才會套用。"
      ]
    }
  }
);
