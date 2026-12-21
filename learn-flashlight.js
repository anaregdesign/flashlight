window.lessons.push(
  {
    id: "wire", layer: 0, term: "ConnectRPC · Protobuf",
    source: "https://github.com/anaregdesign/flashlight/blob/main/docs/database-design.md#field-masks",
    copy: {
      ja: [
        "必要なフィールドだけを取得するには？",
        "フィールドマスクは、受け取りたい項目を指定する一覧です。Flashlight の読み取り操作 Get に渡すと、不要な項目を省いて通信量を減らせます。",
        "tickets の 001 には status と description があります。マスクに status だけを指定すると、状態を表す open が返り、長い説明文は省かれます。",
        "Get は ConnectRPC で呼び出します。Protobuf がリクエストとレスポンスの型を定めます。Go SDK でマスクを省くと全項目が届きます。空の sdk.DocumentMask{} を渡すと、キーと作成・更新時刻だけが届きます。"
      ],
      en: [
        "How do you fetch only the fields you need?",
        "A field mask lists the fields you want to receive. Pass it to Get so Flashlight sends less data back to the app.",
        "Document 001 in tickets has a status and a description. Select only status to get the value open and leave the long description out of the response.",
        "The app calls Get over ConnectRPC. Protobuf defines the request and response types. In the Go SDK, omit the mask for all fields. Pass an empty sdk.DocumentMask{} to get only the key and the creation and update times."
      ],
      es: [
        "¿Cómo solicitar solo los campos necesarios?",
        "Una máscara de campos indica qué datos quieres recibir. Al incluirla en una petición Get, reduces los datos que Flashlight envía a la aplicación.",
        "El documento 001 de tickets tiene dos campos, status y description. Si pides solo status, recibes el valor open y evitas descargar la descripción completa.",
        "La aplicación llama a Get mediante ConnectRPC. Protobuf define los tipos de petición y respuesta. En el SDK de Go, omite la máscara para recibir todos los campos. Si pasas una máscara vacía, sdk.DocumentMask{}, solo recibes la clave y las fechas de creación y actualización."
      ],
      ko: [
        "필요한 필드만 가져오려면 어떻게 할까요?",
        "필드 마스크는 받을 항목을 지정하는 목록이에요. Flashlight의 읽기 요청인 Get에 넣으면 주고받는 데이터가 줄어요.",
        "tickets의 001 문서에는 status와 description이 있어요. 마스크에 status만 지정하면 긴 설명은 빠지고 상태를 나타내는 open이 돌아와요.",
        "앱은 ConnectRPC로 Get을 호출해요. Protobuf는 요청과 응답의 타입을 정해요. Go SDK에서 마스크를 생략하면 모든 필드를 받아요. 빈 마스크 sdk.DocumentMask{}를 보내면 키와 생성·수정 시각만 받아요."
      ],
      "zh-Hans": [
        "怎样只获取需要的字段？",
        "字段掩码列出想要接收的字段。用 Get 读取文档时指定这份清单，Flashlight 就能少传一些数据。",
        "tickets 集合中的文档 001 有 status 和 description 两个字段。只选择 status，就能收到状态值 open，省去长篇描述。",
        "应用通过 ConnectRPC 调用 Get。Protobuf 定义请求和响应的类型。在 Go SDK 中，省略掩码会返回所有字段。传入空掩码 sdk.DocumentMask{} 则只返回键、创建时间和更新时间。"
      ],
      "zh-Hant": [
        "怎麼只取得需要的欄位？",
        "欄位遮罩列出想要接收的欄位。用 Get 讀取文件時指定這份清單，Flashlight 就能減少傳輸量。",
        "tickets 集合中的文件 001 有 status 和 description 兩個欄位。只選取 status，就能收到狀態值 open，省去冗長的說明。",
        "應用程式透過 ConnectRPC 呼叫 Get。Protobuf 定義請求與回應的型別。在 Go SDK 中，省略遮罩會傳回所有欄位。傳入空遮罩 sdk.DocumentMask{} 則只傳回鍵、建立時間和更新時間。"
      ]
    },
    sequence: {
      ja: [["Get の対象","tickets / 001"],["マスクで選ぶ項目","status"],["返された値","open"]],
      en: [["Get document","tickets / 001"],["Select field","status"],["Returned value","open"]],
      es: [["Documento solicitado con Get","tickets / 001"],["Campo seleccionado","status"],["Valor recibido","open"]],
      ko: [["Get 대상","tickets / 001"],["선택한 필드","status"],["반환된 값","open"]],
      "zh-Hans": [["Get 读取的文档","tickets / 001"],["指定字段","status"],["返回值","open"]],
      "zh-Hant": [["Get 讀取的文件","tickets / 001"],["指定欄位","status"],["傳回值","open"]]
    }
  },
  {
    id: "apply", layer: 0, term: "Apply · update_time",
    source: "https://github.com/anaregdesign/flashlight/blob/main/docs/database-design.md#conditional-operations",
    copy: {
      ja: [
        "古いデータで上書きするのを防ぐには？",
        "読み取ったときの最終更新時刻（update_time）を保存の条件にします。その後に誰かが同じドキュメントを変更していたら、Flashlight は書き込みを拒否します。",
        "アプリ A が tickets の 001 を読むと、最終更新は 09:00 でした。アプリ B が 09:03 に更新すると、09:00 を条件にした A の書き込みは ABORTED で失敗します。",
        "Apply は、指定した更新時刻と保存済みの値が完全に一致するかを確認します。条件が一つでも合わなければ、その Apply の変更はすべて見送ります。応答が途切れて結果が不明な場合は、再送せずに保存先の状態を確認します。"
      ],
      en: [
        "How do you avoid overwriting a newer change?",
        "Use the last update time (update_time) you read as a write condition. Flashlight rejects your write if someone has changed the same document since then.",
        "App A reads document 001 in tickets and sees an update time of 09:00. App B updates it at 09:03. A’s write with the 09:00 condition fails with ABORTED.",
        "Apply checks for an exact match with the stored timestamp. If any condition fails, none of the changes in that Apply take effect. If the reply is lost and the outcome is unknown, inspect the stored state without resending the request."
      ],
      es: [
        "¿Cómo evitar sobrescribir un cambio más reciente?",
        "Usa la hora de la última actualización (update_time) que leíste como condición de escritura. Flashlight rechaza la petición si alguien modificó el documento después.",
        "La app A lee el documento 001 de tickets y ve que se actualizó a las 09:00. La app B lo modifica a las 09:03. La escritura de A con la condición de las 09:00 falla con el código ABORTED.",
        "Apply exige que la marca de tiempo coincida exactamente con la guardada. Si falla una condición, no se aplica ningún cambio de esa petición. Si se pierde la respuesta y desconoces el resultado, comprueba los datos guardados sin reenviar la petición."
      ],
      ko: [
        "최신 변경을 덮어쓰지 않으려면 어떻게 할까요?",
        "문서를 읽을 때 받은 최종 수정 시각(update_time)을 저장 조건으로 써요. 그사이 다른 사람이 같은 문서를 바꿨다면 Flashlight가 저장을 거절해요.",
        "앱 A가 tickets의 001 문서를 읽었을 때 최종 수정 시각은 09:00이었어요. 앱 B가 09:03에 수정하면 09:00을 조건으로 보낸 A의 저장 요청은 ABORTED로 실패해요.",
        "Apply는 지정한 시각과 저장된 시각이 정확히 일치하는지 확인해요. 조건이 하나라도 맞지 않으면 그 요청에 포함된 변경은 모두 적용되지 않아요. 응답이 끊겨 결과를 알 수 없다면 요청을 다시 보내지 말고 저장된 상태를 확인하세요."
      ],
      "zh-Hans": [
        "怎样防止旧数据覆盖新修改？",
        "把读取时的最后更新时间（update_time）设为写入条件。如果此后有人改过同一份文档，Flashlight 就会拒绝这次写入。",
        "应用 A 读取 tickets 集合中的文档 001，看到最后更新时间是 09:00。应用 B 在 09:03 更新了它。A 以 09:00 为条件写入时，请求失败并返回 ABORTED。",
        "Apply 检查指定时间戳是否与保存的值完全一致。只要有一个条件不满足，这次请求中的所有修改都不会生效。如果响应丢失，无法确定结果，请核实已保存的数据，切勿重发请求。"
      ],
      "zh-Hant": [
        "如何避免舊資料覆蓋新的變更？",
        "將讀取時的最後更新時間（update_time）設為寫入條件。如果之後有人改過同一份文件，Flashlight 就會拒絕這次寫入。",
        "應用程式 A 讀取 tickets 集合中的文件 001，看到最後更新時間是 09:00。應用程式 B 在 09:03 更新了它。A 以 09:00 為條件寫入時，要求失敗並傳回 ABORTED。",
        "Apply 會檢查指定的時間戳記是否與儲存的值完全相符。只要有一個條件不符，這次要求中的所有變更都不會生效。如果回應遺失，無法確定結果，請核對已儲存的資料，切勿重送要求。"
      ]
    },
    sequence: {
      ja: [["A が読んだ更新時刻","09:00"],["B の更新後","09:03"],["A の条件付き書き込み","ABORTED"]],
      en: [["Update time read by A","09:00"],["After B’s update","09:03"],["A’s conditional write","ABORTED"]],
      es: [["Hora que leyó A","09:00"],["Tras el cambio de B","09:03"],["Escritura condicional de A","ABORTED"]],
      ko: [["A가 읽은 수정 시각","09:00"],["B가 수정한 뒤","09:03"],["A의 조건부 쓰기","ABORTED"]],
      "zh-Hans": [["A 读到的更新时间","09:00"],["B 更新后","09:03"],["A 的条件写入","ABORTED"]],
      "zh-Hant": [["A 讀到的更新時間","09:00"],["B 更新後","09:03"],["A 的條件寫入","ABORTED"]]
    }
  },
  {
    id: "projections", layer: 0, term: "Projection · Count",
    source: "https://github.com/anaregdesign/flashlight/blob/main/docs/changes.md#query-and-count",
    copy: {
      ja: [
        "Count の結果が更新より遅れるのはなぜ？",
        "検索用に元のデータから作る一覧や集計をプロジェクションと呼びます。Count は保存済みの件数を読むので、毎回数え直す必要がありません。",
        "tickets で status が open のドキュメントが 2 件あります。001 を closed に変えると、Get では closed が返ります。Count で open を数えると、集計が追いつくまでは 2 件のままで、その後 1 件になります。",
        "status を対象にした非同期インデックス by_status で count を有効にします。Worker は変更通知を受けて元のドキュメントを読み直し、インデックスと件数を更新します。Count には索引の全項目の値を定義順で渡します。この例では open だけです。"
      ],
      en: [
        "Why can Count lag behind a write?",
        "A projection is data prepared for a query, such as a running total. Count reads that stored total, saving a recount on every request.",
        "Two documents in tickets have status set to open. Change 001 to closed and Get shows closed. Count for open may still return two until the total catches up and drops to one.",
        "Enable counts on the asynchronous by_status index over status. A worker receives a change notice, rereads the source document and updates the index and totals. Count takes one value for every indexed field in order. Here the only value is open."
      ],
      es: [
        "¿Por qué puede tardar en actualizarse el resultado de Count?",
        "Una proyección reúne datos para una consulta, como un total acumulado. Count lee ese total guardado y evita repetir el recuento en cada petición.",
        "Dos documentos de tickets tienen el valor open en el campo status. Al cambiar el 001 a closed, Get ya devuelve closed. Count puede seguir indicando dos para open hasta que el total baje a uno.",
        "Activa el recuento en el índice asíncrono by_status sobre el campo status. Al recibir un aviso de cambio, un Worker vuelve a leer el documento y actualiza el índice y los totales. Count requiere un valor por cada campo en el orden del índice. Aquí basta con open."
      ],
      ko: [
        "저장 후에도 Count 결과가 늦게 바뀌는 이유는 뭘까요?",
        "프로젝션은 조회를 위해 원본에서 미리 만든 목록이나 집계예요. Count는 저장된 합계를 읽어서 매번 다시 세지 않아도 돼요.",
        "tickets에서 status가 open인 문서가 두 개 있어요. 001을 closed로 바꾸면 Get은 closed를 반환해요. Count로 open을 세면 아직 두 개로 나올 수 있고 집계가 끝나면 한 개로 바뀌어요.",
        "status 필드의 비동기 색인 by_status에서 집계를 켜요. Worker는 변경 알림을 받으면 원본 문서를 다시 읽고 색인과 합계를 갱신해요. Count에는 색인의 모든 필드 값을 정의된 순서로 전달해요. 이 예에서는 open 하나면 돼요."
      ],
      "zh-Hans": [
        "为什么写入后 Count 的结果可能滞后？",
        "为查询预先整理的数据叫“投影”，例如按条件统计的总数。Count 读取已保存的总数，无需每次重新统计。",
        "tickets 中有两份文档的 status 为 open。把 001 改为 closed 后，Get 返回 closed。用 Count 查询 open 的数量，可能仍会得到 2，等统计更新后才变为 1。",
        "为 status 字段的异步索引 by_status 启用计数。Worker 收到变更通知后，重新读取原始文档，更新索引和总数。调用 Count 时，要按索引顺序传入每个字段的值。这里仅需传入 open。"
      ],
      "zh-Hant": [
        "為什麼寫入後 Count 的結果可能延遲更新？",
        "為查詢預先整理的資料叫做「投影」，例如依條件統計的總數。Count 讀取儲存好的總數，無須每次重新計算。",
        "tickets 中有兩份文件的 status 為 open。把 001 改成 closed 後，Get 會傳回 closed。用 Count 查詢 open 的數量，可能仍會得到 2，等統計更新後才變成 1。",
        "在 status 欄位的非同步索引 by_status 上啟用計數。Worker 收到變更通知後，重新讀取原始文件，更新索引和總數。呼叫 Count 時，要依索引順序傳入每個欄位的值。這裡只需傳入 open。"
      ]
    },
    sequence: {
      ja: [["更新前の Count","open → 2"],["更新直後の Get","001 → closed"],["集計後の Count","open → 1"]],
      en: [["Count before the write","open → 2"],["Get after the write","001 → closed"],["Count after catch-up","open → 1"]],
      es: [["Count antes del cambio","open → 2"],["Get tras el cambio","001 → closed"],["Count actualizado","open → 1"]],
      ko: [["변경 전 Count","open → 2"],["변경 직후 Get","001 → closed"],["집계 후 Count","open → 1"]],
      "zh-Hans": [["更新前的 Count","open → 2"],["更新后的 Get","001 → closed"],["统计更新后的 Count","open → 1"]],
      "zh-Hant": [["更新前的 Count","open → 2"],["更新後的 Get","001 → closed"],["統計更新後的 Count","open → 1"]]
    }
  },
  {
    id: "database", layer: 0, term: "Database · Collection · Keyspace",
    source: "https://github.com/anaregdesign/flashlight/blob/main/docs/database-design.md#database-routing",
    copy: {
      ja: [
        "別のデータベースでも同じ ID を使える？",
        "はい。Flashlight では、データベース名、コレクション名、ID の組み合わせで一つのドキュメントを特定します。",
        "alpha と beta の両方に、tickets というコレクションと ID が 001 のドキュメントがあります。alpha の 001 を更新しても、beta の 001 は変わりません。",
        "リクエストごとにデータベースを一つ指定します。Flashlight は同名の Hitch Keyspace を使います。一つのトランザクションが扱えるのは一つのデータベースだけです。同じ接続先で Document API の利用を許可されたアプリは、登録済みの全データベースにアクセスできます。"
      ],
      en: [
        "Can two databases reuse a document ID?",
        "Yes. Flashlight identifies a document by the combination of database name, collection name and ID.",
        "Both alpha and beta have a collection named tickets with a document named 001. Updating 001 in alpha leaves 001 in beta unchanged.",
        "Each request selects one database. Flashlight uses the Hitch Keyspace of the same name. Each transaction stays within that database. An app authorized for the Document API on a shared endpoint can access all databases registered there."
      ],
      es: [
        "¿Pueden dos bases de datos usar el mismo ID de documento?",
        "Sí. Flashlight identifica cada documento mediante la combinación del nombre de la base de datos, el nombre de la colección y el ID.",
        "Tanto alpha como beta tienen una colección llamada tickets con un documento de ID 001. Actualizar el 001 de alpha deja intacto el 001 de beta.",
        "Cada petición indica una base de datos. Flashlight usa el Keyspace de Hitch del mismo nombre. Cada transacción se limita a esa base de datos. Una app autorizada para usar la API Document en un punto de acceso compartido puede acceder a todas las bases de datos registradas en él."
      ],
      ko: [
        "서로 다른 데이터베이스에 같은 문서 ID를 써도 될까요?",
        "네. Flashlight는 데이터베이스 이름, 컬렉션 이름, ID의 조합으로 문서를 구별해요.",
        "alpha와 beta에 각각 tickets 컬렉션이 있고 두 곳 모두 ID가 001인 문서가 있어요. alpha의 001을 수정해도 beta의 001은 바뀌지 않아요.",
        "요청마다 데이터베이스를 하나 지정해요. Flashlight는 같은 이름의 Hitch Keyspace를 사용해요. 한 트랜잭션은 그 데이터베이스 안에서만 실행돼요. 같은 엔드포인트에서 Document API 사용을 허가받은 앱은 등록된 모든 데이터베이스에 접근할 수 있어요."
      ],
      "zh-Hans": [
        "不同数据库可以使用相同的文档 ID 吗？",
        "可以。Flashlight 通过数据库名、集合名和 ID 的组合来识别一份文档。",
        "alpha 和 beta 都有一个名为 tickets 的集合，里面各有一份 ID 为 001 的文档。更新 alpha 的 001 不会改变 beta 的 001。",
        "每次请求指定一个数据库，Flashlight 使用同名的 Hitch Keyspace。每个事务只能在一个数据库内执行。获准在共享端点调用 Document API 的应用可以访问该端点上注册的所有数据库。"
      ],
      "zh-Hant": [
        "不同資料庫可以使用相同的文件 ID 嗎？",
        "可以。Flashlight 透過資料庫名稱、集合名稱和 ID 的組合來識別一份文件。",
        "alpha 和 beta 都有一個名為 tickets 的集合，裡面各有一份 ID 為 001 的文件。更新 alpha 的 001 不會改變 beta 的 001。",
        "每次要求指定一個資料庫，Flashlight 使用同名的 Hitch Keyspace。每筆交易只能在一個資料庫內執行。獲准在共用端點呼叫 Document API 的應用程式可存取該端點上註冊的所有資料庫。"
      ]
    },
    sequence: {
      ja: [["データベースは別々","alpha · beta"],["同じコレクション名","tickets"],["同じ ID","001"]],
      en: [["Different databases","alpha · beta"],["Same collection name","tickets"],["Same ID","001"]],
      es: [["Bases de datos distintas","alpha · beta"],["Mismo nombre de colección","tickets"],["Mismo ID","001"]],
      ko: [["서로 다른 데이터베이스","alpha · beta"],["같은 컬렉션 이름","tickets"],["같은 ID","001"]],
      "zh-Hans": [["不同数据库","alpha · beta"],["相同集合名","tickets"],["相同 ID","001"]],
      "zh-Hant": [["不同資料庫","alpha · beta"],["相同集合名稱","tickets"],["相同 ID","001"]]
    }
  }
);
