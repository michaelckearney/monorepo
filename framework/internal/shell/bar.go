package shell

import "fmt"

// barHeight is the bar's height, in CSS pixels. The page is moved down by
// it, so a page that fills the window with height: 100% still fits.
const barHeight = 32

// bar is the code that draws the shell's bar above a server's page: the
// picker, with the server's name, and a new version of the app when there
// is one, with Restart. It is the shell's, not the server's, so it is the
// same whatever version the server is. It sits in a shadow root of its own,
// so the page's styles and the bar's don't meet.
func bar(name, update string) string {
	return fmt.Sprintf(`(function(){
var name=%s, update=%s, h=%d;
var old=document.getElementById("desktop-shell-bar"); if(old) old.remove();
var host=document.createElement("div"); host.id="desktop-shell-bar";
host.style.cssText="position:fixed;top:0;left:0;right:0;height:"+h+"px;z-index:2147483647";
var root=host.attachShadow({mode:"closed"});
root.innerHTML='<style>'+
':host{all:initial}'+
'.bar{box-sizing:border-box;height:'+h+'px;display:flex;align-items:center;gap:8px;padding:0 8px;font:13px/1 -apple-system,BlinkMacSystemFont,"Segoe UI",system-ui,sans-serif;background:#f4f4f5;color:#18181b;border-bottom:1px solid #e4e4e7;-webkit-user-select:none;user-select:none}'+
'@media (prefers-color-scheme:dark){.bar{background:#18181b;color:#fafafa;border-color:#27272a}button:hover{background:#27272a}.update button{background:#fafafa;color:#18181b}}'+
'button{all:unset;cursor:pointer;display:inline-flex;align-items:center;gap:4px;padding:4px 8px;border-radius:6px}'+
'button:hover{background:#e4e4e7}'+
'.spacer{flex:1}'+
'.update{display:flex;align-items:center;gap:8px;color:inherit;opacity:.85}'+
'.update button{background:#18181b;color:#fafafa;opacity:1}'+
'.update[hidden]{display:none}'+
'</style><div class="bar"><button class="picker" aria-label="Server"><span class="name"></span><span aria-hidden="true">▾</span></button><span class="spacer"></span><span class="update" hidden><span class="text"></span><button class="restart">Restart</button></span></div>';
root.querySelector(".name").textContent=name;
var up=root.querySelector(".update");
function setUpdate(v){ up.hidden=!v; root.querySelector(".text").textContent=v?("Version "+v+" is ready"):""; }
setUpdate(update);
var shell=window.__desktopShell;
function ask(cap,args){ if(shell&&shell.ask) shell.ask(cap,args); }
root.querySelector(".picker").addEventListener("click",function(e){ var r=e.currentTarget.getBoundingClientRect(); ask("picker",{x:Math.round(r.left),y:Math.round(r.bottom)}); });
root.querySelector(".restart").addEventListener("click",function(){ ask("restart",{}); });
if(shell){ var ev=shell.event; shell.event=function(n,d){ if(n==="update"){ setUpdate(d); return; } ev(n,d); }; }
var style=document.getElementById("desktop-shell-bar-style");
if(!style){ style=document.createElement("style"); style.id="desktop-shell-bar-style"; (document.head||document.documentElement).appendChild(style); }
style.textContent="html{box-sizing:border-box!important;padding-top:"+h+"px!important;height:100%%}";
(document.body||document.documentElement).appendChild(host);
})();`, jsonString(name), jsonString(update), barHeight)
}
