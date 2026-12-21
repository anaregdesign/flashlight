window.lessons.push(
  {
    id: "fanout", layer: 4, term: "Topic · Subscription",
    source: "https://github.com/anaregdesign/whistle/blob/main/docs/specification.md#1-service-boundary",
    copy: {
      ja: [
        "一つのメッセージを複数のサービスに届けるには？",
        "送信側が一度メッセージを送ると、Whistle が登録済みの受け取り先に一通ずつ届けます。受け取り先ごとに処理の進み具合を管理します。",
        "例えば、同じ依頼をメール送信用の mail と履歴記録用の audit に届けます。mail が完了し、audit だけが失敗した場合、Whistle は audit だけに再配信できます。",
        "送信先の Topic に、受け取り先ごとに別の Subscription を作ります。同じ Subscription に複数の Worker をつなぐと、届いた仕事を分担します。Whistle はメッセージを保存すると Publish の成功を返します。各サービスの処理はまだ終わっていないことがあります。"
      ],
      en: [
        "How do you reach several services with one message?",
        "The sender publishes once. Whistle delivers a copy to each registered recipient and tracks their progress separately.",
        "For example, send a request to both mail, which sends an email, and audit, which records the request. If mail finishes and audit fails, Whistle can retry just the audit delivery.",
        "Create a separate Subscription on the Topic for each recipient. Workers on the same Subscription share its workload. A successful Publish means Whistle has durably recorded the message. Either service may still be working."
      ],
      es: [
        "¿Cómo enviar un mensaje a varios servicios a la vez?",
        "El emisor publica el mensaje una sola vez. Whistle entrega una copia a cada destinatario registrado y sigue el progreso de cada uno por separado.",
        "Por ejemplo, mail envía un correo y audit registra la misma solicitud. Si mail termina y audit falla, Whistle puede repetir la entrega solo a audit.",
        "Crea una Subscription en el Topic para cada destinatario. Los Workers de una misma Subscription se reparten el trabajo. Cuando Publish confirma que Whistle guardó el mensaje de forma duradera, los servicios aún pueden tener tareas pendientes."
      ],
      ko: [
        "메시지 하나를 여러 서비스에 전달하려면 어떻게 할까요?",
        "보내는 쪽은 메시지를 한 번만 발행해요. Whistle이 등록된 수신처마다 한 부씩 전달하고 진행 상황을 따로 관리해요.",
        "예를 들어 같은 요청을 메일을 발송하는 mail과 요청 내역을 기록하는 audit에 보내요. mail이 작업을 마치고 audit만 실패하면 Whistle은 audit에만 다시 보낼 수 있어요.",
        "Topic에 수신처별로 Subscription을 만들어요. 같은 Subscription에 연결한 여러 Worker는 일을 나눠 맡아요. Publish가 성공하면 Whistle에 메시지가 저장된 거예요. 각 서비스의 처리는 아직 진행 중일 수 있어요."
      ],
      "zh-Hans": [
        "如何把一条消息发给多个服务？",
        "发送方只需发布一次消息。Whistle 会给每个已登记的接收方各发一份，并分别跟踪处理进度。",
        "例如，同一条请求交给 mail 发送邮件，交给 audit 记录历史。如果 mail 已完成，只有 audit 失败，Whistle 可以单独向 audit 重新投递。",
        "在同一个 Topic 上为每个接收方分别创建一个 Subscription。连接到同一个 Subscription 的多个 Worker 会分担工作。Publish 成功表示 Whistle 已将消息持久化，此时各个服务可能还在处理。"
      ],
      "zh-Hant": [
        "如何把一則訊息傳給多個服務？",
        "傳送端只要發布一次訊息。Whistle 會將訊息各傳一份給已登記的接收端，並分別追蹤處理進度。",
        "例如，同一個請求交給 mail 寄出電子郵件，交給 audit 留下紀錄。如果 mail 已完成，只有 audit 失敗，Whistle 可以單獨向 audit 重新傳送。",
        "在同一個 Topic 上為每個接收端各建立一個 Subscription。連到同一個 Subscription 的多個 Worker 會分擔工作。Publish 成功表示 Whistle 已將訊息寫入儲存空間，此時各項服務可能還在處理。"
      ]
    },
    sequence: {
      ja: [["一度送信","Topic · jobs"],["二つに配信","mail + audit"],["失敗した側だけ再配信","audit"]],
      en: [["Publish once","Topic · jobs"],["Deliver to both","mail + audit"],["Retry the failed delivery","audit"]],
      es: [["Publicar una vez","Topic · jobs"],["Entregar a ambos","mail + audit"],["Repetir la entrega fallida","audit"]],
      ko: [["한 번 발행","Topic · jobs"],["두 곳에 전달","mail + audit"],["실패한 곳에만 재전송","audit"]],
      "zh-Hans": [["发布一次","Topic · jobs"],["分别投递","mail + audit"],["只重试失败的一方","audit"]],
      "zh-Hant": [["發布一次","Topic · jobs"],["分別傳送","mail + audit"],["只重試失敗的一方","audit"]]
    }
  },
  {
    id: "redelivery", layer: 4, term: "Pull · Push · Ack",
    source: "https://github.com/anaregdesign/whistle/blob/main/README.md#track-delivery-and-recover-failures",
    copy: {
      ja: [
        "同じメッセージが二度届いたら？",
        "処理が終わっても、完了の返事が途中で消えると、Whistle が同じメッセージをもう一度届けることがあります。何度処理しても結果が変わらない性質を冪等性と呼びます。",
        "例えば、audit がメッセージ P42 を履歴に記録した直後に通信が切れました。再び P42 が届いたら、audit は保存済みの記録を確認し、行を増やさずに完了を伝えます。",
        "この例では、publication_id と Subscription の組に一意制約を付けます。delivery_id は配信のたびに変わります。保存が確定したら、メッセージを取りに行く Pull では Worker が Receipt を添えて Ack を送ります。Whistle から届く Push では、受け取り側が期限内に HTTP 2xx を返します。"
      ],
      en: [
        "What if the same message arrives twice?",
        "If the reply gets lost after the work is done, Whistle may deliver the message again. An operation that gives the same result even when repeated is called idempotent.",
        "Suppose audit records message P42 and the connection drops. When P42 arrives again, audit finds the saved entry and confirms completion without adding another row.",
        "In this example, enforce uniqueness on the pair of publication_id and Subscription. The delivery_id changes with each attempt. After commit, a worker that fetched the message with Pull sends Ack with its Receipt. A Push receiver replies with HTTP 2xx before the deadline."
      ],
      es: [
        "¿Qué pasa si el mismo mensaje llega dos veces?",
        "Si la respuesta se pierde después de completar la tarea, Whistle puede volver a entregar el mensaje. Una operación es idempotente si repetirla deja el mismo resultado.",
        "Supongamos que audit registra el mensaje P42 y se corta la conexión. Cuando vuelve a llegar P42, audit encuentra el registro y confirma que terminó sin añadir otra fila.",
        "En este ejemplo, aplica una restricción de unicidad a la combinación de publication_id y Subscription. El valor de delivery_id cambia con cada intento. Tras confirmar la transacción, el Worker que solicitó el mensaje con Pull envía Ack con su Receipt. En Push, el receptor responde con HTTP 2xx antes del plazo límite."
      ],
      ko: [
        "같은 메시지가 두 번 오면 어떻게 할까요?",
        "일을 마친 뒤 응답이 사라지면 Whistle이 같은 메시지를 다시 보낼 수 있어요. 같은 작업을 반복해도 결과가 달라지지 않는 성질을 멱등성이라고 해요.",
        "예를 들어 audit이 메시지 P42를 기록한 직후 연결이 끊겼어요. P42가 다시 도착하면 audit은 기존 기록을 확인하고 새 행을 추가하지 않은 채 완료를 알려요.",
        "이 예에서는 publication_id와 Subscription의 조합에 고유 제약 조건을 걸어요. delivery_id는 시도할 때마다 바뀌어요. 저장을 확정한 뒤 Pull로 메시지를 가져온 Worker는 Receipt와 함께 Ack를 보내요. Push로 받은 쪽은 기한 내에 HTTP 2xx로 응답해요."
      ],
      "zh-Hans": [
        "同一条消息收到两次怎么办？",
        "工作完成后，如果回复在途中丢失，Whistle 可能再次投递同一条消息。重复执行同一个操作，结果仍然不变，这种性质叫作幂等性。",
        "假设 audit 刚记录完消息 P42，连接就中断了。再次收到 P42 时，audit 查到已有记录，就直接确认完成，避免重复添加一行。",
        "在这个例子中，给 publication_id 和 Subscription 的组合加上唯一性约束。delivery_id 每次投递都会改变。事务提交后，主动通过 Pull 获取消息的 Worker 携带 Receipt 发送 Ack。通过 Push 接收消息的服务则要在截止时间前返回 HTTP 2xx。"
      ],
      "zh-Hant": [
        "同一則訊息收到兩次怎麼辦？",
        "工作完成後，如果回覆在途中遺失，Whistle 可能會再次傳送同一則訊息。重複執行同一個動作，結果仍然不變，這種性質稱為冪等性。",
        "假設 audit 剛記錄完訊息 P42，連線就中斷了。再次收到 P42 時，audit 查到已有紀錄，就直接確認完成，避免重複新增一筆資料。",
        "在這個例子中，為 publication_id 和 Subscription 的組合設定唯一性限制。delivery_id 每次傳送都會改變。交易提交後，主動透過 Pull 取得訊息的 Worker 帶著 Receipt 送出 Ack。透過 Push 接收訊息的服務則要在期限前回傳 HTTP 2xx。"
      ]
    },
    sequence: {
      ja: [["初回の配信","P42 · audit"],["返事が届かず再配信","P42 · audit"],["保存された行数","1"]],
      en: [["First delivery","P42 · audit"],["Retry after lost reply","P42 · audit"],["Rows saved","1"]],
      es: [["Primera entrega","P42 · audit"],["Reintento tras perder la respuesta","P42 · audit"],["Filas guardadas","1"]],
      ko: [["첫 전달","P42 · audit"],["응답 유실 후 재전송","P42 · audit"],["저장된 행 수","1"]],
      "zh-Hans": [["首次投递","P42 · audit"],["回复丢失后重试","P42 · audit"],["保存的行数","1"]],
      "zh-Hant": [["首次傳送","P42 · audit"],["回覆遺失後重試","P42 · audit"],["儲存的筆數","1"]]
    }
  },
  {
    id: "tick", layer: 4, term: "Tick · NotBefore",
    source: "https://github.com/anaregdesign/whistle/blob/main/README.md#choose-pull-or-push",
    copy: {
      ja: [
        "配信予約と定期的な確認はどう使い分ける？",
        "Whistle では、一件のメッセージに配信を始めてよい時刻を指定できます。アプリが未処理の仕事を探せるように、定期的に合図を送ることもできます。",
        "例えば、朝9時以降に配信したいメッセージには NotBefore を指定します。一方、アプリが毎分仕事を確認する場合は、Topic の tick_interval を 1m に設定し、合図（Tick）を受け取るたびに期限が来た仕事を探します。",
        "Whistle は NotBefore までメッセージを配信先の Partition の外に置くので、後から来た急ぎのメッセージが先に進めます。実際の配信は指定時刻より遅れることがあります。Tick も遅れたり、重複したり、抜けたりするため、アプリ自身が期限と処理状況を保存します。"
      ],
      en: [
        "How does scheduling a message differ from a periodic check?",
        "Whistle can hold a single message until a chosen time. It can also send regular signals that prompt an app to look for outstanding work.",
        "For a message that can go out from 9 a.m. onward, set NotBefore. For a check every minute, set tick_interval to 1m on a Topic. Each time the app receives a signal called a tick, it looks for work that is due.",
        "Whistle holds a scheduled message outside the partition until NotBefore, so a later urgent message can go first. Actual delivery can happen later than the scheduled time. Ticks can arrive late, repeat or be skipped, so the app must persist its own deadlines and progress."
      ],
      es: [
        "¿Cuándo conviene programar un mensaje o hacer revisiones periódicas?",
        "Whistle puede retener un mensaje hasta la hora indicada. También puede enviar señales periódicas para que una aplicación busque tareas pendientes.",
        "Para enviar un mensaje a partir de las nueve de la mañana, usa NotBefore. Para revisar las tareas cada minuto, configura tick_interval en 1m en un Topic. Cada vez que recibe una señal llamada tick, la aplicación busca las tareas que ya puede ejecutar.",
        "Whistle mantiene el mensaje programado fuera de la partición hasta NotBefore. Así, un mensaje urgente que llegue después puede adelantarse. La entrega puede producirse más tarde de lo previsto. Los ticks pueden retrasarse, repetirse o faltar, así que la aplicación debe guardar sus propios plazos y su progreso."
      ],
      ko: [
        "메시지 예약과 주기적인 확인은 어떻게 다를까요?",
        "Whistle은 지정한 시각까지 메시지를 보관할 수 있어요. 앱이 남은 일을 찾도록 주기적으로 신호를 보낼 수도 있어요.",
        "오전 9시부터 보낼 수 있는 메시지에는 NotBefore를 지정해요. 매분 확인하려면 Topic의 tick_interval을 1m으로 설정해요. 앱은 Tick이라는 신호를 받을 때마다 처리할 시간이 된 일을 찾아요.",
        "Whistle은 NotBefore가 될 때까지 예약된 메시지를 파티션 밖에 보관해요. 그래서 나중에 온 긴급 메시지가 먼저 나갈 수 있어요. 실제 전달 시각은 예약 시각보다 늦어질 수 있어요. Tick도 늦게 오거나 중복되거나 빠질 수 있어 앱이 기한과 진행 상황을 직접 저장해야 해요."
      ],
      "zh-Hans": [
        "什么时候用定时消息，什么时候用定期检查？",
        "Whistle 可以把一条消息保留到指定时间，也可以定期发送信号，提醒应用查找待处理的任务。",
        "如果一条消息最早可以在上午九点发出，就设置 NotBefore。如果需要每分钟检查一次，就把 Topic 的 tick_interval 设为 1m。应用每次收到名为 Tick 的信号，就查找已到执行时间的任务。",
        "Whistle 将定时消息暂存在分区之外，等到 NotBefore 才允许它进入分区。这样，后来发布的紧急消息就能先行。实际送达时间可能晚于指定时间。Tick 也可能迟到、重复或缺失，因此应用需要自行保存期限和处理进度。"
      ],
      "zh-Hant": [
        "什麼時候用排程訊息，什麼時候用定期檢查？",
        "Whistle 可以將一則訊息保留到指定時間，也可以定期傳送訊號，提醒應用程式找出待處理的工作。",
        "如果一則訊息最早可以在上午九點送出，就設定 NotBefore。如果需要每分鐘檢查一次，就把 Topic 的 tick_interval 設為 1m。應用程式每次收到名為 Tick 的訊號，就找出已到執行時間的工作。",
        "Whistle 將排程訊息暫存在分割區之外，到了 NotBefore 才允許它進入分割區。這樣一來，稍後發布的緊急訊息就能先送出。實際送達時間可能晚於指定時間。Tick 也可能延遲、重複或漏掉，因此應用程式需自行保存期限和處理進度。"
      ]
    },
    sequence: {
      ja: [["配信予約を受け付ける","08:50"],["急ぎの別件を配信","08:55"],["予約分を配信できる時刻","09:00 · NotBefore"]],
      en: [["Accept a scheduled message","08:50"],["Deliver a new urgent message","08:55"],["Scheduled message eligible","09:00 · NotBefore"]],
      es: [["Aceptar el mensaje programado","08:50"],["Entregar otro mensaje urgente","08:55"],["Se puede enviar el primero","09:00 · NotBefore"]],
      ko: [["예약 메시지 접수","08:50"],["새 긴급 메시지 전달","08:55"],["예약 메시지 전달 가능","09:00 · NotBefore"]],
      "zh-Hans": [["接受定时消息","08:50"],["投递新的紧急消息","08:55"],["定时消息可开始投递","09:00 · NotBefore"]],
      "zh-Hant": [["接受排程訊息","08:50"],["傳送新的緊急訊息","08:55"],["排程訊息可開始傳送","09:00 · NotBefore"]]
    }
  }
);
