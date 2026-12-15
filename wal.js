"use strict";

const walCopy = {
  ja: {
    title:"停電後に新しいタスク名を復元するには？",
    intro:"タスク042を「Nova」に改名して保存した直後、停電でサーバーが1台止まりました。そのファイルにはまだ「Atlas」とあります。",
    body:"データ本体を更新する前に、変更内容を順にディスクに記録します。これが WAL（Write-Ahead Log）です。Hitch では Raft Journal が変更の記録を、Tarp がデータ本体を保存します。",
    labels:["反映済み","合意済み","合意未確認"], restart:"再起動して復元",
    before:"番号は変更の順序です。ファイルには100番まで反映され、サーバー同士は101番まで合意しています。",
    after:"再起動後に101番を反映し、「Nova」に戻ります。102番は合意を確認するまで反映しません。"
  },
  en: {
    title:"How does a server recover after a power cut?",
    intro:"Task 042 was saved as Nova. One server lost power while its file still said Atlas.",
    body:"The database records changes in order on disk before updating the data file. This is a Write-Ahead Log (WAL). Hitch uses its Raft Journal for the log. Tarp stores the data.",
    labels:["Applied","Agreed","Unconfirmed"], restart:"Restart and recover",
    before:"The numbers show the order of changes. The file is up to date through 100. The servers have agreed on changes through 101.",
    after:"On restart, applying 101 restores Nova. Hitch skips 102 until it can confirm agreement."
  },
  es: {
    title:"¿Cómo se recupera un servidor tras un apagón?",
    intro:"La tarea 042 se guardó como Nova. Un servidor se quedó sin luz cuando su archivo aún decía Atlas.",
    body:"Los cambios se anotan en orden en el disco antes de actualizar los datos. Este registro se llama WAL (Write-Ahead Log). En Hitch, el Raft Journal guarda el registro y Tarp guarda los datos.",
    labels:["Aplicado","Acordado","Sin confirmar"], restart:"Reiniciar y recuperar",
    before:"Los números indican el orden de los cambios. El archivo refleja hasta el 100. Los servidores han acordado hasta el 101.",
    after:"Al reiniciar, se aplica el cambio 101 y vuelve el nombre Nova. Hitch solo aplica el 102 si confirma el acuerdo."
  },
  ko: {
    title:"정전 뒤에 새 작업 이름을 어떻게 복구할까요?",
    intro:"042번 작업을 Nova로 저장한 직후 서버 한 대가 꺼졌어요. 그 서버의 파일에는 아직 Atlas라고 적혀 있어요.",
    body:"데이터 파일을 바꾸기 전에 변경 내용을 순서대로 디스크에 남기는 기록이 WAL(Write-Ahead Log)이에요. Hitch의 Raft Journal이 이 기록을 보관하고 Tarp가 실제 데이터를 저장해요.",
    labels:["반영 완료","합의 완료","합의 미확인"], restart:"재시작 후 복구",
    before:"번호는 변경 순서예요. 파일에는 100번까지 반영됐고 서버들은 101번까지 합의했어요.",
    after:"재시작 후 101번을 반영해 Nova를 복구해요. 102번은 서버 간 합의를 확인할 때까지 반영하지 않아요."
  },
  "zh-Hans": {
    title:"断电后怎样恢复新任务名？",
    intro:"042 号任务改名为 Nova 并保存后，一台服务器断电了。它的文件里还是 Atlas。",
    body:"更新数据文件前，先把修改依次记在磁盘上。这份记录叫作预写日志（WAL，Write-Ahead Log）。Hitch 的 Raft Journal 保存这份记录，Tarp 保存数据本身。",
    labels:["已生效","已达成一致","尚未确认"], restart:"重启并恢复",
    before:"编号代表修改顺序。文件已更新到第 100 条，服务器已就第 101 条及之前的修改达成一致。",
    after:"重启后按第 101 条恢复名称 Nova。只有确认服务器已达成一致，第 102 条才会生效。"
  },
  "zh-Hant": {
    title:"斷電後怎樣還原新任務名稱？",
    intro:"042 號任務改名為 Nova 並儲存後，一台伺服器斷電了。它的檔案裡還是 Atlas。",
    body:"更新資料檔前，先把變更依序記在磁碟上。這份紀錄稱為預寫日誌（WAL，Write-Ahead Log）。Hitch 的 Raft Journal 保留這份紀錄，Tarp 儲存資料本身。",
    labels:["已套用","已有共識","尚未確認"], restart:"重新啟動並復原",
    before:"編號代表變更順序。檔案已更新到第 100 筆，伺服器已就第 101 筆及之前的變更達成共識。",
    after:"重新啟動後套用第 101 筆，名稱恢復為 Nova。確認伺服器達成共識前，不套用第 102 筆。"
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
  return `<details class="explanation" open id="wal">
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

function showRecovery(recovered) {
  const button=document.querySelector("#wal [data-replay]");
  replayed=recovered;
  const c=walCopy[current];
  button.textContent=replayed?t.reset:c.restart;
  document.getElementById("wal-records").innerHTML=walRecords();
  document.querySelector("#wal .status").textContent=replayed?c.after:c.before;
}

document.addEventListener("click",event=>{
  const button=event.target.closest("#wal [data-replay]");
  if(!button) return;
  showRecovery(!replayed);
});
