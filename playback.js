"use strict";

// Play a diagram only while the part that changes is on screen. A visitor
// taking control keeps their chosen state until they leave the example.
function observeExamples() {
  const scenes=new Map();
  const events=new AbortController();
  const options={signal:events.signal};
  function sync(scene) {
    clearTimeout(scene.timer);
    const running=scene.visible && !paused && !document.hidden && !scene.manual
      && !scene.root.contains(document.activeElement);
    scene.root.querySelectorAll('[role="status"], #steps').forEach(node=>{
      node.setAttribute("aria-live",running?"off":"polite");
    });
    if(!running) return;
    scene.timer=setTimeout(()=>{
      scene.next();
      sync(scene);
    },scene.delay);
  }
  const observer=new IntersectionObserver(entries=>{
    if(events.signal.aborted) return;
    for(const entry of entries) {
      const scene=scenes.get(entry.target);
      scene.visible=entry.isIntersecting && entry.intersectionRatio>=.25;
      if(!entry.isIntersecting) scene.manual=false;
      sync(scene);
    }
  },{threshold:[0,.25]});

  function watch(selector,next,delay=4400,controls=selector) {
    const target=$(selector), root=$(controls);
    const scene={root,next,delay,visible:false,manual:false};
    scenes.set(target,scene);
    function takeControl(event) {
      if(!event.target.closest("button, a, summary")) return;
      scene.manual=true;
      sync(scene);
    }
    // Stop before the click, so an automatic update cannot replace a
    // control between pointer down and pointer up or while it has focus.
    for(const type of ["pointerdown","focusin","click"]) {
      root.addEventListener(type,takeControl,options);
    }
    root.addEventListener("focusout",()=>sync(scene),options);
    observer.observe(target);
  }

  if($("#reading")) {
    const steps=[...document.querySelectorAll(".sequence li")];
    let currentStep=0;
    watch(".sequence",()=>{
      currentStep=(currentStep+1)%steps.length;
      steps.forEach((el,i)=>el.classList.toggle("highlight",i===currentStep));
    },3000);
    if(!paused) steps[0].classList.add("highlight");
  } else {
    watch(".art",()=>showTrace((state.step+1)%3),3200);
    watch("#scale-demo",()=>showScale(serverCount%3+1),4400,"#scale");
    watch("#architecture-demo",()=>showRoute(state.layers?0:state.read?2:1),7000,"#architecture");
    const actions=["initial",...Object.keys(documentOperations)];
    watch(".doc-preview",()=>showDocument(actions[(actions.indexOf(documentExample.scene)+1)%actions.length]),4200,"#document-demo");
    watch("#flashlight-demo",()=>showMatches(!indexFiltered),5200,"#flashlight");
    watch("#schema-lists",()=>showCheckout(!schemaCheckedOut),5200,"#schema");
    watch("#atomic .panel",()=>showLoan(!loanConflict));
    watch("#wal .panel",()=>showRecovery(!replayed),5200);
    watch("#pubsub-demo",()=>updateDemo(!state.sent || state.ack.every(Boolean)?"send":state.ack[0]?"ack1":"ack0"),3200);
    watch("#tarp-demo",()=>updateDemo("edit"));
    watch("#hitch-demo",()=>updateDemo(state.stopped===2?"restore":"stop"));
    // Alternate the recoverable single loss and a loss of two blocks.
    let repairNext=true;
    watch("#parity-demo",()=>{
      if(state.restored || state.lost===2) {
        repairNext=!state.restored;
        updateDemo("parityReset");
      } else updateDemo(state.lost===1 && repairNext?"repair":"damage");
    },3800);
  }
  document.addEventListener("visibilitychange",()=>scenes.forEach(sync),options);
  window.addEventListener("motionchange",()=>{
    for(const scene of scenes.values()) {
      if(!paused) scene.manual=false;
      sync(scene);
    }
  },options);
  return ()=>{
    events.abort();
    observer.disconnect();
    for(const scene of scenes.values()) clearTimeout(scene.timer);
  };
}
