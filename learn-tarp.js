window.lessons.push(
{
  "id": "btree",
  "layer": 2,
  "term": "B+ tree",
  "source": "https://github.com/anaregdesign/tarp/blob/v0.26.0/docs/format.md#private-btree-files",
  "copy": {
    "ja": [
      "042番の記録は、どのファイルのどこにある？",
      "タスクの ID を検索キーに使う例です。Tarp は届いた順にデータを書き足すため、041 番と 042 番が別のファイルに入ることもあります。",
      "B+木は、キーの範囲を少しずつ絞り込む索引です。Tarp は標準でこの索引を使います。040〜049 の範囲をたどると、最後のページ（葉）で 042 の位置がわかります。ここではファイル F3 の先頭から 128 バイト先です。",
      "キーは索引の中で順番に並んでいます。040番から049番までの番号だけを一覧にするなら、各キーの値を一度も読む必要がありません。"
    ],
    "en": [
      "Which file holds record 042, and where?",
      "In this example task IDs are lookup keys. Tarp appends records as they arrive, so 041 and 042 may be in different files.",
      "A B+ tree is an index that narrows the search by key range. Tarp uses it by default. Follow 040–049 to a final page called a leaf. Its entry for 042 points 128 bytes into file F3.",
      "The index keeps keys in order. To list just the numbers from 040 through 049, Tarp can skip reading the values entirely."
    ],
    "es": [
      "¿En qué archivo está el registro 042 y en qué posición?",
      "Aquí los ID de tarea sirven de claves. Tarp añade los registros según llegan, así que 041 y 042 pueden estar en archivos distintos.",
      "Un árbol B+ es un índice que acota la búsqueda por rangos de claves. Tarp lo usa por defecto. El rango 040–049 lleva a una página final llamada hoja. Allí la clave 042 señala una posición a 128 bytes del inicio de F3.",
      "Las claves están ordenadas en el índice. Para listar solo los números del 040 al 049, Tarp puede ahorrarse la lectura de los valores."
    ],
    "ko": [
      "042번 기록은 어느 파일의 어디에 있을까요?",
      "여기서는 작업 ID를 검색 키로 써요. Tarp는 기록이 들어온 순서대로 덧붙여서 041번과 042번이 다른 파일에 들어갈 수도 있어요.",
      "B+ 트리는 키 범위를 좁혀 가며 찾는 색인이에요. Tarp의 기본 색인이죠. 040~049 범위를 따라가면 마지막 페이지(잎)에 042의 위치가 나와요. 파일 F3의 시작점에서 128바이트 떨어져 있어요.",
      "색인에는 키가 순서대로 정리돼 있어요. 040번부터 049번까지 번호만 나열하려면 값을 한 번도 읽지 않아도 돼요."
    ],
    "zh-Hans": [
      "042 号记录在哪个文件的什么位置？",
      "这里用任务 ID 作为键。Tarp 按写入顺序追加记录，041 和 042 可能在不同文件里。",
      "B+ 树是一种逐步缩小键范围的索引，Tarp 默认使用它。沿 040 到 049 的分支找到最后一页（叶子页），就能查到 042 的记录在文件 F3 开头往后 128 字节处。",
      "索引里的键已经排好序。如果只想列出 040 到 049 之间的编号，Tarp 不必读取任何值。"
    ],
    "zh-Hant": [
      "042 號紀錄在哪個檔案的什麼位置？",
      "這裡用任務 ID 作為鍵。Tarp 依寫入順序加入紀錄，041 和 042 可能在不同檔案裡。",
      "B+ 樹是一種逐步縮小鍵範圍的索引，Tarp 預設使用它。沿著 040 到 049 的分支找到最後一頁（葉節點），就能查到 042 的紀錄在檔案 F3 開頭往後 128 位元組處。",
      "索引裡的鍵已經排好順序。如果只想列出 040 到 049 之間的編號，Tarp 不必讀取任何值。"
    ]
  }
},
{
  "id": "compaction",
  "layer": 2,
  "term": "Incremental compaction",
  "source": "https://github.com/anaregdesign/tarp/blob/v0.26.0/docs/durability.md#maintenance-capacity-and-backup",
  "copy": {
    "ja": [
      "古いデータが残ったファイルをいつ削除できる？",
      "タスクの ID をキーにします。042 番を「Atlas」から「Nova」に改名すると、Tarp は新しい記録を追記します。ファイル F1 には古い「Atlas」と、今も必要な 057 番が残ります。",
      "使わなくなった記録を少しずつ整理するのが「増分コンパクション」です。Tarp は追記を終えたファイルの中から、古い記録の多い F1 を選びます。057 番を F2 に移し、索引も 057 番の新しい保存先を指すように更新します。",
      "移し替えには一時的な空き容量が必要です。バックアップが古いファイルを読んでいる間は、整理が済んでも削除を待ちます。"
    ],
    "en": [
      "When can Tarp delete a file containing old data?",
      "Here, each task ID is a key in Tarp. Renaming task 042 from Atlas to Nova appends a new record. File F1 still holds the obsolete Atlas record and the current record for task 057.",
      "Incremental compaction reclaims space a few files at a time. Tarp chooses F1 because it no longer receives writes and has unused space. It moves 057 to F2 and updates the index to point there.",
      "The move needs temporary space. If a backup is still reading the old file, Tarp waits to delete it even after the index points to the new one."
    ],
    "es": [
      "¿Cuándo se puede borrar el archivo con el valor anterior?",
      "En este ejemplo cada ID de tarea es una clave en Tarp. Al renombrar la tarea 042 de Atlas a Nova, Tarp añade un registro. El archivo F1 todavía contiene la versión antigua de 042 y la versión actual de la tarea 057.",
      "La compactación incremental recupera espacio poco a poco. Tarp elige F1 porque ya no recibe datos y contiene registros obsoletos. Mueve 057 a F2 y actualiza el índice para que apunte a F2.",
      "El traslado necesita espacio temporal. Si una copia de seguridad sigue leyendo el archivo antiguo, Tarp espera para borrarlo aunque el índice ya apunte al nuevo."
    ],
    "ko": [
      "예전 값이 남은 파일은 언제 지울 수 있을까요?",
      "이 예에서는 작업 ID를 Tarp의 키로 써요. 042번 작업의 이름을 Atlas에서 Nova로 바꾸면 새 기록이 추가돼요. 파일 F1에는 이제 쓰지 않는 Atlas 기록과 여전히 필요한 057번 작업의 기록이 함께 남아 있어요.",
      "증분 컴팩션은 조금씩 파일을 정리해 공간을 확보하는 작업이에요. Tarp는 더 이상 쓰지 않는 기록이 있고 새 기록을 추가하지 않는 F1을 골라요. 057번을 F2로 옮기고 색인이 F2를 가리키게 해요.",
      "기록을 옮기는 동안에는 여유 공간이 필요해요. 백업 작업이 예전 파일을 읽고 있다면 색인을 바꾼 뒤에도 파일을 지우지 않고 기다려요."
    ],
    "zh-Hans": [
      "旧值所在的文件什么时候能删？",
      "这里用任务 ID 作为 Tarp 的键。把 042 号任务从 Atlas 改名为 Nova 后，Tarp 会追加一条新记录。文件 F1 里既有已经过时的 Atlas 记录，也有仍然需要的 057 号任务的最新记录。",
      "增量合并就是分批整理文件，腾出空间。Tarp 选择已经停止追加且有旧记录的 F1，把仍需保留的 057 移到 F2，再更新索引，让它指向 F2。",
      "搬移记录需要临时空间。如果备份任务还在读取旧文件，即使索引已经更新，Tarp 也会等它读完再删除。"
    ],
    "zh-Hant": [
      "舊值所在的檔案什麼時候能刪？",
      "這裡用任務 ID 作為 Tarp 的鍵。把 042 號任務從 Atlas 改名為 Nova 後，Tarp 會加上一筆新紀錄。檔案 F1 裡既有已經過時的 Atlas 紀錄，也有仍然需要的 057 號任務的最新紀錄。",
      "增量合併就是分批整理檔案，騰出空間。Tarp 選擇已停止寫入且有舊紀錄的 F1，把仍需保留的 057 移到 F2，再更新索引，讓它指向 F2。",
      "搬移紀錄需要暫時的空間。如果備份工作還在讀取舊檔案，即使索引已經更新，Tarp 也會等它讀完再刪除。"
    ]
  }
},
{
  "id": "lru",
  "layer": 2,
  "term": "LRU",
  "source": "https://github.com/anaregdesign/tarp/blob/v0.26.0/README.md#contract",
  "copy": {
    "ja": [
      "メモリがいっぱいになったら、どのデータを外す？",
      "タスクの ID をキーにします。データは同じ大きさで、メモリに入るのは2件です。042、057、042 の順に読み、次に 068 を読みます。",
      "Tarp は読み出した値をメモリに一時保存します。これがキャッシュです。LRU（Least Recently Used）は、最後に使ってから最も時間がたった値を外すルールです。",
      "直前に読んだ 042 を残し、057 を外します。057 はディスクに残るので、次に必要なときは索引から探せます。"
    ],
    "en": [
      "What leaves memory when the cache fills up?",
      "Task IDs are the keys here. Memory fits two equal-sized records. You read 042, then 057, then 042 again. Now you need 068.",
      "Tarp keeps recently read values in memory, in a cache. LRU (least recently used) removes the value that has gone the longest without use.",
      "Tarp keeps 042 and removes 057 from the cache. The index can still locate 057 on disk."
    ],
    "es": [
      "¿Qué dato se retira cuando se llena la memoria?",
      "Aquí las claves son los ID de las tareas. En memoria caben dos registros del mismo tamaño. Lees 042, luego 057 y otra vez 042. Ahora necesitas 068.",
      "Tarp guarda los valores leídos en una zona de memoria llamada caché. LRU (Least Recently Used) retira el valor que lleva más tiempo sin usarse.",
      "Sale la 057. Acabas de leer la 042. La 057 sigue en el disco, así que la próxima vez Tarp podrá localizarla en el índice y volver a leerla."
    ],
    "ko": [
      "메모리가 가득 차면 어떤 데이터를 뺄까요?",
      "작업 ID가 키예요. 메모리에는 크기가 같은 기록 두 개만 들어가요. 042, 057, 042 순으로 읽었어요. 이제 068을 읽을 차례예요.",
      "Tarp는 읽은 값을 메모리에 잠시 보관해요. 이 공간이 캐시예요. LRU(Least Recently Used)는 마지막으로 읽은 지 가장 오래된 값을 빼는 규칙이에요.",
      "정답은 057번이에요. 042번은 방금 읽었으니까요. 057번도 디스크에는 그대로 남아 있어 다음에 필요하면 색인을 따라가 다시 읽을 수 있어요."
    ],
    "zh-Hans": [
      "内存满了，先移出哪条记录？",
      "这里用任务 ID 作为键。内存放得下两条大小相同的记录。你依次读取 042、057、042，接着要读 068。",
      "Tarp 把读过的值暂存在内存里，这就是缓存。LRU（Least Recently Used）会先移出最久没用过的值。",
      "移出的是 057，因为你刚读过 042。057 仍然保存在磁盘上，下次需要时，Tarp 可以通过索引找到它，再读一次。"
    ],
    "zh-Hant": [
      "記憶體滿了，先移出哪筆紀錄？",
      "這裡用任務 ID 作為鍵。記憶體放得下兩筆大小相同的紀錄。你依序讀取 042、057、042，接著要讀 068。",
      "Tarp 把讀過的值暫存在記憶體裡，這就是快取。LRU（Least Recently Used）會先移出最久沒用過的值。",
      "移出的是 057，因為你剛讀過 042。057 仍然保存在磁碟上，下次需要時，Tarp 可以透過索引找到它，再讀一次。"
    ]
  }
}
);
