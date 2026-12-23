const assert=require('node:assert/strict');
const fs=require('node:fs');
const vm=require('node:vm');
const {test}=require('node:test');
test('Plan and Auto are selectable buttons and switching modes only emits a change',()=>{
 const create=()=>({
  value:'',dataset:{},attrs:{},handlers:{},textContent:'',
  setAttribute(key,value){this.attrs[key]=value;},
  addEventListener(key,fn){this.handlers[key]=fn;},
  dispatchEvent(event){this.handlers[event.type]?.();},focus(){this.focused=true;}
 });
 const root=create(),select=create(),summary=create(),plan=create(),auto=create();
 select.value='plan';plan.dataset.mode='plan';auto.dataset.mode='auto';
 root.querySelectorAll=()=>[plan,auto];
 const window={drydockWorkflow:{runAutoWorkflow(){assert.fail('clicking a mode must not start Auto');}}};
 const nodes={'workflow-mode':select,'workflow-mode-picker':root,'workflow-mode-summary':summary};
 vm.runInNewContext(fs.readFileSync('cmd/drydock/web/workflow-mode.js','utf8'),{document:{getElementById:id=>nodes[id]},window,Event});
 assert.equal(plan.attrs['aria-pressed'],'true');
 auto.handlers.click();
 assert.equal(select.value,'auto');
 assert.equal(auto.attrs['aria-pressed'],'true');assert.equal(plan.attrs['aria-pressed'],'false');
 assert.match(summary.textContent,/local drafts only/);
 window.focusDrydockMode();assert.equal(auto.focused,true);
 plan.handlers.click();assert.equal(select.value,'plan');assert.equal(plan.attrs['aria-pressed'],'true');
});
