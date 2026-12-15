window.lessons.push(
  {
    id: "wire", layer: 0, term: "ConnectRPC · Protobuf",
    source: "https://github.com/anaregdesign/flashlight/blob/main/docs/database-design.md#2-rpc-contract",
    copy: {
      ja: [
        "本を借りられるかどうかだけを調べるには？",
        "図書館アプリで、蔵書一覧（books）の 001 番を調べます。書名と著者は画面に出ているので、必要なのは貸し出せるかどうかです。",
        "アプリは ConnectRPC を使って、Flashlight のサーバーにデータの取得（Get）を依頼します。依頼と応答の形式や各項目の型を決めるのが Protobuf です。",
        "受け取る項目を選ぶフィールドマスクに available だけを指定します。結果は true（貸出可能）です。キー（books / 001）と作成・更新時刻も届きますが、書名と著者は省けます。"
      ],
      en: [
        "How can a library app request just a book’s availability?",
        "The library app already shows the title and author of copy 001 in the books collection. It only needs to check whether someone can borrow it.",
        "The app uses ConnectRPC to call Get on a separate Flashlight server. Protobuf defines the shape of the request and the reply, including the types of values each can carry.",
        "A field mask selects which fields to return. Request only available to get true (available), the key books / 001 and the creation and update times. This skips the title and author."
      ],
      es: [
        "¿Cómo consultar solo la disponibilidad de un ejemplar?",
        "La aplicación de la biblioteca ya muestra el título y el autor del ejemplar 001 de la colección books. Solo falta saber si se puede prestar.",
        "La aplicación usa ConnectRPC para llamar a Get en otro servidor que ejecuta Flashlight. Protobuf define la estructura de la petición y la respuesta, incluidos los tipos de datos.",
        "Una máscara de campos elige qué datos recibir. Si pides solo available, obtienes true (disponible), la clave books / 001 y las fechas de creación y actualización. Así omites el título y el autor."
      ],
      ko: [
        "책을 빌릴 수 있는지만 확인하려면 어떻게 할까요?",
        "도서관 앱에 소장 도서 목록(books)의 001번 책 제목과 저자가 이미 나와 있어요. 대출할 수 있는지만 확인하면 돼요.",
        "앱은 ConnectRPC를 이용해 다른 서버에서 실행 중인 Flashlight의 Get을 호출해요. Protobuf는 요청과 응답의 구조와 각 값의 자료형을 정해 줘요.",
        "받을 항목을 고르는 필드 마스크에 available만 지정해요. 결과는 true(대출 가능)예요. 키(books / 001)와 생성·수정 시각도 받지만 제목과 저자는 생략해요."
      ],
      "zh-Hans": [
        "怎样只查询一本书能否借阅？",
        "图书馆应用已经显示了馆藏目录（books）中 001 号书的书名和作者。现在只需查询这本书是否可借。",
        "应用通过 ConnectRPC 调用另一台服务器上 Flashlight 的 Get 方法。Protobuf 规定请求和响应的结构，以及每个值的数据类型。",
        "字段掩码用来选择要接收的字段。只指定 available，就会收到 true（可借）、键 books / 001 和创建、更新时间。书名和作者都省去了。"
      ],
      "zh-Hant": [
        "怎麼只查一本書能不能借？",
        "圖書館應用程式已顯示館藏目錄（books）中 001 號書的書名和作者。現在只想知道這本書能不能借。",
        "應用程式透過 ConnectRPC 呼叫另一台伺服器上 Flashlight 的 Get 方法。Protobuf 定義請求與回應的結構，以及每個值的資料型別。",
        "欄位遮罩可以選擇要接收的欄位。只指定 available，就會收到 true（可借）、鍵 books / 001 和建立、更新時間。書名和作者都省略了。"
      ]
    }
  },
  {
    id: "apply", layer: 0, term: "Apply · update_time",
    source: "https://github.com/anaregdesign/flashlight/blob/main/docs/database-design.md#conditional-operations",
    copy: {
      ja: [
        "2か所の窓口で同じ1冊を貸し出そうとしたら？",
        "窓口 A で 001 番の本を調べると、貸出可能でした。その直後に窓口 B が貸し出しました。A の画面には古い情報が残っています。",
        "A は「最終更新時刻（update_time）が 09:00 のままなら貸し出す」と指定します。B が 09:03 に更新したので、Flashlight は A の貸出を拒否します。",
        "A が読み直すと 001 番は貸出中です。001 番と 002 番を1回の Apply でまとめて貸し出す場合も、片方の条件が合わなければ両方の変更を取りやめます。これを原子性と呼びます。"
      ],
      en: [
        "What if two desks try to lend the same copy?",
        "Desk A sees that copy 001 is available. Desk B checks it out moments later. The screen at A still shows the older record.",
        "A requests checkout only if the last update time (update_time) is still 09:00. B checked out the book at 09:03, so Flashlight rejects A’s request.",
        "A reads again and sees 001 is checked out. If A groups 001 and 002 in one Apply request, a failed condition on either prevents both writes. This all-or-nothing rule is called atomicity."
      ],
      es: [
        "¿Qué pasa si dos mostradores intentan prestar el mismo ejemplar?",
        "El mostrador A ve que el ejemplar 001 está disponible. Un instante después, B registra el préstamo. La pantalla de A todavía muestra los datos anteriores.",
        "A solicita el préstamo solo si la hora de actualización (update_time) sigue siendo las 09:00. B registró el préstamo a las 09:03, así que Flashlight rechaza la solicitud de A.",
        "A vuelve a consultar y ve que 001 ya está prestado. Si A agrupa 001 y 002 en una petición Apply y falla una condición, no se modifica ninguno. Esta regla de todo o nada se llama atomicidad."
      ],
      ko: [
        "두 창구에서 같은 책 한 권을 동시에 대출하려면 어떻게 될까요?",
        "창구 A에서 001번 책을 확인했을 때는 대출 가능했어요. 곧이어 창구 B가 대출을 처리했지만 A의 화면에는 여전히 이전 정보가 보여요.",
        "A는 마지막 수정 시각(update_time)이 09:00 그대로일 때만 대출을 요청해요. B가 09:03에 대출을 처리했으니 Flashlight는 A의 요청을 거절해요.",
        "A가 다시 조회하면 001번은 대출 중이에요. 001번과 002번의 대출을 한 번의 Apply 요청으로 묶으면 한 쪽만 조건이 맞지 않아도 둘 다 변경하지 않아요. 이를 원자성이라고 해요."
      ],
      "zh-Hans": [
        "两个柜台同时借出同一本书会怎样？",
        "柜台 A 查到 001 号书可借。随后柜台 B 办理了借出手续。A 的屏幕上仍显示旧信息。",
        "A 要求只有最后更新时间（update_time）仍为 09:00 时才借出。B 在 09:03 已经借出这本书，所以 Flashlight 拒绝 A 的请求。",
        "A 再查时就会看到 001 已借出。如果 A 把 001 和 002 的借出操作放在同一个 Apply 请求里，只要有一个条件不满足，两项都不会生效。这叫原子性。"
      ],
      "zh-Hant": [
        "兩個櫃台同時借出同一本書，會怎樣？",
        "櫃台 A 查到 001 號書可以借。隨後櫃台 B 辦理了借閱手續。A 的畫面上仍顯示舊資料。",
        "A 要求只有最後更新時間（update_time）仍是 09:00 時才借出。B 在 09:03 已經借出這本書，所以 Flashlight 拒絕 A 的要求。",
        "A 再查時就會看到 001 已借出。如果 A 把 001 和 002 的借閱操作放在同一次 Apply 請求中，只要有一個條件不符，兩項都不會生效。這叫做原子性。"
      ]
    }
  },
  {
    id: "projections", layer: 0, term: "Projection · Count",
    source: "https://github.com/anaregdesign/flashlight/blob/main/docs/changes.md#query-and-count",
    copy: {
      ja: [
        "1冊貸し出したのに、借りられる冊数が減らないのはなぜ？",
        "夏目漱石の本で借りられるのは 001 番と 002 番の2冊です。001 番を貸し出すと、Get ではすぐに貸出中とわかりますが、Count はまだ2冊と返すことがあります。",
        "検索や集計のために別に用意するデータをプロジェクションと呼びます。この例では変更通知を受けたプログラムが本の記録を読み直し、著者と貸出状況で検索する索引と冊数を更新します。",
        "Count は毎回数え直さず、保存済みの冊数を読みます。貸出処理とは別に進む集計が終わると、借りられるのは 002 番の1冊になります。"
      ],
      en: [
        "Why can the available count stay the same after a checkout?",
        "Two books by Natsume Sōseki are available, 001 and 002. After checkout, Get shows 001 is on loan, but Count may still report two available copies by that author.",
        "A projection is data prepared for a query. Here a background worker receives a change notice, rereads the book record and updates the index and counts by author and availability.",
        "Count reads the saved total. Once the background update finishes, it reports one available copy, 002."
      ],
      es: [
        "¿Por qué no baja enseguida el número de ejemplares disponibles?",
        "Hay dos libros disponibles de Natsume Sōseki, 001 y 002. Al prestar el 001, Get ya lo muestra como prestado, pero Count aún puede indicar dos disponibles de ese autor.",
        "Una proyección reúne datos para una consulta. Aquí, un programa en segundo plano recibe el aviso, vuelve a leer la ficha y actualiza el índice y los totales por autor y disponibilidad.",
        "Count lee el total guardado. Cuando termina la actualización, queda un ejemplar disponible, el 002."
      ],
      ko: [
        "한 권을 빌려줬는데 대출 가능한 권수가 그대로인 이유는 뭘까요?",
        "나쓰메 소세키의 책 중 001번과 002번 두 권을 빌릴 수 있어요. 001번을 대출하면 Get은 바로 대출 중으로 표시하지만 Count는 여전히 두 권을 반환할 수 있어요.",
        "조회에 쓰려고 따로 만든 데이터를 프로젝션이라고 해요. 변경 알림을 받은 백그라운드 프로그램이 책 정보를 다시 읽고 저자와 대출 가능 여부에 따라 색인과 권수를 갱신해요.",
        "Count는 저장된 합계를 읽어요. 집계가 끝나면 빌릴 수 있는 책은 002번 한 권으로 나와요."
      ],
      "zh-Hans": [
        "借出一本书后，为什么可借册数没变？",
        "夏目漱石的书中，001 和 002 两本可借。借出 001 后，用 Get 已经能看到它被借走了，但 Count 可能仍显示这位作者有两本书可借。",
        "为查询预先整理的数据叫“投影”。后台程序收到变更通知后，会重读图书记录，按作者和借阅状态更新索引和册数。",
        "Count 读取已保存的总数。后台更新完成后，可借的就只剩 002 这一本了。"
      ],
      "zh-Hant": [
        "借出一本書後，為什麼可借冊數沒變？",
        "夏目漱石的書中，001 和 002 兩本可借。借出 001 後，用 Get 已經能看到它被借走了，但 Count 可能仍顯示這位作者有兩本書可借。",
        "為查詢預先整理的資料叫做「投影」。背景程式收到變更通知後，會重新讀取圖書紀錄，依作者和借閱狀態更新索引和冊數。",
        "Count 讀取已儲存的總數。背景更新完成後，可借的就只剩 002 這一本了。"
      ]
    }
  }
);
