"use strict";

const walCopy = {
  ja: {
    title:"停電のあと、貸出状況はどう戻る？",
    intro:"ID 001 の本の貸出が確定したあと、停電でサーバーが1台止まりました。そのファイルにはまだ「貸出可能」とあります。",
    body:"データ本体を更新する前に、変更内容を順にディスクに記録します。これが WAL（Write-Ahead Log）です。Hitch では Raft Journal が変更の記録を、Tarp がデータ本体を保存します。",
    labels:["反映済み","合意済み","合意未確認"], restart:"再起動して復元",
    before:"番号は変更の順序です。ファイルには100番まで反映済みです。サーバー同士は101番の貸出まで合意しています。",
    after:"再起動後、101番を反映して「貸出中」に戻します。102番の返却は合意を確認するまで反映しません。"
  },
  en: {
    title:"How does a server recover a loan after a power cut?",
    intro:"The loan of copy 001 was confirmed. One server lost power while its file still said the copy was available.",
    body:"The database records changes in order on disk before updating the data file. This is a Write-Ahead Log (WAL). Hitch uses its Raft Journal for the log. Tarp stores the data.",
    labels:["Applied","Agreed","Unconfirmed"], restart:"Restart and recover",
    before:"The numbers give the order of changes. The file is up to date through 100. The servers agreed through 101, the checkout.",
    after:"On restart, applying 101 marks the copy as checked out. Hitch can apply the return at 102 only after confirming agreement."
  },
  es: {
    title:"¿Cómo se recupera un préstamo tras un apagón?",
    intro:"Se confirmó el préstamo del ejemplar 001. Un servidor perdió la corriente cuando su archivo aún lo indicaba como disponible.",
    body:"Los cambios se anotan en orden en el disco antes de actualizar los datos. Este registro se llama WAL (Write-Ahead Log). En Hitch, el Raft Journal guarda el registro y Tarp guarda los datos.",
    labels:["Aplicado","Acordado","Sin confirmar"], restart:"Reiniciar y recuperar",
    before:"Los números indican el orden de los cambios. El archivo refleja hasta el 100. Los servidores han acordado hasta el 101, el préstamo.",
    after:"Al reiniciar, el cambio 101 marca el ejemplar como prestado. La devolución del 102 solo se aplica si se confirma el acuerdo."
  },
  ko: {
    title:"정전 뒤에 대출 상태를 어떻게 복구할까요?",
    intro:"001번 책의 대출을 확정한 뒤 서버 한 대의 전원이 꺼졌어요. 그 서버의 데이터 파일에는 아직 대출 가능이라고 적혀 있어요.",
    body:"데이터 파일을 바꾸기 전에 변경 내용을 순서대로 디스크에 남기는 기록이 WAL(Write-Ahead Log)이에요. Hitch의 Raft Journal이 이 기록을 보관하고 Tarp가 실제 데이터를 저장해요.",
    labels:["반영 완료","합의 완료","합의 미확인"], restart:"재시작 후 복구",
    before:"번호는 변경 순서예요. 파일에는 100번까지 반영됐고 서버들은 101번 대출까지 합의했어요.",
    after:"재시작 후 101번을 반영해 대출 중으로 되돌려요. 102번 반납은 서버 간 합의를 확인할 때까지 반영하지 않아요."
  },
  "zh-Hans": {
    title:"断电后如何恢复借阅状态？",
    intro:"001 号书借出后，一台服务器断电了。它的数据文件里仍显示这本书可借。",
    body:"更新数据文件前，先把修改依次记在磁盘上。这份记录叫作预写日志（WAL，Write-Ahead Log）。Hitch 的 Raft Journal 保存这份记录，Tarp 保存数据本身。",
    labels:["已生效","已达成一致","尚未确认"], restart:"重启并恢复",
    before:"编号代表修改顺序。文件已更新到第 100 条。服务器已对前面的修改和第 101 条借出记录达成一致。",
    after:"重启后按第 101 条恢复为已借出。第 102 条还书记录要等服务器达成一致后才会生效。"
  },
  "zh-Hant": {
    title:"斷電後如何還原借閱狀態？",
    intro:"001 號書借出後，一台伺服器斷電了。它的資料檔裡仍顯示這本書可借閱。",
    body:"更新資料檔前，先把變更依序記在磁碟上。這份紀錄稱為預寫日誌（WAL，Write-Ahead Log）。Hitch 的 Raft Journal 保留這份紀錄，Tarp 儲存資料本身。",
    labels:["已套用","已有共識","尚未確認"], restart:"重新啟動並復原",
    before:"編號代表變更順序。檔案已更新到第 100 筆。伺服器已對先前的變更和第 101 筆借出紀錄達成共識。",
    after:"重新啟動後依第 101 筆還原為已借出。第 102 筆還書紀錄要等伺服器達成共識後才會生效。"
  }
};

let replayed = false;
function walRecords() {
  const c=walCopy[current];
  const entries=[true,false,true];
  const last=replayed?1:0;
  return `<div class="demoTitle">Raft Journal <span>books/001</span></div>
    ${entries.map((available,i)=>`<div class="wal-record ${i===last?"active":""}">
      <code>${100+i}</code><strong>${bookState(available)}</strong><span>${c.labels[i<=last?0:i]}</span>
    </div>`).join("")}
    <div class="wal-result">Tarp <span>→</span> <b>${bookState(entries[last])}</b></div>`;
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
