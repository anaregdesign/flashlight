window.lessons.push(
{
  "id": "btree",
  "layer": 2,
  "term": "B+ tree",
  "source": "https://github.com/anaregdesign/tarp/blob/v0.26.0/docs/format.md#private-btree-files",
  "copy": {
    "ja": [
      "042番の記録は、どのファイルのどこにある？",
      "この例では、タスクの ID をそのまま Tarp の検索キーにします。Tarp は書き込み順にファイルに追記するので、ID が連続する 041 と 042 でも、保存先のファイルが違うことがあります。",
      "Tarp の標準の索引は、キーの範囲を段階的に絞り込む B+木です。たとえば 040〜049 の範囲をたどると、最後に「葉」と呼ばれるページに着きます。そこで 042 を引くと、ファイル F3 の先頭から 128 バイトの位置にあるとわかります。",
      "キーは索引の中で順番に並んでいます。040番から049番までの番号だけを一覧にするなら、各キーの値を一度も読む必要がありません。"
    ],
    "en": [
      "Which file holds record 042, and where?",
      "For this Tarp example, we use a task’s ID as its lookup key. Tarp appends records as they arrive, so consecutive IDs like 041 and 042 can end up in different files.",
      "Tarp’s default index is a B+ tree. Each step narrows the range of keys to search. Follow the branch for 040–049 to a final page called a leaf. In this example the entry for 042 points 128 bytes from the start of file F3.",
      "The index keeps keys in order. To list just the numbers from 040 through 049, Tarp can skip reading the values entirely."
    ],
    "es": [
      "¿En qué archivo está el registro 042 y en qué posición?",
      "En este ejemplo de Tarp usamos el ID de cada tarea como clave de búsqueda. Tarp añade los registros según llegan, así que los números consecutivos 041 y 042 pueden acabar en archivos distintos.",
      "El índice predeterminado de Tarp es un árbol B+. Cada paso reduce el rango de claves que hay que buscar. La rama del 040 al 049 lleva a una página final llamada hoja. En este ejemplo, la clave 042 indica una posición a 128 bytes del inicio del archivo F3.",
      "Las claves están ordenadas en el índice. Para listar solo los números del 040 al 049, Tarp puede ahorrarse la lectura de los valores."
    ],
    "ko": [
      "042번 기록은 어느 파일의 어디에 있을까요?",
      "이 예에서는 작업 ID를 그대로 Tarp의 검색 키로 써요. Tarp는 기록이 들어온 순서대로 파일에 덧붙여요. 그래서 연속된 번호인 041과 042도 서로 다른 파일에 저장될 수 있어요.",
      "Tarp의 기본 색인은 키 범위를 단계별로 좁혀 가는 B+ 트리예요. 040~049번을 담당하는 가지를 따라가면 마지막에 ‘잎’이라는 페이지가 나와요. 이 예에서 042번의 위치는 파일 F3의 시작점에서 128바이트 떨어진 곳이에요.",
      "색인에는 키가 순서대로 정리돼 있어요. 040번부터 049번까지 번호만 나열하려면 값을 한 번도 읽지 않아도 돼요."
    ],
    "zh-Hans": [
      "042 号记录在哪个文件的什么位置？",
      "这个例子直接用任务 ID 作为 Tarp 查找记录的键。Tarp 按写入顺序追加记录，所以即使任务编号 041 和 042 相邻，记录也可能在不同的文件里。",
      "Tarp 默认使用 B+ 树作为索引，每一步都会缩小要查找的键的范围。沿着 040 到 049 的分支找到最后一页，也就是“叶子页”。在这个例子里，键 042 对应的记录距离文件 F3 开头 128 字节。",
      "索引里的键已经排好序。如果只想列出 040 到 049 之间的编号，Tarp 不必读取任何值。"
    ],
    "zh-Hant": [
      "042 號紀錄在哪個檔案的什麼位置？",
      "這個範例直接用任務 ID 作為 Tarp 查找紀錄的鍵。Tarp 依寫入順序加入紀錄，所以即使任務編號 041 和 042 相鄰，紀錄也可能在不同的檔案裡。",
      "Tarp 預設使用 B+ 樹作為索引，每一步都會縮小要查找的鍵的範圍。沿著 040 到 049 的分支找到最後一頁，也就是「葉節點」。在這個範例裡，鍵 042 對應的紀錄距離檔案 F3 開頭 128 位元組。",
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
      "タスクの ID を Tarp のキーに使う例です。042 番のタスク名を「Atlas」から「Nova」に変更すると、新しい記録が末尾に追加されます。古いファイル F1 には、不要になった「Atlas」と、今も必要な 057 番の記録が残っています。",
      "Tarp は追記を終えたファイルの中から、空き容量を取り戻しやすいものを選びます。必要な 057 番の記録を新しいファイル F2 に移し、次に 057 番を探すときは F2 を読めるように索引を更新します。こうして少しずつ整理する作業が「増分コンパクション」です。",
      "移し替えには一時的な空き容量が必要です。バックアップが古いファイルを読んでいる間は、整理が済んでも削除を待ちます。"
    ],
    "en": [
      "When can Tarp delete a file containing old data?",
      "Here, each task ID is a key in Tarp. Renaming task 042 from Atlas to Nova appends a new record. File F1 still holds the obsolete Atlas record and the current record for task 057.",
      "Tarp chooses files closed to new writes where it can recover space. It moves records it still needs, including 057, into a new file, F2. It then updates the index so the next lookup for 057 points to F2. Reclaiming space in small steps is called incremental compaction.",
      "The move needs temporary space. If a backup is still reading the old file, Tarp waits to delete it even after the index points to the new one."
    ],
    "es": [
      "¿Cuándo se puede borrar el archivo con el valor anterior?",
      "En este ejemplo cada ID de tarea es una clave en Tarp. Al renombrar la tarea 042 de Atlas a Nova, Tarp añade un registro. El archivo F1 todavía contiene la versión antigua de 042 y la versión actual de la tarea 057.",
      "Entre los archivos que ya no reciben datos, Tarp elige los que vale la pena reorganizar. Traslada los registros necesarios, incluido el 057, a otro archivo y actualiza el índice. Hacerlo poco a poco se llama compactación incremental.",
      "El traslado necesita espacio temporal. Si una copia de seguridad sigue leyendo el archivo antiguo, Tarp espera para borrarlo aunque el índice ya apunte al nuevo."
    ],
    "ko": [
      "예전 값이 남은 파일은 언제 지울 수 있을까요?",
      "이 예에서는 작업 ID를 Tarp의 키로 써요. 042번 작업의 이름을 Atlas에서 Nova로 바꾸면 새 기록이 추가돼요. 파일 F1에는 이제 쓰지 않는 Atlas 기록과 여전히 필요한 057번 작업의 기록이 함께 남아 있어요.",
      "Tarp는 더 이상 새 기록을 추가하지 않는 파일 중 정리 효과가 큰 것을 골라요. 057번처럼 필요한 기록은 새 파일로 옮기고 색인이 새 위치를 가리키게 해요. 이렇게 조금씩 정리하는 작업을 ‘증분 컴팩션’이라고 해요.",
      "기록을 옮기는 동안에는 여유 공간이 필요해요. 백업 작업이 예전 파일을 읽고 있다면 색인을 바꾼 뒤에도 파일을 지우지 않고 기다려요."
    ],
    "zh-Hans": [
      "旧值所在的文件什么时候能删？",
      "这里用任务 ID 作为 Tarp 的键。把 042 号任务从 Atlas 改名为 Nova 后，Tarp 会追加一条新记录。文件 F1 里既有已经过时的 Atlas 记录，也有仍然需要的 057 号任务的最新记录。",
      "Tarp 从已停止追加数据的文件中挑出值得整理的文件，把 057 等仍然需要的记录移到新文件里，再把索引指向新位置。这样分批整理的过程叫作“增量合并”。",
      "搬移记录需要临时空间。如果备份任务还在读取旧文件，即使索引已经更新，Tarp 也会等它读完再删除。"
    ],
    "zh-Hant": [
      "舊值所在的檔案什麼時候能刪？",
      "這裡用任務 ID 作為 Tarp 的鍵。把 042 號任務從 Atlas 改名為 Nova 後，Tarp 會加上一筆新紀錄。檔案 F1 裡既有已經過時的 Atlas 紀錄，也有仍然需要的 057 號任務的最新紀錄。",
      "Tarp 從已停止寫入的檔案中挑出值得整理的檔案，把 057 等仍然需要的紀錄移到新檔案裡，再把索引指向新位置。這樣分批整理的過程叫做「增量合併」。",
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
      "よく使うデータは、毎回ディスクから読む？",
      "この例では、タスクの ID を Tarp のキーにします。各タスクのデータは同じ大きさで、メモリには2件分しか入りません。042 番、057 番、もう一度 042 番の順に読みました。次に 068 番を読むと、どのタスクがメモリから外れるでしょうか？",
      "Tarp は読み出した値をメモリに一時保存します。これがキャッシュです。空きが足りないとき、最後に使ってから最も時間がたったものを外す方式を LRU（Least Recently Used）と呼びます。",
      "答えは057番。042番は直前に読みました。057番もディスクには残っているので、次に必要なときは索引をたどって読み直せます。"
    ],
    "en": [
      "Does reading a key always involve the disk?",
      "In this example, a task’s ID is its key in Tarp. Memory has room for just two equally sized task records. You read 042, then 057, then 042 again. When you read 068, which record leaves memory?",
      "Tarp temporarily keeps values in memory in a cache. When it needs space, it removes the value that has gone the longest without being used. This rule is called least recently used, or LRU.",
      "Tarp removes 057 from the cache because you read 042 more recently. Record 057 is still on disk, so Tarp can find it using the index the next time you need it."
    ],
    "es": [
      "¿Hace falta leer el disco cada vez que consultas una clave?",
      "En este ejemplo, cada ID de tarea es una clave de Tarp. En memoria solo caben dos tareas del mismo tamaño. Lees la 042, luego la 057 y otra vez la 042. Al leer la 068, ¿cuál sale de la memoria?",
      "Tarp guarda temporalmente los valores en una zona de memoria llamada caché. Cuando necesita espacio, retira el valor que lleva más tiempo sin usarse. Esta regla se conoce como LRU.",
      "Sale la 057. Acabas de leer la 042. La 057 sigue en el disco, así que la próxima vez Tarp podrá localizarla en el índice y volver a leerla."
    ],
    "ko": [
      "자주 여는 데이터도 매번 디스크에서 읽을까요?",
      "여기서는 작업 ID를 Tarp의 키로 써요. 메모리에 크기가 같은 작업 두 개만 저장할 수 있어요. 042번, 057번을 읽고 다시 042번을 읽었어요. 이제 068번을 읽으면 어떤 작업이 메모리에서 빠질까요?",
      "Tarp는 읽은 값을 메모리에 잠시 보관해요. 이 공간을 캐시라고 해요. 자리가 부족할 때 마지막으로 읽은 지 가장 오래된 값을 빼는 방식이 LRU예요.",
      "정답은 057번이에요. 042번은 방금 읽었으니까요. 057번도 디스크에는 그대로 남아 있어 다음에 필요하면 색인을 따라가 다시 읽을 수 있어요."
    ],
    "zh-Hans": [
      "反复读取同一个键，每次都要读磁盘吗？",
      "这里用任务 ID 作为 Tarp 的键。假设内存只能存下两条大小相同的任务记录。你先读了 042，再读了 057，然后又读了一遍 042。现在读取 068，哪一条会被移出内存？",
      "Tarp 会把读到的值暂时保存在内存里，这就是缓存。空间不足时，优先移出最久没用过的值。这条规则叫作 LRU。",
      "移出的是 057，因为你刚读过 042。057 仍然保存在磁盘上，下次需要时，Tarp 可以通过索引找到它，再读一次。"
    ],
    "zh-Hant": [
      "反覆讀取同一個鍵，每次都要讀磁碟嗎？",
      "這裡用任務 ID 作為 Tarp 的鍵。假設記憶體只能存下兩筆大小相同的任務紀錄。你先讀了 042，再讀了 057，接著又讀了一遍 042。現在讀取 068，哪一筆會被移出記憶體？",
      "Tarp 會把讀到的值暫時留在記憶體裡，這就是快取。空間不足時，優先移出最久沒用過的值。這條規則叫做 LRU。",
      "移出的是 057，因為你剛讀過 042。057 仍然保存在磁碟上，下次需要時，Tarp 可以透過索引找到它，再讀一次。"
    ]
  }
}
);
