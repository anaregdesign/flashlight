"use strict";

const walCopy = {
  ja: {
    title:"WAL によるデータの復旧",
    intro:"WAL（Write-Ahead Log）は、データ本体を更新する前に、変更内容を順番にディスクに残す記録です。",
    body:"Hitch では Raft Journal がこの役割を担います。再起動後は、サーバー間で合意した変更のうち、Tarp のファイルに未反映の分を順に適用して復旧します。",
    example:"蔵書番号 001 の本を貸し出した直後に停電しました。1台のサーバーでは、ファイルにまだ「貸出可能」と記録されています。",
    labels:["反映済み","合意済み","合意未確認"], restart:"再起動して復元",
    before:"番号は変更の順序です。ファイルには100番まで反映済みで、101番の貸出まで合意済みです。",
    after:"101番を反映し「貸出中」に戻します。102番の返却は合意を確認するまで反映しません。"
  },
  en: {
    title:"Data recovery with a WAL",
    intro:"A Write-Ahead Log (WAL) records changes in order on disk before the database updates its data files.",
    body:"Hitch uses its Raft Journal as the WAL. After a restart, Hitch replays the changes the servers agreed on that are still missing from the Tarp file.",
    example:"The servers confirmed the loan of copy 001. One lost power before updating its data file.",
    labels:["Applied","Agreed","Unconfirmed"], restart:"Restart and recover",
    before:"The numbers show the order of changes. The file includes entries through 100. The servers agreed through 101, the checkout.",
    after:"Replaying 101 marks the copy as checked out. Hitch waits for agreement before applying the return at 102."
  },
  es: {
    title:"Recuperación de datos con WAL",
    intro:"El WAL (Write-Ahead Log) es un registro que guarda los cambios en orden en el disco antes de actualizar los archivos de datos.",
    body:"Hitch usa su Raft Journal como WAL. Al reiniciarse, aplica en orden los cambios que los servidores ya habían acordado y que aún faltan en el archivo de Tarp.",
    example:"Los servidores confirmaron el préstamo del ejemplar 001. Uno se quedó sin corriente antes de actualizar su archivo.",
    labels:["Aplicado","Acordado","Sin confirmar"], restart:"Reiniciar y recuperar",
    before:"Los números indican el orden de los cambios. El archivo refleja hasta el 100. Los servidores han acordado hasta el 101, el préstamo.",
    after:"Al aplicar el cambio 101, el ejemplar figura como prestado. La devolución del 102 debe esperar a que se confirme el acuerdo."
  },
  ko: {
    title:"WAL을 이용한 데이터 복구",
    intro:"WAL(Write-Ahead Log)은 데이터 파일을 바꾸기 전에 변경 내용을 순서대로 디스크에 남기는 기록이에요.",
    body:"Hitch에서는 Raft Journal이 이 역할을 해요. 재시작하면 서버들이 합의한 변경 중 Tarp 파일에 아직 반영되지 않은 내용을 순서대로 적용해 데이터를 복구해요.",
    example:"001번 책의 대출이 확정된 직후 서버 한 대가 파일을 갱신하기 전에 전원이 꺼졌어요.",
    labels:["반영 완료","합의 완료","합의 미확인"], restart:"재시작 후 복구",
    before:"번호는 변경 순서예요. 파일에는 100번까지 반영됐고 서버들은 101번 대출까지 합의했어요.",
    after:"101번을 반영해 대출 중으로 되돌려요. 102번 반납은 서버 간 합의를 확인할 때까지 반영하지 않아요."
  },
  "zh-Hans": {
    title:"使用 WAL 恢复数据",
    intro:"预写日志（WAL，Write-Ahead Log）在更新数据文件前，先把修改按顺序记到磁盘上。",
    body:"Hitch 使用 Raft Journal 作为预写日志。重启后，Hitch 会按顺序重放服务器已达成一致、但尚未写入 Tarp 文件的修改，恢复数据。",
    example:"服务器刚确认借出 001 号书，其中一台还没更新数据文件就断电了。",
    labels:["已生效","已达成一致","尚未确认"], restart:"重启并恢复",
    before:"编号表示修改顺序。文件已更新到第 100 条。服务器已对截至第 101 条的修改达成一致。",
    after:"重放第 101 条后，状态恢复为已借出。第 102 条还书记录要等服务器达成一致后才会生效。"
  },
  "zh-Hant": {
    title:"使用 WAL 復原資料",
    intro:"預寫日誌（WAL，Write-Ahead Log）會在更新資料檔前，先將變更依序記在磁碟上。",
    body:"Hitch 使用 Raft Journal 作為預寫日誌。重新啟動後，Hitch 會依序套用伺服器已達成共識、但尚未寫入 Tarp 檔案的變更，復原資料。",
    example:"伺服器剛確認借出 001 號書，其中一台還沒更新資料檔就斷電了。",
    labels:["已套用","已有共識","尚未確認"], restart:"重新啟動並復原",
    before:"編號代表變更順序。檔案已更新到第 100 筆。伺服器已對截至第 101 筆的變更達成共識。",
    after:"套用第 101 筆後，狀態復原為已借出。第 102 筆還書紀錄要等伺服器達成共識後才會生效。"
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
      <div class="prose"><p>${c.intro}</p><p>${c.body}</p>${exampleNote(c.example)}${relatedLessons(5)}</div>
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
