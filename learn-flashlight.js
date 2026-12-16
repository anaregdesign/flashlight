window.lessons.push(
  {
    id: "wire", layer: 0, term: "ConnectRPC · Protobuf",
    source: "https://github.com/anaregdesign/flashlight/blob/main/docs/database-design.md#2-rpc-contract",
    copy: {
      ja: [
        "必要なフィールドだけを取得するには？",
        "フィールドマスクは、受け取りたい項目を指定する一覧です。Flashlight の読み取り操作 Get に渡すと、不要な項目を省いて通信量を減らせます。",
        "例えば蔵書 001 の貸出状況だけを調べるなら、available を指定します。書名や著者を受け取らずに、true（貸出可能）とわかります。",
        "アプリは ConnectRPC でサーバーの Get を呼びます。要求と応答の形式や値の型は Protobuf で定めます。マスクを省くと全項目が届き、空のマスクならキーと作成・更新時刻だけが届きます。"
      ],
      en: [
        "How do you fetch only the fields you need?",
        "A field mask lists the fields you want to receive. Pass it to Get so Flashlight sends less data back to the app.",
        "For example, ask for available on copy 001 in books. The answer is true. The app can show that the copy is available without downloading the title or author.",
        "The app calls Get through ConnectRPC. Protobuf defines the request and reply formats and value types. Omit the mask for all fields. An empty mask returns only the key and creation and update times."
      ],
      es: [
        "¿Cómo solicitar solo los campos necesarios?",
        "Una máscara de campos indica qué datos quieres recibir. Al incluirla en una petición Get, reduces los datos que Flashlight envía a la aplicación.",
        "Por ejemplo, pide solo available del ejemplar 001 de books. El valor true indica que está disponible. Así evitas descargar el título y el autor.",
        "La aplicación llama a Get mediante ConnectRPC. Protobuf define los formatos de petición y respuesta y los tipos de datos. Sin máscara recibes todos los campos. Una máscara vacía devuelve solo la clave y las fechas de creación y actualización."
      ],
      ko: [
        "필요한 필드만 가져오려면 어떻게 할까요?",
        "필드 마스크는 받을 항목을 지정하는 목록이에요. Flashlight의 읽기 요청인 Get에 넣으면 주고받는 데이터가 줄어요.",
        "예를 들어 소장 도서 목록(books)에서 001번의 available만 요청해요. true가 돌아오면 제목과 저자를 받지 않아도 대출할 수 있다는 걸 알아요.",
        "앱은 ConnectRPC로 서버의 Get을 호출해요. Protobuf는 요청과 응답의 형식과 값의 타입을 정해요. 마스크를 생략하면 모든 필드를, 빈 마스크를 보내면 키와 생성·수정 시각만 받아요."
      ],
      "zh-Hans": [
        "怎样只获取需要的字段？",
        "字段掩码列出想要接收的字段。用 Get 读取文档时指定这份清单，Flashlight 就能少传一些数据。",
        "例如，查询馆藏目录 books 中 001 号书的 available 字段。返回 true 就表示可借，无需再下载书名和作者。",
        "应用通过 ConnectRPC 调用服务器的 Get。Protobuf 定义请求和响应的格式及数据类型。省略掩码会返回所有字段。传入空掩码则只返回键和创建、更新时间。"
      ],
      "zh-Hant": [
        "怎麼只取得需要的欄位？",
        "欄位遮罩列出想要接收的欄位。用 Get 讀取文件時指定這份清單，Flashlight 就能減少傳輸量。",
        "例如，查詢館藏目錄 books 中 001 號書的 available 欄位。傳回 true 就表示可借，無須再下載書名和作者。",
        "應用程式透過 ConnectRPC 呼叫伺服器的 Get。Protobuf 定義請求與回應的格式及資料型別。省略遮罩會傳回所有欄位，傳入空遮罩則只傳回鍵和建立、更新時間。"
      ]
    }
  },
  {
    id: "apply", layer: 0, term: "Apply · update_time",
    source: "https://github.com/anaregdesign/flashlight/blob/main/docs/database-design.md#conditional-operations",
    copy: {
      ja: [
        "古いデータで上書きするのを防ぐには？",
        "読み取ったときの最終更新時刻（update_time）を保存の条件にできます。その後で誰かが更新していたら、Flashlight は書き込みを拒否します。",
        "図書館の窓口 A で蔵書番号 001 の記録を読むと、最終更新は 09:00 でした。窓口 B が先に貸し出し、記録は 09:03 に変わりました。窓口 A が 09:00 を条件に貸出を依頼しても、二重に貸し出されることはありません。",
        "Apply は複数の変更をまとめて確定します。1つでも条件が合わなければ、どの変更も反映しません。この性質を原子性と呼びます。"
      ],
      en: [
        "How can a write avoid overwriting newer changes?",
        "A conditional write takes effect only if a check passes. Supply the last update time (update_time) you read, and Flashlight rejects the write if someone has changed the document since then.",
        "Desk A reads the 09:00 version of copy 001. Desk B checks it out at 09:03. A’s checkout fails because 09:00 no longer matches.",
        "Apply groups several changes into one request. If any condition fails, none of those changes takes effect. This all-or-nothing rule is called atomicity."
      ],
      es: [
        "¿Cómo evitar que una copia antigua sobrescriba cambios recientes?",
        "Una escritura condicional solo se realiza si se cumple una condición. Si indicas la hora de actualización (update_time) que leíste, Flashlight rechaza la escritura si alguien modificó el documento después.",
        "El mostrador A lee la versión de las 09:00 del ejemplar 001. B registra el préstamo a las 09:03. El intento de A falla porque las horas ya no coinciden.",
        "Apply agrupa varios cambios en una petición. Si falla una sola condición, no se aplica ningún cambio. Esta regla de todo o nada se llama atomicidad."
      ],
      ko: [
        "이전 데이터로 최신 변경을 덮어쓰지 않으려면요?",
        "문서를 읽을 때 받은 최종 수정 시각(update_time)을 저장 조건으로 쓸 수 있어요. 그사이 다른 사람이 문서를 바꿨다면 Flashlight가 저장을 거절해요.",
        "창구 A가 본 001번 책의 수정 시각은 09:00이었어요. 창구 B가 09:03에 대출을 처리했어요. 이제 09:00을 조건으로 한 A의 대출 요청은 실패해요.",
        "Apply는 여러 변경을 하나의 요청으로 묶어요. 조건이 하나라도 맞지 않으면 어떤 변경도 적용하지 않아요. 이를 원자성이라고 해요."
      ],
      "zh-Hans": [
        "怎样防止旧数据覆盖新修改？",
        "可以把读取时的最后更新时间（update_time）设为写入条件。如果此后有人改过文档，Flashlight 就会拒绝这次写入。",
        "柜台 A 查到 001 号书的最后更新时间为 09:00。柜台 B 在 09:03 办理了借出手续。时间不再匹配，A 的借出请求就会失败。",
        "Apply 把多项修改放进一个请求。只要一个条件不满足，所有修改都不会生效。这叫原子性。"
      ],
      "zh-Hant": [
        "如何避免舊資料覆蓋新的變更？",
        "可以把讀取時的最後更新時間（update_time）設為寫入條件。如果之後有人改過文件，Flashlight 就會拒絕這次寫入。",
        "櫃台 A 查到 001 號書的最後更新時間為 09:00。櫃台 B 在 09:03 辦理了借閱手續。時間已不相符，A 的借出要求就會失敗。",
        "Apply 將多項修改放進一次請求。只要有一個條件不符，所有修改都不會生效。這叫做原子性。"
      ]
    }
  },
  {
    id: "projections", layer: 0, term: "Projection · Count",
    source: "https://github.com/anaregdesign/flashlight/blob/main/docs/changes.md#query-and-count",
    copy: {
      ja: [
        "Count の結果が更新より遅れるのはなぜ？",
        "検索用に元のデータから作る一覧や集計をプロジェクションと呼びます。Count は保存済みの件数を読むので、毎回数え直す必要がありません。",
        "夏目漱石の本は 001 と 002 の2冊が貸出可能です。001 を貸し出すと、Get ですぐに貸出中と確認できます。Count は集計が終わるまで2冊のままで、その後1冊になります。",
        "Count を使うには、非同期で更新する索引で集計を有効にします。別のプログラムが変更通知を受けて元のデータを読み直し、索引と件数を更新します。検索条件には索引の全項目の値が必要です。"
      ],
      en: [
        "Why can Count lag behind a write?",
        "A projection is data prepared for a query, such as a running total. Count reads that stored total, saving a recount on every request.",
        "Two books by Natsume Sōseki are available, 001 and 002. After checkout, Get shows 001 is on loan. Count may still show two until the new total of one is ready.",
        "Enable counts on an asynchronous index. A background worker receives change notices, rereads the source and updates the index and totals. Count requires a value for every indexed field."
      ],
      es: [
        "¿Por qué puede tardar en actualizarse el resultado de Count?",
        "Una proyección reúne datos para una consulta, como un total acumulado. Count lee ese total guardado y evita repetir el recuento en cada petición.",
        "Hay dos libros disponibles de Natsume Sōseki, 001 y 002. Tras el préstamo, Get ya muestra el 001 como prestado. Count puede seguir indicando dos hasta que el recuento baje a uno.",
        "Activa el recuento en un índice asíncrono. Un programa en segundo plano recibe los avisos, vuelve a leer los datos y actualiza el índice y los totales. Count requiere un valor para cada campo del índice."
      ],
      ko: [
        "저장 후에도 Count 결과가 늦게 바뀌는 이유는 뭘까요?",
        "프로젝션은 조회를 위해 원본에서 미리 만든 목록이나 집계예요. Count는 저장된 합계를 읽어서 매번 다시 세지 않아도 돼요.",
        "나쓰메 소세키의 책 중 001번과 002번 두 권을 빌릴 수 있어요. 001번을 빌려주면 Get에는 바로 대출 중으로 나와요. Count는 집계가 끝나면 두 권에서 한 권으로 바뀌어요.",
        "비동기 색인에서 집계를 켜야 해요. 백그라운드 프로그램이 변경 알림을 받으면 원본을 다시 읽고 색인과 합계를 갱신해요. Count에는 색인의 모든 필드 값을 지정해야 해요."
      ],
      "zh-Hans": [
        "为什么写入后 Count 的结果可能滞后？",
        "为查询预先整理的数据叫“投影”，例如按条件统计的总数。Count 读取已保存的总数，无需每次重新统计。",
        "夏目漱石的书有 001 和 002 两本可借。借出 001 后，Get 立即显示已借出。Count 可能仍显示两本，统计更新后才变为一本。",
        "要在异步索引上启用计数。后台程序收到变更通知后，重新读取原始数据，更新索引和总数。调用 Count 时必须指定索引中每个字段的值。"
      ],
      "zh-Hant": [
        "為什麼寫入後 Count 的結果可能延遲更新？",
        "為查詢預先整理的資料叫做「投影」，例如依條件統計的總數。Count 讀取儲存好的總數，無須每次重新計算。",
        "夏目漱石的書有 001 和 002 兩本可借。借出 001 後，Get 立即顯示已借出。Count 可能仍顯示兩本，統計更新後才變成一本。",
        "要在非同步索引上啟用計數。背景程式收到變更通知後，重新讀取原始資料，更新索引和總數。呼叫 Count 時必須指定索引中每個欄位的值。"
      ]
    }
  }
);

