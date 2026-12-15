window.lessons.push(
{
  "id": "btree",
  "layer": 2,
  "term": "B+ tree",
  "source": "https://github.com/anaregdesign/tarp/blob/v0.26.0/docs/format.md#private-btree-files",
  "copy": {
    "ja": [
      "B+木はどうやってデータを探す？",
      "B+木はキーを順番に並べ、探す範囲を段階的に絞り込む索引です。Tarp は標準でこの索引を使うので、ファイルを先頭から読む必要がありません。",
      "例えば K2 を探すとき、K1〜K3 の範囲をたどると、最後のページ（葉）に着きます。K2 の記録はファイル F3 の先頭から 128 バイト先にあるとわかります。",
      "Tarp はデータを届いた順に追記するので、隣り合うキーの値が別のファイルに入ることもあります。キーだけを列挙する KeysRange なら、値を読まずに索引だけで済みます。"
    ],
    "en": [
      "How does a B+ tree find a record?",
      "A B+ tree is an index that keeps keys in order and narrows a search one range at a time. Tarp uses it by default to locate records without scanning entire files.",
      "To find K2, follow the K1–K3 range to the last page, called a leaf. Its entry for K2 points 128 bytes into file F3.",
      "Tarp appends data as it arrives, so neighboring keys can have values in different files. KeysRange lists keys from the index alone, without reading their values."
    ],
    "es": [
      "¿Cómo localiza un registro un árbol B+?",
      "Un árbol B+ es un índice que ordena las claves y acota la búsqueda por rangos. Tarp lo usa por defecto para localizar registros sin leer archivos enteros.",
      "Para buscar K2, sigue el rango K1–K3 hasta la página final, llamada hoja. La entrada de K2 señala una posición a 128 bytes del inicio de F3.",
      "Tarp añade los datos según llegan. Los valores de claves contiguas pueden estar en archivos distintos. KeysRange lista las claves usando solo el índice, sin leer los valores."
    ],
    "ko": [
      "B+ 트리는 어떻게 데이터를 찾을까요?",
      "B+ 트리는 키를 순서대로 정리하고 검색 범위를 단계별로 좁혀 가는 색인이에요. Tarp는 이 기본 색인으로 파일 전체를 읽지 않고도 기록을 찾아요.",
      "K2를 찾으려면 K1~K3 범위를 따라 마지막 페이지인 잎으로 가요. K2 항목을 보면 파일 F3의 시작점에서 128바이트 떨어진 위치에 기록이 있어요.",
      "Tarp는 데이터를 받은 순서대로 덧붙여서 이웃한 키의 값이 서로 다른 파일에 있을 수 있어요. KeysRange는 값을 읽지 않고 색인만으로 키 목록을 보여 줘요."
    ],
    "zh-Hans": [
      "B+ 树怎样查找记录？",
      "B+ 树是一种按键排序、逐步缩小查找范围的索引。Tarp 默认用它定位记录，无需从头扫描整个文件。",
      "查找 K2 时，沿 K1 到 K3 的分支找到最后一页（叶子页）。K2 的索引项指向文件 F3 开头往后 128 字节的位置。",
      "Tarp 按写入顺序追加数据，相邻键的值可能在不同文件中。KeysRange 只需读取索引就能列出键，无需读取对应的值。"
    ],
    "zh-Hant": [
      "B+ 樹怎麼查找紀錄？",
      "B+ 樹是一種依鍵排序、逐步縮小查找範圍的索引。Tarp 預設用它定位紀錄，無須從頭掃描整個檔案。",
      "查找 K2 時，沿著 K1 到 K3 的分支找到最後一頁（葉節點）。K2 的索引項目指向檔案 F3 開頭往後 128 位元組的位置。",
      "Tarp 依寫入順序加入資料，相鄰鍵的值可能在不同檔案中。KeysRange 只要讀取索引就能列出鍵，無須讀取對應的值。"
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
      "増分コンパクションで空き容量を増やすには？",
      "Tarp は値を更新するたびに新しい記録を追記します。古い記録が占める容量を少しずつ取り戻す作業が増分コンパクションです。",
      "K1 の値を v1 から v2 に更新しました。追記を終えたファイル F1 には古い v1 と、まだ必要な K2 の記録があります。Tarp は K2 の記録を F2 に移し、索引の保存先を更新します。",
      "移し替えには一時的な空き容量が必要です。バックアップが F1 を読んでいる間は、索引を更新した後も F1 を削除せずに待ちます。"
    ],
    "en": [
      "How does incremental compaction reclaim space?",
      "Tarp appends a new record whenever a value changes. Incremental compaction recovers the space taken by obsolete records in small steps.",
      "K1 changes from v1 to v2. File F1 is closed to new writes and contains the old v1 and a current record for K2. Tarp moves K2’s record to F2 and updates the index to point there.",
      "The move needs temporary space. If a backup is still reading the old file, Tarp waits to delete it even after the index points to the new one."
    ],
    "es": [
      "¿Cómo recupera espacio la compactación incremental?",
      "Tarp añade un registro cuando cambia un valor. La compactación incremental recupera poco a poco el espacio que ocupan los registros obsoletos.",
      "El valor de K1 cambia de v1 a v2. F1 ya no recibe escrituras y contiene el antiguo v1 y el registro vigente de K2. Tarp traslada el registro de K2 a F2 y actualiza el índice para que apunte allí.",
      "El traslado necesita espacio temporal. Si una copia de seguridad sigue leyendo el archivo antiguo, Tarp espera para borrarlo aunque el índice ya apunte al nuevo."
    ],
    "ko": [
      "증분 컴팩션은 어떻게 공간을 확보할까요?",
      "Tarp는 값이 바뀔 때마다 새 기록을 덧붙여요. 오래된 기록이 차지한 공간을 조금씩 회수하는 작업을 증분 컴팩션이라고 해요.",
      "K1의 값이 v1에서 v2로 바뀌었어요. 기록 추가가 끝난 파일 F1에는 옛 값 v1과 아직 필요한 K2의 기록이 있어요. Tarp는 K2의 기록을 F2로 옮기고 색인이 F2를 가리키게 해요.",
      "기록을 옮기는 동안에는 여유 공간이 필요해요. 백업 작업이 예전 파일을 읽고 있다면 색인을 바꾼 뒤에도 파일을 지우지 않고 기다려요."
    ],
    "zh-Hans": [
      "增量合并如何回收空间？",
      "Tarp 在值变化时追加一条新记录。增量合并会分批回收过期记录占用的空间。",
      "K1 的值从 v1 变为 v2。已停止追加的文件 F1 中既有旧值 v1，也有仍然有效的 K2 记录。Tarp 把 K2 的记录移到 F2，再将索引指向新位置。",
      "移动记录需要临时空间。如果备份程序还在读取旧文件，即使索引已经更新，Tarp 也会等它读完再删除。"
    ],
    "zh-Hant": [
      "增量合併如何回收空間？",
      "Tarp 在值變動時加上一筆新紀錄。增量合併會分批回收過時紀錄占用的空間。",
      "K1 的值從 v1 變為 v2。已停止寫入的檔案 F1 裡有舊值 v1，也有仍然有效的 K2 紀錄。Tarp 把 K2 的紀錄移到 F2，再將索引指向新位置。",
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
      "LRU はどのデータをキャッシュから外す？",
      "Tarp は一度読んだ値をメモリに一時保存して、読み直しを減らします。このキャッシュが埋まると、最後に使ってから最も時間がたった値を外します。これが LRU（Least Recently Used）です。",
      "同じ大きさの値を2件だけ保存できるとします。K1、K2、K1 の順に読みました。次に K3 を読むと、直前に使った K1 が残り、K2 が外れます。",
      "実際の上限はバイト数で決まります。K2 の値はディスクに残るので、次に必要なときは索引から保存先を探して読み直せます。"
    ],
    "en": [
      "Which value does LRU evict from the cache?",
      "Tarp keeps recently read values in memory to avoid repeated disk reads. When this cache fills up, LRU (least recently used) removes the value that has gone unused the longest.",
      "Suppose two equal-sized values fit. Read K1, K2 and then K1 again. Reading K3 now evicts K2 because you used K1 more recently.",
      "The actual limit is in bytes. K2’s value remains on disk, so Tarp can use the index to find it again."
    ],
    "es": [
      "¿Qué valor retira LRU de la caché?",
      "Tarp conserva en memoria los valores leídos para evitar lecturas repetidas del disco. Cuando se llena esta caché, LRU (Least Recently Used) retira el valor que lleva más tiempo sin usarse.",
      "Imagina que caben dos valores del mismo tamaño. Lees K1, luego K2 y otra vez K1. Al leer K3 se retira K2 porque has usado K1 más recientemente.",
      "El límite real se mide en bytes. El valor de K2 sigue en disco y Tarp puede volver a localizarlo con el índice."
    ],
    "ko": [
      "LRU는 캐시에서 어떤 값을 뺄까요?",
      "Tarp는 디스크를 반복해서 읽지 않도록 읽은 값을 메모리에 잠시 보관해요. 이 캐시가 가득 차면 마지막으로 사용한 지 가장 오래된 값을 빼요. 이 규칙이 LRU(Least Recently Used)예요.",
      "같은 크기의 값 두 개만 들어간다고 해 볼게요. K1, K2, K1 순서로 읽었어요. 이제 K3를 읽으면 방금 사용한 K1은 남고 K2는 빠져요.",
      "실제 용량 제한은 바이트 단위예요. K2의 값은 디스크에 남아 있어서 다음에 색인으로 위치를 찾아 다시 읽을 수 있어요."
    ],
    "zh-Hans": [
      "LRU 会从缓存中移出哪个值？",
      "Tarp 把读过的值暂存在内存中，减少重复读盘。缓存满时，LRU（Least Recently Used）先移出最久没用过的值。",
      "假设缓存能放两个大小相同的值。依次读取 K1、K2、K1。接着读取 K3 时，刚用过的 K1 会留下，K2 会被移出。",
      "实际容量上限按字节计算。K2 的值仍在磁盘上，下次可以通过索引找到它并重新读取。"
    ],
    "zh-Hant": [
      "LRU 會從快取中移出哪個值？",
      "Tarp 把讀過的值暫存在記憶體裡，減少重複讀取磁碟。快取滿時，LRU（Least Recently Used）先移出最久沒用過的值。",
      "假設快取能放兩個大小相同的值。依序讀取 K1、K2、K1。接著讀取 K3 時，剛用過的 K1 會留下，K2 會被移出。",
      "實際容量上限以位元組計算。K2 的值仍在磁碟上，下次可以透過索引找到它並重新讀取。"
    ]
  }
}
);
