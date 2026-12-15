window.lessons.push(
  {
    id: "wire", layer: 0, term: "ConnectRPC · Protobuf",
    source: "https://github.com/anaregdesign/flashlight/blob/main/docs/database-design.md#2-rpc-contract",
    copy: {
      ja: [
        "名前だけを取得するには？",
        "アプリが items コレクションのドキュメント 042 から名前「Atlas」を表示します。長い説明文までダウンロードする必要はあるでしょうか？",
        "アプリは ConnectRPC を使って、別のサーバーで動く Flashlight の Get を呼び出します。リクエストとレスポンスの形式や、各値の型を定めるのが Protobuf です。",
        "取得する項目を選ぶフィールドマスクに name だけを指定すると、ドキュメントのキーと作成・更新時刻のほかには name だけが届きます。description を省いた分、通信量が減ります。"
      ],
      en: [
        "How do you request just the name?",
        "An app needs to display “Atlas”, the name of document 042 in the items collection. Does it have to download the long description too?",
        "The app uses ConnectRPC to call Get on a separate Flashlight server. Protobuf defines the shape of the request and the reply, including the types of values each can carry.",
        "A field mask lists the fields the app wants. If it selects only name, the reply contains the document key, creation and update timestamps, and name. Leaving out description saves bandwidth."
      ],
      es: [
        "¿Cómo se pide solo el nombre?",
        "Una aplicación necesita mostrar «Atlas», el nombre del documento 042 de la colección items. ¿Tiene que descargar también la descripción completa?",
        "La aplicación usa ConnectRPC para llamar a Get en otro servidor que ejecuta Flashlight. Protobuf define la estructura de la petición y la respuesta, incluidos los tipos de datos.",
        "Una máscara de campos indica qué datos necesita la aplicación. Si elige solo name, recibe la clave del documento, las fechas de creación y actualización y el campo name. Al omitir description, se transmiten menos datos."
      ],
      ko: [
        "이름만 요청하려면 어떻게 할까요?",
        "앱에서 items 컬렉션에 있는 042번 문서의 이름인 ‘Atlas’를 표시하려고 해요. 긴 설명까지 받아야 할까요?",
        "앱은 ConnectRPC를 이용해 다른 서버에서 실행 중인 Flashlight의 Get을 호출해요. Protobuf는 요청과 응답의 구조와 각 값의 자료형을 정해 줘요.",
        "원하는 항목을 고르는 ‘필드 마스크’에 name만 지정해 보세요. 문서 키와 생성 및 수정 시각 외에는 name만 받아요. description을 빼면 주고받는 데이터가 줄어들어요."
      ],
      "zh-Hans": [
        "怎样只获取名称？",
        "应用要显示 items 集合中 042 号文档的名称“Atlas”。还需要下载很长的说明吗？",
        "应用通过 ConnectRPC 调用另一台服务器上 Flashlight 的 Get 方法。Protobuf 规定请求和响应的结构，以及每个值的数据类型。",
        "应用可以用“字段掩码”列出需要的字段。如果只选 name，返回的内容就是文档的键、创建和更新时间以及 name 字段。省去 description，就能减少传输的数据量。"
      ],
      "zh-Hant": [
        "怎麼只取得名稱？",
        "應用程式要顯示 items 集合中 042 號文件的名稱「Atlas」。還需要下載很長的說明嗎？",
        "應用程式透過 ConnectRPC 呼叫另一台伺服器上 Flashlight 的 Get 方法。Protobuf 定義請求與回應的結構，以及每個值的資料型別。",
        "應用程式可以用「欄位遮罩」列出需要的欄位。只選 name，就會收到文件的鍵、建立和更新時間，以及 name 欄位。省去 description，就能減少傳輸的資料量。"
      ]
    }
  },
  {
    id: "apply", layer: 0, term: "Apply · update_time",
    source: "https://github.com/anaregdesign/flashlight/blob/main/docs/database-design.md#conditional-operations",
    copy: {
      ja: [
        "2つのクライアントが同じドキュメントを編集したら？",
        "クライアント A が items の 042 を読み出したあと、クライアント B が名前を Atlas から Nova に変えました。A が古い内容を丸ごと保存すると、名前が Atlas に戻りかねません。",
        "そこで A は、読み出したときに受け取った更新時刻（update_time）を保存時の条件にします。Flashlight は今の更新時刻と一致する場合にだけ変更を受け付けます。",
        "042 と別のドキュメントの変更を1回の Apply にまとめると、条件が合わないときは両方とも更新されません。これが「原子性」です。A は最新版を読み直し、B の変更を残して修正できます。"
      ],
      en: [
        "What if two clients edit the same document?",
        "Client A reads document 042 in items. Client B then changes its name from Atlas to Nova. Saving A’s old copy in full could change the name back to Atlas.",
        "A can send the update_time it received on the read as a condition on the save. Flashlight accepts the edit only if that timestamp still matches.",
        "Group changes to 042 and another document in one Apply request. If the condition fails, neither changes. This all-or-nothing rule is called atomicity. A can reread the latest version and merge the edits."
      ],
      es: [
        "¿Y si dos clientes editan el mismo documento?",
        "El cliente A lee el documento 042 de items. Después, el cliente B cambia el nombre de Atlas a Nova. Si A guarda su copia anterior completa, el nombre podría volver a ser Atlas.",
        "A puede poner como condición la hora de actualización (update_time) que recibió al leer el documento. Flashlight solo acepta los cambios si esa hora sigue coincidiendo.",
        "Si A agrupa los cambios del documento 042 y de otro documento en una petición Apply y la condición falla, ambos quedan intactos. Esta regla de todo o nada se llama atomicidad. A puede leer la versión más reciente y combinar los cambios."
      ],
      ko: [
        "두 클라이언트가 같은 문서를 고치면 어떻게 될까요?",
        "클라이언트 A가 items의 042번 문서를 읽은 뒤 클라이언트 B가 이름을 Atlas에서 Nova로 바꿨어요. A가 이전 버전 전체를 저장하면 이름이 Atlas로 되돌아갈 수 있어요.",
        "A는 문서를 읽을 때 받은 수정 시각(update_time)을 저장 조건으로 걸 수 있어요. Flashlight는 이 시각이 현재 문서의 수정 시각과 일치할 때만 변경을 받아들여요.",
        "042번 문서와 다른 문서의 변경을 한 번의 Apply 요청으로 묶으면 조건이 맞지 않을 때 둘 다 바뀌지 않아요. 이를 ‘원자성’이라고 해요. A는 최신 버전을 다시 읽고 수정 내용을 합칠 수 있어요."
      ],
      "zh-Hans": [
        "两个客户端同时编辑同一份文档怎么办？",
        "客户端 A 读取 items 中的 042 号文档后，客户端 B 将名称从 Atlas 改为 Nova。如果 A 保存整份旧副本，名称就可能变回 Atlas。",
        "A 可以把读取时收到的更新时间（update_time）作为保存条件。只有它与当前文档的更新时间一致，Flashlight 才会接受修改。",
        "把 042 号文档和另一份文档的变更放在同一次 Apply 请求里，如果条件不满足，两份文档都不会改变。这种要么全做、要么全不做的性质叫作“原子性”。A 可以重新读取最新版本，合并双方的修改。"
      ],
      "zh-Hant": [
        "兩個用戶端同時編輯同一份文件怎麼辦？",
        "用戶端 A 讀取 items 中的 042 號文件後，用戶端 B 將名稱從 Atlas 改為 Nova。如果 A 儲存整份舊副本，名稱就可能變回 Atlas。",
        "A 可以把讀取時收到的更新時間（update_time）當作儲存條件。只有它和目前文件的更新時間一致，Flashlight 才會接受修改。",
        "把 042 號文件和另一份文件的變更放進同一次 Apply 請求裡，如果條件不符，兩份文件都不會改變。這種要做就全做的特性稱為「原子性」。A 可以重新讀取最新版，合併雙方的修改。"
      ]
    }
  },
  {
    id: "projections", layer: 0, term: "Projection · Count",
    source: "https://github.com/anaregdesign/flashlight/blob/main/docs/changes.md#query-and-count",
    copy: {
      ja: [
        "有効にしたのに、件数がまだ12件なのはなぜ？",
        "items で有効なドキュメントは12件です。042 の状態を inactive から active に変えると、Get ではすぐに新しい状態を確認できても、Count はまだ12件を返すことがあります。",
        "この例では、状態別の索引と件数をバックグラウンドで更新します。変更通知を受けて元のドキュメントを読み直し、検索や集計のためのデータを作る処理を「プロジェクション」と呼びます。",
        "Count は保存済みの件数を読むので、毎回すべてのドキュメントを数えずに済みます。非同期の更新が追いついたあとで読み直すと、13件と表示されます。"
      ],
      en: [
        "Why does the active count still show 12?",
        "The items collection has 12 active documents. You change 042 from inactive to active. Get shows the new status immediately, but Count can still return 12.",
        "In this example, a background worker maintains an index and a count for each status. On a change notice, it rereads the original document and updates a view built from it. That view is called a projection.",
        "Count reads the stored total, saving a recount on every request. The worker runs asynchronously, so the next request shows 13 once it catches up."
      ],
      es: [
        "¿Por qué sigue habiendo 12 documentos activos?",
        "La colección items tiene 12 documentos activos. Cambias el estado de 042 de inactive a active. Get muestra el nuevo estado de inmediato, pero Count aún puede devolver 12.",
        "En este ejemplo, un programa en segundo plano mantiene un índice y un contador por estado. Cuando recibe un aviso de cambio, vuelve a leer el documento y actualiza una vista creada a partir de él. Esa vista se llama proyección.",
        "Count lee el total guardado y evita contar todos los documentos en cada petición. Como el proceso es asíncrono, la siguiente consulta mostrará 13 cuando el programa se ponga al día."
      ],
      ko: [
        "활성 문서가 왜 아직 12개일까요?",
        "items 컬렉션에는 활성 문서가 12개 있어요. 042번 문서의 상태를 inactive에서 active로 바꾸면 Get으로는 바로 새 상태를 확인할 수 있지만 Count는 여전히 12를 반환할 수 있어요.",
        "이 예제에서는 백그라운드 프로그램이 상태별로 색인과 문서 수를 관리해요. 변경 알림을 받으면 원본 문서를 다시 읽고 검색과 집계에 쓰는 데이터를 갱신해요. 이렇게 원본에서 따로 만든 데이터를 ‘프로젝션’이라고 불러요.",
        "Count는 저장해 둔 합계를 읽으므로 요청할 때마다 문서를 전부 세지 않아도 돼요. 이 작업은 비동기로 진행돼요. 프로그램이 갱신을 마친 뒤 다시 조회하면 13개로 나와요."
      ],
      "zh-Hans": [
        "为什么激活后仍然只显示 12 份文档？",
        "items 集合中有 12 份已激活的文档。你把 042 号文档的状态从 inactive 改为 active。Get 可以立即读到新状态，Count 却可能仍然返回 12。",
        "这个例子让后台程序按状态维护索引和计数。程序收到变更通知后，重新读取原文档，更新根据它生成的查询和统计数据。这些数据叫作“投影”。",
        "Count 直接读取保存好的总数，省去了每次请求时重新统计所有文档的工作。后台程序异步运行，等它处理完这次更新，再查询就会看到 13 份。"
      ],
      "zh-Hant": [
        "為什麼啟用後仍然只顯示 12 份文件？",
        "items 集合中有 12 份已啟用的文件。你把 042 號文件的狀態從 inactive 改為 active。Get 可以立即讀到新狀態，Count 卻可能仍然傳回 12。",
        "這個範例讓背景程式依狀態維護索引和計數。程式收到變更通知，就會重新讀取原始文件，更新依據它產生的查詢和統計資料。這些資料稱為「投影」。",
        "Count 直接讀取儲存好的總數，省去每次請求時重新統計所有文件的工夫。背景程式採非同步方式執行，等它處理完這次更新，再查詢就會看到 13 份。"
      ]
    }
  }
);
