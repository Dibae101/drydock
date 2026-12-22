'use strict';
(async()=>{
 const status=document.getElementById('status'),screen=document.getElementById('screen'),api=window.manualTerminal;
 try{
  const term=new Terminal({cursorBlink:true,screenReaderMode:true,scrollback:1800,fontSize:14,
   theme:{background:'#ffffff',foreground:'#172131',cursor:'#355694',selectionBackground:'#d9e5ff'}});
  const fit=new FitAddon.FitAddon();
  term.loadAddon(fit);term.open(screen);fit.fit();
  const input=screen.querySelector('textarea');
  input?.setAttribute('aria-label','Local Terminal input');
  function applyTheme(value){
   const dark=value==='dark';document.documentElement.dataset.theme=dark?'dark':'light';
   term.options.theme=dark?{background:'#121212',foreground:'#ededed',cursor:'#a5bdff',selectionBackground:'#374a6f'}:
    {background:'#ffffff',foreground:'#172131',cursor:'#355694',selectionBackground:'#d9e5ff'};
  }
  let running=false;
  api.onTheme(applyTheme);
  api.onOutput(data=>term.write(data,()=>api.consumed(data.length)));
  api.onExit(code=>{
   running=false;term.options.disableStdin=true;
   status.textContent='Shell exited ('+code+'). Use End shell to return to the Terminal checks.';
  });
  term.onData(data=>{if(running)for(let i=0;i<data.length;i+=8192)api.write(data.slice(i,i+8192));});
  let scheduled=false;
  new ResizeObserver(()=>{
   if(scheduled)return;
   scheduled=true;
   requestAnimationFrame(()=>{scheduled=false;fit.fit();if(running)api.resize(term.cols,term.rows);});
  }).observe(screen);
  const started=await api.start(term.cols,term.rows);
  running=!!started?.running;
  if(running){
   applyTheme(started.theme);
   if(started.remote){
    document.getElementById('terminal-heading').textContent='SSH · '+started.label;
    document.getElementById('terminal-description').textContent='Commands run on the server after SSH signs in. Input and output stay out of Chat.';
   }
  }
  status.textContent=running?(started.remote?'Private SSH shell':'Private local shell')+' · use End shell or type exit to end':'The shell could not start.';
  if(running)term.focus();else term.options.disableStdin=true;
 }catch{status.textContent='The local terminal could not load.';}
})();
