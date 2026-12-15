"use strict";

const changeCopy = {
  ja: {
    title:"トランザクションと同時更新",
    request:"トランザクションは複数の変更をひとまとめにする処理です。すべての変更が反映されるか、1つも反映されない性質を原子性と呼びます。",
    rule:"Flashlight の Apply は、Hitch のトランザクションで変更をまとめます。読み取ったときの最終更新時刻を条件にすると、先に誰かが更新していた場合は全体を取りやめます。",
    example:"蔵書番号 001 の本が貸出可能なら、状態を「貸出中」に変え、貸出記録 L001 を作ります。この2つの変更をまとめて依頼します。",
    record:"保存先", before:"処理前", after:"処理後", current:"貸出可能", conflict:"先に借りた人がいる",
    absent:"なし", added:"作成済み",
    success:"ID 001 の本が貸出中になり、貸出記録 L001 ができました。",
    rejected:"先に別の人が借りました。今回の依頼では本の状態を変えず、L001 も作りません。",
    lost:"通信断と再試行のリスク",
    possible:"通信が切れると、依頼が届かなかったのか、変更の確定後に応答だけが失われたのかを判断できません。結果を確かめずに別の ID で再試行すると、記録が重複するおそれがあります。",
    verify:"貸出の依頼に応答がなければ、アプリは最初に割り当てた貸出番号 L001 で記録を探せます。"
  },
  en: {
    title:"Transactions and concurrent updates",
    request:"A transaction groups changes into a single operation. Either all the changes take effect or none do. This guarantee is called atomicity.",
    rule:"Flashlight groups the edits in an Apply request into one Hitch transaction. You can require the last update time to match the one you read. If someone else has changed the record, the whole request fails.",
    example:"After checking that copy 001 is available, the library requests two changes together. It marks 001 as checked out and creates loan L001.",
    record:"Record", before:"Before", after:"After", current:"Available", conflict:"Someone else got it first",
    absent:"None", added:"Created",
    success:"Copy 001 is now checked out and loan L001 is on file.",
    rejected:"Someone else borrowed copy 001 first. Its status stays the same and loan L001 isn’t created.",
    lost:"Lost connections and the risk of retries",
    possible:"If a connection drops, the request may never have arrived, or the server may have saved the changes and lost the reply. Retrying with a new ID before checking the outcome can create a duplicate.",
    verify:"If the library gets no reply, it can look up the original loan number, L001, to see if the record exists."
  },
  es: {
    title:"Transacciones y actualizaciones simultáneas",
    request:"Una transacción agrupa varios cambios en una sola operación. Se aplican todos o ninguno. Esta garantía se llama atomicidad.",
    rule:"Flashlight agrupa los cambios de una solicitud Apply en una transacción de Hitch. Puedes exigir que la hora de actualización coincida con la que leíste. Si alguien modificó el registro, se cancela toda la solicitud.",
    example:"Tras comprobar que el ejemplar 001 está disponible, la biblioteca pide marcarlo como prestado y crear el préstamo L001 en una sola operación.",
    record:"Registro", before:"Antes", after:"Después", current:"Disponible", conflict:"Alguien se adelantó",
    absent:"No existe", added:"Creado",
    success:"El ejemplar 001 figura como prestado y se creó el préstamo L001.",
    rejected:"Otra persona ya se llevó el ejemplar 001. La solicitud deja su estado intacto y no crea el préstamo L001.",
    lost:"Cortes de conexión y riesgos al reintentar",
    possible:"Si se corta la conexión, puede que la solicitud nunca llegara o que el servidor guardara los cambios y se perdiera la respuesta. Reintentar con otro ID sin comprobar el resultado puede crear un duplicado.",
    verify:"Si no llega la respuesta, la biblioteca puede buscar el número de préstamo original, L001, y comprobar si existe el registro."
  },
  ko: {
    title:"트랜잭션과 동시 수정",
    request:"트랜잭션은 여러 변경을 하나로 묶어 처리해요. 모든 변경이 함께 반영되거나 하나도 반영되지 않는 성질을 원자성이라고 해요.",
    rule:"Flashlight의 Apply는 여러 변경을 Hitch의 트랜잭션 하나로 처리해요. 읽을 때 확인한 마지막 수정 시각이 그대로라는 조건을 걸면 다른 사람이 먼저 수정했을 때 요청 전체를 취소해요.",
    example:"001번 책이 대출 가능한지 확인하고 대출 중으로 바꾸는 일과 대출 기록 L001을 만드는 일을 한 번에 요청해요.",
    record:"저장 위치", before:"처리 전", after:"처리 후", current:"대출 가능", conflict:"다른 사람이 먼저 대출",
    absent:"없음", added:"생성됨",
    success:"001번 책이 대출 중으로 바뀌고 대출 기록 L001이 생겼어요.",
    rejected:"다른 사람이 001번 책을 먼저 빌렸어요. 이번 요청은 책의 상태를 바꾸지 않고 L001도 만들지 않아요.",
    lost:"연결이 끊겼을 때 재시도의 위험",
    possible:"연결이 끊기면 요청이 도착하지 않았는지, 서버가 변경을 저장한 뒤 응답만 사라졌는지 알 수 없어요. 결과를 확인하지 않고 새 ID로 다시 요청하면 기록이 중복될 수 있어요.",
    verify:"대출 요청에 응답이 없으면 앱은 처음에 정한 대출 번호 L001로 기록이 있는지 확인할 수 있어요."
  },
  "zh-Hans": {
    title:"事务与并发更新",
    request:"事务把多项修改合为一次操作。这些修改要么全部生效，要么都不生效。这种特性叫作原子性。",
    rule:"Flashlight 用一个 Hitch 事务处理一次 Apply 请求中的修改。如果要求最后更新时间与读取时一致，别人抢先修改记录后，整个请求都会被拒绝。",
    example:"确认 001 号书可借后，图书馆在一次请求中将它改为已借出，并创建借阅记录 L001。",
    record:"记录", before:"处理前", after:"处理后", current:"可借", conflict:"别人先借走了",
    absent:"无", added:"已创建",
    success:"001 号书已借出，借阅记录 L001 已创建。",
    rejected:"别人已经借走了 001 号书。这次请求不会改变书的状态，也不会创建 L001。",
    lost:"连接中断与重试风险",
    possible:"连接中断后，请求可能没送到，也可能是服务器已保存修改，只丢了回复。没有确认结果就用新 ID 重试，可能产生重复记录。",
    verify:"如果借书请求没有收到回复，应用可以用原来的借阅编号 L001 查询记录是否存在。"
  },
  "zh-Hant": {
    title:"交易與並行更新",
    request:"交易將多項變更合為一次操作。這些變更要嘛全部生效，要嘛都不生效。這種特性稱為原子性。",
    rule:"Flashlight 用一筆 Hitch 交易處理一次 Apply 請求中的變更。如果要求最後更新時間與讀取時一致，別人搶先修改紀錄後，整筆請求就會遭拒。",
    example:"確認 001 號書可借後，圖書館在一次請求中將它改為已借出，並建立借閱紀錄 L001。",
    record:"紀錄", before:"處理前", after:"處理後", current:"可借", conflict:"別人先借走了",
    absent:"無", added:"已建立",
    success:"001 號書已借出，借閱紀錄 L001 已建立。",
    rejected:"別人已經借走了 001 號書。這次請求不會改變書的狀態，也不會建立 L001。",
    lost:"連線中斷與重試風險",
    possible:"連線中斷後，可能是請求沒送達，也可能是伺服器已儲存變更，只有回覆遺失。還沒確認結果就用新 ID 重試，可能產生重複紀錄。",
    verify:"如果借書請求沒有收到回覆，應用程式可以用原本的借閱編號 L001 查詢紀錄是否存在。"
  }
};

