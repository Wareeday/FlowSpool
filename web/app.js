'use strict';
const el=id=>document.getElementById(id);
let token='', flows={}, steps=['trim','llm'], drag=null, role='';
const labels={trim:'Trim spaces',uppercase:'Uppercase',llm:'Route to AI',slack:'Send to Slack',notify:'Webhook',whatsapp:'WhatsApp'};
function statusLine(text,err=false){el('status').textContent=text;el('status').className=err?'error':''}
async function api(path,method='GET',body){
 const res=await fetch(path,{method,headers:{Authorization:'Bearer '+token,'Content-Type':'application/json'},body:JSON.stringify(body)});
 if(!res.ok)throw Error((await res.text()).trim());
 return res.json();
}
function btn(text,fn){
 const b=document.createElement('button');b.textContent=text;b.onclick=fn;return b;
}
function move(i,j){if(j<0||j>=steps.length)return;steps.splice(j,0,steps.splice(i,1)[0]);draw()}
function draggable(item,value){
 item.draggable=true;item.ondragstart=e=>{drag=value;e.dataTransfer.setData('text/plain',String(value))};item.ondragend=()=>drag=null;
}
function draw(){
 const box=el('steps');box.replaceChildren();
 steps.forEach((key,i)=>{
 const item=document.createElement('div');item.className='node';draggable(item,i);
 const title=document.createElement('span');title.textContent=(i+1)+' · '+labels[key];
 item.append(title,btn('↑',()=>move(i,i-1)),btn('↓',()=>move(i,i+1)),btn('×',()=>{steps.splice(i,1);draw()}));
 item.ondrop=e=>{e.preventDefault();e.stopPropagation();if(typeof drag==='number')move(drag,i);else if(drag){steps.splice(i,0,drag);draw()}drag=null};
 box.append(item);
 });
}
for(const [key,label] of Object.entries(labels)){
 const item=btn(label,()=>{steps.push(key);draw()});draggable(item,key);el('palette').append(item);
}
el('steps').ondragover=e=>e.preventDefault();
el('steps').ondrop=e=>{e.preventDefault();if(typeof drag==='number')move(drag,steps.length-1);else if(drag){steps.push(drag);draw()}drag=null};
function load(name){
 const f=flows[name];el('name').value=name;steps=f?[...f.Steps]:[];
 el('cron').value=f?.Cron||'';el('scheduleText').value=f?.Text||'';el('saved').value=name;draw();
}
async function usage(){
 const list=await api('/usage');el('usage').replaceChildren();
 if(!list.length)el('usage').textContent='No provider calls yet';
 for(const u of list){const line=document.createElement('div');line.textContent=u.Provider+' · '+u.Calls+' calls · '+u.Failures+' failed · '+(u.Input+u.Output)+' tokens · $'+u.USD.toFixed(6);el('usage').append(line)}
}
async function refresh(name){
 flows=await api('/flows');el('saved').replaceChildren(...Object.keys(flows).map(k=>new Option(k,k)));
 load(Object.hasOwn(flows,name)?name:Object.keys(flows)[0]);await usage();
}
el('create').onclick=()=>load('');
el('saved').onchange=e=>load(e.target.value);
function action(fn){return async e=>{e.preventDefault();try{await fn()}catch(err){statusLine(err.message,true)}}}
el('auth').onsubmit=action(async()=>{
 token=el('token').value;el('token').value='';role=(await api('/me')).role;
 el('save').disabled=role!=='admin';el('run').disabled=role==='viewer';
 await refresh('support');statusLine('Connected · '+role);
});
el('save').onclick=action(async()=>{
 const name=el('name').value;
 await api('/flows/'+encodeURIComponent(name),'PUT',{Steps:steps,Cron:el('cron').value,Text:el('scheduleText').value});
 await refresh(name);statusLine('Saved '+name);
});
el('run').onclick=action(async()=>{
 const name=el('name').value;
 if(!Object.hasOwn(flows,name)||JSON.stringify(steps)!==JSON.stringify(flows[name].Steps))throw Error('Save your steps before running');
 el('run').disabled=true;
 try{
 const {id}=await api('/hooks/'+encodeURIComponent(name),'POST',{text:el('payload').value});
 for(let i=0;i<120;i++){
 const j=await api('/jobs/'+id);el('result').textContent=j.state+' · '+id+'\n'+(j.result?.text||'');
 if(['completed','archived','retry'].includes(j.state))break;
 await new Promise(resolve=>setTimeout(resolve,1000));
 }
 await usage();
 }finally{el('run').disabled=role==='viewer'}
});
draw();
