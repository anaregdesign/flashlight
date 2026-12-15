"use strict";

const changeCopy = {
  ja: {
    title:"2件のタスクの期限を一緒に変更できる？",
    swap:"「Atlas」（5月3日）と「Luna」（5月19日）の期限を入れ替えます。片方だけ変わると、2件の期限が同じ日になってしまいます。そこで、アプリは2件をまとめて保存します。保存の条件は、画面を開いたあとに誰もこの2件を編集していないことです。",
    rule:"2件をひとまとめにする操作をトランザクションと呼びます。2件とも変更されるか、どちらも変更されないかのいずれかになる性質が「原子性」です。Flashlight は Apply で受け取った一連の変更を、Hitch の1つのトランザクションで処理します。",
    before:"変更前", after:"結果", current:"誰も編集していない", stale:"別の人が編集した",
    success:"どちらも編集されていないので、2件の期限が入れ替わりました。",
    rejected:"保存前に別の人が「Luna」の説明を書き換えました。条件を満たさないため、どちらの期限も変わりません。",
    lost:"保存中に通信が切れたら、失敗？",
    possible:"「保存完了」が表示されないとき、保存の依頼がサーバーに届いていない場合と、すでに保存が済んでいて返事だけが届かなかった場合があります。",
    verify:"たとえば、タスクを追加する操作をすぐに繰り返すと、同じタスクが2件できるかもしれません。まず一覧にタスクがあるかを確認します。アプリが操作ごとに固有の ID も記録しておくと、後から誰かがタスク名を変えても、どの操作で追加されたかを確かめられます。"
  },
  en: {
    title:"Can two due dates change together?",
    swap:"Swap the due dates of Atlas (May 3) and Luna (May 19). Changing just one would leave both tasks due on the same day. The app asks to update both together, provided nobody has edited either task since it was opened.",
    rule:"Both edits take effect together or neither does. This property is called atomicity. Flashlight groups the changes in one Apply request into a single Hitch transaction.",
    before:"Before", after:"Result", current:"Both current", stale:"One out of date",
    success:"Neither task was edited. Both due dates changed.",
    rejected:"Someone edited Luna’s description, so the condition failed and both due dates stayed the same.",
    lost:"If the connection drops, did the save fail?",
    possible:"The app may have missed the reply even though the save succeeded. A request that never arrived and a reply lost after saving look the same on screen.",
    verify:"Repeating the action right away could apply it twice. First check what was saved. If later edits could obscure the result, the app can record a unique ID with each operation to tell which ones took effect."
  },
  es: {
    title:"¿Se pueden cambiar dos fechas límite a la vez?",
    swap:"Intercambia las fechas límite de Atlas (3 de mayo) y Luna (19 de mayo). Si solo cambiara una, ambas tareas vencerían el mismo día. La aplicación pide cambiar las dos a la vez siempre que nadie haya editado las tareas desde que se abrieron.",
    rule:"Se aplican ambos cambios o ninguno. Esta propiedad se llama atomicidad. Flashlight agrupa los cambios de una solicitud Apply en una única transacción de Hitch.",
    before:"Antes", after:"Resultado", current:"Ambas al día", stale:"Una desactualizada",
    success:"Nadie editó las tareas y se intercambiaron las dos fechas límite.",
    rejected:"Alguien editó la descripción de Luna. No se cumple la condición y las dos fechas límite siguen igual.",
    lost:"Si se corta la conexión, ¿ha fallado el guardado?",
    possible:"Los datos pueden haberse guardado aunque la aplicación no reciba respuesta. En pantalla, una solicitud que nunca llegó y una respuesta perdida tras guardar se ven igual.",
    verify:"Repetir la acción de inmediato podría aplicarla dos veces. Comprueba primero qué se guardó. Si otras ediciones pueden ocultar el resultado, la aplicación puede guardar un ID único con cada operación para saber cuáles se aplicaron."
  },
  ko: {
    title:"두 작업의 마감일을 함께 바꿀 수 있을까요?",
    swap:"Atlas(5월 3일)와 Luna(5월 19일)의 마감일을 바꿔 볼게요. 하나만 바꾸면 두 작업의 마감일이 같아져요. 앱은 두 작업을 연 뒤 아무도 수정하지 않았을 때만 두 마감일을 함께 바꿔 달라고 요청해요.",
    rule:"두 변경이 모두 반영되거나 하나도 반영되지 않아요. 이 성질을 원자성이라고 해요. Flashlight는 한 번의 Apply 요청으로 받은 변경을 Hitch 트랜잭션 하나로 처리해요.",
    before:"변경 전", after:"결과", current:"둘 다 최신", stale:"하나는 이전 버전",
    success:"두 작업 모두 수정되지 않아 마감일이 서로 바뀌었어요.",
    rejected:"다른 사람이 Luna의 설명을 수정했어요. 조건을 충족하지 못해 두 마감일 모두 그대로예요.",
    lost:"저장 중에 연결이 끊기면 저장에 실패한 걸까요?",
    possible:"저장은 끝났지만 앱에 응답만 도착하지 않았을 수 있어요. 요청이 도착하지 않은 경우와 저장 후 응답만 사라진 경우는 화면에서 구분할 수 없어요.",
    verify:"바로 같은 작업을 반복하면 두 번 처리될 수 있어요. 먼저 저장된 내용을 확인하세요. 이후 편집 때문에 결과를 구별하기 어렵다면 앱에서 작업마다 고유한 ID를 함께 기록해 어떤 작업이 반영됐는지 확인할 수 있어요."
  },
  "zh-Hans": {
    title:"能同时更改两项任务的截止日期吗？",
    swap:"交换 Atlas（5 月 3 日）和 Luna（5 月 19 日）的截止日期。如果只改一个，两项任务就会在同一天到期。应用要求同时更改两项任务，前提是打开后没人编辑过其中任何一项。",
    rule:"两项修改要么一起生效，要么都不生效。这种特性叫作原子性。Flashlight 把一次 Apply 请求中的修改交给 Hitch，用一个事务完成。",
    before:"修改前", after:"结果", current:"都是最新版", stale:"有一份是旧版",
    success:"两项任务都没人编辑，截止日期已交换。",
    rejected:"有人修改了 Luna 的说明。条件不再满足，两个截止日期都保持原样。",
    lost:"保存时断网，是不是就没存上？",
    possible:"即使应用没有收到回复，数据也可能已经保存了。请求没有送到，或保存后回复丢失，在屏幕上看起来是一样的。",
    verify:"立刻重复操作可能导致处理两次。先检查保存的内容。如果后续修改可能掩盖结果，应用可以在每次操作时一起保存唯一的操作 ID，方便确认哪些操作已经生效。"
  },
  "zh-Hant": {
    title:"能同時變更兩項任務的截止日期嗎？",
    swap:"交換 Atlas（5 月 3 日）和 Luna（5 月 19 日）的截止日期。如果只改一個，兩項任務就會在同一天到期。應用程式要求同時變更兩項任務，前提是開啟後沒人編輯過其中任何一項。",
    rule:"兩項修改要嘛一起生效，要嘛都不生效。這種特性稱為原子性。Flashlight 把一次 Apply 請求中的修改交給 Hitch，用一筆交易完成。",
    before:"修改前", after:"結果", current:"都是最新版", stale:"有一份是舊版",
    success:"兩項任務都沒人編輯，截止日期已交換。",
    rejected:"有人修改了 Luna 的說明。條件不再符合，兩個截止日期都維持原樣。",
    lost:"儲存時斷線，就代表儲存失敗嗎？",
    possible:"即使應用程式沒有收到回覆，資料也可能已經儲存了。請求沒有送達，或是儲存後回覆遺失，在畫面上看起來都一樣。",
    verify:"立刻重做一次可能造成重複處理。先檢查儲存的內容。如果後續修改可能掩蓋結果，應用程式可以在每次操作時一起儲存唯一的操作 ID，方便確認哪些操作已生效。"
  }
};

