'use strict';
const pageTheme = document.documentElement;
const themes = ['light', 'dark'];
let chosenTheme = 'light';
try {
 if(/^project-[0-9]{1,16}$/.test(localStorage.getItem('drydock.saved-archive.v1')||''))
  pageTheme.dataset.restoringSource='true';
 const previous = localStorage.getItem('drydock.appearance');
 if (themes.includes(previous)) chosenTheme = previous;
} catch (_) {}
function showTheme(value) {
 pageTheme.dataset.theme = value;
 document.querySelectorAll('[data-drydock-theme]').forEach(control => {
  control.setAttribute('aria-pressed', String(control.dataset.drydockTheme === value));
 });
}
showTheme(chosenTheme);
document.addEventListener('DOMContentLoaded',()=>{
 showTheme(chosenTheme);
 document.querySelectorAll('[data-drydock-theme]').forEach(control => {
 control.addEventListener('click', () => {
  const value = control.dataset.drydockTheme;
  if (!themes.includes(value)) return;
  showTheme(value);
  try { localStorage.setItem('drydock.appearance',value); } catch (_) {}
 });
});
});
