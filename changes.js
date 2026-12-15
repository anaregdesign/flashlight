"use strict";

const changeCopy = {
  ja: {
    title:"2件の期限を同時に入れ替えられる？",
    swap:"「Atlas」と「Luna」の期限を入れ替えます。画面を開いてからどちらかが編集されていたら、入れ替えを中止します。",
    rule:"2件とも変更するか、どちらも変更しない。この性質を「原子性」と呼びます。Flashlight が受け取った一括保存の依頼（Apply）を、Hitch が1つの処理単位（transaction）として扱います。",
    before:"変更前", after:"結果", current:"編集なし", stale:"別の人が編集",
    success:"誰も編集していないので、期限が入れ替わりました。",
    rejected:"別の人が「Luna」の説明を変えたため、どちらの期限も変わりません。",
    lost:"保存中に通信が切れたら？",
    possible:"「保存完了」と表示されなくても、保存は済んでいるかもしれません。依頼が届かなかったのか、返事だけが届かなかったのか、画面では区別できません。",
    verify:"タスクの追加を繰り返すと、同じタスクが2件できることがあります。アプリは再送前に一覧を確認できます。操作ごとに固有の ID を一緒に保存すれば、改名後も追加の結果を確かめられます。"
  },
  en: {
    title:"Can two tasks swap due dates?",
    swap:"The app swaps the due dates of Atlas and Luna only if neither task has changed since the app opened them.",
    rule:"Both changes take effect or neither does. This is atomicity. Flashlight processes each Apply request as one unit, called a transaction, in Hitch.",
    before:"Before", after:"Result", current:"No edits", stale:"One task edited",
    success:"Neither task changed, so the dates swapped.",
    rejected:"Someone edited Luna’s description, so both dates stayed the same.",
    lost:"What if the connection drops during a save?",
    possible:"No reply can mean the request never arrived or the save succeeded and the reply was lost.",
    verify:"Trying again could create a duplicate task. The app can check the list first. A unique ID saved with each operation identifies it even if the task is later renamed."
  },
  es: {
    title:"¿Se pueden intercambiar dos fechas límite?",
    swap:"La aplicación intercambia las fechas de Atlas y Luna solo si nadie ha editado las tareas desde que se abrieron.",
    rule:"Se aplican ambos cambios o ninguno. Eso es la atomicidad. Flashlight procesa cada solicitud Apply como una sola operación en Hitch, llamada transacción.",
    before:"Antes", after:"Resultado", current:"Sin cambios", stale:"Una tarea editada",
    success:"Nadie editó las tareas, así que se intercambiaron las fechas.",
    rejected:"Alguien editó la descripción de Luna. Ambas fechas siguen igual.",
    lost:"¿Y si se corta la conexión al guardar?",
    possible:"Si no hay respuesta, puede que la solicitud nunca llegara o que los datos se guardaran y se perdiera la respuesta.",
    verify:"Reintentar podría duplicar la tarea. La aplicación puede comprobar primero la lista. Un ID único guardado con cada operación permite reconocerla aunque después cambie el nombre de la tarea."
  },
  ko: {
    title:"두 작업의 마감일을 맞바꿀 수 있을까요?",
    swap:"앱에서 Atlas와 Luna를 연 뒤 아무도 두 작업을 수정하지 않았을 때만 마감일을 맞바꿔요.",
    rule:"두 변경이 모두 반영되거나 하나도 반영되지 않는 성질을 원자성이라고 해요. Flashlight는 한 번의 Apply 요청을 Hitch에서 하나로 묶어 처리해요. 이 단위가 트랜잭션이에요.",
    before:"변경 전", after:"결과", current:"수정 없음", stale:"다른 사람이 수정",
    success:"수정된 작업이 없어 마감일이 서로 바뀌었어요.",
    rejected:"다른 사람이 Luna의 설명을 수정해서 두 마감일 모두 그대로예요.",
    lost:"저장 중에 연결이 끊기면요?",
    possible:"저장 요청이 도착하지 않아도, 저장은 됐지만 응답만 사라져도 앱은 답을 받지 못해요.",
    verify:"바로 다시 추가하면 작업이 두 번 등록될 수 있어요. 앱은 먼저 목록을 확인해요. 요청마다 고유 ID를 함께 저장하면 작업 이름이 바뀌어도 어떤 요청이 처리됐는지 알 수 있어요."
  },
  "zh-Hans": {
    title:"两项任务能互换截止日期吗？",
    swap:"打开 Atlas 和 Luna 后，只有两项任务都没人编辑过，应用才会互换它们的截止日期。",
    rule:"两项修改要么一起生效，要么都不生效。这叫作原子性。Flashlight 把一次 Apply 请求中的修改交给 Hitch 一起处理，这个处理单元叫作事务。",
    before:"修改前", after:"结果", current:"无人编辑", stale:"有人编辑过",
    success:"两项任务都没人编辑，截止日期已互换。",
    rejected:"有人修改了 Luna 的说明，两项任务的截止日期都保持原样。",
    lost:"保存时断网会怎样？",
    possible:"没收到回复，可能是保存请求没送到，也可能是已经保存，只丢了回复。",
    verify:"立即重试可能重复添加任务。应用可以先查看任务列表。为每次操作保存唯一的 ID，即使任务改了名，也能查出哪次操作已生效。"
  },
  "zh-Hant": {
    title:"兩項任務能互換截止日期嗎？",
    swap:"開啟 Atlas 和 Luna 後，只有兩項任務都沒人編輯過，應用程式才會互換它們的截止日期。",
    rule:"兩項變更要嘛一起生效，要嘛都不生效。這稱為原子性。Flashlight 把一次 Apply 請求中的變更交給 Hitch 一起處理，這個處理單位稱為交易。",
    before:"修改前", after:"結果", current:"無人編輯", stale:"有人編輯過",
    success:"兩項任務都沒人編輯，截止日期已互換。",
    rejected:"有人修改了 Luna 的說明，兩項任務的截止日期都維持原樣。",
    lost:"儲存時斷線會怎樣？",
    possible:"沒收到回覆，可能是儲存請求沒送達，也可能是已經儲存，只有回覆遺失。",
    verify:"立刻重試可能重複新增任務。應用程式可以先查看任務清單。每次操作都存下專屬的 ID，即使任務改了名稱，也能查出哪次操作已生效。"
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
  return `<details class="explanation" open id="atomic">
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

function showSwap(stale) {
  staleEdit=stale;
  const c=changeCopy[current];
  document.querySelectorAll("[data-swap]").forEach(b=>b.setAttribute("aria-pressed",String(b.dataset.swap===(stale?"stale":"current"))));
  document.getElementById("swap-results").innerHTML=dateSwap();
  document.querySelector("#atomic .status").textContent=staleEdit?c.rejected:c.success;
}

document.addEventListener("click",event=>{
  const btn=event.target.closest("[data-swap]");
  if(!btn) return;
  showSwap(btn.dataset.swap==="stale");
});
