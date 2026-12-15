window.lessons.push(
{
  "id": "btree",
  "layer": 2,
  "term": "B+ tree",
  "source": "https://github.com/anaregdesign/tarp/blob/v0.26.0/docs/format.md#private-btree-files",
  "copy": {
    "ja": [
      "042番の記録は、どのファイルのどこにある？",
      "記事を保存した順に書き足すと、連番の041番と042番が別々のファイルに入ることもあります。ここでは記事番号をそのままキーにしてみましょう。",
      "Tarp の標準の索引は、目次を何段にも重ねたような「B+木」です。たとえば「040〜049」の枝をたどると、末端の「葉」で042番のファイル番号と先頭からの位置がわかります。",
      "キーは索引の中で順番に並んでいます。040番から049番までの番号だけを一覧にするなら、記事の本文を一度も読む必要がありません。"
    ],
    "en": [
      "Which file holds post 042, and where?",
      "Posts are appended as they arrive, so 041 and 042 can end up in different files. For this example, use each post number as its key.",
      "Tarp’s default index is a B+ tree, like a table of contents with several levels. Follow a branch such as 040–049 to a final page called a leaf. The entry for 042 gives the file number and the position within it.",
      "The index keeps keys in order. To list just the numbers from 040 through 049, Tarp can skip reading the post bodies entirely."
    ],
    "es": [
      "¿En qué archivo está la entrada 042 y en qué posición?",
      "Las entradas se añaden según llegan. Por eso, la 041 y la 042 podrían estar en archivos distintos. En este ejemplo usamos el número de cada entrada como clave.",
      "El índice predeterminado de Tarp es un árbol B+, parecido a un índice de varios niveles. Sigue una rama como la del 040 al 049 hasta la última página, llamada hoja. Allí, la ficha de la clave 042 indica el número de archivo y la posición dentro de él.",
      "Las claves están ordenadas en el índice. Para listar solo los números del 040 al 049, Tarp puede ahorrarse la lectura del texto de las entradas."
    ],
    "ko": [
      "042번 글은 어느 파일의 어디에 있을까요?",
      "글을 저장한 순서대로 덧붙이다 보면 041번과 042번이 서로 다른 파일에 들어갈 수도 있어요. 여기서는 글 번호를 그대로 키로 써 볼게요.",
      "Tarp의 기본 색인은 목차를 여러 층으로 나눈 듯한 B+ 트리예요. 예를 들어 040~049번을 담당하는 가지를 따라가면 마지막에 ‘잎’이라는 페이지가 나와요. 거기서 042번이 담긴 파일 번호와 파일 안의 위치를 알 수 있어요.",
      "색인에는 키가 순서대로 정리돼 있어요. 040번부터 049번까지 번호만 나열하려면 글 본문을 한 번도 읽지 않아도 돼요."
    ],
    "zh-Hans": [
      "042 号文章在哪个文件的什么位置？",
      "文章按保存的先后顺序追加，041 和 042 可能分散在不同的文件里。这里把文章编号直接当作键。",
      "Tarp 默认用 B+ 树做索引，就像一本有多级目录的书。沿着 040 到 049 这样的分支找到最末端的“叶子页”，就能查到 042 对应的文件编号，以及它离文件开头有多远。",
      "索引里的键已经排好序。如果只想列出 040 到 049 之间的编号，Tarp 连一篇文章的正文都不用读。"
    ],
    "zh-Hant": [
      "042 號文章在哪個檔案的什麼位置？",
      "文章按儲存的先後順序加入，041 和 042 可能分散在不同的檔案裡。這裡直接用文章編號當作鍵。",
      "Tarp 預設用 B+ 樹做索引，就像一本有多層目錄的書。沿著 040 到 049 這樣的分支找到最末端的「葉節點」，就能查到 042 對應的檔案編號，以及它離檔案開頭有多遠。",
      "索引裡的鍵已經排好順序。如果只想列出 040 到 049 之間的編號，Tarp 連一篇文章的內文都不用讀。"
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
      "古いタイトルが残るファイルを、いつ消せる？",
      "042番のタイトルを同じキーで何度も書き直しました。最初の記録はもう使いませんが、同じファイルには今も必要な057番が入っています。",
      "Tarp は追記を終えたファイルから、整理の効果が大きいものを選びます。057番など必要な記録を新しいファイルに移し、索引の参照先を切り替えます。少しずつ進めるこの作業が「増分コンパクション」です。",
      "移し替えには一時的な空き容量が必要です。バックアップが古いファイルを読んでいる間は、整理が済んでも削除を待ちます。"
    ],
    "en": [
      "When can the file with the old title go?",
      "You’ve changed the title of 042 several times under the same key. The first record is obsolete, but its file also holds post 057, which readers still need.",
      "Tarp picks files that are closed to new writes and worth cleaning. It moves the records it still needs, including 057, to a new file and redirects the index. Doing this a little at a time is called incremental compaction.",
      "The move needs temporary space. If a backup is still reading the old file, Tarp waits to delete it even after the index points to the new one."
    ],
    "es": [
      "¿Cuándo se puede borrar el archivo con el título anterior?",
      "Has cambiado varias veces el título de la entrada 042 con la misma clave. El primer registro ya sobra, pero su archivo también contiene la entrada 057, que aún hace falta.",
      "Entre los archivos que ya no reciben datos, Tarp elige los que vale la pena reorganizar. Traslada los registros necesarios, incluido el 057, a otro archivo y actualiza el índice. Hacerlo poco a poco se llama compactación incremental.",
      "El traslado necesita espacio temporal. Si una copia de seguridad sigue leyendo el archivo antiguo, Tarp espera para borrarlo aunque el índice ya apunte al nuevo."
    ],
    "ko": [
      "예전 제목이 남은 파일은 언제 지울 수 있을까요?",
      "같은 키로 042번의 제목을 여러 번 바꿨어요. 첫 기록은 더 이상 쓰지 않지만 같은 파일 안에 아직 필요한 057번 글도 있어요.",
      "Tarp는 더 이상 새 기록을 추가하지 않는 파일 중 정리 효과가 큰 것을 골라요. 057번처럼 필요한 기록은 새 파일로 옮기고 색인이 새 위치를 가리키게 해요. 이렇게 조금씩 정리하는 작업을 ‘증분 컴팩션’이라고 해요.",
      "기록을 옮기는 동안에는 여유 공간이 필요해요. 백업 작업이 예전 파일을 읽고 있다면 색인을 바꾼 뒤에도 파일을 지우지 않고 기다려요."
    ],
    "zh-Hans": [
      "旧标题所在的文件什么时候能删？",
      "你用同一个键改了好几次 042 的标题。最早的记录已经没用了，可同一个文件里还有读者需要的 057。",
      "Tarp 从已停止追加数据的文件中挑出值得整理的文件，把 057 等仍然需要的记录移到新文件里，再把索引指向新位置。这样分批整理的过程叫作“增量合并”。",
      "搬移记录需要临时空间。如果备份任务还在读取旧文件，即使索引已经更新，Tarp 也会等它读完再删除。"
    ],
    "zh-Hant": [
      "舊標題所在的檔案什麼時候能刪？",
      "你用同一個鍵改了好幾次 042 的標題。最早的紀錄已經用不到了，可是同一個檔案裡還有讀者需要的 057。",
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
      "何度も開く記事は、毎回ディスクから読む？",
      "メモリに記事2件分だけ置けるとします。同じ大きさの記事を042番、057番、もう一度042番の順に読みました。次に068番を開くと、どれがメモリから外れるでしょう？",
      "Tarp は読み出した値をメモリに一時保存します。これがキャッシュです。空きが足りないとき、最後に使ってから最も時間がたったものを外す方式を LRU と呼びます。",
      "答えは057番。042番は直前に読みました。057番もディスクには残っているので、次に必要なときは索引をたどって読み直せます。"
    ],
    "en": [
      "Does every visit to a post require a disk read?",
      "Imagine room in memory for just two equally sized posts. You read 042, then 057, then 042 again. When you open 068, which one leaves memory?",
      "Tarp temporarily keeps values in memory in a cache. When it needs space, it drops the value that has gone the longest without a visit. This rule is called least recently used, or LRU.",
      "Out goes 057. You just read 042. Post 057 still lives on disk, so the next time someone asks for it, Tarp can follow the index and read it again."
    ],
    "es": [
      "¿Hace falta leer el disco cada vez que abres una entrada?",
      "Imagina que en la memoria solo caben dos entradas del mismo tamaño. Lees la 042, luego la 057 y otra vez la 042. Al abrir la 068, ¿cuál sale de la memoria?",
      "Tarp guarda temporalmente los valores en una zona de memoria llamada caché. Cuando necesita espacio, retira el valor que lleva más tiempo sin usarse. Esta regla se conoce como LRU.",
      "Sale la 057. Acabas de leer la 042. La 057 sigue en el disco, así que la próxima vez Tarp podrá localizarla en el índice y volver a leerla."
    ],
    "ko": [
      "자주 여는 글도 매번 디스크에서 읽을까요?",
      "메모리에 같은 크기의 글 두 편만 들어간다고 해 볼게요. 042번, 057번을 읽고 다시 042번을 읽었어요. 이제 068번을 열면 어떤 글이 메모리에서 빠질까요?",
      "Tarp는 읽은 값을 메모리에 잠시 보관해요. 이 공간을 캐시라고 해요. 자리가 부족할 때 마지막으로 읽은 지 가장 오래된 값을 빼는 방식이 LRU예요.",
      "정답은 057번이에요. 042번은 방금 읽었으니까요. 057번도 디스크에는 그대로 남아 있어 다음에 필요하면 색인을 따라가 다시 읽을 수 있어요."
    ],
    "zh-Hans": [
      "反复打开同一篇文章，每次都要读磁盘吗？",
      "假设内存只放得下两篇大小相同的文章。你先读了 042，再读了 057，然后又读了一遍 042。现在打开 068，哪一篇会被移出内存？",
      "Tarp 会把读到的值暂时保存在内存里，这就是缓存。空间不足时，优先移出最久没用过的值。这条规则叫作 LRU。",
      "移出的是 057，因为你刚读过 042。057 仍然保存在磁盘上，下次需要时，Tarp 可以通过索引找到它，再读一次。"
    ],
    "zh-Hant": [
      "反覆打開同一篇文章，每次都要讀磁碟嗎？",
      "假設記憶體只放得下兩篇大小相同的文章。你先讀了 042，再讀了 057，接著又讀了一遍 042。現在打開 068，哪一篇會被移出記憶體？",
      "Tarp 會把讀到的值暫時留在記憶體裡，這就是快取。空間不足時，優先移出最久沒用過的值。這條規則叫做 LRU。",
      "移出的是 057，因為你剛讀過 042。057 仍然保存在磁碟上，下次需要時，Tarp 可以透過索引找到它，再讀一次。"
    ]
  }
}
);