window.lessons.push({
  "id": "database",
  "layer": 0,
  "term": "Database · Collection · Keyspace",
  "source": "https://github.com/anaregdesign/flashlight/blob/main/docs/database-design.md#database-routing",
  "copy": {
    "ja": [
      "同じ蔵書番号を別の図書館でも使える？",
      "データベースは複数のコレクションをまとめる単位です。例えば、図書館ごとに蔵書（books）と会員（members）をまとめます。",
      "東館の east と西館の west が同じ Flashlight を使っていても、east の books の 001 と west の books の 001 は別の本です。東館の本を貸し出しても西館の在庫は変わりません。",
      "Flashlight はリクエストごとにデータベースを1つ選び、同名の Hitch Keyspace を使います。1回のトランザクションはその中で完結します。認証は共通で、接続を許可されたアプリは両館のデータを操作できます。"
    ],
    "en": [
      "Can two libraries reuse the same book ID?",
      "A database groups collections. Each library can keep its books and members together in one database.",
      "On one Flashlight endpoint, copy 001 in the east database and copy 001 in west are separate records in their respective books collections. Lending one leaves the other available.",
      "Each request selects one database and its matching Hitch Keyspace. Transactions stay within that database. Authentication is shared, so authorized Document clients can access both libraries."
    ],
    "es": [
      "¿Pueden dos bibliotecas usar el mismo número de ejemplar?",
      "Una base de datos agrupa colecciones. Cada biblioteca puede reunir sus libros (books) y socios (members) en una base de datos.",
      "Aunque compartan Flashlight, el ejemplar 001 de books en east y el 001 de books en west son registros distintos. Prestar uno no cambia la disponibilidad del otro.",
      "Cada petición elige una base de datos y su Keyspace de Hitch del mismo nombre. Cada transacción se limita a esa base. La autenticación es común y los clientes autorizados pueden acceder a las dos bibliotecas."
    ],
    "ko": [
      "두 도서관에서 같은 등록 번호를 쓸 수 있나요?",
      "데이터베이스는 여러 컬렉션을 묶어요. 각 도서관은 소장 도서(books)와 회원(members)을 한 데이터베이스에서 관리할 수 있어요.",
      "Flashlight를 함께 써도 east와 west의 books 컬렉션에 있는 001번은 서로 다른 책이에요. 한쪽에서 대출해도 다른 쪽의 대출 상태는 그대로예요.",
      "요청마다 데이터베이스 하나와 이름이 같은 Hitch Keyspace를 사용해요. 트랜잭션은 그 안에서만 실행돼요. 인증을 공유하므로 허용된 앱은 두 도서관의 데이터에 모두 접근할 수 있어요."
    ],
    "zh-Hans": [
      "两家图书馆能用同一个馆藏编号吗？",
      "数据库把多个集合组织在一起。每家图书馆可以把馆藏（books）和读者（members）放在同一个数据库里。",
      "即使共用 Flashlight，east 和 west 两个数据库中 books 集合的 001 也是两条独立的记录。借出其中一本不会改变另一本的状态。",
      "每次请求选择一个数据库，使用同名的 Hitch Keyspace。事务只在该数据库内执行。两馆共用认证，获准的应用可以访问两馆的数据。"
    ],
    "zh-Hant": [
      "兩間圖書館能用同一個館藏編號嗎？",
      "資料庫將多個集合組織在一起。每間圖書館可以把館藏（books）和讀者（members）放在同一個資料庫裡。",
      "即使共用 Flashlight，east 和 west 兩個資料庫中 books 集合的 001 也是兩筆獨立的紀錄。借出其中一本不會改變另一本的狀態。",
      "每次請求選擇一個資料庫，使用同名的 Hitch Keyspace。交易只在該資料庫內執行。兩館共用驗證，獲准的應用程式可以存取兩館的資料。"
    ]
  }
});
