'use strict';
const run = document.getElementById('run');
const status = document.getElementById('status');
const summary = document.getElementById('summary');
const list = document.getElementById('stages');
const detail = document.getElementById('detail');
const names = {
 failed: ['Initial fixture check', 'FAILED', 'failed'],
 repair_proposed: ['Database host correction', 'PROPOSED', 'pending'],
 verified: ['Independent recheck', 'PASSED', 'passed']
};
const add = (tag, text, parent, className = '') => {
 const item = document.createElement(tag);
 item.className = className;
 item.textContent = text;
 parent.append(item);
 return item;
};
function inspect(stage, button) {
 for (const other of list.querySelectorAll('button')) other.setAttribute('aria-pressed', String(other === button));
 detail.replaceChildren();
 const [title, label, color] = names[stage.stage];
 add('strong', title, detail);
 add('p', label, detail, color);
 const obs = stage.latestObservation;
 add('p', obs.detail || 'The correction is proposed. It does not count as a pass until checked.', detail);
 if (obs.check) add('code', obs.check, detail);
 add('p', 'Fixture revision · ' + stage.revision.slice(0, 12), detail, 'muted');
}
function show(result) {
  list.replaceChildren();
  let first;
  for (const stage of result.stages) {
   const [title, label, color] = names[stage.stage];
   const button = add('button', '', add('li', '', list), 'stage');
   button.type = 'button';
   add('span', title, button);
   add('span', label, button, 'pill ' + color);
   button.addEventListener('click', () => inspect(stage, button));
   first ||= button;
  }
  first.click();
  const last = result.stages.at(-1);
  status.textContent = last.stage === 'verified' && last.latestObservation.passed ? 'Verified' : 'Not verified';
  summary.textContent = 'Static result only; no live service ran';
}
const saved = document.getElementById('saved');
async function refreshHistory() {
 try {
  const response = await fetch('/api/runs', {cache:'no-store'});
  if (!response.ok) throw Error('History unavailable');
  const rows = await response.json();
  saved.replaceChildren();
  if (!rows.length) add('li','No saved runs yet.',saved,'muted');
  for (const row of rows) {
   const b = add('button', 'Parcel · ' + new Date(row.createdAt).toLocaleString(), add('li','',saved),'stage');
   b.type='button';
   b.addEventListener('click', () => show(row.result));
  }
 } catch (_) { saved.textContent = 'Saved runs are unavailable.'; }
}
refreshHistory();
run.addEventListener('click', async () => {
 run.disabled = true;
 status.textContent = 'Checking…';
 summary.textContent = 'Running the offline fixture';
 try {
  const response = await fetch('/api/runs', {method:'POST',headers:{'Content-Type':'application/json'},body:'{}'});
  if (!response.ok) throw Error('Cannot read results');
  const {result} = await response.json();
  if (result.mode !== 'offline-static-fixture' || !Array.isArray(result.stages) ||
      result.stages.length !== 3 || result.stages.some(s => !Object.hasOwn(names, s.stage))) throw Error('Unexpected results');
  show(result);
  await refreshHistory();
 } catch (_) {
  status.textContent = 'Unavailable';
  summary.textContent = 'Could not complete the local fixture check';
  list.replaceChildren();
  add('li', 'No result available. Try again when the local server is running.', list, 'muted');
  detail.textContent = 'No evidence is available for this attempt.';
 } finally {
  run.disabled = false;
 }
});
