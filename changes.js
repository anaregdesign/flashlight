"use strict";

const changeCopy = {
  ja: {
    title:"同じ1冊を2人が同時に借りようとしたら？",
    request:"アプリは ID 001 の本が「貸出可能」と確認できたら、状態を「貸出中」に変え、貸出記録 L001 を作るように Flashlight にまとめて依頼します（Apply）。",
    rule:"確認後に本の情報が変わっていないことが条件です。Hitch は2つの変更をひとまとめに処理します（transaction）。両方が反映されるか、どちらも反映されない性質を「原子性」と呼びます。",
    record:"保存先", before:"処理前", after:"処理後", current:"貸出可能", conflict:"先に借りた人がいる",
    absent:"なし", added:"作成済み",
    success:"ID 001 の本が貸出中になり、貸出記録 L001 ができました。",
    rejected:"先に別の人が借りました。今回の依頼では本の状態を変えず、L001 も作りません。",
    lost:"貸出処理中に通信が切れたら？",
    possible:"返事がないだけでは、依頼が届かなかったのか、貸出が済んで返事だけが届かなかったのか判断できません。",
    verify:"別の番号でやり直すと、貸出記録が重複するおそれがあります。アプリは今回の貸出に割り当てた番号 L001 で、記録があるか確認できます。"
  },
  en: {
    title:"What if two people try to borrow the same copy?",
    request:"After checking copy 001 is available, the app asks Flashlight to mark it checked out and create loan L001 in one request called Apply.",
    rule:"Hitch checks that the book record hasn’t changed and handles both edits as a single transaction. Both take effect or neither does. This is atomicity.",
    record:"Record", before:"Before", after:"After", current:"Available", conflict:"Someone else got it first",
    absent:"None", added:"Created",
    success:"Copy 001 is now checked out and loan L001 is on file.",
    rejected:"Someone else borrowed copy 001 first. Its status stays the same and loan L001 isn’t created.",
    lost:"What if the connection drops during checkout?",
    possible:"No reply can mean the request never arrived or the loan was saved and the reply was lost.",
    verify:"Trying again with a new loan number risks a duplicate. The app can look up the original loan number, L001, to see whether the record exists."
  },
  es: {
    title:"¿Y si dos personas piden el mismo ejemplar?",
    request:"Tras comprobar que el ejemplar 001 está disponible, la aplicación pide a Flashlight que lo marque como prestado y cree el préstamo L001 en una sola solicitud (Apply).",
    rule:"Hitch comprueba que la ficha siga intacta y trata ambos cambios como una unidad, una transacción. Se aplican ambos o ninguno. Eso es la atomicidad.",
    record:"Registro", before:"Antes", after:"Después", current:"Disponible", conflict:"Alguien se adelantó",
    absent:"No existe", added:"Creado",
    success:"El ejemplar 001 figura como prestado y se creó el préstamo L001.",
    rejected:"Otra persona ya se llevó el ejemplar 001. La solicitud deja su estado intacto y no crea el préstamo L001.",
    lost:"¿Y si se corta la conexión durante el préstamo?",
    possible:"Si no hay respuesta, puede que la solicitud nunca llegara o que se guardara el préstamo y se perdiera la respuesta.",
    verify:"Reintentar con otro número podría duplicar el préstamo. La aplicación puede buscar el número original, L001, para comprobar si ya existe."
  },
  ko: {
    title:"두 사람이 같은 책 한 권을 동시에 빌리려 하면요?",
    request:"앱은 001번 책이 대출 가능하다고 확인한 뒤 대출 중으로 바꾸고 대출 기록 L001을 만들도록 Flashlight에 한 번에 요청해요(Apply).",
    rule:"Hitch는 책 정보가 그사이에 바뀌지 않았는지 확인하고 두 변경을 하나의 단위인 트랜잭션으로 처리해요. 두 변경이 모두 반영되거나 하나도 반영되지 않는 성질을 원자성이라고 해요.",
    record:"저장 위치", before:"처리 전", after:"처리 후", current:"대출 가능", conflict:"다른 사람이 먼저 대출",
    absent:"없음", added:"생성됨",
    success:"001번 책이 대출 중으로 바뀌고 대출 기록 L001이 생겼어요.",
    rejected:"다른 사람이 001번 책을 먼저 빌렸어요. 이번 요청은 책의 상태를 바꾸지 않고 L001도 만들지 않아요.",
    lost:"대출 중에 연결이 끊기면요?",
    possible:"응답이 없으면 요청이 도착하지 않았는지, 대출은 됐지만 응답만 사라졌는지 알 수 없어요.",
    verify:"새 번호로 다시 요청하면 대출 기록이 중복될 수 있어요. 앱은 처음에 정한 대출 번호 L001로 기록이 있는지 확인할 수 있어요."
  },
  "zh-Hans": {
    title:"两个人同时借同一本书怎么办？",
    request:"确认 001 号书可借后，应用向 Flashlight 发出一次请求（Apply），把状态改为已借出，同时创建借阅记录 L001。",
    rule:"Hitch 检查图书信息是否仍与刚才一致，再将两项修改作为一个整体处理，这叫作事务。两项修改要么一起生效，要么都不生效，这叫作原子性。",
    record:"记录", before:"处理前", after:"处理后", current:"可借", conflict:"别人先借走了",
    absent:"无", added:"已创建",
    success:"001 号书已借出，借阅记录 L001 已创建。",
    rejected:"别人已经借走了 001 号书。这次请求不会改变书的状态，也不会创建 L001。",
    lost:"借书时断网了怎么办？",
    possible:"没收到回复，可能是请求没送到，也可能是借阅记录已保存，只丢了回复。",
    verify:"用新编号重试可能造成重复记录。应用可以先用原来的借阅编号 L001 查询记录是否存在。"
  },
  "zh-Hant": {
    title:"兩個人同時借同一本書怎麼辦？",
    request:"確認 001 號書可借後，應用程式向 Flashlight 發出一次請求（Apply），將狀態改為已借出，同時建立借閱紀錄 L001。",
    rule:"Hitch 檢查圖書資料是否仍與剛才一致，再將兩項變更當成一個整體處理，這稱為交易。兩項變更要嘛一起生效，要嘛都不生效，這稱為原子性。",
    record:"紀錄", before:"處理前", after:"處理後", current:"可借", conflict:"別人先借走了",
    absent:"無", added:"已建立",
    success:"001 號書已借出，借閱紀錄 L001 已建立。",
    rejected:"別人已經借走了 001 號書。這次請求不會改變書的狀態，也不會建立 L001。",
    lost:"借書時斷線了怎麼辦？",
    possible:"沒收到回覆，可能是請求沒送達，也可能是借閱紀錄已儲存，只有回覆遺失。",
    verify:"用新編號重試可能造成重複紀錄。應用程式可以先用原本的借閱編號 L001 查詢紀錄是否存在。"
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
      <div class="prose"><p>${c.request}</p><p>${c.rule}</p>${relatedLessons(6)}</div>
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
    <div class="prose"><p>${c.possible}</p><p>${c.verify}</p>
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
