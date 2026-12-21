window.lessons.push(
  {
    id: "mvcc", layer: 1, term: "MVCC",
    source: "https://github.com/anaregdesign/hitch/blob/v0.18.0/docs/design/snapshot.md",
    copy: {
      ja: [
        "更新が続いても、同じ時点の値を読むには？",
        "Hitch はキーごとに複数のバージョンとその確定時刻を記録します。読み取り時点までに確定した最新のバージョンを選ぶ仕組みが MVCC です。",
        "キー K1 の値が v1 のときに、読み取り時点を固定したスナップショットを開きます。別の処理が K1 を v2 に更新しても、同じスナップショットで読むと v1 が返ります。",
        "Hitch SDK の OpenSnapshot は、1つの Keyspace で読み取り時点を最長 60 秒間固定します。Flashlight の List と Query はページ間でスナップショットを共有しないため、次のページに新しい変更が反映されることがあります。"
      ],
      en: [
        "How can repeated reads see the same value while updates continue?",
        "Hitch keeps multiple versions of each key’s value with their commit times. Multiversion concurrency control (MVCC) selects the latest version committed at or before the chosen read time.",
        "Open a snapshot when K1 holds v1. Another client updates K1 to v2. Reading K1 through the same snapshot still returns v1.",
        "OpenSnapshot in the Hitch SDK fixes the read time for one Keyspace for up to 60 seconds. Flashlight List and Query pages do not share a snapshot, so later pages can reflect newer changes."
      ],
      es: [
        "¿Cómo leer el mismo valor mientras siguen las actualizaciones?",
        "Hitch guarda varias versiones del valor de cada clave y la hora en que se confirmó cada una. El control de concurrencia multiversión (MVCC) elige la última versión confirmada hasta el instante de lectura.",
        "Abres una instantánea cuando K1 vale v1. Otro cliente cambia K1 a v2. Al leer K1 en la misma instantánea, sigues obteniendo v1.",
        "OpenSnapshot en el SDK de Hitch fija el instante de lectura de un Keyspace durante un máximo de 60 segundos. En Flashlight, las páginas de List y Query no comparten una instantánea. Las siguientes pueden reflejar cambios recientes."
      ],
      ko: [
        "데이터가 바뀌어도 같은 시점의 값을 읽으려면 어떻게 할까요?",
        "Hitch는 키마다 여러 버전의 값과 각각의 확정 시각을 보관해요. 읽기 시점까지 확정된 버전 중 가장 최신 버전을 고르는 방식이 다중 버전 동시성 제어(MVCC)예요.",
        "K1의 값이 v1일 때 스냅샷을 열어 읽기 시점을 고정해요. 다른 클라이언트가 K1을 v2로 바꿔도 같은 스냅샷에서 읽으면 여전히 v1이 나와요.",
        "Hitch SDK의 OpenSnapshot은 한 Keyspace의 읽기 시점을 최대 60초 동안 고정해요. Flashlight의 List와 Query는 페이지 간에 스냅샷을 공유하지 않아서 다음 페이지에 새 변경이 반영될 수 있어요."
      ],
      "zh-Hans": [
        "数据不断更新，怎样反复读取同一时刻的值？",
        "Hitch 为每个键保存多个版本的值和各自的提交时间。多版本并发控制（MVCC）会从读取时刻及之前已提交的版本中选出最新的一个。",
        "在 K1 的值为 v1 时打开快照，固定读取时间点。即使另一个客户端把 K1 改成 v2，从同一份快照读取 K1 仍会得到 v1。",
        "Hitch SDK 的 OpenSnapshot 可以为一个 Keyspace 固定读取时间点，有效期最长为 60 秒。Flashlight 的 List 和 Query 不跨页共享快照，后面的页面可能显示新的修改。"
      ],
      "zh-Hant": [
        "資料持續更新，怎麼重複讀取同一時間點的值？",
        "Hitch 為每個鍵儲存多個版本的值和各自的提交時間。多版本並行控制（MVCC）會從讀取時間點及之前已提交的版本中選出最新的一個。",
        "在 K1 的值為 v1 時開啟快照，固定讀取時間點。即使另一個用戶端把 K1 改成 v2，從同一份快照讀取 K1 仍會得到 v1。",
        "Hitch SDK 的 OpenSnapshot 可以為一個 Keyspace 固定讀取時間點，有效期限最長為 60 秒。Flashlight 的 List 和 Query 不會跨頁共用快照，後面的頁面可能顯示新的變更。"
      ]
    },
    sequence: {
      ja: [["スナップショットを開く","K1 = v1"], ["別の処理が更新","K1 = v2"], ["同じスナップショットで読む","K1 = v1"]],
      en: [["Open snapshot","K1 = v1"], ["Another client writes","K1 = v2"], ["Read same snapshot","K1 = v1"]],
      es: [["Abrir instantánea","K1 = v1"], ["Otro cliente escribe","K1 = v2"], ["Leer la misma instantánea","K1 = v1"]],
      ko: [["스냅샷 열기","K1 = v1"], ["다른 클라이언트의 쓰기","K1 = v2"], ["같은 스냅샷 읽기","K1 = v1"]],
      "zh-Hans": [["打开快照","K1 = v1"], ["其他客户端写入","K1 = v2"], ["读取同一份快照","K1 = v1"]],
      "zh-Hant": [["開啟快照","K1 = v1"], ["其他用戶端寫入","K1 = v2"], ["讀取同一份快照","K1 = v1"]]
    }
  },
  {
    id: "transaction", layer: 1, term: "1PC · 2PC",
    source: "https://github.com/anaregdesign/hitch/blob/v0.18.0/docs/design/atomic-commit.md",
    copy: {
      ja: [
        "2つの shard にまたがる変更をまとめて確定するには？",
        "Hitch はキーの範囲を shard という単位に分けます。1回のトランザクションで扱うキーがすべて同じ shard にあれば、1段階で変更を確定できます（1PC）。",
        "shard A の K1 に 10、shard B の K2 に 20 を書き込みます。まず各 shard が変更案を記録します。両方の準備を確認してから、全体の確定を決めます。これが二相コミット（2PC）です。",
        "準備が済んでも取り消しは可能です。代表のキーを持つ shard が確定か取り消しかを記録します。ほかの shard で反映が遅れた場合は、読み取り時にその決定を確認できます。"
      ],
      en: [
        "How do you commit changes across two shards?",
        "Hitch divides keys into ranges called shards. If every key in a transaction belongs to one shard, Hitch can commit the changes in one phase (1PC).",
        "Set K1 to 10 on shard A and K2 to 20 on shard B. Each shard records its proposed change. Once both are ready, a single decision commits both changes. This is two-phase commit (2PC).",
        "A prepared transaction can still roll back. The shard holding the transaction’s primary key records the final decision. If another shard is still applying the change, a read can consult that decision."
      ],
      es: [
        "¿Cómo se confirman cambios en dos fragmentos a la vez?",
        "Hitch divide las claves en rangos llamados fragmentos. Si todas las claves de una transacción están en un mismo fragmento, Hitch puede confirmar los cambios en una fase (1PC).",
        "Quieres asignar 10 a K1 en el fragmento A y 20 a K2 en el B. Cada fragmento registra su cambio propuesto. Cuando ambos están listos, una sola decisión confirma los dos cambios. Es la confirmación en dos fases (2PC).",
        "Una transacción preparada aún puede cancelarse. El fragmento que guarda la clave principal de la transacción registra la decisión final. Una lectura puede consultarla mientras otro fragmento termina de aplicar el cambio."
      ],
      ko: [
        "두 샤드의 변경을 한꺼번에 확정하려면 어떻게 할까요?",
        "Hitch는 키 범위에 따라 데이터를 샤드로 나눠요. 한 트랜잭션의 모든 키가 같은 샤드에 있으면 한 단계로 변경을 확정할 수 있어요(1PC).",
        "샤드 A의 K1에 10을, 샤드 B의 K2에 20을 쓰려고 해요. 각 샤드가 변경할 내용을 먼저 기록해요. 양쪽 모두 준비되면 한 번의 결정으로 두 변경을 확정해요. 이것이 2단계 커밋(2PC)이에요.",
        "준비가 끝난 뒤에도 취소할 수 있어요. 대표 키를 맡은 샤드가 확정 또는 취소 결정을 기록해요. 다른 샤드가 아직 변경을 반영하는 중이라도 데이터를 읽을 때 이 결정을 확인할 수 있어요."
      ],
      "zh-Hans": [
        "怎样让两个分片里的修改一起生效？",
        "Hitch 按键的范围把数据分成多个分片。事务涉及的所有键都在同一个分片时，Hitch 可以用一阶段提交（1PC）。",
        "要把分片 A 中的 K1 设为 10，把分片 B 中的 K2 设为 20。两个分片先分别记下拟做的修改。双方就绪后，再统一决定提交两项修改。这叫两阶段提交（2PC）。",
        "准备完成后事务仍可能回滚。持有事务主键的分片记录最终决定。即使另一个分片还在应用修改，读取时也能查询这个决定。"
      ],
      "zh-Hant": [
        "如何讓兩個分片中的變更一起生效？",
        "Hitch 依鍵的範圍把資料分成多個分片。交易涉及的所有鍵都在同一個分片時，Hitch 可以用一階段提交（1PC）。",
        "要把分片 A 裡的 K1 設為 10，把分片 B 裡的 K2 設為 20。兩個分片先各自記下預計的變更。雙方就緒後，再統一決定提交兩項變更。這叫兩階段提交（2PC）。",
        "準備完成後仍可取消交易。持有交易主鍵的分片記錄最終決定。即使另一個分片還在套用變更，讀取時也能查到這個決定。"
      ]
    },
    sequence: {
      ja: [["shard A が準備","K1 = 10"], ["shard B が準備","K2 = 20"], ["まとめて確定","K1 + K2"]],
      en: [["Shard A prepares","K1 = 10"], ["Shard B prepares","K2 = 20"], ["Commit together","K1 + K2"]],
      es: [["Preparar en A","K1 = 10"], ["Preparar en B","K2 = 20"], ["Confirmar juntos","K1 + K2"]],
      ko: [["샤드 A 준비","K1 = 10"], ["샤드 B 준비","K2 = 20"], ["함께 확정","K1 + K2"]],
      "zh-Hans": [["分片 A 准备","K1 = 10"], ["分片 B 准备","K2 = 20"], ["一起提交","K1 + K2"]],
      "zh-Hant": [["分片 A 準備","K1 = 10"], ["分片 B 準備","K2 = 20"], ["一起提交","K1 + K2"]]
    }
  },
  {
    id: "journal", layer: 1, term: "WAL · Raft Journal",
    source: "https://github.com/anaregdesign/hitch/blob/v0.18.0/docs/design/journal.md#reopen-and-checkpoint",
    copy: {
      ja: [
        "再起動したとき、どの変更を再生する？",
        "WAL（Write-Ahead Log）はデータファイルの更新に先立ち、変更を順番にディスクへ記録します。Hitch は Raft Journal から、確定済みで Tarp にまだ反映されていない変更を再生します。",
        "Tarp は記録 100 まで反映済みで、K1 の値は v1 です。再起動時に Hitch は確定済みの記録 101 を再生し、K1 を v2 に戻します。v3 に変える記録 102 は未確定なので、まだ反映しません。",
        "1台に記録があるだけでは、変更が確定したとは判断できません。3台の Raft グループでは少なくとも2台の合意が必要です。変更を確定してメモリに反映すると、Hitch は Tarp のファイル更新を待たずに成功を返せます。"
      ],
      en: [
        "Which changes does Hitch replay after a restart?",
        "A write-ahead log (WAL) records changes on disk in order before data files are updated. Hitch uses its Raft Journal to replay committed changes that have yet to reach Tarp.",
        "Tarp has applied entries through 100, where K1 holds v1. On restart, Hitch replays committed entry 101 to restore K1 to v2. Entry 102 would set K1 to v3. It is still unconfirmed, so K1 stays at v2.",
        "A log entry on one server alone cannot prove a commit. In a Raft group of three, at least two must agree. Once the change is committed and applied in memory, Hitch can report success before Tarp updates its files."
      ],
      es: [
        "¿Qué cambios vuelve a aplicar Hitch al reiniciar?",
        "Un registro de escritura anticipada (WAL) anota los cambios en disco en orden antes de actualizar los archivos de datos. Hitch usa su Raft Journal para volver a aplicar los cambios confirmados que aún no han llegado a Tarp.",
        "Tarp ha aplicado las entradas hasta la 100 y K1 vale v1. Al reiniciar, Hitch aplica la entrada confirmada 101 para restaurar K1 a v2. La entrada 102 cambiaría K1 a v3, pero sigue sin confirmarse y queda pendiente.",
        "Una entrada en un solo servidor no demuestra que el cambio se haya confirmado. En un grupo Raft de tres servidores, al menos dos deben estar de acuerdo. Tras confirmar el cambio y aplicarlo en memoria, Hitch puede indicar que la operación tuvo éxito antes de que Tarp actualice los archivos."
      ],
      ko: [
        "재시작하면 어떤 변경을 다시 적용할까요?",
        "WAL(Write-Ahead Log)은 데이터 파일을 갱신하기 전에 변경 내용을 디스크에 순서대로 기록해요. Hitch는 Raft Journal에서 확정됐지만 아직 Tarp에 반영되지 않은 변경을 찾아 다시 적용해요.",
        "Tarp에는 100번 기록까지 반영돼 있고 K1의 값은 v1이에요. 재시작하면 Hitch는 확정된 101번을 다시 적용해 K1을 v2로 복구해요. K1을 v3로 바꾸는 102번은 아직 확정되지 않아 적용을 보류해요.",
        "한 서버의 로그만으로는 확정 여부를 알 수 없어요. 서버 세 대로 구성한 Raft 그룹에서는 두 대 이상이 동의해야 해요. 변경을 확정하고 메모리에 반영하면 Hitch는 Tarp가 파일을 갱신하기 전에 성공을 알릴 수 있어요."
      ],
      "zh-Hans": [
        "重启后，Hitch 会重放哪些修改？",
        "预写日志（WAL）会在更新数据文件前，先把修改依次写到磁盘上。Hitch 从 Raft Journal 中重放已提交但尚未写入 Tarp 的修改。",
        "Tarp 已应用到第 100 条，K1 的值为 v1。重启时，Hitch 重放已提交的第 101 条，把 K1 恢复为 v2。第 102 条要把 K1 改成 v3，但尚未提交，暂不应用。",
        "一台服务器的日志不能证明修改已经提交。在三台服务器组成的 Raft 组中，至少需要两台同意。提交并在内存中生效后，Hitch 就能回复成功，Tarp 可以稍后更新文件。"
      ],
      "zh-Hant": [
        "重新啟動後，Hitch 會重播哪些變更？",
        "預寫日誌（WAL）會在更新資料檔前，先把變更依序寫到磁碟上。Hitch 從 Raft Journal 中重播已提交但尚未寫入 Tarp 的變更。",
        "Tarp 已套用到第 100 筆，K1 的值為 v1。重新啟動時，Hitch 重播已提交的第 101 筆，把 K1 還原為 v2。第 102 筆要把 K1 改成 v3，但尚未提交，暫不套用。",
        "一台伺服器的日誌無法證明變更已經提交。在三台伺服器組成的 Raft 群組中，至少需要兩台同意。提交並在記憶體中生效後，Hitch 就能回覆成功，Tarp 可以稍後更新檔案。"
      ]
    },
    sequence: {
      ja: [["100 · Tarp に反映済み","K1 = v1"], ["101 · 確定済みを再生","K1 = v2"], ["102 · 未確定のため保留","K1 = v2"]],
      en: [["100 · Already in Tarp","K1 = v1"], ["101 · Replay commit","K1 = v2"], ["102 · Still pending","K1 = v2"]],
      es: [["100 · Ya en Tarp","K1 = v1"], ["101 · Aplicar cambio","K1 = v2"], ["102 · Sin confirmar","K1 = v2"]],
      ko: [["100 · Tarp에 반영됨","K1 = v1"], ["101 · 확정된 변경 재적용","K1 = v2"], ["102 · 미확정으로 보류","K1 = v2"]],
      "zh-Hans": [["100 · 已写入 Tarp","K1 = v1"], ["101 · 重放已提交的修改","K1 = v2"], ["102 · 尚未提交，暂缓","K1 = v2"]],
      "zh-Hant": [["100 · 已寫入 Tarp","K1 = v1"], ["101 · 重播已提交的變更","K1 = v2"], ["102 · 尚未提交，暫緩","K1 = v2"]]
    }
  }
);
