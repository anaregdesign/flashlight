"use strict";

const walCopy = {
  ja: {
    title:"WAL とは？ 停電のあと、どこから再開する？",
    intro:"042 番の名前を Atlas から Nova に変えた直後に、サーバーの電源が落ちました。データのファイルには、まだ Atlas と書かれています。どうすれば Nova に戻せるでしょう？",
    body:"データ本体を書き換える前に、何を変えるかをディスクに順番に記録しておきます。この記録が WAL（Write-Ahead Log）です。Hitch では Raft Journal がこの役割を担い、Tarp が変更を反映したデータを保存します。",
    labels:["反映済み","確定済み","未確定"], restart:"再起動して復旧する",
    before:"Tarp に反映済みなのは 100 番まで。Hitch が確定を確認できたのは 101 番までです。",
    after:"101 番だけを反映し、名前が Nova に戻りました。102 番の Iris は記録にあっても、確定を確認できるまで反映しません。"
  },
  en: {
    title:"What is a WAL? Where do we start after a power cut?",
    intro:"A server loses power just after we rename document 042 from Atlas to Nova. Its data file still says Atlas. How can it recover Nova?",
    body:"Before updating the data file, the database records the changes in order on disk. This record is the write-ahead log (WAL). In Hitch, the Raft Journal serves this purpose. Tarp stores the resulting data.",
    labels:["Applied","Committed","Unconfirmed"], restart:"Restart and recover",
    before:"Tarp has applied entries through 100. Hitch can confirm that entries through 101 are committed.",
    after:"Replaying just entry 101 restores Nova. Iris appears in entry 102, but Hitch waits for proof of commitment before applying it."
  },
  es: {
    title:"¿Qué es un WAL? ¿Por dónde se empieza tras un apagón?",
    intro:"Un servidor se apaga justo después de cambiar el nombre del documento 042 de Atlas a Nova. Su archivo de datos aún dice Atlas. ¿Cómo se recupera Nova?",
    body:"Antes de actualizar el archivo de datos, la base de datos anota los cambios en orden en el disco. Este registro anticipado se llama WAL (Write-Ahead Log). En Hitch, el diario de Raft cumple esta función. Tarp guarda los datos resultantes.",
    labels:["Aplicado","Confirmado","Sin confirmar"], restart:"Reiniciar y recuperar",
    before:"Tarp ha aplicado los cambios hasta el 100. Hitch ha confirmado los cambios hasta el 101.",
    after:"Solo se aplica el cambio 101 y se recupera Nova. Iris aparece en la entrada 102, pero Hitch espera a que se confirme antes de aplicarla."
  },
  ko: {
    title:"WAL이란 무엇이고 정전 후에는 어디서 다시 시작할까요?",
    intro:"042번 문서의 이름을 Atlas에서 Nova로 바꾼 직후 서버 전원이 꺼졌어요. 데이터 파일에는 아직 Atlas라고 적혀 있어요. 어떻게 Nova를 복구할까요?",
    body:"데이터 파일을 바꾸기 전에 변경 내용을 디스크에 순서대로 기록해 둬요. 이 기록이 WAL(Write-Ahead Log)이에요. Hitch에서는 Raft Journal이 이 역할을 하고, Tarp는 변경을 반영한 데이터를 저장해요.",
    labels:["반영 완료","확정","미확정"], restart:"재시작하고 복구하기",
    before:"Tarp에는 100번까지 반영됐고, Hitch는 101번까지 확정된 것을 확인했어요.",
    after:"101번만 반영해 이름이 Nova로 돌아왔어요. 102번의 Iris는 기록에 있어도 확정 여부를 확인할 때까지 반영하지 않아요."
  },
  "zh-Hans": {
    title:"什么是 WAL？断电后从哪里开始恢复？",
    intro:"刚把 042 号文档的名称从 Atlas 改为 Nova，服务器就断电了。数据文件里还是 Atlas。怎样才能找回 Nova？",
    body:"更新数据文件之前，数据库先把改动按顺序记在磁盘上。这份记录叫作预写日志（WAL，Write-Ahead Log）。在 Hitch 中，Raft 日志承担这个任务，Tarp 保存应用改动后的数据。",
    labels:["已应用","已提交","未确认"], restart:"重启并恢复",
    before:"Tarp 已应用到第 100 条。Hitch 能确认前 101 条都已提交。",
    after:"只重放第 101 条，名称就恢复为 Nova。第 102 条虽然记着 Iris，但在确认提交之前不会生效。"
  },
  "zh-Hant": {
    title:"什麼是 WAL？斷電後從哪裡開始復原？",
    intro:"剛把 042 號文件的名稱從 Atlas 改為 Nova，伺服器就斷電了。資料檔裡還是 Atlas。怎樣才能找回 Nova？",
    body:"更新資料檔之前，資料庫先把變更依序記在磁碟上。這份紀錄稱為預寫日誌（WAL，Write-Ahead Log）。在 Hitch 中，Raft 日誌負責這項工作，Tarp 儲存套用變更後的資料。",
    labels:["已套用","已提交","未確認"], restart:"重新啟動並復原",
    before:"Tarp 已套用到第 100 筆。Hitch 能確認前 101 筆都已提交。",
    after:"只重播第 101 筆，名稱就恢復為 Nova。第 102 筆雖然寫著 Iris，但在確認提交前不會生效。"
  }
};

let replayed = false;
function walRecords() {
  const c=walCopy[current];
  const entries=[sampleNames[2],sampleNames[5],"Iris"];
  const last=replayed?1:0;
  return `<div class="demoTitle">Raft Journal <span>items / 042</span></div>
    ${entries.map((name,i)=>`<div class="wal-record ${i===last?"active":""}">
      <code>${100+i}</code><strong>${name}</strong><span>${c.labels[i<=last?0:i]}</span>
    </div>`).join("")}
    <div class="wal-result">Tarp <span>→</span> <b>${entries[last]}</b></div>`;
}

function walExample() {
  const c=walCopy[current];
  return `<details class="explanation" id="wal">
    <summary><span>Hitch · Raft Journal</span>${c.title}</summary>
    <div class="walkthrough">
      <div class="prose"><p>${c.intro}</p><p>${c.body}</p>${relatedLessons(5)}</div>
      <div class="panel" role="group" aria-label="${t.model} · WAL">
        <div id="wal-records">${walRecords()}</div>
        <div class="buttons"><button type="button" data-replay aria-controls="wal-records">${replayed?t.reset:c.restart}</button></div>
        ${status(replayed?c.after:c.before)}
      </div>
    </div>
  </details>`;
}

document.addEventListener("click",event=>{
  const button=event.target.closest("#wal [data-replay]");
  if(!button) return;
  replayed=!replayed;
  const c=walCopy[current];
  button.textContent=replayed?t.reset:c.restart;
  document.getElementById("wal-records").innerHTML=walRecords();
  document.querySelector("#wal .status").textContent=replayed?c.after:c.before;
});
