window.lessons.push(
  {
    id: "wire", layer: 0, term: "ConnectRPC · Protobuf",
    source: "https://github.com/anaregdesign/flashlight/blob/main/docs/database-design.md#2-rpc-contract",
    copy: {
      ja: [
        "タスクの名前だけを取得するには？",
        "タスク管理アプリでは、タスク1件を1つのドキュメントとして items というコレクションに保存しています。ID が 042 のタスクの名前は「Atlas」です。一覧に名前だけを表示する場合も、長い説明文まで受け取る必要があるでしょうか？",
        "アプリは Flashlight に「items の 042 を読みたい」と Get で要求します。このようにサーバーの処理を呼び出すために使うのが ConnectRPC です。要求や応答の形式と、各項目の型は Protobuf で定義します。",
        "Get で受け取る項目の一覧を「フィールドマスク」と呼びます。ここに name だけを指定すると、Flashlight は名前の「Atlas」と、ドキュメントのキー、作成時刻、更新時刻を返します。説明文（description）を省いた分、通信量が減ります。"
      ],
      en: [
        "How can an app fetch just a task’s name?",
        "A task manager saves each task as a document in a collection called items. Task 042 is named Atlas. To show its name in a list, does the app have to download its long description too?",
        "The app uses ConnectRPC to call Get on a separate Flashlight server. Protobuf defines the shape of the request and the reply, including the types of values each can carry.",
        "A field mask lists the fields the app wants. If it selects only name, the reply contains the document key, creation and update timestamps, and name. Leaving out description saves bandwidth."
      ],
      es: [
        "¿Cómo puede una aplicación pedir solo el nombre de una tarea?",
        "Una aplicación guarda cada tarea como un documento de la colección items. La tarea 042 se llama Atlas. Para mostrar el nombre en la lista, ¿tiene que descargar también la descripción completa?",
        "La aplicación usa ConnectRPC para llamar a Get en otro servidor que ejecuta Flashlight. Protobuf define la estructura de la petición y la respuesta, incluidos los tipos de datos.",
        "Una máscara de campos indica qué datos necesita la aplicación. Si elige solo name, recibe la clave del documento, las fechas de creación y actualización y el campo name. Al omitir description, se transmiten menos datos."
      ],
      ko: [
        "작업 이름만 가져오려면 어떻게 할까요?",
        "작업 관리 앱은 작업 하나를 문서 하나로 만들어 items 컬렉션에 저장해요. 042번 작업의 이름은 Atlas예요. 목록에 이름만 표시할 때도 긴 설명까지 내려받아야 할까요?",
        "앱은 ConnectRPC를 이용해 다른 서버에서 실행 중인 Flashlight의 Get을 호출해요. Protobuf는 요청과 응답의 구조와 각 값의 자료형을 정해 줘요.",
        "원하는 항목을 고르는 ‘필드 마스크’에 name만 지정해 보세요. 문서 키와 생성 및 수정 시각 외에는 name만 받아요. description을 빼면 주고받는 데이터가 줄어들어요."
      ],
      "zh-Hans": [
        "怎样只获取任务名称？",
        "任务管理应用把每个任务作为一份文档保存在 items 集合里。042 号任务的名称是 Atlas。要在列表里显示名称，还需要下载完整的任务说明吗？",
        "应用通过 ConnectRPC 调用另一台服务器上 Flashlight 的 Get 方法。Protobuf 规定请求和响应的结构，以及每个值的数据类型。",
        "应用可以用“字段掩码”列出需要的字段。如果只选 name，返回的内容就是文档的键、创建和更新时间以及 name 字段。省去 description，就能减少传输的数据量。"
      ],
      "zh-Hant": [
        "怎麼只取得任務名稱？",
        "任務管理應用程式將每項任務存成一份文件，放在 items 集合裡。042 號任務的名稱是 Atlas。要在清單中顯示名稱，還需要下載完整的任務說明嗎？",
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
        "2つのアプリが同じタスクを編集したら？",
        "アプリ A がタスク一覧（items）から ID が 042 のタスク「Atlas」を開きました。その後、アプリ B がタスク名を「Nova」に変更します。A が手元の古いドキュメントを丸ごと保存すると、名前が「Atlas」に戻ってしまいます。",
        "A は読み出した版の最終更新時刻（update_time）を保存の条件にできます。A が読んだ版は 09:00、B が保存した版は 09:03 の更新です。時刻が一致しないので、Flashlight は A の上書きを拒否します。",
        "タスクのドキュメントを2件まとめて変更するには、1回の Apply で両方の変更を依頼します。片方でも条件が合わなければ、どちらも更新されません。この性質を「原子性」と呼びます。A は最新版を読み直して、B の変更を残したまま編集できます。"
      ],
      en: [
        "What if two apps edit the same task?",
        "App A opens task 042, named Atlas, in the items task list. App B then renames the task Nova. If A saves its old copy of the entire task document, the name could change back to Atlas.",
        "A can ask Flashlight to save only if the last update time (update_time) still matches the version it read. A read the 09:00 version. B saved at 09:03, so Flashlight rejects A’s attempted overwrite.",
        "Group changes to 042 and another document in one Apply request. If the condition fails, neither changes. This all-or-nothing rule is called atomicity. A can reread the latest version and merge the edits."
      ],
      es: [
        "¿Qué pasa si dos aplicaciones editan la misma tarea?",
        "La aplicación A abre la tarea 042 de la lista items. La tarea se llama Atlas. La aplicación B la renombra como Nova. Si A guarda su copia anterior del documento completo, el nombre podría volver a ser Atlas.",
        "A puede pedir a Flashlight que guarde solo si la hora de la última actualización (update_time) coincide con la de su copia. A leyó la versión de las 09:00 y B guardó a las 09:03. Las horas no coinciden, así que Flashlight rechaza el intento de A.",
        "Si A agrupa los cambios del documento 042 y de otro documento en una petición Apply y la condición falla, ambos quedan intactos. Esta regla de todo o nada se llama atomicidad. A puede leer la versión más reciente y combinar los cambios."
      ],
      ko: [
        "두 앱이 같은 작업을 고치면 어떻게 될까요?",
        "앱 A가 작업 목록(items)에서 042번 작업 Atlas를 열었어요. 그 뒤 앱 B가 작업 이름을 Nova로 바꿨어요. A가 이전 작업 문서 전체를 저장하면 이름이 Atlas로 되돌아갈 수 있어요.",
        "A는 읽은 문서의 마지막 수정 시각(update_time)이 그대로일 때만 저장하도록 요청할 수 있어요. A가 읽은 버전의 수정 시각은 09:00이고 B가 저장한 시각은 09:03이에요. 시각이 다르므로 Flashlight는 A의 덮어쓰기를 거부해요.",
        "042번 문서와 다른 문서의 변경을 한 번의 Apply 요청으로 묶으면 조건이 맞지 않을 때 둘 다 바뀌지 않아요. 이를 ‘원자성’이라고 해요. A는 최신 버전을 다시 읽고 수정 내용을 합칠 수 있어요."
      ],
      "zh-Hans": [
        "两个应用同时编辑同一个任务怎么办？",
        "应用 A 打开任务列表 items 中的 042 号任务，名称是 Atlas。随后应用 B 把任务名称改为 Nova。如果 A 保存整份旧版任务文档，名称就可能变回 Atlas。",
        "A 可以要求 Flashlight 只在最后更新时间（update_time）与旧副本一致时保存。A 读取的是 09:00 的版本，B 在 09:03 保存了修改。两个时间不同，Flashlight 会拒绝 A 的覆盖请求。",
        "把 042 号文档和另一份文档的变更放在同一次 Apply 请求里，如果条件不满足，两份文档都不会改变。这种要么全做、要么全不做的性质叫作“原子性”。A 可以重新读取最新版本，合并双方的修改。"
      ],
      "zh-Hant": [
        "兩個應用程式同時編輯同一項任務怎麼辦？",
        "應用程式 A 開啟任務清單 items 中的 042 號任務，名稱是 Atlas。接著應用程式 B 把任務名稱改為 Nova。如果 A 儲存整份舊版任務文件，名稱就可能變回 Atlas。",
        "A 可以要求 Flashlight 只在最後更新時間（update_time）與舊副本一致時儲存。A 讀到的是 09:00 的版本，B 在 09:03 儲存了修改。兩個時間不同，Flashlight 會拒絕 A 的覆寫要求。",
        "把 042 號文件和另一份文件的變更放進同一次 Apply 請求裡，如果條件不符，兩份文件都不會改變。這種要做就全做的特性稱為「原子性」。A 可以重新讀取最新版，合併雙方的修改。"
      ]
    }
  },
  {
    id: "projections", layer: 0, term: "Projection · Count",
    source: "https://github.com/anaregdesign/flashlight/blob/main/docs/changes.md#query-and-count",
    copy: {
      ja: [
        "有効なタスクを1件増やしても、件数が変わらないのはなぜ？",
        "タスク一覧（items）に、有効なタスクが12件あります。ここで ID が 042 のタスクを無効（inactive）から有効（active）に変更します。Get で 042 を読むとすでに有効なのに、Count で有効な件数を調べると、まだ12件と表示されることがあります。",
        "この例では、別のプログラムが変更通知を受け取るたびにタスクのドキュメントを読み直し、状態別の索引と件数を更新します。こうして検索や集計のために元のデータから作ったものを「プロジェクション」と呼びます。",
        "Count は保存済みの件数を読むので、毎回すべてのドキュメントを数えずに済みます。集計は保存処理と別に進みます。集計が終わってからもう一度 Count で調べると、13件と表示されます。"
      ],
      en: [
        "Why can the active task count stay at 12 after you activate another task?",
        "The task list called items has 12 active tasks. You change the status of task 042 from inactive to active. Get reads the updated task immediately, but Count can still report 12 active tasks.",
        "In this example, a background worker maintains an index and a count for each status. On a change notice, it rereads the original document and updates a view built from it. That view is called a projection.",
        "Count reads the stored total, saving a recount on every request. The worker runs asynchronously, so the next request shows 13 once it catches up."
      ],
      es: [
        "¿Por qué sigue habiendo 12 tareas activas después de activar otra?",
        "La lista items tiene 12 tareas activas. Cambias el estado de la tarea 042 de inactive a active. Get muestra el nuevo estado de inmediato, pero Count aún puede indicar que hay 12 tareas activas.",
        "En este ejemplo, un programa en segundo plano mantiene un índice y un contador por estado. Cuando recibe un aviso de cambio, vuelve a leer el documento y actualiza una vista creada a partir de él. Esa vista se llama proyección.",
        "Count lee el total guardado y evita contar todos los documentos en cada petición. Como el proceso es asíncrono, la siguiente consulta mostrará 13 cuando el programa se ponga al día."
      ],
      ko: [
        "작업을 하나 더 활성화했는데 왜 여전히 12개일까요?",
        "작업 목록(items)에 활성 상태인 작업이 12개 있어요. 042번 작업의 상태를 inactive에서 active로 바꿨어요. Get으로는 바로 새 상태를 확인할 수 있지만 Count로 활성 작업 수를 조회하면 여전히 12개일 수 있어요.",
        "이 예제에서는 백그라운드 프로그램이 상태별로 색인과 문서 수를 관리해요. 변경 알림을 받으면 원본 문서를 다시 읽고 검색과 집계에 쓰는 데이터를 갱신해요. 이렇게 원본에서 따로 만든 데이터를 ‘프로젝션’이라고 불러요.",
        "Count는 저장해 둔 합계를 읽으므로 요청할 때마다 문서를 전부 세지 않아도 돼요. 이 작업은 비동기로 진행돼요. 프로그램이 갱신을 마친 뒤 다시 조회하면 13개로 나와요."
      ],
      "zh-Hans": [
        "为什么又启用了一个任务，已启用的数量却没变？",
        "任务列表 items 里有 12 个已启用的任务。把 042 号任务从停用（inactive）改成启用（active）后，Get 可以立即读到新状态，但 Count 返回的已启用任务数可能仍然是 12。",
        "这个例子让后台程序按状态维护索引和计数。程序收到变更通知后，重新读取原文档，更新根据它生成的查询和统计数据。这些数据叫作“投影”。",
        "Count 读取已保存的总数，省去了每次请求时重新统计所有任务的工作。后台程序异步运行，等它处理完这次更新，再查询就会看到 13 个已启用的任务。"
      ],
      "zh-Hant": [
        "為什麼又啟用了一項任務，已啟用的數量卻沒變？",
        "任務清單 items 裡有 12 項已啟用的任務。把 042 號任務從停用（inactive）改成啟用（active）後，Get 可以立即讀到新狀態，但 Count 傳回的已啟用任務數可能仍然是 12。",
        "這個範例讓背景程式依狀態維護索引和計數。程式收到變更通知，就會重新讀取原始文件，更新依據它產生的查詢和統計資料。這些資料稱為「投影」。",
        "Count 直接讀取儲存好的總數，省去每次查詢時重新統計所有任務的工夫。背景程式採非同步方式執行，等它處理完這次更新，再查詢就會看到 13 項已啟用的任務。"
      ]
    }
  }
);
