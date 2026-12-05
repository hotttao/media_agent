import {spawn,type ChildProcess} from 'node:child_process';
import {createInterface} from 'node:readline';
import {afterAll,beforeAll,describe,it,expect} from 'vitest';
import {createRelaySessionAPI,createSessionRuntime} from '../src/index';
const binary=process.env.GO_RELAY_FIXTURE;
describe.skipIf(!binary)('actual Go Server SDK Relay',()=>{
 let process:ChildProcess;let base:string;
 beforeAll(async()=>{
  process=spawn(binary!,[],{stdio:['ignore','pipe','pipe']});
  base=await new Promise<string>((resolve,reject)=>{process.once('error',reject);process.once('exit',code=>reject(new Error('Go fixture exited '+code)));createInterface({input:process.stdout!}).once('line',resolve);});
 });
 afterAll(()=>{process?.kill();});
 function api(cookie=true){return createRelaySessionAPI({basePath:'/relay',workspaceKey:'me',fetch:(path,init)=>fetch(base+path,{...init,headers:{...init?.headers,Origin:'http://business.test',...(cookie?{Cookie:'app-session=fixture'}:{})}})});}
 it('loads history, submits, resolves a request and resumes SSE through the Go handler',async()=>{
  const signal=new AbortController().signal;const client=api();expect((await client.listSessions(signal))[0].id).toBe('owned');
  expect((await client.createSession('UI fixture',signal)).id).toBe('owned');expect((await client.listMessages('owned',signal))[0].content_json).toContain('Go Relay history');
  expect(await client.runTurn('owned','hello','key',signal)).toMatchObject({turn_id:'turn'});
  const request=(await client.listRequests('owned',signal))[0];expect(request.payload).toEqual({question:'Continue?'});
  const resolved=await client.resolveRequest('owned','turn','request',{confirmed:true},signal);expect(resolved.response).toEqual({confirmed:true});
  const events:string[]=[];expect(await client.subscribe('owned',3,signal,event=>events.push(event.type))).toBe(4);expect(events).toEqual(['turn.completed']);
  await expect(client.listMessages('foreign',signal)).rejects.toMatchObject({status:404});await expect(api(false).listSessions(signal)).rejects.toMatchObject({status:401});
 });
 it('uses the same session store as the platform',async()=>{
  const runtime=createSessionRuntime({api:api()});try{await runtime.load('owned');expect(runtime.getState().messages[0].content_json).toContain('Go Relay history');expect(runtime.canResume).toBe(false);}finally{runtime.destroy();}
 });
});
