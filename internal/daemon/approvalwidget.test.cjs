const {test}=require('node:test');
const assert=require('node:assert/strict');
const {readFileSync}=require('node:fs');
const vm=require('node:vm');
const html=readFileSync(process.env.CODEBRIDGE_WIDGET_HTML||`${__dirname}/approvalwidget.html`,'utf8');
const script=html.match(/<script>([\s\S]*?)<\/script>/)[1];
const approval=id=>({approval_id:id,token:'synthetic-secret-not-for-display',verb:'browser.browse',summary:'Test only',selector:'profile-test',session_id:'session-test',expires_at:'2030-01-01T00:00:00Z',allowed_scopes:['once','session']});
function fixture(callTool,hostOverrides={}){
 const elements=Object.fromEntries(['activity','controls','allow','deny','scope','request','result','followup'].map(id=>[id,{disabled:false,hidden:false,textContent:'',value:'once',options:[],replaceChildren(...nodes){this.options=nodes;if(nodes.length&&!nodes.some(n=>n.value===this.value))this.value=nodes[0].value;},appendChild(node){this.options.push(node);}}]));
 const listeners={};let closes=0;
 const host={toolResponseMetadata:{'codebridge/approval':approval('A')},callTool,requestClose(){closes++;},...hostOverrides};
 const window={openai:host,addEventListener(name,fn){listeners[name]=fn;}};
 const document={getElementById:id=>elements[id],createElement:()=>({value:'',textContent:''}),visibilityState:'visible'};
 vm.runInNewContext(script,{window,document,setTimeout,clearTimeout,Date});
 return {host,elements,update(){listeners['openai:set_globals']();},closes:()=>closes,
  click(decision){const button=elements[decision];return button.disabled?Promise.resolve():button.onclick();}};
}
const result=(id,status)=>({structuredContent:{approval_id:id,status}});
const deferred=()=>{let resolve;const promise=new Promise(r=>resolve=r);return {promise,resolve};};
test('globals cannot duplicate an in-flight or terminal human decision',async()=>{
 const pending=deferred();const calls=[];
 const f=fixture((name,args)=>{calls.push(args.decision);return pending.promise;});
 const click=f.click('allow');f.update();const duplicate=f.click('deny');
 pending.resolve(result('A','approved'));
 assert.equal(f.elements.allow.disabled,true);assert.equal(f.elements.scope.disabled,true);assert.deepEqual(calls,['allow']);
 await Promise.all([click,duplicate]);f.update();await f.click('deny');
 assert.deepEqual(calls,['allow']);assert.equal(f.elements.allow.disabled,true);assert.match(f.elements.result.textContent,/Approval approved/);
});
test('lost reply is explicitly uncertain and never offers a resend',async()=>{
 let calls=0;const f=fixture(async()=>{calls++;throw Error('synthetic reply loss');});
 await f.click('allow');f.update();await f.click('deny');
 assert.equal(calls,1);assert.equal(f.elements.deny.disabled,true);
 assert.match(f.elements.result.textContent,/may have been committed/);assert.doesNotMatch(f.elements.result.textContent,/no permission was granted/i);
});
test('late replies never overwrite another approval and stale globals cannot resurrect a token',async()=>{
 const pending=deferred();let calls=0;const f=fixture(()=>{calls++;return pending.promise;});
 const click=f.click('allow');f.host.toolResponseMetadata={'codebridge/approval':approval('B')};f.update();
 pending.resolve(result('A','approved'));await click;
 assert.equal(f.elements.allow.disabled,false);assert.equal(f.elements.result.textContent,'');assert.match(f.elements.request.textContent,/Test only/);
 f.host.toolResponseMetadata={'codebridge/approval':approval('A')};f.update();await f.click('deny');
 assert.equal(calls,1);assert.equal(f.elements.allow.disabled,true);
});
test('canonical callback envelopes preserve server refusal semantics',async()=>{
 for(const key of ['mcp_tool_result','call_tool_result']){
  const f=fixture(async()=>({[key]:{isError:true,structuredContent:{status:'denied'}}}));
  await f.click('allow');assert.match(f.elements.result.textContent,/refused by the server/);assert.equal(f.elements.allow.disabled,true);
 }
});
test('unconfirmed or mismatched callback is not reported as approval success',async()=>{
 for(const reply of [{},result('other','approved'),result('A','pending'),result('A','denied')]){
  const f=fixture(async()=>reply);await f.click('allow');assert.match(f.elements.result.textContent,/outcome unconfirmed/);assert.equal(f.elements.allow.disabled,true);
 }
});
test('decisions display only validated outcomes, never arbitrary payload or token',async()=>{
 const f=fixture(async()=>({...result('A','denied'),_meta:{token:approval('A').token},extra:approval('A').token}));
 await f.click('deny');assert.match(f.elements.result.textContent,/Approval denied/);
 assert.ok(!Object.values(f.elements).map(e=>e.textContent).join(' ').includes(approval('A').token));
});
test('missing hidden metadata or host capability fails closed',async()=>{
 for(const metadata of [undefined,{}, {_meta:{}}]){
  let calls=0;const f=fixture(async()=>{calls++;});f.host.toolResponseMetadata=metadata;f.host.toolOutput={error:{category:'approval_required'}};f.update();
  await f.click('allow');assert.equal(calls,0);assert.equal(f.elements.controls.hidden,true);assert.equal(f.elements.allow.disabled,true);
 }
 const f=fixture(undefined);assert.equal(f.elements.controls.hidden,true);
});
test('ordinary success closes at most once while ordinary refusal stays visible',()=>{
 const f=fixture(async()=>{});f.host.toolResponseMetadata={mcp_tool_result:{structuredContent:{ok:true}}};f.host.toolOutput={ok:true};f.update();f.update();
 assert.equal(f.closes(),1);assert.equal(f.elements.controls.hidden,true);assert.equal(f.elements.activity.hidden,true);assert.match(f.elements.request.textContent,/No approval is pending/);
 f.host.toolResponseMetadata={call_tool_result:{isError:true}};f.host.toolOutput={error:{category:'forbidden'}};f.update();
 assert.equal(f.closes(),1);assert.equal(f.elements.activity.hidden,false);assert.match(f.elements.request.textContent,/operation was refused/);
});
test('metadata prefetch is not a completed operation and cannot close the widget',()=>{
 for(const metadata of [{},{_meta:{}},{status:'loading'}]){
  const f=fixture(async()=>{});f.host.toolResponseMetadata=metadata;f.update();f.update();
  assert.equal(f.closes(),0);assert.equal(f.elements.controls.hidden,true);
  assert.match(f.elements.request.textContent,/Waiting for the tool result/);
 }
});

