const {test}=require('node:test');
const assert=require('node:assert/strict');
const {readFileSync}=require('node:fs');
const vm=require('node:vm');
const html=readFileSync(process.env.CODEBRIDGE_WIDGET_HTML||`${__dirname}/approvalwidget.html`,'utf8');
const script=html.match(/<script>([\s\S]*?)<\/script>/)[1];
const approval=id=>({approval_id:id,token:'synthetic-secret-not-for-display',verb:'browser.browse',summary:'Test only',selector:'profile-test',session_id:'session-test',expires_at:'2030-01-01T00:00:00Z'});
function fixture(callTool){
 const elements=Object.fromEntries(['controls','allow','deny','scope','request','result'].map(id=>[id,{disabled:false,hidden:false,textContent:'',value:'once'}]));
 const listeners={};let closes=0;
 const host={toolResponseMetadata:{'codebridge/approval':approval('A')},callTool,requestClose(){closes++;}};
 const window={openai:host,addEventListener(name,fn){listeners[name]=fn;}};
 vm.runInNewContext(script,{window,document:{getElementById:id=>elements[id]}});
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
 assert.equal(f.closes(),1);assert.equal(f.elements.controls.hidden,true);assert.match(f.elements.request.textContent,/No approval is pending/);
 f.host.toolResponseMetadata={call_tool_result:{isError:true}};f.host.toolOutput={error:{category:'forbidden'}};f.update();
 assert.equal(f.closes(),1);assert.match(f.elements.request.textContent,/operation was refused/);
});
test('metadata prefetch is not a completed operation and cannot close the widget',()=>{
 for(const metadata of [{},{_meta:{}},{status:'loading'}]){
  const f=fixture(async()=>{});f.host.toolResponseMetadata=metadata;f.update();f.update();
  assert.equal(f.closes(),0);assert.equal(f.elements.controls.hidden,true);
  assert.match(f.elements.request.textContent,/Waiting for the tool result/);
 }
});
