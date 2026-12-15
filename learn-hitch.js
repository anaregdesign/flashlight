window.lessons.push(
  {
    "id": "mvcc",
    "layer": 1,
    "term": "MVCC",
    "source": "https://github.com/anaregdesign/hitch/blob/v0.16.0/docs/design/snapshot.md",
    "copy": {
      "ja": [
        "蔵書一覧を見ている途中で、本が貸し出されたら？",
        "蔵書一覧を開いたとき、001 番は貸出可能でした。その後、誰かが借りました。一覧を開いた時点の貸出状況をもう一度確認できるでしょうか？",
        "MVCC（多版同時実行制御）は、更新前のデータも読める仕組みです。Hitch は各版とその確定時刻を保存します。貸出前に Hitch SDK で読み取る時点を固定しておくと、その時点では 001 番が貸出可能だったとわかります。",
        "時点を固定したデータを「スナップショット」と呼びます。有効期間は最長60秒です。Flashlight で通常の一覧を読む場合は、ページごとに新しい変更が反映されることがあります。"
      ],
      "en": [
        "What if someone borrows a book while you browse?",
        "Copy 001 is available when you open the library catalog. Someone checks it out a moment later. Can you still see its status at the time you opened the catalog?",
        "MVCC (multiversion concurrency control) lets you read earlier versions. Hitch stores each version with its commit time. A snapshot opened in the Hitch SDK before checkout fixes the time of the read. It still shows 001 as available.",
        "The snapshot lasts up to 60 seconds. With regular Flashlight pagination, a later page can reflect newer edits."
      ],
      "es": [
        "¿Qué pasa si se presta un libro mientras consultas el catálogo?",
        "Al abrir el catálogo, el ejemplar 001 está disponible. Poco después, alguien se lo lleva en préstamo. ¿Puedes volver a ver su estado al abrir el catálogo?",
        "Con MVCC (control de concurrencia multiversión) puedes leer versiones anteriores. Hitch guarda cada versión con su hora de confirmación. Una instantánea abierta en el SDK de Hitch antes del préstamo fija el momento de lectura. En ella, 001 sigue disponible.",
        "La instantánea dura hasta 60 segundos. Con la paginación habitual de Flashlight, las páginas siguientes pueden reflejar cambios más recientes."
      ],
      "ko": [
        "목록을 보는 중에 책이 대출되면 어떻게 될까요?",
        "도서 목록을 열었을 때 001번 책은 대출 가능했어요. 잠시 후 누군가 빌려 갔어요. 목록을 처음 열었을 때의 상태를 다시 볼 수 있을까요?",
        "MVCC(다중 버전 동시성 제어)는 변경 전 데이터도 읽을 수 있게 해요. Hitch는 각 버전과 확정 시각을 보관해요. 대출 전에 Hitch SDK로 스냅샷을 열면 그 시점을 기준으로 읽어서 001번이 대출 가능으로 보여요.",
        "이 스냅샷은 최대 60초간 유효해요. Flashlight에서 일반적인 방식으로 목록을 조회하면 다음 페이지에 새 변경이 반영될 수 있어요."
      ],
      "zh-Hans": [
        "浏览馆藏目录时，有人借走了书怎么办？",
        "打开馆藏目录时，001 号书还可以借。随后有人借走了它。还能查看打开目录时的状态吗？",
        "MVCC（多版本并发控制）让你能读到旧版本。Hitch 保存各个版本和提交时间。如果在借出前用 Hitch SDK 打开快照，读取时间点就固定了。快照里 001 仍然可借。",
        "这份快照最长有效 60 秒。使用 Flashlight 的普通分页查询时，后面的页面可能会显示之后的修改。"
      ],
      "zh-Hant": [
        "瀏覽館藏目錄時，有人借走了書怎麼辦？",
        "開啟館藏目錄時，001 號書還可以借。隨後有人借走了它。還能查看開啟目錄時的狀態嗎？",
        "MVCC（多版本並行控制）讓你能讀到舊版本。Hitch 儲存各個版本和提交時間。如果在借出前用 Hitch SDK 開啟快照，讀取時間點就固定了。快照裡 001 仍然可借。",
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
        "貸し出した本を検索結果から同時に外すには？",
        "夏目漱石の本で借りられるのは 001 番と 002 番です。001 番を貸し出したら、著者と貸出状況で探す索引にも反映し、検索結果に 002 番だけが残るようにします。",
        "Hitch はキーの範囲ごとにデータを分けます。この単位がシャードです。ここでは A に本の記録、B に同期索引があります。Flashlight は両方の変更を1つのトランザクションにまとめます。まず A と B が変更案を記録します。両方の準備が整うと、代表のキーを持つ側が全体の確定を記録します。これが二相コミット（2PC）です。",
        "もう一方が作業中でも、読み出すときにその決定を確認できます。すべてのキーが同じシャードにあれば、Hitch SDK は一相コミット（1PC）でまとめて確定できます。"
      ],
      "en": [
        "How does a checkout update search results at the same time?",
        "A search for available books by Natsume Sōseki returns 001 and 002. When someone borrows 001, the index by author and availability must change too. Only 002 should remain.",
        "Hitch splits data into key ranges called shards. A holds the book record, B its synchronous index. Flashlight requests one transaction for both. In two-phase commit (2PC), both shards record their proposed changes. Once both are ready, the shard with the primary key records one decision for both.",
        "Reads can check that decision while the other shard finishes. If one shard holds all the keys, the Hitch SDK can commit in one phase (1PC)."
      ],
      "es": [
        "¿Cómo se actualiza la búsqueda al registrar un préstamo?",
        "Al buscar libros disponibles de Natsume Sōseki aparecen 001 y 002. Al prestar el 001, hay que actualizar el índice por autor y disponibilidad para que solo aparezca el 002.",
        "Hitch divide los datos por rangos de claves llamados fragmentos. A guarda la ficha y B el índice síncrono. Flashlight pide una sola transacción. En la confirmación en dos fases (2PC), ambos anotan sus cambios provisionales. Cuando están listos, el fragmento con la clave principal registra la decisión para los dos.",
        "Las lecturas pueden consultar la decisión mientras el otro fragmento termina. Si todas las claves están en un solo fragmento, el SDK de Hitch puede confirmar en una fase (1PC)."
      ],
      "ko": [
        "대출 처리와 동시에 검색 결과도 바꾸려면 어떻게 할까요?",
        "나쓰메 소세키의 책 중 대출 가능한 책을 찾으면 001번과 002번이 나와요. 001번이 대출되면 저자와 대출 가능 여부로 찾는 색인도 바꿔서 002번만 남겨야 해요.",
        "Hitch는 키 범위에 따라 데이터를 샤드로 나눠요. A에는 도서 기록이, B에는 동기 색인이 있어요. Flashlight가 두 변경을 하나의 트랜잭션으로 묶으면 두 샤드가 먼저 변경할 내용을 기록해요. 둘 다 준비되면 대표 키를 맡은 샤드가 전체의 결정을 기록해요. 이를 2단계 커밋(2PC)이라고 해요.",
        "다른 샤드가 작업 중이어도 읽을 때 이 결정을 확인할 수 있어요. 모든 키가 한 샤드에 있으면 Hitch SDK가 한 단계로 확정해요(1PC)."
      ],
      "zh-Hans": [
        "借出图书时，如何同步更新搜索结果？",
        "查找夏目漱石可借的书会找到 001 和 002。借出 001 时，还要更新按作者和借阅状态查询的索引，让搜索结果只剩 002。",
        "Hitch 按键的范围划分数据，每块叫一个分片。A 保存图书记录，B 保存同步索引。Flashlight 把两处修改合成一笔事务。两个分片先记下拟做的修改。双方就绪后，持有主键的分片记录整笔事务的决定。这叫两阶段提交（2PC）。",
        "另一分片还在处理时，读取操作也能查到这个决定。如果所有键都在一个分片，Hitch SDK 可以用一阶段提交（1PC）。"
      ],
      "zh-Hant": [
        "借出圖書時，如何同步更新搜尋結果？",
        "查詢夏目漱石可借的書會找到 001 和 002。借出 001 時，還要更新依作者和借閱狀態查詢的索引，讓搜尋結果只剩 002。",
        "Hitch 依鍵的範圍劃分資料，每一塊叫做分片。A 儲存圖書紀錄，B 儲存同步索引。Flashlight 把兩處修改合成一筆交易。兩個分片先記下預計的修改。雙方就緒後，持有主鍵的分片記錄整筆交易的決定。這叫兩階段提交（2PC）。",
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
        "貸出を記録した直後に停電しても、なぜ記録が残る？",
        "001 番の貸出が完了した直後、停電で Hitch のサーバー（Store）が1台停止しました。Tarp が管理するデータファイルでは、まだ貸出可能なままです。",
        "WAL（Write-Ahead Log）は、データを更新する前に変更内容を順番にディスクに残す記録です。Hitch では Raft Journal がこの役割を担います。今回は同じデータを持つサーバー群（Raft グループ）1組で処理します。過半数が記録し、変更が確定してメモリにも反映されれば、Hitch は Tarp のファイル更新を待たずに成功を返せます。",
        "再起動時、Tarp には100番の「貸出可能」まで反映されています。Hitch は確定済みの101番を再生して「貸出中」に戻します。102番の「貸出可能」は記録があっても未確定なので反映しません。"
      ],
      "en": [
        "How can a checkout survive a power cut?",
        "Just after the library confirms checkout of copy 001, one Hitch storage server (Store) loses power. Its Tarp data files still show 001 as available.",
        "A Write-Ahead Log (WAL) records changes on disk in order before data files are updated. Hitch uses its Raft Journal for this. Here one Raft group handles the change. A majority of servers logs it, Raft commits it and Hitch applies it in memory. Hitch can then confirm the save before Tarp updates its files.",
        "On restart, Tarp reflects entry 100 (available). Hitch replays committed entry 101 (checked out). Entry 102 says available again, but its presence in the log alone does not prove a commit, so Hitch skips it."
      ],
      "es": [
        "¿Cómo se recupera un préstamo tras un corte de luz?",
        "Justo después de confirmar el préstamo del ejemplar 001, un servidor de Hitch (Store) pierde la corriente. Sus archivos de Tarp todavía indican que 001 está disponible.",
        "Un WAL (Write-Ahead Log) anota los cambios en disco en orden antes de actualizar los datos. Hitch usa el Raft Journal para ello. Aquí interviene un solo grupo Raft. La mayoría de los servidores registra el cambio, Raft lo confirma y Hitch lo aplica en memoria. Hitch ya puede informar del éxito sin esperar a Tarp.",
        "Al reiniciar, Tarp refleja la entrada 100 (disponible). Hitch aplica la entrada confirmada 101 (prestado). La 102 dice «disponible», pero anotarla no basta para confirmarla. Hitch no la aplica."
      ],
      "ko": [
        "대출 직후 정전이 돼도 기록이 남는 이유는 뭘까요?",
        "001번 책 대출이 완료된 직후 정전으로 Hitch 서버(Store) 한 대가 멈췄어요. 이 서버의 Tarp 파일에는 아직 001번이 대출 가능으로 표시돼 있어요.",
        "WAL(Write-Ahead Log)은 데이터 파일을 바꾸기 전에 변경 내용을 디스크에 순서대로 기록하는 로그예요. Hitch의 Raft Journal이 이 역할을 해요. 여기서는 한 서버 그룹(Raft 그룹)이 처리해요. 과반수가 기록하고 Raft가 확정한 변경을 메모리에 반영하면 Hitch는 Tarp의 파일 갱신을 기다리지 않고 성공을 알릴 수 있어요.",
        "재시작할 때 Tarp에는 100번 기록(대출 가능)까지 반영돼 있어요. Hitch는 확정된 101번을 다시 적용해 대출 중으로 복구해요. 102번(대출 가능)은 기록만 있고 확정되지 않아서 적용하지 않아요."
      ],
      "zh-Hans": [
        "刚办完借书手续就断电，借阅记录为什么还在？",
        "001 号书刚办完借出手续，一台 Hitch 服务器（Store）就断电了。它的 Tarp 数据文件里，001 号书仍然可借。",
        "预写日志（WAL，Write-Ahead Log）在更新数据文件前，先将修改按顺序记到磁盘上。Hitch 的 Raft Journal 就是这样的日志。这里由一组服务器（Raft 组）处理。过半数的服务器记录修改，Raft 提交并在内存中生效后，Hitch 就能回复成功，Tarp 可以稍后更新文件。",
        "重启时，Tarp 已应用到第 100 条（可借）。Hitch 重放已提交的第 101 条，恢复为已借出。第 102 条（可借）虽有记录，却还未提交，所以不应用。"
      ],
      "zh-Hant": [
        "剛辦完借書手續就斷電，借閱紀錄為什麼還在？",
        "001 號書剛辦完借閱手續，一台 Hitch 伺服器（Store）就斷電了。它的 Tarp 資料檔裡，001 號書仍然可借。",
        "預寫日誌（WAL，Write-Ahead Log）在更新資料檔前，先將變更依序記到磁碟上。Hitch 的 Raft Journal 就是這樣的日誌。這裡由一組伺服器（Raft 群組）處理。過半數的伺服器記錄變更，Raft 提交並在記憶體中生效後，Hitch 就能回覆成功，Tarp 可以稍後更新檔案。",
        "重新啟動時，Tarp 已套用到第 100 筆（可借）。Hitch 重播已提交的第 101 筆，還原為已借出。第 102 筆（可借）雖有紀錄，卻還沒提交，所以不套用。"
      ]
    }
  }
);