let loanConflict = false;

function loanResults() {
  const c=changeCopy[current];
  const available=!loanConflict;
  const rows=[
    ["books/001",bookState(available),bookState(false)],
    ["loans/L001",c.absent,available?c.added:c.absent]
  ];
  return `<table>
    <thead><tr><th scope="col">${c.record}</th><th scope="col">${c.before}</th><th scope="col">${c.after}</th></tr></thead>
    <tbody>${rows.map(([path,before,after])=>`<tr>
      <th scope="row"><code>${path}</code></th>
      <td>${before}</td>
      <td class="${available?"active":""}">${after}</td>
    </tr>`).join("")}</tbody>
  </table>`;
}

function atomicExample() {
  const c=changeCopy[current];
  return `<details class="explanation" open id="atomic">
    <summary><span>Flashlight × Hitch</span>${c.title}</summary>
    <div class="walkthrough">
      <div class="prose"><p>${c.request}</p><p>${c.rule}</p>${exampleNote(c.example)}${relatedLessons(6)}</div>
      <div class="panel" role="group" aria-label="${t.model} · Apply">
        <div class="buttons modes">
          <button type="button" data-loan="available" aria-pressed="${!loanConflict}">${c.current}</button>
          <button type="button" data-loan="conflict" aria-pressed="${loanConflict}">${c.conflict}</button>
        </div>
        <div id="loan-results">${loanResults()}</div>
        ${status(loanConflict?c.rejected:c.success)}
      </div>
    </div>
  </details>`;
}

function uncertainExample() {
  const c=changeCopy[current];
  return `<details class="explanation" id="uncertain">
    <summary><span>Flashlight</span>${c.lost}</summary>
    <div class="prose"><p>${c.possible}</p>${exampleNote(c.verify)}
      <a href="${repository}flashlight#recover-from-an-uncertain-commit">${t.more} ${arrow}</a>
    </div>
  </details>`;
}

function showLoan(conflict) {
  loanConflict=conflict;
  const c=changeCopy[current];
  document.querySelectorAll("[data-loan]").forEach(b=>b.setAttribute("aria-pressed",String(b.dataset.loan===(conflict?"conflict":"available"))));
  document.getElementById("loan-results").innerHTML=loanResults();
  document.querySelector("#atomic .status").textContent=conflict?c.rejected:c.success;
}

document.addEventListener("click",event=>{
  const btn=event.target.closest("[data-loan]");
  if(!btn) return;
  showLoan(btn.dataset.loan==="conflict");
});
