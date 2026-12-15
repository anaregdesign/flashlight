window.lessons.push(
  {
    id: "wire", layer: 0, term: "ConnectRPC · Protobuf",
    source: "https://github.com/anaregdesign/flashlight/blob/main/docs/database-design.md#2-rpc-contract",
    copy: {
      ja: [
        "タスクの名前だけを取得するには？",
        "タスク一覧（items）にある 042 番の名前は「Atlas」です。一覧に名前を表示するために、長い説明文まで読み込む必要はあるでしょうか？",
        "アプリは ConnectRPC を使って、Flashlight のサーバーにデータの取得（Get）を依頼します。依頼と応答の形式や各項目の型を決めるのが Protobuf です。",
        "受け取りたい項目の一覧（フィールドマスク）に name だけを指定します。届くのは「Atlas」と、タスクのキー（items / 042）、作成・更新時刻です。説明文（description）が省かれ、通信量が減ります。"
      ],
      en: [
        "How can an app fetch just a task’s name?",
        "Task 042 in the items list is named Atlas. Can the app display its name without downloading a long description?",
        "The app uses ConnectRPC to call Get on a separate Flashlight server. Protobuf defines the shape of the request and the reply, including the types of values each can carry.",
        "A field mask lists the fields to return. Select only name to get Atlas along with the key (items / 042) and creation and update times. Omitting description saves bandwidth."
      ],
      es: [
        "¿Cómo puede una aplicación pedir solo el nombre de una tarea?",
        "La tarea 042 de la lista items se llama Atlas. ¿Se puede mostrar el nombre sin descargar la descripción completa?",
        "La aplicación usa ConnectRPC para llamar a Get en otro servidor que ejecuta Flashlight. Protobuf define la estructura de la petición y la respuesta, incluidos los tipos de datos.",
        "Una máscara de campos indica qué datos necesita la aplicación. Si elige solo name, recibe la clave del documento, las fechas de creación y actualización y el campo name. Al omitir description, se transmiten menos datos."
      ],
      ko: [
        "작업 이름만 가져오려면 어떻게 할까요?",
        "작업 목록(items)에서 042번 작업 이름은 Atlas예요. 긴 설명을 내려받지 않고 이름만 표시할 수 있을까요?",
        "앱은 ConnectRPC를 이용해 다른 서버에서 실행 중인 Flashlight의 Get을 호출해요. Protobuf는 요청과 응답의 구조와 각 값의 자료형을 정해 줘요.",
        "원하는 항목을 고르는 ‘필드 마스크’에 name만 지정해 보세요. 문서 키와 생성 및 수정 시각 외에는 name만 받아요. description을 빼면 주고받는 데이터가 줄어들어요."
      ],
      "zh-Hans": [
        "怎样只获取任务名称？",
        "任务列表 items 里，042 号任务叫 Atlas。只显示名称时，可以省去很长的说明吗？",
        "应用通过 ConnectRPC 调用另一台服务器上 Flashlight 的 Get 方法。Protobuf 规定请求和响应的结构，以及每个值的数据类型。",
        "应用可以用“字段掩码”列出需要的字段。如果只选 name，返回的内容就是文档的键、创建和更新时间以及 name 字段。省去 description，就能减少传输的数据量。"
      ],
      "zh-Hant": [
        "怎麼只取得任務名稱？",
        "任務清單 items 裡，042 號任務叫 Atlas。只顯示名稱時，可以省略很長的說明嗎？",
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
        "アプリ A がタスク一覧（items）の 042 番「Atlas」を開きました。その後、アプリ B が名前を「Nova」に変更しました。A が古い内容を丸ごと保存すると「Atlas」に戻ってしまいます。",
        "そこで A は「最終更新時刻（update_time）が 09:00 のままなら保存」と指定します。B が 09:03 に更新したので、Flashlight は A の上書きを拒否します。",
        "Apply は複数の変更をまとめて保存する操作です。2件のうち1件でも条件が合わなければ、両方とも変更しません。これを原子性と呼びます。A は最新版を読み直し、B の修正を残して編集できます。"
      ],
      en: [
        "What if two apps edit the same task?",
        "App A opens task 042, Atlas, in the items list. App B renames it Nova. If A saves its old copy in full, the name could revert to Atlas.",
        "A can request a save only if the last update time (update_time) is still 09:00. B saved at 09:03, so Flashlight blocks A’s overwrite.",
        "Group changes to 042 and another document in one Apply request. If the condition fails, neither changes. This all-or-nothing rule is called atomicity. A can reread the latest version and merge the edits."
      ],
      es: [
        "¿Qué pasa si dos aplicaciones editan la misma tarea?",
        "La aplicación A abre la tarea 042, Atlas, de la lista items. B le cambia el nombre a Nova. Si A guarda su copia anterior completa, el nombre podría volver a ser Atlas.",
        "A puede pedir que se guarde solo si la hora de actualización (update_time) sigue siendo las 09:00. B guardó a las 09:03, así que Flashlight rechaza el intento de A.",
        "Si A agrupa los cambios del documento 042 y de otro documento en una petición Apply y la condición falla, ambos quedan intactos. Esta regla de todo o nada se llama atomicidad. A puede leer la versión más reciente y combinar los cambios."
      ],
      ko: [
        "두 앱이 같은 작업을 고치면 어떻게 될까요?",
        "앱 A가 작업 목록(items)의 042번 작업 Atlas를 열었어요. 앱 B가 이름을 Nova로 바꿨어요. A가 이전 내용을 그대로 저장하면 Atlas로 되돌아갈 수 있어요.",
        "A는 마지막 수정 시각(update_time)이 09:00 그대로일 때만 저장하도록 요청해요. B가 09:03에 저장했으니 Flashlight는 A의 덮어쓰기를 거부해요.",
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
        "タスクを有効にしても件数がすぐに増えないのはなぜ？",
        "タスク一覧（items）には有効なタスクが12件あります。042 番を無効（inactive）から有効（active）に変えました。Get で 042 を読むと有効なのに、Count で件数を調べるとまだ12件です。",
        "検索や集計のために元のデータから作る一覧や件数を「プロジェクション」と呼びます。ここでは別のプログラムが変更通知を受けてタスクを読み直し、状態別の索引と件数を更新します。",
        "Count は毎回全件を数えず、保存済みの件数を読みます。タスクの保存とは別に進む集計が終わると、13件になります。"
      ],
      en: [
        "Why can the active task count lag behind?",
        "The items list has 12 active tasks. You switch task 042 from inactive to active. Get shows the new status, but Count still shows 12.",
        "A projection is data prepared for a particular query, such as a count by status. When a change notice arrives, a background worker rereads the task and updates the index and counts.",
        "Count reads the saved total instead of recounting every task. The update runs separately. Once it finishes, Count shows 13."
      ],
      es: [
        "¿Por qué tarda en cambiar el total de tareas activas?",
        "La lista items tiene 12 tareas activas. Cambias el estado de la tarea 042 de inactive a active. Get muestra el nuevo estado de inmediato, pero Count aún puede indicar que hay 12 tareas activas.",
        "Una proyección reúne datos para una consulta, como el total por estado. Al recibir un aviso de cambio, un programa en segundo plano vuelve a leer la tarea y actualiza el índice y los totales.",
        "Count lee el total guardado y evita volver a contar cada tarea. Al terminar la actualización en segundo plano, Count muestra 13."
      ],
      ko: [
        "작업을 하나 더 활성화했는데 왜 여전히 12개일까요?",
        "작업 목록(items)에 활성 상태인 작업이 12개 있어요. 042번 작업의 상태를 inactive에서 active로 바꿨어요. Get으로는 바로 새 상태를 확인할 수 있지만 Count로 활성 작업 수를 조회하면 여전히 12개일 수 있어요.",
        "프로젝션은 상태별 작업 수처럼 조회를 위해 미리 만든 데이터예요. 백그라운드 프로그램이 변경 알림을 받으면 작업을 다시 읽고 상태별 색인과 작업 수를 갱신해요.",
        "Count는 매번 작업을 전부 세지 않고 저장된 합계를 읽어요. 별도로 진행되는 집계가 끝나면 13개로 나와요."
      ],
      "zh-Hans": [
        "为什么又启用了一个任务，已启用的数量却没变？",
        "任务列表 items 里有 12 个已启用的任务。把 042 号任务从停用（inactive）改成启用（active）后，Get 可以立即读到新状态，但 Count 返回的已启用任务数可能仍然是 12。",
        "为查询预先整理的数据叫“投影”，比如每种状态的任务数。后台程序收到变更通知后会重新读取任务，更新按状态查询的索引和计数。",
        "Count 读取已保存的总数，无需每次重新统计。后台更新完成后，再查就会看到 13 个。"
      ],
      "zh-Hant": [
        "為什麼又啟用了一項任務，已啟用的數量卻沒變？",
        "任務清單 items 裡有 12 項已啟用的任務。把 042 號任務從停用（inactive）改成啟用（active）後，Get 可以立即讀到新狀態，但 Count 傳回的已啟用任務數可能仍然是 12。",
        "為查詢預先整理的資料叫做「投影」，例如每種狀態的任務數。背景程式收到變更通知後會重新讀取任務，更新依狀態查詢的索引和計數。",
        "Count 讀取已儲存的總數，無須每次重新統計。背景更新完成後，再查就會看到 13 項。"
      ]
    }
  }
);
