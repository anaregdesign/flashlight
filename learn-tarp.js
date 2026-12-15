window.lessons.push(
{
  "id": "btree",
  "layer": 2,
  "term": "B+ tree",
  "source": "https://github.com/anaregdesign/tarp/blob/v0.26.0/docs/format.md#private-btree-files",
  "copy": {
    "ja": [
      "001番の記録は、どのファイルのどこにある？",
      "本の ID を検索キーに使う例です。Tarp は届いた順にデータを書き足すため、001 番と 002 番が別のファイルに入ることもあります。",
      "B+木は、キーの範囲を少しずつ絞り込む索引です。Tarp は標準でこの索引を使います。001〜005 の範囲をたどると、最後のページ（葉）で 001 の位置がわかります。ここではファイル F3 の先頭から 128 バイト先です。",
      "キーは索引の中で順番に並んでいます。001番から005番までの番号だけを一覧にするなら、各キーの値を一度も読む必要がありません。"
    ],
    "en": [
      "Which file holds record 001, and where?",
      "Here each library copy’s ID is its lookup key. Tarp appends records as they arrive, so 001 and 002 can end up in different files.",
      "A B+ tree is an index that narrows the search by key range. Tarp uses it by default. Follow 001–005 to a final page called a leaf. Its entry for 001 points 128 bytes into file F3.",
      "The index keeps keys in order. To list just the numbers from 001 through 005, Tarp can skip reading the values entirely."
    ],
    "es": [
      "¿En qué archivo está el registro 001 y en qué posición?",
      "Aquí usamos el ID de cada ejemplar como clave. Tarp añade los registros según llegan, así que 001 y 002 pueden estar en archivos distintos.",
      "Un árbol B+ es un índice que acota la búsqueda por rangos de claves. Tarp lo usa por defecto. El rango 001–005 lleva a una página final llamada hoja. Allí la clave 001 señala una posición a 128 bytes del inicio de F3.",
      "Las claves están ordenadas en el índice. Para listar solo los números del 001 al 005, Tarp puede ahorrarse la lectura de los valores."
    ],
    "ko": [
      "001번 기록은 어느 파일의 어디에 있을까요?",
      "여기서는 책 한 권마다 붙인 ID를 검색 키로 써요. Tarp는 기록이 들어온 순서대로 덧붙여서 001번과 002번이 다른 파일에 들어갈 수도 있어요.",
      "B+ 트리는 키 범위를 좁혀 가며 찾는 색인이에요. Tarp의 기본 색인이죠. 001~005 범위를 따라가면 마지막 페이지(잎)에 001의 위치가 나와요. 파일 F3의 시작점에서 128바이트 떨어져 있어요.",
      "색인에는 키가 순서대로 정리돼 있어요. 001번부터 005번까지 번호만 나열하려면 값을 한 번도 읽지 않아도 돼요."
    ],
    "zh-Hans": [
      "001 号记录在哪个文件的什么位置？",
      "这里用每本书的馆藏编号作为键。Tarp 按写入顺序追加记录，001 和 002 可能在不同文件里。",
      "B+ 树是一种逐步缩小键范围的索引，Tarp 默认使用它。沿 001 到 005 的分支找到最后一页（叶子页），就能查到 001 的记录在文件 F3 开头往后 128 字节处。",
      "索引里的键已经排好序。如果只想列出 001 到 005 之间的编号，Tarp 不必读取任何值。"
    ],
    "zh-Hant": [
      "001 號紀錄在哪個檔案的什麼位置？",
      "這裡用每本書的館藏編號作為鍵。Tarp 依寫入順序加入紀錄，001 和 002 可能在不同檔案裡。",
      "B+ 樹是一種逐步縮小鍵範圍的索引，Tarp 預設使用它。沿著 001 到 005 的分支找到最後一頁（葉節點），就能查到 001 的紀錄在檔案 F3 開頭往後 128 位元組處。",
      "索引裡的鍵已經排好順序。如果只想列出 001 到 005 之間的編號，Tarp 不必讀取任何值。"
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
      "本の ID をキーにする例です。001 番を貸し出すと、Tarp は「貸出中」の記録を追記します。ファイル F1 には 001 番の古い「貸出可能」と、今も必要な 002 番の記録が残ります。",
      "使わなくなった記録を少しずつ整理するのが「増分コンパクション」です。Tarp は追記を終えたファイルの中から、古い記録の多い F1 を選びます。002 番を F2 に移し、索引も 002 番の新しい保存先を指すように更新します。",
      "移し替えには一時的な空き容量が必要です。バックアップが古いファイルを読んでいる間は、整理が済んでも削除を待ちます。"
    ],
    "en": [
      "When can Tarp delete a file containing old data?",
      "In this example Tarp uses a library copy’s ID as its key. Checking out 001 appends a new record. File F1 still holds 001’s old availability and the current record for 002.",
      "Incremental compaction reclaims space a few files at a time. Tarp chooses F1 because it no longer receives writes and has unused space. It moves 002 to F2 and updates the index to point there.",
      "The move needs temporary space. If a backup is still reading the old file, Tarp waits to delete it even after the index points to the new one."
    ],
    "es": [
      "¿Cuándo se puede borrar el archivo con el valor anterior?",
      "Aquí la clave en Tarp es el ID de cada ejemplar. Al prestar el 001 se añade un registro. F1 conserva el estado anterior de 001 y el registro vigente de 002.",
      "La compactación incremental recupera espacio poco a poco. Tarp elige F1 porque ya no recibe datos y contiene registros obsoletos. Mueve 002 a F2 y actualiza el índice para que apunte a F2.",
      "El traslado necesita espacio temporal. Si una copia de seguridad sigue leyendo el archivo antiguo, Tarp espera para borrarlo aunque el índice ya apunte al nuevo."
    ],
    "ko": [
      "예전 값이 남은 파일은 언제 지울 수 있을까요?",
      "여기서는 책 한 권마다 붙인 ID를 Tarp의 키로 써요. 001번을 빌려주면 대출 중이라는 기록이 추가돼요. 파일 F1에는 001번의 이전 상태와 지금도 필요한 002번 기록이 남아 있어요.",
      "증분 컴팩션은 조금씩 파일을 정리해 공간을 확보하는 작업이에요. Tarp는 더 이상 쓰지 않는 기록이 있고 새 기록을 추가하지 않는 F1을 골라요. 002번을 F2로 옮기고 색인이 F2를 가리키게 해요.",
      "기록을 옮기는 동안에는 여유 공간이 필요해요. 백업 작업이 예전 파일을 읽고 있다면 색인을 바꾼 뒤에도 파일을 지우지 않고 기다려요."
    ],
    "zh-Hans": [
      "旧值所在的文件什么时候能删？",
      "这里用每本书的馆藏编号作为键。借出 001 后，Tarp 追加一条已借出记录。文件 F1 中还保留着 001 之前的可借记录和仍然有效的 002 号书的记录。",
      "增量合并就是分批整理文件，腾出空间。Tarp 选择已经停止追加且有旧记录的 F1，把仍需保留的 002 移到 F2，再更新索引，让它指向 F2。",
      "移动记录需要临时空间。如果备份程序还在读取旧文件，即使索引已经更新，Tarp 也会等它读完再删除。"
    ],
    "zh-Hant": [
      "舊值所在的檔案什麼時候能刪？",
      "這裡用每本書的館藏編號作為鍵。借出 001 後，Tarp 加上一筆已借出的紀錄。檔案 F1 中還保留著 001 之前的可借紀錄和仍然有效的 002 號書的紀錄。",
      "增量合併就是分批整理檔案，騰出空間。Tarp 選擇已停止寫入且有舊紀錄的 F1，把仍需保留的 002 移到 F2，再更新索引，讓它指向 F2。",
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
      "本の ID をキーにします。貸出状況を2冊分だけメモリに置けるとします。001、002、001 の順に調べてから、003 を読みます。",
      "Tarp は読み出した値をメモリに一時保存します。これがキャッシュです。LRU（Least Recently Used）は、最後に使ってから最も時間がたった値を外すルールです。",
      "直前に読んだ 001 を残し、002 を外します。002 はディスクに残るので、次に必要なときは索引から探せます。"
    ],
    "en": [
      "What leaves memory when the cache fills up?",
      "Here a copy’s ID is its key. The cache holds two equal-sized availability records. You check 001, then 002, then 001 again. Now you check 003.",
      "Tarp keeps recently read values in memory, in a cache. LRU (least recently used) removes the value that has gone the longest without use.",
      "Tarp keeps 001 and removes 002 from the cache. The index can still locate 002 on disk."
    ],
    "es": [
      "¿Qué dato se retira cuando se llena la memoria?",
      "Cada ejemplar tiene su ID como clave. En memoria caben dos registros de disponibilidad del mismo tamaño. Consultas 001, 002, otra vez 001 y por último 003.",
      "Tarp guarda los valores leídos en una zona de memoria llamada caché. LRU (Least Recently Used) retira el valor que lleva más tiempo sin usarse.",
      "Tarp retira el registro 002 porque acabas de consultar 001. El 002 sigue en disco y Tarp puede localizarlo con el índice."
    ],
    "ko": [
      "메모리가 가득 차면 어떤 데이터를 뺄까요?",
      "책 한 권마다 붙인 ID가 키예요. 메모리에 두 권의 대출 상태만 보관할 수 있어요. 001, 002, 001 순으로 조회한 뒤 003을 읽어요.",
      "Tarp는 읽은 값을 메모리에 잠시 보관해요. 이 공간이 캐시예요. LRU(Least Recently Used)는 마지막으로 읽은 지 가장 오래된 값을 빼는 규칙이에요.",
      "정답은 002번이에요. 001번은 방금 읽었으니까요. 002번도 디스크에는 그대로 남아 있어 다음에 필요하면 색인을 따라가 다시 읽을 수 있어요."
    ],
    "zh-Hans": [
      "内存满了，先移出哪条记录？",
      "这里用每本书的馆藏编号作为键。内存只能存下两本书的借阅状态。你依次查询 001、002、001，接着要查 003。",
      "Tarp 把读过的值暂存在内存里，这就是缓存。LRU（Least Recently Used）会先移出最久没用过的值。",
      "移出的是 002，因为你刚读过 001。002 仍然保存在磁盘上，下次需要时，Tarp 可以通过索引找到它，再读一次。"
    ],
    "zh-Hant": [
      "記憶體滿了，先移出哪筆紀錄？",
      "這裡用每本書的館藏編號作為鍵。記憶體只能存下兩本書的借閱狀態。你依序查詢 001、002、001，接著要查 003。",
      "Tarp 把讀過的值暫存在記憶體裡，這就是快取。LRU（Least Recently Used）會先移出最久沒用過的值。",
      "移出的是 002，因為你剛讀過 001。002 仍然保存在磁碟上，下次需要時，Tarp 可以透過索引找到它，再讀一次。"
    ]
  }
}
);
