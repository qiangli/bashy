package main

// pageHTML is the one page a person sees: drop files in, take files out.
// It reads and writes only through the same JSON API the CLI uses; all
// URLs are relative, so the token never leaves the address bar.
const pageHTML = `<!doctype html>
<html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="referrer" content="no-referrer">
<title>Drop</title>
<style>
body{font:16px/1.45 system-ui,sans-serif;max-width:46rem;margin:0 auto;padding:1rem;color:#222;background:#fafafa}
@media (prefers-color-scheme:dark){body{color:#e8e8e8;background:#1b1b1b}#zone{border-color:#555}a{color:#8ab4f8}}
h1{font-size:1.3rem;margin:.2rem 0 1rem}
#zone{border:2px dashed #aaa;border-radius:10px;padding:1.6rem;text-align:center;cursor:pointer}
#zone.over{border-color:#2a7;background:rgba(40,170,120,.08)}
#bar{height:6px;background:#2a7;width:0;border-radius:3px;transition:width .1s}
#msg{min-height:1.4em;margin:.5rem 0;font-size:.95rem}
table{width:100%;border-collapse:collapse;margin-top:.5rem}
td{padding:.35rem .25rem;border-bottom:1px solid rgba(128,128,128,.25);word-break:break-all}
td.n{text-align:right;white-space:nowrap;font-variant-numeric:tabular-nums;color:#888}
</style></head><body>
<h1>Drop: files on this LAN</h1>
<div id="zone" tabindex="0">Drop files here, or tap to choose<input id="pick" type="file" multiple hidden></div>
<div id="bar"></div><div id="msg"></div>
<table><tbody id="files"></tbody></table>
<script>
const zone=document.getElementById('zone'),pick=document.getElementById('pick'),
 bar=document.getElementById('bar'),msg=document.getElementById('msg'),tbody=document.getElementById('files');
function size(n){const u=['B','KB','MB','GB'];let i=0;while(n>=1024&&i<3){n/=1024;i++}return (i?n.toFixed(1):n)+' '+u[i]}
async function refresh(){
 const r=await fetch('api/files');if(!r.ok){msg.textContent='Cannot list files ('+r.status+')';return}
 const d=await r.json();tbody.replaceChildren();
 if(!d.items.length){const tr=tbody.insertRow();tr.insertCell().textContent='No files yet.';return}
 for(const f of d.items){const tr=tbody.insertRow(),a=document.createElement('a');
  a.href='f/'+encodeURIComponent(f.name);a.textContent=f.name;a.download=f.name;tr.insertCell().append(a);
  const s=tr.insertCell();s.className='n';s.textContent=size(f.size);
  const t=tr.insertCell();t.className='n';t.textContent=new Date(f.modified).toLocaleString()}
}
function send(list){
 if(!list.length)return;const fd=new FormData();for(const f of list)fd.append('file',f,f.name);
 const x=new XMLHttpRequest();x.open('POST','api/upload');
 x.upload.onprogress=e=>{if(e.lengthComputable)bar.style.width=(100*e.loaded/e.total)+'%'};
 x.onload=()=>{bar.style.width='0';let d={};try{d=JSON.parse(x.responseText)}catch(e){}
  msg.textContent=x.status==200?'Saved: '+d.saved.join(', '):(d.error||('Upload failed ('+x.status+')'));refresh()};
 x.onerror=()=>{bar.style.width='0';msg.textContent='Upload failed: the receiver is not reachable.'};
 msg.textContent='Sending '+list.length+' file(s)…';x.send(fd);
}
zone.onclick=()=>pick.click();zone.onkeydown=e=>{if(e.key=='Enter'||e.key==' ')pick.click()};
pick.onchange=()=>{send(pick.files);pick.value=''};
zone.ondragover=e=>{e.preventDefault();zone.classList.add('over')};
zone.ondragleave=()=>zone.classList.remove('over');
zone.ondrop=e=>{e.preventDefault();zone.classList.remove('over');send(e.dataTransfer.files)};
refresh();setInterval(refresh,5000);
</script></body></html>
`
