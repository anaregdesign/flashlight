// The conceptual view keeps the application, API and embedded library in context.
// Expand the deployment in the next chapter to see the actual replica counts.
function productMap(copy) {
  const [blue, violet, pink] = tones;
  const wire = (d,color) => `<path d="${d}" fill="none" stroke="${color}" opacity=".65" stroke-width="2"/>
    <path class="packet" d="${d}" stroke="${color}" stroke-width="4" stroke-linecap="round" fill="none" pathLength="100" stroke-dasharray="12 88"/>`;
  const store = x => `<g transform="translate(${x} 395)">
    <rect x="-82" y="7" width="164" height="150" rx="19" fill="#2b1656" stroke="#66489a"/>
    <rect x="-82" width="164" height="150" rx="19" fill="url(#store)" stroke="#ab88ff" stroke-width="1.5"/>
    <g class="part-hitch">
      <text y="35" fill="#e8dbff" font-size="23">Hitch Store</text>
      <path d="M-65 51H65" stroke="#ad8dff" opacity=".45"/>
    </g>
    <g class="part-tarp">
      <g stroke="${pink}" stroke-width="2" fill="url(#platter)">
        <path d="M-35 74V103a35 10 0 0 0 70 0V74Z"/>
        <path d="M-35 89a35 10 0 0 0 70 0"/>
        <ellipse cy="74" rx="35" ry="10" fill="#841958"/>
        <ellipse cy="74" rx="23" ry="6" fill="#c63581" stroke="none"/>
        <ellipse cy="74" rx="9" ry="3" fill="#ffe2f3" stroke="none"/>
        <path d="M-23 100h3m5 1h3" stroke="#fff" stroke-linecap="round"/>
      </g>
      <text y="137" fill="#ffabd4" font-size="22">Tarp</text>
    </g>
  </g>`;
  return `<svg viewBox="0 0 620 576" class="network concept" role="img" aria-label="${copy.diagram}" text-anchor="middle" font-weight="650">
    <defs>
      <linearGradient id="front" x2=".7" y2="1"><stop stop-color="#145376"/><stop offset=".58" stop-color="#101d42"/><stop offset="1" stop-color="#123556"/></linearGradient>
      <linearGradient id="store" x2=".5" y2="1"><stop stop-color="#492889"/><stop offset=".5" stop-color="#211646"/><stop offset="1" stop-color="#170e35"/></linearGradient>
      <linearGradient id="platter"><stop stop-color="#ff62aa"/><stop offset=".14" stop-color="#af205f"/><stop offset=".45" stop-color="#3d0e3f"/><stop offset=".82" stop-color="#b12772"/><stop offset="1" stop-color="#fa8bea"/></linearGradient>
    </defs>
    <g class="part-app">
      <g transform="translate(116 12)">
        <rect width="388" height="130" rx="20" fill="#181c3d" stroke="#7685c9" stroke-width="1.8"/>
        <rect x="18" y="17" width="89" height="95" rx="12" fill="#232958" stroke="#49549d"/>
        <g fill="none" stroke="#bbd1ff" stroke-linecap="round" stroke-linejoin="round" stroke-width="4">
          <path d="M18 40H107" stroke="#6b75b0" stroke-width="2"/>
          <path d="M29 29h.5m8 0h.5m8 0h.5"/>
          <path d="M48 65L37 76 48 87M77 65l11 11-11 11M68 58L57 94"/>
        </g>
        <text x="245" y="56" font-size="25" fill="#edf3ff">${t.app}</text>
        <text x="245" y="92" fill="#c2ceea" font-size="21" font-family="ui-monospace,monospace" font-weight="500">items / 042</text>
      </g>
      ${wire("M310 142V207",blue)}
      <path d="M302 196l8 11 8-11" stroke="${blue}" stroke-width="2.5" fill="none"/>
    </g>
    <g class="part-doc">
      <rect x="131" y="225" width="358" height="84" rx="21" fill="#143b5a" stroke="#2183b1"/>
      <rect x="131" y="217" width="358" height="84" rx="21" fill="url(#front)" stroke="${blue}" stroke-width="2.3"/>
      <g transform="translate(202 259) scale(.69)" color="${blue}">${mark(0)}</g>
      <text x="341" y="271" font-size="37" fill="#8af6ff" letter-spacing="-1.4">Flashlight</text>
    </g>
    <g class="part-hitch">
      ${wire("M310 310V384",violet)}
      ${wire("M310 310V330Q310 349 291 349H133Q111 349 111 371V384",violet)}
      ${wire("M310 310V330Q310 349 329 349H487Q509 349 509 371V384",violet)}
      <path d="M103 375l8 10 8-10M302 375l8 10 8-10M501 375l8 10 8-10" stroke="#d0bbff" stroke-width="2.5" fill="none"/>
    </g>
    ${[111,310,509].map(store).join("")}
  </svg>`;
}