test('remote widget renders only host-actionable once and session scopes',()=>{
 const f=fixture(async()=>{});
 assert.deepEqual(Array.from(f.elements.scope.options,option=>option.value),['once','session']);
 f.host.toolResponseMetadata={'codebridge/approval':{...approval('B'),allowed_scopes:['project','always']}};
 f.update();
 assert.deepEqual(Array.from(f.elements.scope.options,option=>option.value),[]);
 assert.equal(f.elements.allow.disabled,true);
 assert.equal(f.elements.deny.disabled,false);
});

test('confirmed approval sends one replay-fenced follow-up without persisting authority',async()=>{
 const states=[],messages=[];
 const f=fixture(async()=>result('A','approved'),{
  widgetState:{},
  async setWidgetState(value){states.push(value);this.widgetState=value;},
  async sendFollowUpMessage(value){messages.push(value);}
 });
 await f.click('allow');
 f.update();
 await f.click('allow');
 assert.equal(states.length,1);assert.equal(messages.length,1);
 assert.deepEqual(JSON.parse(JSON.stringify(states[0])),{codebridge_approval_followup:{approval_id:'A',attempted:true}});
 const serialized=JSON.stringify([states,messages]);
 assert.ok(!serialized.includes(approval('A').token));
 assert.match(messages[0].prompt,/exact original parameters/);
});

test('deny and unconfirmed decisions never submit a follow-up',async()=>{
 for(const reply of [result('A','denied'),{},result('other','approved')]){
  let followups=0,stateWrites=0;
  const f=fixture(async()=>reply,{async setWidgetState(){stateWrites++;},async sendFollowUpMessage(){followups++;}});
  await f.click(reply.structuredContent?.status==='denied'?'deny':'allow');
  assert.equal(stateWrites,0);assert.equal(followups,0);
 }
});

test('persisted approval follow-up fence suppresses lifecycle replay',async()=>{
 let followups=0,stateWrites=0;
 const f=fixture(async()=>result('A','approved'),{
  widgetState:{codebridge_approval_followup:{approval_id:'A',attempted:true}},
  async setWidgetState(){stateWrites++;},async sendFollowUpMessage(){followups++;}
 });
 await f.click('allow');
 assert.equal(stateWrites,0);assert.equal(followups,0);
});
