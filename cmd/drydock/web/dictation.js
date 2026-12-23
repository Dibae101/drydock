'use strict';
{
 const mic=document.getElementById('voice-input');
 const notice=document.getElementById('voice-status');
 const download=document.getElementById('voice-download');
 const input=document.getElementById('target-prompt');
 const engines=[window.SpeechRecognition,window.webkitSpeechRecognition].filter(Boolean);
 const Speech=engines.find(e=>'processLocally' in e.prototype&&typeof e.available==='function');
 const options={langs:['en-US'],processLocally:true};
 const mac=/Mac/.test(navigator.platform||'')&&!('ontouchend' in document);
 const fallback=mac?'Click the message box and use your Mac’s Dictation shortcut (System Settings → Keyboard → Dictation).':'Use your device’s keyboard dictation in the message box, or type instead.';
 const defaultNotice=notice.textContent;
 let active=null,busy=false,noticeTimer=null;
 function say(msg,{keep=false}={}){
  if(noticeTimer!==null)clearTimeout(noticeTimer);
  noticeTimer=null;
  notice.textContent=msg;
  if(!keep)noticeTimer=setTimeout(()=>{noticeTimer=null;notice.textContent=defaultNotice;},2500);
 }
 function setListening(listening){
  const label=listening?'Stop dictation':'Dictate on this device';
  mic.setAttribute('data-listening',String(listening));
  mic.setAttribute('aria-label',label);
  mic.title=label;
 }
 function updateBusy(value){busy=value;mic.disabled=value;download.disabled=value;}
 mic.addEventListener('click',async()=>{
  if(busy)return;
  if(active){try{active.stop();}catch(_){}return;}
  download.hidden=true;
  if(!Speech){say('This browser doesn’t support on-device dictation. '+fallback);return;}
  updateBusy(true);
  try{
   const state=await Speech.available(options);
   if(state==='downloadable'){
    if(typeof Speech.install==='function'){
     say('English dictation needs a one-time browser download. Your microphone stays off during setup.',{keep:true});
     download.hidden=false;
    }else say('The browser can’t download the English dictation pack here. '+fallback);
    return;
   }
   if(state==='downloading'){
    say('Your browser is downloading the English dictation pack. Try Mic again when it finishes.');return;
   }
   if(state!=='available'){
    say('This browser can’t use offline English dictation here. '+fallback);return;
   }
   const rec=new Speech();let received=false,failed=false;
   rec.lang='en-US';rec.processLocally=true;rec.interimResults=false;rec.continuous=false;
   if(rec.processLocally!==true){say('On-device processing couldn’t be verified. '+fallback);return;}
   rec.onresult=event=>{
    const transcript=event.results?.[0]?.[0]?.transcript?.trim();
    if(!transcript)return;
    const join=input.value&& !/\s$/.test(input.value)?' ':'';
    input.value=(input.value+join+transcript).slice(0,input.maxLength);
    received=true;input.focus();say('Draft ready. Review it, then press Send.');
   };
   rec.onend=()=>{
    if(active===rec){active=null;setListening(false);}
    if(!received&&!failed)say('Dictation stopped without text. Click Mic to try again.');
   };
   rec.onerror=event=>{
    failed=true;
    if(event.error==='not-allowed'||event.error==='service-not-allowed')say('The browser blocked microphone or offline speech access. Check the site’s microphone permission. '+fallback);
    else if(event.error==='audio-capture')say('No usable microphone was found. Check your Mac’s input device or system permissions. '+fallback);
    else if(event.error==='no-speech')say('No speech was detected. Click Mic to try again.');
    else say('On-device dictation couldn’t start. '+fallback);
   };
   rec.start();active=rec;setListening(true);
   say('Listening on this device only…',{keep:true});
  }catch(_){say('This page couldn’t check or start on-device dictation. '+fallback);}
  finally{updateBusy(false);}
 });
 download.addEventListener('click',async()=>{
  if(busy||download.hidden||typeof Speech?.install!=='function')return;
  updateBusy(true);say('Downloading the English dictation pack. The microphone is off.',{keep:true});
  try{
   const installed=await Speech.install(options);
   if(!installed){say('The browser couldn’t install the language pack. '+fallback);return;}
   download.hidden=true;say('English dictation is installed. Click Mic to start.');
  }catch(_){say('The browser blocked the language-pack download. '+fallback);}
  finally{updateBusy(false);}
 });
}
