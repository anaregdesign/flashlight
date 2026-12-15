"use strict";

const changeCopy = {
  ja: {
    title:"2件を保存するとき、片方だけ変わることはある？",
    swap:"042 番と 018 番の日付を入れ替えます。片方だけ変えると、2件とも同じ日になってしまいます。そこでアプリは「どちらも開いたときと同じ版なら、両方を変更して」とまとめて頼みます。",
    rule:"2件とも変更するか、どちらも変更しないか。この性質を「原子性」と呼びます。Flashlight は一度の Apply で受け取った変更を、Hitch の1つのトランザクションとして扱います。",
    before:"変更前", after:"結果", current:"どちらも最新", stale:"片方が古い",
    success:"2件とも条件に合い、日付が入れ替わりました。",
    rejected:"別の人が 018 番の説明を書き換えました。版が違うので、日付はどちらも変わりません。",
    lost:"保存中に通信が切れたら、失敗？",
    possible:"アプリが返事を受け取れなくても、保存は済んでいるかもしれません。依頼が届かなかった場合と、保存したあとに返事だけが届かなかった場合は、画面からは区別できません。",
    verify:"すぐに同じ操作を繰り返すと、二重に処理してしまうことがあります。まず保存された内容を確認します。その後に別の変更があり得る場合は、アプリで操作ごとに固有の ID を一緒に記録しておくと、どの操作が反映されたかを確かめられます。"
  },
  en: {
    title:"Can just one of two edits go through?",
    swap:"Swap the dates of 042 and 018. Changing just one would leave both on the same date. The app asks to change both together, provided neither document has changed since it was opened.",
    rule:"Both edits take effect together or neither does. This property is called atomicity. Flashlight groups the changes in one Apply request into a single Hitch transaction.",
    before:"Before", after:"Result", current:"Both current", stale:"One out of date",
    success:"Both versions match. The dates have been swapped.",
    rejected:"Someone edited the description of 018. Its version no longer matches, so both dates stay as they were.",
    lost:"If the connection drops, did the save fail?",
    possible:"The app may have missed the reply even though the save succeeded. A request that never arrived and a reply lost after saving look the same on screen.",
    verify:"Repeating the action right away could apply it twice. First check what was saved. If later edits could obscure the result, the app can record a unique ID with each operation to tell which ones took effect."
  },
  es: {
    title:"¿Puede guardarse solo uno de los dos cambios?",
    swap:"Vamos a intercambiar las fechas de 042 y 018. Si solo cambiara una, quedarían iguales. La aplicación pide cambiar las dos juntas siempre que nadie haya modificado los documentos desde que se abrieron.",
    rule:"Se aplican ambos cambios o ninguno. Esta propiedad se llama atomicidad. Flashlight agrupa los cambios de una solicitud Apply en una única transacción de Hitch.",
    before:"Antes", after:"Resultado", current:"Ambas al día", stale:"Una desactualizada",
    success:"Las dos versiones coinciden y las fechas se intercambian.",
    rejected:"Alguien editó la descripción de 018. Su versión ya no coincide, así que las dos fechas siguen igual.",
    lost:"Si se corta la conexión, ¿ha fallado el guardado?",
    possible:"Los datos pueden haberse guardado aunque la aplicación no reciba respuesta. En pantalla, una solicitud que nunca llegó y una respuesta perdida tras guardar se ven igual.",
    verify:"Repetir la acción de inmediato podría aplicarla dos veces. Comprueba primero qué se guardó. Si otras ediciones pueden ocultar el resultado, la aplicación puede guardar un ID único con cada operación para saber cuáles se aplicaron."
  },
  ko: {
    title:"두 건을 저장할 때 한 건만 바뀔 수도 있을까요?",
    swap:"042번과 018번의 날짜를 맞바꿔 볼게요. 하나만 바꾸면 두 날짜가 같아져요. 그래서 앱은 두 문서가 모두 열었을 때와 같은 버전이면 두 날짜를 한꺼번에 바꿔 달라고 요청해요.",
    rule:"두 변경이 모두 반영되거나 하나도 반영되지 않아요. 이 성질을 원자성이라고 해요. Flashlight는 한 번의 Apply 요청으로 받은 변경을 Hitch 트랜잭션 하나로 처리해요.",
    before:"변경 전", after:"결과", current:"둘 다 최신", stale:"하나는 이전 버전",
    success:"두 버전이 모두 일치해서 날짜가 서로 바뀌었어요.",
    rejected:"다른 사람이 018번의 설명을 고쳤어요. 버전이 달라져서 두 날짜 모두 그대로예요.",
    lost:"저장 중에 연결이 끊기면 저장에 실패한 걸까요?",
    possible:"저장은 끝났지만 앱에 응답만 도착하지 않았을 수 있어요. 요청이 도착하지 않은 경우와 저장 후 응답만 사라진 경우는 화면에서 구분할 수 없어요.",
    verify:"바로 같은 작업을 반복하면 두 번 처리될 수 있어요. 먼저 저장된 내용을 확인하세요. 이후 편집 때문에 결과를 구별하기 어렵다면 앱에서 작업마다 고유한 ID를 함께 기록해 어떤 작업이 반영됐는지 확인할 수 있어요."
  },
  "zh-Hans": {
    title:"一起修改两份文档，会只改了一份吗？",
    swap:"试着交换 042 和 018 的日期。只改一个就会让两个日期相同。因此应用要求一起修改，前提是两份文档都和打开时的版本一致。",
    rule:"两项修改要么一起生效，要么都不生效。这种特性叫作原子性。Flashlight 把一次 Apply 请求中的修改交给 Hitch，用一个事务完成。",
    before:"修改前", after:"结果", current:"都是最新版", stale:"有一份是旧版",
    success:"两份文档的版本都符合条件，日期已交换。",
    rejected:"有人修改了 018 的说明。版本不再匹配，两个日期都保持原样。",
    lost:"保存时断网，是不是就没存上？",
    possible:"即使应用没有收到回复，数据也可能已经保存了。请求没有送到，或保存后回复丢失，在屏幕上看起来是一样的。",
    verify:"立刻重复操作可能导致处理两次。先检查保存的内容。如果后续修改可能掩盖结果，应用可以在每次操作时一起保存唯一的操作 ID，方便确认哪些操作已经生效。"
  },
  "zh-Hant": {
    title:"一起修改兩份文件，會只改了一份嗎？",
    swap:"試著交換 042 和 018 的日期。只改一個就會讓兩個日期相同。因此應用程式要求一起修改，前提是兩份文件都和開啟時的版本一致。",
    rule:"兩項修改要嘛一起生效，要嘛都不生效。這種特性稱為原子性。Flashlight 把一次 Apply 請求中的修改交給 Hitch，用一筆交易完成。",
    before:"修改前", after:"結果", current:"都是最新版", stale:"有一份是舊版",
    success:"兩份文件的版本都符合條件，日期已交換。",
    rejected:"有人修改了 018 的說明。版本不再相符，兩個日期都維持原樣。",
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
    <thead><tr><th scope="col">ID</th><th scope="col">${c.before}</th><th scope="col">${c.after}</th></tr></thead>
    <tbody>${rows.map((row,i)=>`<tr>
      <th scope="row">${row.id}</th>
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
