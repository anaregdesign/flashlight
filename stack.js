// Isometric projection of the three layers. Kept as vectors so the labels stay sharp.
const names = ["Flashlight", "Hitch", "Tarp"];
const tones = ["#49ebff", "#ae84ff", "#ff579d"];
const marks = [
  '<path d="M-21-30H6L22-14V26Q22 30 18 30H-18Q-22 30-22 26V-26Q-22-30-18-30M6-30V-14H22M-10 0H10M-10 12H5"/>',
  '<path d="M0-13V0M-23 13V4Q-23 0-19 0H19Q23 0 23 4V13"/><rect x="-10" y="-30" width="20" height="17" rx="4"/><rect x="-33" y="13" width="20" height="17" rx="4"/><rect x="13" y="13" width="20" height="17" rx="4"/>',
  '<ellipse cy="-20" rx="26" ry="10"/><path d="M-26-20V20A26 10 0 0 0 26 20V-20M-26-1A26 10 0 0 0 26-1"/>'
];
function mark(i) {
  return `<g fill="none" stroke="currentColor" stroke-width="5" stroke-linecap="round" stroke-linejoin="round">${marks[i]}</g>`;
}
function icon(i) {
  return `<svg viewBox="-38 -38 76 76" aria-hidden="true">${mark(i)}</svg>`;
}
function noise(seed) {
  return () => ((seed = Math.imul(1664525,seed) + 1013904223 >>> 0) / 4294967296);
}
function glass(i) {
  const col=tones[i], dark=["#0049c4","#4d0ada","#b0075c"][i],
        base=["#032043","#1d0c42","#360922"][i], edge=["#dfffff","#f7e3ff","#ffe6f6"][i];
  const rand=noise(i+100);
  const diamond="M-200-13L-31-88Q0-102 31-88L200-13Q229 0 200 13L31 88Q0 102-31 88L-200 13Q-229 0-200-13Z";
  const front="M-214.5 0Q-214.5 6.5-200 13L-31 88Q0 102 31 88L200 13Q214.5 6.5 214.5 0";
  const side=front+"V24Q214.5 30.5 200 37L31 112Q0 126-31 112L-200 37Q-214.5 30.5-214.5 24Z";
  const rects = Array.from({length:54},(_,k)=>{
    const x=12+rand()*182,y=13+x*.444+rand()*12;
    return `<path d="M${x} ${y}v${rand()*5+1}" opacity="${rand()*.82}"/>`;
  }).join("");
  let etch='';
  for(let n=0;n<18;n++) {
    const x=64+rand()*95, y=(1-x/190)*(rand()-.5)*140;
    const s=n%2 ? -1:1;
    etch+=`<path d="M${x} ${y}l${(-x+52)*.43} ${s*7}h-16" opacity=".4"/><circle cx="${x}" cy="${y}" r="${rand()+.3}" fill="${edge}"/>`;
  }
  const stops = (arr)=>arr.map(([at,c,a])=>`<stop offset="${at}%" stop-color="${c}" stop-opacity="${a??1}"/>`).join("");
  return `<defs>
    <path id="d${i}" d="${diamond}"/>
    <path id="f${i}" d="${front}"/>
    <linearGradient id="glass${i}" x1="0" x2=".9" y1="0" y2="1">
      ${stops([[0,col],[13,dark],[29,base],[50,base],[77,dark],[96,col]])}
    </linearGradient>
    <linearGradient id="body${i}">
      ${stops([[0,edge],[1,col],[3,dark],[11,base],[31,dark],[43,col,.86],[49,edge],[51,col],[57,dark],[72,base],[90,dark],[97,col],[99,edge],[100,col]])}
    </linearGradient>
    <linearGradient id="rim${i}">
      ${stops([[0,"white"],[5,col],[25,edge],[32,col],[49,"#fff"],[57,col],[76,col],[93,"white"],[100,col]])}
    </linearGradient>
    <radialGradient id="halo${i}">${stops([[0,col,.56],[47,dark,.37],[80,dark,.09],[100,col,0]])}</radialGradient>
    <radialGradient id="center${i}">${stops([[0,col,.62],[60,dark,.22],[100,col,0]])}</radialGradient>
    <linearGradient id="shine${i}" x1="0" x2="1" y1=".62" y2=".28">
      ${stops([[0,col,.35],[25,col,0],[45,edge,.1],[46,col,.03],[70,col,.02],[90,edge,.22],[100,col,.07]])}
    </linearGradient>
  </defs>
  <ellipse cy="34" rx="340" ry="166" fill="url(#halo${i})"/>
  <use href="#d${i}" y="36" fill="none" stroke="${col}" opacity=".42" transform="scale(.94 .98)" stroke-dasharray="2 7"/>
  <g fill="none" stroke="${col}" stroke-width="7" filter="url(#haze)" opacity=".86"><use href="#d${i}"/><use href="#f${i}" y="25"/></g>
  <path d="${side}" fill="url(#body${i})" stroke="${col}" stroke-width="1.2"/>
  <path d="${side}" fill="${base}" opacity=".32"/>
  <g fill="none" stroke="url(#rim${i})">
    <use href="#f${i}" y="24" stroke-width="2"/>
    <use href="#f${i}" y="21" stroke-width="1" opacity=".75"/>
    <use href="#f${i}" y="17" stroke-width="4" opacity=".2"/>
    <use href="#f${i}" y="5" stroke-width="1.5" opacity=".8"/>
    <use href="#f${i}" y="10" opacity=".38"/>
  </g>
  <g stroke="${edge}" stroke-width=".8" opacity=".7" transform="translate(0,90) scale(1,-1) translate(0,-19)">${rects}</g>
  <use href="#d${i}" fill="url(#glass${i})"/>
  <use href="#d${i}" fill="url(#shine${i})"/>
  <use href="#d${i}" fill="url(#center${i})"/>
  <g fill="none" stroke="${col}">
    <use href="#d${i}" stroke-width="2.5" opacity=".55" transform="scale(.975 .94)"/>
    <use href="#d${i}" opacity=".56" transform="scale(.92 .88)"/>
    <use href="#d${i}" opacity=".72" stroke-width="2.8" transform="scale(.84 .79)" stroke-dasharray="1 7"/>
    <use href="#d${i}" opacity=".55" transform="scale(.76 .71)"/>
    <g opacity=".6" stroke-width=".8">${etch}<g transform="scale(-1 -1)">${etch}</g></g>
    <use href="#d${i}" stroke-width="5" opacity=".72" filter="url(#soft)"/>
    <use href="#d${i}" stroke="url(#rim${i})" stroke-width="2.2"/>
    <use href="#d${i}" class="glint" stroke="#fff" stroke-width="2.8" stroke-dasharray="54 833" pathLength="887"/>
  </g>
  <g color="${col}" filter="url(#haze)">${mark(i)}</g>
  <g color="${col}" filter="url(#soft)">${mark(i)}</g>
  <g color="#fff">${mark(i)}</g>
  <g fill="#fff" class="sparkle">
    ${[[-196,-15],[142,39],[20,93]].map(([x,y])=>`<g transform="translate(${x},${y})">
      <circle r="8" fill="${col}" filter="url(#soft)"/><path d="M-13 0Q0-1-1-11Q1 0 15 0Q0 1 0 10Q-1 0-13 0Z"/></g>`).join("")}
  </g>`;
}
function drawStack(t) {
  const rand=noise(789);
  let axis="";
  for(let k=0;k<110;k++){
    const x=rand()*356-178, y=rand()*415+96;
    axis+=`<path d="M${x} ${y}v${2+rand()*50}" opacity="${.06+rand()*.2}"/>`;
  }
  const plates=[2,1,0].map(i=>{
    const c=tones[i], name=names[i];
    return `<g transform="translate(281 ${138+i*170})" class="layer l${i}">
    <g class="float">${glass(i)}</g>
    <a href="${link({},"role-"+name.toLowerCase())}" aria-label="${name} · ${t.layers[i]}">
      <path d="M139 -19h34l34 -29h37" stroke="${c}" fill="none" stroke-width="1.2"/>
      <circle cx="139" cy="-19" r="10" stroke="${c}" stroke-opacity=".52" fill="${c}" fill-opacity=".12"/>
      <circle cx="139" cy="-19" r="4" fill="white" stroke="${c}" stroke-width="2"/>
      <rect x="225" y="-81" width="178" height="75" fill="transparent"/>
      <text x="255" y="-41" fill="${c}" font-size="24" font-weight="700" letter-spacing="-.5">${name}</text>
      <text x="256" y="-16" fill="#d2d3e8" font-size="16" font-weight="500">${t.layers[i]}</text>
    </a>
    </g>`;
  }).join("");
  return `<svg viewBox="0 0 690 640" xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" class="stack">
    <defs>
      <filter id="soft" x="-50%" y="-50%" width="200%" height="200%"><feGaussianBlur stdDeviation="3"/></filter>
      <filter id="haze" x="-90%" y="-90%" width="280%" height="280%"><feGaussianBlur stdDeviation="9"/></filter>
      <linearGradient id="shaft" x1="0" x2="0" y1="0" y2="1"><stop stop-color="${tones[0]}"/><stop offset=".5" stop-color="${tones[1]}"/><stop offset="1" stop-color="${tones[2]}"/></linearGradient>
    </defs>
    <g transform="translate(281 0)" fill="none">
      <path d="M-196 150V488M196 150V488M0 68V584M118 142V525M-118 154V525" stroke="url(#shaft)" stroke-dasharray="3 6" opacity=".8" class="flow"/>
      <g stroke="#beaaff">${axis}</g>
      <path d="M-9 568l9 4 9-4m-181-18 152 66q20 8 40 0l152-66" opacity=".6" stroke="#ff55be" stroke-dasharray="1 5"/>
    </g>${plates}
  </svg>`.replaceAll('<use href=', '<use xlink:href=');
}
