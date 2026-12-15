window.lessons.push(
  {
    id: "wire", layer: 0, term: "ConnectRPC · Protobuf",
    source: "https://github.com/anaregdesign/flashlight/blob/main/docs/database-design.md#2-rpc-contract",
    copy: {
      ja: [
        "記事のタイトルだけ、どう頼む？",
        "ブログのトップで「夜の東京」を紹介します。042番のタイトルを表示するために、長い本文まで受け取る必要はあるでしょうか？",
        "ブログは ConnectRPC を使って別のサーバーにある Flashlight の読み出し機能（Get）を呼び出します。依頼と返事の形式を、データの型まで決めるのが Protobuf です。",
        "欲しい項目を選ぶ「フィールドマスク」にタイトルを指定すると、記事のキーと作成・更新時刻のほかには、タイトルだけが届きます。本文を省いた分、通信量が減ります。"
      ],
      en: [
        "How do you ask for just the title?",
        "The blog features “Tokyo at night” on its home page. Does it have to download the entire post just to display the title of 042?",
        "The blog server uses ConnectRPC to call Get on a separate Flashlight server. Protobuf defines the shape of the request and the reply, including the types of values each can carry.",
        "A field mask lists the fields the blog wants. If it selects only the title, the reply contains the key, timestamps and title. Leaving out the body saves bandwidth."
      ],
      es: [
        "¿Cómo se pide solo el título?",
        "El blog destaca «Tokio de noche» en la portada. ¿Tiene que descargar la entrada 042 entera para mostrar su título?",
        "El servidor del blog usa ConnectRPC para llamar a Get en otro servidor que ejecuta Flashlight. Protobuf define la estructura de la petición y la respuesta, incluidos los tipos de datos.",
        "Una máscara de campos indica qué datos necesita el blog. Si elige solo el título, recibe la clave, las marcas de tiempo y el título. Al omitir el cuerpo de la entrada, se transmiten menos datos."
      ],
      ko: [
        "제목만 요청하려면 어떻게 할까요?",
        "블로그 첫 화면에 추천 글 ‘도쿄의 밤’을 소개해요. 042번 글의 제목을 보여 주려면 긴 본문까지 받아야 할까요?",
        "블로그 서버는 ConnectRPC를 이용해 다른 서버에서 실행 중인 Flashlight의 Get을 호출해요. Protobuf는 요청과 응답의 구조와 각 값의 자료형을 정해 줘요.",
        "원하는 항목을 고르는 ‘필드 마스크’에 제목만 지정해 보세요. 글의 키와 시각 정보에 제목만 더해져서 돌아와요. 본문을 빼면 주고받는 데이터가 줄어들어요."
      ],
      "zh-Hans": [
        "怎样只请求文章标题？",
        "博客要在首页推荐《东京之夜》。为了显示 042 号文章的标题，需要连整篇正文也下载吗？",
        "博客服务器通过 ConnectRPC 调用另一台服务器上 Flashlight 的 Get 方法。Protobuf 规定请求和响应的结构，以及每个值的数据类型。",
        "博客可以用“字段掩码”列出需要的字段。如果只选标题，返回的内容就是文章的键、时间戳和标题。省去正文，就能减少传输的数据量。"
      ],
      "zh-Hant": [
        "怎麼只要求取得文章標題？",
        "部落格要在首頁推薦《東京之夜》。為了顯示 042 號文章的標題，需要連整篇內文都下載嗎？",
        "部落格伺服器透過 ConnectRPC 呼叫另一台伺服器上 Flashlight 的 Get 方法。Protobuf 定義請求與回應的結構，以及每個值的資料型別。",
        "部落格可以用「欄位遮罩」列出需要的欄位。只選標題，就會收到文章的鍵、時間戳記和標題。省去內文，就能減少傳輸的資料量。"
      ]
    }
  },
  {
    id: "apply", layer: 0, term: "Apply · update_time",
    source: "https://github.com/anaregdesign/flashlight/blob/main/docs/database-design.md#conditional-operations",
    copy: {
      ja: [
        "2人が同じ記事を直したら？",
        "編集者が042番を開いたあと、著者がタイトルを変更しました。編集者が古い画面から記事を丸ごと保存すると、著者の修正が消えかねません。",
        "そこで、記事を開いたときに受け取った更新時刻（update_time）を、保存時の条件にします。Flashlight は今の更新時刻と一致する場合にだけ変更を受け付けます。",
        "記事とトップの見出しを1回の Apply にまとめると、条件が合わないときは両方とも更新されません。これが「原子性」です。編集者は最新版を開いて修正を重ねられます。"
      ],
      en: [
        "What if two people edit the same post?",
        "An editor opens post 042. Then the author changes the title. Saving the editor’s old copy in full could erase the author’s change.",
        "The blog can send the update_time it received when the editor opened the post as a condition on the save. Flashlight accepts the edit only if that timestamp still matches.",
        "Put the post and the home page headline in one Apply request. If the condition fails, neither changes. This all-or-nothing rule is called atomicity. The editor can reopen the latest version and merge the edits."
      ],
      es: [
        "¿Y si dos personas editan la misma entrada?",
        "Una editora abre la entrada 042 y después el autor cambia el título. Si la editora guarda su copia anterior completa, podría borrar ese cambio.",
        "El blog puede poner como condición la hora de actualización (update_time) que recibió al abrir la entrada. Flashlight solo acepta los cambios si esa hora sigue coincidiendo.",
        "Si la entrada y el titular de portada se envían juntos en una petición Apply, un fallo de la condición deja ambos intactos. Esta regla de todo o nada se llama atomicidad. La editora puede abrir la versión más reciente y combinar los cambios."
      ],
      ko: [
        "두 사람이 같은 글을 고치면 어떻게 될까요?",
        "편집자가 042번 글을 연 뒤에 글쓴이가 제목을 바꿨어요. 편집자가 예전 화면에서 글 전체를 저장하면 글쓴이가 바꾼 제목이 사라질 수 있어요.",
        "글을 열 때 받은 수정 시각(update_time)을 저장 조건으로 걸 수 있어요. Flashlight는 이 시각이 현재 글의 수정 시각과 일치할 때만 변경을 받아들여요.",
        "글과 첫 화면의 헤드라인을 한 번의 Apply 요청으로 묶으면 조건이 맞지 않을 때 둘 다 바뀌지 않아요. 이를 ‘원자성’이라고 해요. 편집자는 최신 글을 다시 열고 수정 내용을 합칠 수 있어요."
      ],
      "zh-Hans": [
        "两个人同时编辑一篇文章怎么办？",
        "编辑打开 042 号文章后，作者改了标题。如果编辑把旧页面上的整篇文章存回去，作者的修改就可能被覆盖。",
        "博客可以把打开文章时收到的更新时间（update_time）作为保存条件。只有它与当前文章的更新时间一致，Flashlight 才会接受修改。",
        "把文章和首页标题放在同一次 Apply 请求里，如果条件不满足，两处都不会改变。这种要么全做、要么全不做的性质叫作“原子性”。编辑可以重新打开最新版，合并双方的修改。"
      ],
      "zh-Hant": [
        "兩個人同時編輯一篇文章怎麼辦？",
        "編輯打開 042 號文章後，作者改了標題。如果編輯把舊頁面上的整篇文章存回去，作者的修改就可能被覆蓋。",
        "部落格可以把開啟文章時收到的更新時間（update_time）當作儲存條件。只有它和目前文章的更新時間一致，Flashlight 才會接受修改。",
        "把文章和首頁標題放進同一次 Apply 請求裡，如果條件不符，兩處都不會改變。這種要做就全做的特性稱為「原子性」。編輯可以重新開啟最新版，合併雙方的修改。"
      ]
    }
  },
  {
    id: "projections", layer: 0, term: "Projection · Count",
    source: "https://github.com/anaregdesign/flashlight/blob/main/docs/changes.md#query-and-count",
    copy: {
      ja: [
        "公開したのに、記事数が増えないのはなぜ？",
        "公開中の記事は12件。下書きの042番を公開すると、記事はすぐに開けるのに、トップの表示はまだ12件です。",
        "このブログでは、公開状態ごとに記事をまとめる索引と件数を、裏で動くプログラムが更新します。変更通知を受けて元の記事を読み直し、表示用のデータを作る処理を「プロジェクション」と呼びます。",
        "Count は保存済みの件数を読むので、毎回すべての記事を数えずに済みます。この非同期処理が追いついたあとで読み込むと、13件と表示されます。"
      ],
      en: [
        "Why is the total still 12 after publishing?",
        "The blog has 12 published posts. You publish draft 042 and can open it right away, but the home page still says 12.",
        "This blog has a background worker maintain an index and a count for each publication status. On a change notice, the worker rereads the original post and updates a view built from it. That view is called a projection.",
        "Count reads the stored total, saving a recount on every visit. The worker runs asynchronously, so the next request shows 13 once it catches up."
      ],
      es: [
        "¿Por qué el total sigue en 12 después de publicar?",
        "El blog tiene 12 entradas publicadas. Publicas el borrador 042 y ya puedes abrirlo, pero la portada todavía indica 12.",
        "En este blog, un programa en segundo plano mantiene un índice y un contador por estado de publicación. Cuando recibe un aviso de cambio, vuelve a leer la entrada y actualiza una vista creada a partir de ella. Esa vista se llama proyección.",
        "Count lee el total guardado y evita contar todas las entradas en cada visita. Como el proceso es asíncrono, la siguiente consulta mostrará 13 cuando el programa se ponga al día."
      ],
      ko: [
        "글을 발행했는데 왜 여전히 12편일까요?",
        "블로그에 공개된 글이 12편 있어요. 초안이던 042번 글을 발행하니 글은 바로 열리는데 첫 화면에는 여전히 12편이라고 나와요.",
        "이 블로그에서는 백그라운드 프로그램이 공개 상태별로 색인과 글 수를 관리해요. 변경 알림을 받으면 원문을 다시 읽고 화면에 보여 줄 데이터를 갱신해요. 이렇게 원문에서 따로 만든 데이터를 ‘프로젝션’이라고 불러요.",
        "Count는 저장해 둔 합계를 읽으므로 방문할 때마다 글을 전부 세지 않아도 돼요. 이 작업은 비동기로 진행돼요. 프로그램이 갱신을 마친 뒤 다시 조회하면 13편으로 나와요."
      ],
      "zh-Hans": [
        "发布了文章，为什么还是 12 篇？",
        "博客原来有 12 篇已发布的文章。你发布了 042 号草稿，马上就能打开它，首页却仍然显示 12 篇。",
        "这个博客让后台程序按发布状态维护索引和计数。程序收到变更通知后，重新读取原文，更新一份根据原文生成的展示数据。这份数据叫作“投影”。",
        "Count 直接读取保存好的总数，省去了每次访问时重新统计所有文章的工作。后台程序异步运行，等它处理完这次更新，再查询就会看到 13 篇。"
      ],
      "zh-Hant": [
        "文章發表了，為什麼還是 12 篇？",
        "部落格原本有 12 篇已發表的文章。你發表了 042 號草稿，馬上就能開啟文章，首頁卻還是顯示 12 篇。",
        "這個部落格讓背景程式依發表狀態維護索引和篇數。程式收到變更通知，就會重新讀取原文，更新一份根據原文產生的顯示資料。這份資料稱為「投影」。",
        "Count 直接讀取儲存好的總數，省去每次造訪時重新統計所有文章的工夫。背景程式採非同步方式執行，等它處理完這次更新，再查詢就會看到 13 篇。"
      ]
    }
  }
);
