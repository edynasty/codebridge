const {test}=require('node:test');
const assert=require('node:assert/strict');
const {readFileSync}=require('node:fs');
const vm=require('node:vm');
const script=readFileSync(`${__dirname}/approvalwidget.html`,'utf8').match(/<script>([\s\S]*?)<\/script>/)[1];
const deferred=()=>{let resolve,reject;const promise=new Promise((a,b)=>{resolve=a;reject=b;});return {promise,resolve,reject};};
const watch=(run='run_A')=>({run_id:run,session_id:'ses_A',project_id:'prj_A',token:'hidden-watch-secret',cursor:5,expires_in_seconds:3600});
const envelope=(w,status='running')=>({mcp_tool_result:{_meta:{'codebridge/runtime_watch':w},structuredContent:{run:{run_id:w.run_id,session_id:w.session_id,project_id:w.project_id,status,terminal:status!=='running'}}}});
function fixture(callTool,overrides={}){
 const ids=['activity','controls','allow','deny','scope','request','result','followup'];
 const elements=Object.fromEntries(ids.map(id=>[id,{disabled:false,hidden:false,textContent:'',value:'once',options:[],replaceChildren(){this.options=[];},appendChild(option){this.options.push(option);}}]));
 const listeners={},timers=new Map();let next=0,now=0;const messages=[],states=[];
 const document={visibilityState:'visible',getElementById:id=>elements[id],createElement:()=>({value:'',textContent:''})};
 const host={toolResponseMetadata:envelope(watch()),callTool,sendFollowUpMessage:async m=>messages.push(m),setWidgetState:async s=>{states.push(s);host.widgetState=s;},...overrides};
 const window={openai:host,addEventListener:(n,f)=>listeners[n]=f};
 vm.runInNewContext(script,{window,document,Date:{now:()=>now},setTimeout:f=>{timers.set(++next,f);return next;},clearTimeout:id=>timers.delete(id)});
 return {host,elements,document,messages,states,update:()=>listeners['openai:set_globals'](),hide:()=>{document.visibilityState='hidden';listeners.visibilitychange();},show:()=>{document.visibilityState='visible';listeners.visibilitychange();},pagehide:()=>listeners.pagehide({persisted:true}),pageshow:()=>listeners.pageshow({persisted:true}),expire:()=>{now=3600001;},async tick(){const f=timers.values().next().value;timers.clear();if(f)await f();},pending:()=>timers.size};
}
const batch=(run='run_A',kind='run.completed',pos=6)=>({structuredContent:{cursor:pos,events:[{pos,run_id:run,kind}]}});
test('terminal wake sends only one metadata-only follow-up and never calls a capability',async()=>{
 const calls=[];const f=fixture(async(n,a)=>{calls.push([n,a]);return batch();});
 await f.tick();f.update();await f.tick();
 assert.deepEqual(calls.map(c=>c[0]),['events_wait']);assert.equal(f.messages.length,1);assert.match(f.messages[0].prompt,/run_A.*completed/);
 assert.equal(f.messages[0].scrollToBottom,false);
 assert.ok(!JSON.stringify([f.messages,f.states,Object.values(f.elements).map(e=>e.textContent)]).includes('hidden-watch-secret'));
 assert.equal(f.pending(),0);assert.equal(f.elements.controls.hidden,true);
});
test('other Run completion does not trigger Follow-up and cursor advances',async()=>{
 const cursors=[];const f=fixture(async(_,a)=>{cursors.push(a.cursor);return cursors.length===1?batch('run_B'):batch('run_A','run.failed',7);});
 await f.tick();assert.equal(f.messages.length,0);await f.tick();assert.deepEqual(cursors,[5,6]);assert.equal(f.messages.length,1);assert.match(f.messages[0].prompt,/failed/);
});
test('host loss or refusal stops without repeat or false success',async()=>{
 for(const reply of [{isError:true,structuredContent:{}},{structuredContent:{cursor:4,events:[]}},{structuredContent:{cursor:7,events:[{pos:7},{pos:6}]}}]){
  const f=fixture(async()=>reply);await f.tick();assert.equal(f.messages.length,0);assert.equal(f.pending(),0);assert.match(f.elements.followup.textContent,/stopped or was refused/);
 }
 const f=fixture(async()=>batch(),{sendFollowUpMessage:async()=>{throw Error('reply lost');}});await f.tick();f.update();await f.tick();assert.match(f.elements.followup.textContent,/unconfirmed|already attempted/);assert.equal(f.pending(),0);
});
test('visibility expiry and stale replies cannot trigger a new Run follow-up',async()=>{
 const wait=deferred();const f=fixture(()=>wait.promise);const pending=f.tick();
 f.host.toolResponseMetadata=envelope(watch('run_B'));f.update();wait.resolve(batch());await pending;assert.equal(f.messages.length,0);
 f.hide();assert.equal(f.pending(),0);f.show();f.expire();await f.tick();assert.equal(f.messages.length,0);assert.match(f.elements.followup.textContent,/expired/);
});
test('already terminal result follows up without polling; persisted attempt prevents duplicates',async()=>{
 const f=fixture(()=>{throw Error('must not poll');});f.host.toolResponseMetadata=envelope(watch(),'completed');f.update();await new Promise(resolve=>setImmediate(resolve));assert.equal(f.messages.length,1);
 const prior={codebridge_followup:{run_id:'run_A',status:'completed',attempted:true}};
 const g=fixture(async()=>batch(),{widgetState:prior});await g.tick();assert.equal(g.messages.length,0);assert.match(g.elements.followup.textContent,/already attempted/);
});
test('failed retention and unavailable sender never claim delivery',async()=>{
 const f=fixture(async()=>batch(),{setWidgetState:async()=>{throw Error('storage full');}});await f.tick();assert.equal(f.messages.length,0);assert.match(f.elements.followup.textContent,/No message was submitted/);
 const g=fixture(async()=>batch(),{sendFollowUpMessage:undefined});await g.tick();assert.equal(g.messages.length,0);assert.match(g.elements.followup.textContent,/cannot send/);
});
test('terminal replies while hidden wait for visible restoration before any follow-up',async()=>{
 const wait=deferred();const f=fixture(()=>wait.promise);const pending=f.tick();f.hide();wait.resolve(batch());await pending;
 assert.equal(f.messages.length,0);assert.equal(f.states.length,0);assert.match(f.elements.followup.textContent,/paused/);
 f.show();await new Promise(resolve=>setImmediate(resolve));assert.equal(f.messages.length,1);
 const g=fixture(async()=>batch());g.hide();g.host.toolResponseMetadata=envelope(watch(),'completed');g.update();assert.equal(g.messages.length,0);g.show();await new Promise(resolve=>setImmediate(resolve));assert.equal(g.messages.length,1);
});
test('persisted pagehide pauses polling and pageshow resumes a still-valid watch',async()=>{
 const f=fixture(async()=>batch());f.pagehide();await f.tick();assert.equal(f.messages.length,0);assert.equal(f.pending(),0);
 f.pageshow();await f.tick();assert.equal(f.messages.length,1);
});
test('visibility changing during asynchronous host state retention cannot send hidden',async()=>{
 const retention=deferred();const f=fixture(async()=>batch(),{setWidgetState:()=>retention.promise});const pending=f.tick();
 await Promise.resolve();f.hide();retention.resolve();await pending;assert.equal(f.messages.length,0);
 f.show();await new Promise(resolve=>setImmediate(resolve));assert.equal(f.messages.length,1);f.hide();f.show();assert.equal(f.messages.length,1);
});
