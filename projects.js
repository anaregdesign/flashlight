// Each project has a short role, a plain-language introduction and a technical boundary.
const guideCopy = {
  ja: {
    docs:"ドキュメント", home:"概要", projects:"プロジェクト", learn:"技術解説", labs:"実験室",
    search:"検索", prompt:"プロジェクトや技術を検索", empty:"該当する項目がありません。別の言葉で検索してください。", close:"閉じる",
    headline:["アプリを支える","5つのしくみ"],
    lead:"Flashlight は、アプリのデータを保存・検索するデータベースです。ログインやメッセージ配信を含め、5つのプロジェクトのつながりを図解します。",
    system:"Flint はアカウント情報を Flashlight に保存し、バックグラウンド処理の通知に Whistle を使います。Flashlight と Whistle はそれぞれ Hitch にデータを保存します。各保存サーバーの中でファイルを扱うのが Tarp です。",
    start:"構成図を見る", explore:"技術から探す", roles:"プロジェクトと役割", map:"どうつながる？",
    routes:[
      ["データの保存","アプリが Flashlight にデータを渡すと、Hitch が複数のサーバーにコピーを保ちます。それぞれのサーバーの中で、Tarp がファイルを読み書きします。"],
      ["ログイン","Flint が本人を確認し、アプリに結果を伝えます。アカウントやログイン状態の保存先は Flashlight です。アプリ内で何を許可するかは、各アプリが決めます。"],
      ["メッセージの配信","Whistle は、メッセージと配信の進み具合を Hitch に直接記録します。Flint と連携するときは、Whistle が処理のタイミングを知らせ、Flint の Worker が Flashlight の記録を確かめてから仕事を実行します。"]
    ],
    app:"アプリ", producer:"送信側", consumer:"受信側", inside:"各 Store 内", see:"詳しく読む",
    all:"すべて", lessons:"疑問から、使われている技術とその限界をたどれます。", labIntro:"ブラウザ上のシミュレーションです。設定や入力を変えて、データの動きを確かめてください。",
    focus:"技術のポイント", example:"具体例", next:"次の解説", related:"関連プロジェクト", source:"実装と仕様", contents:"この章の内容",
    groups:["保存経路とスケーリング","ドキュメントと検索","同時更新と変更通知","障害と復旧"],
    feed:"ここで扱うのは Flashlight が Hitch を使って届ける変更通知です。Whistle のメッセージ配信とは独立しています。",
    project:{
      flashlight:["ドキュメントデータベース","アプリのデータを保存し、条件に合う情報を探します。","関連する項目をひとまとめにしたデータをドキュメントと呼びます。Flashlight はドキュメントの登録や検索を受け付け、検索に使う索引も更新します。","アプリはリクエストごとにデータベースを1つ選びます。Flashlight は Hitch SDK を使い、ドキュメントと同期インデックスの変更を1回のトランザクションにまとめます。保存先は Hitch なので、リクエストを受けるサーバーと保存するサーバーを別々に増やせます。"],
      flint:["認証サービス","本人を確認し、複数のアプリで共通のログインを提供します。","利用者はパスキーでログインできます。Flint はどのアカウントでログインしたかをアプリに伝えます。会員資格や編集権限は各アプリが管理します。","Flint は OpenID Connect に対応します。アカウントとセッションは Flashlight に保存します。確認メールなどの仕事も登録内容と一緒に記録し、Whistle から通知を受けた Worker が実行します。"],
      whistle:["メッセージ配信サービス","メッセージを受け付け、必要なサービスに届けます。","送信側はメッセージを一度送れば、受信側の作業が終わるのを待たずに次の処理へ進めます。受信側ごとに、どこまで処理できたかを管理できます。","送信先を Topic、配信を受ける単位を Subscription と呼びます。Pull では受信側が取りに来て、Push では Whistle が届けます。配信の進捗は Hitch に保存され、完了の応答が届かなければ再配信されることがあります。"],
      hitch:["分散キーバリューストア","データを複数のサーバーに分けて置き、コピーを保ちます。","Hitch はデータごとに目印となるキーを付けて扱います。キーに応じて保存先を決め、同じデータを複数のサーバーに持たせることで故障に備えます。","キーの範囲を shard、保存を担うサーバーを Store と呼びます。各 shard で Raft を使って変更の順序に合意します。3台で複製する場合、変更の確定には少なくとも2台の合意が必要です。"],
      tarp:["組み込みストレージエンジン","サーバー内のファイルにデータを書き込み、読み出します。","Tarp は各 Hitch Store の中で動くライブラリです。新しいデータを書き足し、どのファイルのどこに記録したかを索引に残します。","B+tree の索引をたどると、キーからファイル内の位置がわかります。古い記録が増えたら、必要なものを新しいファイルへ移す compaction で領域を回収します。複数の Store 間での複製は Hitch が担います。"]
    }
  },
  en: {
    docs:"Documentation", home:"Overview", projects:"Projects", learn:"Guides", labs:"Labs",
    search:"Search", prompt:"Search projects and concepts", empty:"No results. Try another term.", close:"Close",
    headline:["Five projects","behind your app"],
    lead:"Flashlight is a database for storing and searching app data. See how it works with four other projects, from signing in to delivering messages.",
    system:"Flint stores accounts in Flashlight and uses Whistle to signal background work. Flashlight and Whistle each store their data in Hitch. Tarp manages the files inside each storage server.",
    start:"See the architecture", explore:"Browse guides", roles:"Explore the projects", map:"How do they fit together?",
    routes:[
      ["Store data","An app sends data to Flashlight. Hitch keeps copies on several storage servers. Inside each server, Tarp reads and writes the files."],
      ["Sign in","Flint verifies who signed in and tells the app. It stores accounts and sessions in Flashlight. Each app decides what the signed-in user can do."],
      ["Deliver messages","Whistle records messages and delivery progress directly in Hitch. When working with Flint, it signals a Worker to check for work. The Worker checks the job in Flashlight before acting."]
    ],
    app:"App", producer:"Publisher", consumer:"Subscriber", inside:"In each Store", see:"Read more",
    all:"All", lessons:"Start with a question. Learn how each mechanism works and where its limits are.", labIntro:"These simulations run in your browser. Change the inputs and see what happens to the data.",
    focus:"How it works", example:"Example", next:"Next guide", related:"Related projects", source:"Implementation and specification", contents:"In this lab",
    groups:["Storage paths and scaling","Documents and queries","Concurrent writes and change feeds","Failures and recovery"],
    feed:"This is Flashlight’s change feed, delivered through Hitch. It operates independently of Whistle messaging.",
    project:{
      flashlight:["Document database","Store app data and find records that match a set of conditions.","A document groups related fields into one record. Flashlight accepts writes and searches, keeping indexes up to date so apps can find matching documents.","Each request selects one database. Flashlight uses the Hitch SDK to commit document and synchronous index changes in a single transaction. With the data held in Hitch, you can scale request handling and storage independently."],
      flint:["Identity provider","Verify who signs in and share sign-in across apps.","People can sign in with a passkey. Flint tells the app which account signed in. Each app manages its own membership and editing privileges.","Flint speaks OpenID Connect and stores accounts and sessions in Flashlight. It records pending work such as confirmation emails alongside registration data. A Worker acts on that record when Whistle signals it."],
      whistle:["Messaging service","Deliver messages to the services that need them.","A sender can publish a message and continue without waiting for recipients to finish their work. Each recipient can track its progress independently.","Publishers send to a Topic. Each Subscription gets its own copy. A consumer can request work with Pull or receive it from Whistle via Push. Whistle stores progress in Hitch and may deliver a message again if confirmation is missing."],
      hitch:["Distributed key-value store","Spread data across servers and keep copies in sync.","Hitch uses a key to identify each value and decide where it belongs. Keeping copies on multiple storage servers helps the system withstand failures.","Each range of keys is a shard. The servers, called Stores, use Raft to agree on the order of changes for each shard. With three replicas, at least two must agree to commit a change."],
      tarp:["Embedded storage engine","Write data to files and locate it again on disk.","Tarp is a library inside each Hitch Store. It appends new records and keeps an index of where each one lives.","A B+tree index maps a key to a position in a file. As old records accumulate, compaction moves the records still needed into new files to reclaim space. Hitch handles replication between Stores."]
    }
  }
};
