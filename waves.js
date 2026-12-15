// Silk-like strands follow the same moving spine. Only paint the visible hero.
(() => {
  const canvas=document.querySelector("canvas"), ctx=canvas.getContext("2d");
  if(!ctx || canvas.closest('.intro').hidden) return;
  const random=noise(458);
  const stars=Array.from({length:180},()=>[random(),random(),random()*1.2+.35,random()*6.28]);
  let w=0,h=0,frame=0,t=0,last=0,near=true,gradient;
  const still=()=>document.documentElement.classList.contains("still");
  const tau=2*Math.PI;
  function draw() {
    ctx.clearRect(0,0,w,h);
    ctx.fillStyle="#bee6ff";
    for(const [x,y,r,a] of stars) {
      ctx.globalAlpha=.38+.26*Math.sin(t*1.6+a);
      ctx.beginPath();
      ctx.arc(w*x,h*y,r,0,tau);
      ctx.fill();
    }
    ctx.globalCompositeOperation="lighter";
    const narrow=w<850;
    const y0=h*(narrow?.79:.8), amp=Math.min(h*.14,w*.1);
    const step=Math.max(w/160,5);
    ctx.strokeStyle=gradient;
    for(let i=0;i<43;i++) {
      ctx.beginPath();
      const u=i/42;
      for(let x=-1;x<=w+step;x+=step){
        const p=x/w;
        const wave=.54*Math.cos(t*.64+5.1*p+u*3.1)+.51*Math.sin(9.5*p-2.3*u+t*.43);
        const bend=.37*Math.sin(15*p+u*4.6+t*.82);
        const v=narrow?.29*Math.sin(p*4):.66-1.6*p+.54*Math.sin(p*6.15-.9);
        const y=y0+amp*(v+wave+bend+1.32*(u-.5));
        ctx.lineTo(x,y);
      }
      ctx.globalAlpha=.17+.34*Math.pow(Math.cos(3.14*u),4);
      ctx.lineWidth=i%14===0?1.6:.74;
      ctx.stroke();
    }
    ctx.globalAlpha=1;
    ctx.globalCompositeOperation="source-over";
  }
  function size(){
    const dpr=Math.min(2,window.devicePixelRatio||1);
    w=canvas.clientWidth;
    h=canvas.clientHeight;
    canvas.width=w*dpr;
    canvas.height=h*dpr;
    ctx.setTransform(dpr,0,0,dpr,0,0);
    gradient=ctx.createLinearGradient(0,0,w,0);
    ["#009dff","#473aff","#ad48ff","#653dff","#f6259c"].forEach((c,i)=>gradient.addColorStop(i/4,c));
    draw();
  }
  function animate(now) {
    if(now-last>=1000/32) {
      t+=Math.min(now-last,75)/1000;
      last=now;
      draw();
    }
    frame=requestAnimationFrame(animate);
  }
  function sync() {
    cancelAnimationFrame(frame);
    if(near&&!document.hidden&&!still()) frame=requestAnimationFrame(animate);
  }
  size();
  new ResizeObserver(size).observe(canvas);
  new IntersectionObserver(([entry])=>{near=entry.isIntersecting;sync();}).observe(canvas);
  window.addEventListener("motionchange",sync);
  document.addEventListener("visibilitychange",sync);
})();
