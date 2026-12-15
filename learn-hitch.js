window.lessons.push(
  {
    "id": "mvcc",
    "layer": 1,
    "term": "MVCC",
    "source": "https://github.com/anaregdesign/hitch/blob/v0.16.0/docs/design/snapshot.md",
    "copy": {
      "ja": [
        "一覧を読み込む途中で、記事が変わったら？",
        "一覧の読み込み中に、042番が「夜の東京」から「雨の東京」に改題されました。読み始めた時点の一覧を作るには、どちらを載せればよいでしょう？",
        "Hitch は同じキーに対し、確定時刻の異なる複数の版を保ちます。これが多版同時実行制御（MVCC）です。変更前に Hitch SDK でスナップショットを開いておくと、後のページでも「夜の東京」を読めます。",
        "このスナップショットの有効期間は最長60秒です。Flashlight の通常の一覧取得では、次のページに新しい変更が反映されることがあります。"
      ],
      "en": [
        "What if a post changes halfway through a list?",
        "As the blog loads a list page by page, post 042 changes from “Tokyo at night” to “Tokyo in the rain.” Which title belongs in a list as it stood when you started?",
        "Hitch keeps versions of a value under the same key, each with a commit timestamp. This is multiversion concurrency control (MVCC). Open a snapshot in the Hitch SDK before the edit and later pages in that snapshot still show “Tokyo at night.”",
        "The snapshot lasts up to 60 seconds. With regular Flashlight pagination, a later page can reflect newer edits."
      ],
      "es": [
        "¿Y si cambia una entrada a mitad de la lista?",
        "Mientras el blog carga la lista por páginas, la entrada 042 pasa de «Tokio de noche» a «Tokio bajo la lluvia». ¿Qué título corresponde a la lista tal como estaba al empezar?",
        "Hitch conserva varias versiones del valor de una clave y registra cuándo se confirmó cada una. Es el control de concurrencia multiversión (MVCC). Si abres una instantánea con el SDK de Hitch antes del cambio, sus páginas siguientes aún muestran «Tokio de noche».",
        "La instantánea dura hasta 60 segundos. Con la paginación habitual de Flashlight, las páginas siguientes pueden reflejar cambios más recientes."
      ],
      "ko": [
        "목록을 읽는 도중에 글이 바뀌면요?",
        "블로그가 글 목록을 한 페이지씩 가져오는 사이에 042번 글의 제목이 ‘도쿄의 밤’에서 ‘비 내리는 도쿄’로 바뀌었어요. 처음 읽기 시작한 시점의 목록에는 어떤 제목을 넣어야 할까요?",
        "Hitch는 같은 키에 여러 버전의 값을 보관하고 각각의 변경이 확정된 시각을 기록해요. 이를 다중 버전 동시성 제어(MVCC)라고 해요. 수정 전에 Hitch SDK로 스냅샷을 열어 두면 그 스냅샷의 다음 페이지에서도 ‘도쿄의 밤’을 읽을 수 있어요.",
        "이 스냅샷은 최대 60초간 유효해요. Flashlight에서 일반적인 방식으로 목록을 조회하면 다음 페이지에 새 변경이 반영될 수 있어요."
      ],
      "zh-Hans": [
        "列表读到一半，文章改了怎么办？",
        "博客正在逐页读取文章列表，042 号文章的标题从《东京之夜》改成了《雨中的东京》。要还原开始读取时的列表，该显示哪个标题？",
        "Hitch 为同一个键保留多个版本的值，并记录各版本的提交时间。这叫多版本并发控制（MVCC）。如果在修改前用 Hitch SDK 打开快照，之后通过这份快照翻页，看到的仍然是《东京之夜》。",
        "这份快照最长有效 60 秒。使用 Flashlight 的普通分页查询时，后面的页面可能会显示之后的修改。"
      ],
      "zh-Hant": [
        "清單讀到一半，文章改了怎麼辦？",
        "部落格正在逐頁讀取文章清單，042 號文章的標題從《東京之夜》改成了《雨中的東京》。要還原開始讀取時的清單，該顯示哪個標題？",
        "Hitch 為同一個鍵保留多個版本的值，並記錄各版本的提交時間。這叫多版本並行控制（MVCC）。如果在修改前用 Hitch SDK 開啟快照，之後透過這份快照翻頁，看到的仍是《東京之夜》。",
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
        "記事と索引が別のシャードにあっても、一緒に直せる？",
        "042番の公開日を5月から6月に移します。記事を直しても、著者別の索引に古い日付が残ると、5月の一覧に出続けてしまいます。",
        "Flashlight は両方の変更を1件にまとめます。Hitch SDK はまず各シャードに変更案を記録させます。すべての準備が整うと、代表のキーを持つシャードで全体の確定を記録します。これが二相コミット（2PC）です。",
        "ほかのシャードで後処理が残っていても、読むときにその決定を確認できます。1つのシャードに収まる場合は一相コミット（1PC）で済みます。"
      ],
      "en": [
        "Can a post and its index change together across shards?",
        "Move post 042 from May to June. If the author index keeps the old date, readers will still find the post in May.",
        "Flashlight groups the edits into one transaction. When it spans shards, the Hitch SDK first asks every participating shard to record its proposed changes. Once all are ready, the shard holding the primary key records a decision for the whole transaction. This is two-phase commit (2PC).",
        "Reads can check that single decision while other shards finish their work. If one shard holds all the keys, one-phase commit (1PC) is enough."
      ],
      "es": [
        "¿Se pueden actualizar juntos la entrada y el índice en distintos fragmentos?",
        "Cambiamos la fecha de la entrada 042 de mayo a junio. Si el índice por autor conserva la fecha anterior, los lectores aún la encontrarán en mayo.",
        "Flashlight agrupa los cambios en una transacción. Si abarca varios fragmentos, el SDK de Hitch pide a cada uno que registre sus cambios provisionales. Cuando todos están listos, el fragmento que contiene la clave principal registra la decisión para el conjunto. Es la confirmación en dos fases (2PC).",
        "Mientras los demás fragmentos terminan, las lecturas pueden consultar esa decisión. Si todas las claves están en un solo fragmento, basta una fase (1PC)."
      ],
      "ko": [
        "글과 색인이 다른 샤드에 있어도 함께 고칠 수 있나요?",
        "042번 글의 발행일을 5월에서 6월로 옮겨요. 글쓴이별 색인에 예전 날짜가 남으면 독자는 여전히 5월 목록에서 이 글을 보게 돼요.",
        "Flashlight는 두 변경을 하나의 트랜잭션으로 묶어요. 여러 샤드에 걸치면 Hitch SDK가 먼저 각 샤드에 변경할 내용을 임시로 기록하게 해요. 모두 준비되면 대표 키를 맡은 샤드가 전체의 결정을 기록해요. 이를 2단계 커밋(2PC)이라고 해요.",
        "다른 샤드가 뒷정리를 하는 동안에도 읽을 때 이 결정을 확인할 수 있어요. 모든 키가 한 샤드에 있으면 1단계 커밋(1PC)으로 충분해요."
      ],
      "zh-Hans": [
        "文章和索引在不同分片，也能一起修改吗？",
        "把 042 号文章的发布日期从 5 月改到 6 月。如果作者索引还保留旧日期，读者仍会在 5 月的列表里找到它。",
        "Flashlight 把两处修改合成一笔事务。涉及多个分片时，Hitch SDK 先让每个相关分片记下拟做的修改。等大家都准备好，负责这笔事务主键的分片再记录整笔事务的决定。这叫两阶段提交（2PC）。",
        "其他分片还在收尾时，读取操作也能查到这份统一的决定。如果所有键都在同一个分片，一阶段提交（1PC）就够了。"
      ],
      "zh-Hant": [
        "文章和索引在不同分片，也能一起修改嗎？",
        "把 042 號文章的發表日期從 5 月改到 6 月。如果作者索引還保留舊日期，讀者仍會在 5 月的清單裡找到它。",
        "Flashlight 把兩處修改合成一筆交易。涉及多個分片時，Hitch SDK 先讓每個相關分片記下預計要做的修改。等大家都準備好，負責這筆交易主鍵的分片再記錄整筆交易的決定。這叫兩階段提交（2PC）。",
        "其他分片還在收尾時，讀取操作也能查到這份共同的決定。如果所有鍵都在同一個分片，一階段提交（1PC）就夠了。"
      ]
    }
  },
  {
    "id": "journal",
    "layer": 1,
    "term": "Raft Journal",
    "source": "https://github.com/anaregdesign/hitch/blob/v0.16.0/docs/design/journal.md#reopen-and-checkpoint",
    "copy": {
      "ja": [
        "保存直後に電源が落ちても、なぜ記事は残る？",
        "042番の保存直後に1台の Store が停止しました。その Store では、Tarp のファイルへの反映がまだ途中でした。",
        "Hitch は変更を順番に「ジャーナル」に記録します。過半数がディスクに記録し、変更が確定してメモリ上の状態にも反映されれば、Tarp への書き込みを待たずに成功を返せます。",
        "再起動すると、Hitch は Tarp に反映済みの位置を確認します。100番目まで反映済みで、105番目まで確定していれば、101〜105番目の変更だけを順番に再生します。"
      ],
      "en": [
        "Why does a post survive a power cut right after saving?",
        "One Store shuts down just after the blog gets confirmation for post 042. That Store was still updating its Tarp files.",
        "Hitch records changes in order in a journal. Once a majority has written the log to disk and the committed change has been applied in memory, Hitch can report success while the Tarp write is still pending.",
        "On restart, Hitch checks how far Tarp got. If Tarp holds the first 100 entries and 105 are confirmed, Hitch replays only entries 101 through 105 in order."
      ],
      "es": [
        "¿Cómo sobrevive la entrada a un corte de luz justo después de guardarla?",
        "Un Store se apaga justo después de que el blog recibe la confirmación de la entrada 042. El Store aún estaba actualizando los archivos de Tarp.",
        "Hitch anota los cambios en orden en un registro llamado diario. Cuando la mayoría ha escrito en disco y el cambio confirmado ya se ha aplicado en memoria, Hitch puede comunicar el éxito mientras Tarp termina de escribir.",
        "Al reiniciar, Hitch comprueba hasta dónde llegó Tarp. Si Tarp guardó los primeros 100 registros y hay 105 confirmados, Hitch reproduce en orden solo los registros del 101 al 105."
      ],
      "ko": [
        "저장 직후에 전원이 꺼져도 글이 남는 이유는 뭘까요?",
        "블로그가 042번 글의 저장 완료 응답을 받은 직후 Store 한 대가 멈췄어요. 이 Store는 아직 Tarp 파일에 변경 내용을 반영하는 중이었어요.",
        "Hitch는 변경 내용을 순서대로 저널에 기록해요. 과반수가 디스크에 기록하고 확정된 변경을 메모리에도 반영하면 Tarp가 쓰기를 마치기 전에 성공을 알릴 수 있어요.",
        "다시 시작하면 Hitch는 Tarp에 어디까지 반영됐는지 확인해요. 100번째까지 반영됐고 105번째까지 확정됐다면 101번째부터 105번째까지의 변경만 순서대로 다시 적용해요."
      ],
      "zh-Hans": [
        "刚保存就断电，文章为什么还在？",
        "博客刚收到 042 号文章保存成功的回复，一台 Store 就断电了。它还没来得及把修改全部写入 Tarp 文件。",
        "Hitch 把修改按顺序记入日志。只要过半数的服务器已将日志写入磁盘，修改已提交并在内存中生效，Hitch 就可以回复保存成功，Tarp 可以稍后完成写入。",
        "重启时，Hitch 会检查 Tarp 写到了哪里。如果前 100 条已写入 Tarp，前 105 条已确认提交，Hitch 就只需按顺序重放第 101 至 105 条修改。"
      ],
      "zh-Hant": [
        "剛儲存就斷電，文章為什麼還在？",
        "部落格剛收到 042 號文章儲存成功的回覆，一台 Store 就斷電了。它還沒來得及把修改全部寫入 Tarp 檔案。",
        "Hitch 把修改按順序記入日誌。只要過半數的伺服器已將日誌寫入磁碟，修改已提交並在記憶體中生效，Hitch 就可以回覆儲存成功，Tarp 可以稍後完成寫入。",
        "重新啟動時，Hitch 會檢查 Tarp 寫到了哪裡。如果前 100 筆已寫入 Tarp，前 105 筆已確認提交，Hitch 就只需依序重播第 101 至 105 筆修改。"
      ]
    }
  }
);