let staleEdit = false;

function dateSwap() {
  const c=changeCopy[current];
  const rows=sampleDocuments(true);
  const date=new Intl.DateTimeFormat(current,{month:"short",day:"numeric"});
  const format=row=>date.format(new Date(2026,row.m-1,row.d));
  return `<table>
    <thead><tr><th scope="col">${documentCopy[current].fields.name}</th><th scope="col">${c.before}</th><th scope="col">${c.after}</th></tr></thead>
    <tbody>${rows.map((row,i)=>`<tr>
      <th scope="row">${row.name}</th>
      <td>${format(row)}</td>
      <td class="${staleEdit?"":"active"}">${format(staleEdit?row:rows[1-i])}</td>
    </tr>`).join("")}</tbody>
  </table>`;
}

function atomicExample() {
  const c=changeCopy[current];
  return `<details class="explanation" id="atomic">
    <summary><span>Flashlight × Hitch</span>${c.title}</summary>
    <div class="walkthrough">
      <div class="prose"><p>${c.swap}</p><p>${c.rule}</p>${relatedLessons(6)}</div>
      <div class="panel" role="group" aria-label="${t.model} · Apply">
        <div class="buttons modes">
          <button data-swap="current" aria-pressed="${!staleEdit}">${c.current}</button>
          <button data-swap="stale" aria-pressed="${staleEdit}">${c.stale}</button>
        </div>
        <div id="swap-results">${dateSwap()}</div>
        ${status(staleEdit?c.rejected:c.success)}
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

document.addEventListener("click",event=>{
  const btn=event.target.closest("[data-swap]");
  if(!btn) return;
  staleEdit=btn.dataset.swap==="stale";
  const c=changeCopy[current];
  document.querySelectorAll("[data-swap]").forEach(b=>b.setAttribute("aria-pressed",String(b===btn)));
  document.getElementById("swap-results").innerHTML=dateSwap();
  document.querySelector("#atomic .status").textContent=staleEdit?c.rejected:c.success;
});
