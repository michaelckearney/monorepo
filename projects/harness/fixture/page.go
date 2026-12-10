package fixture

import (
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/api"
)

// player plays the story on the page, one step per Next. Next is enabled
// only once the harness has done what the current step expects.
type player struct {
	f *Fixture

	mu      sync.Mutex
	chapter int
	step    int
	status  string // ready, running, stuck, finished
	message string
}

const stepTimeout = 4 * time.Minute

func (p *player) next() {
	p.mu.Lock()
	if p.status == "running" || p.status == "finished" {
		p.mu.Unlock()
		return
	}
	st := story[p.chapter].Steps[p.step]
	retry := p.status == "stuck"
	p.status, p.message = "running", ""
	p.mu.Unlock()
	go func() {
		var err error
		if retry {
			err = p.f.waitState(stepTimeout, func(s api.State) bool { return st.Done(p.f, s) })
		} else {
			p.f.world.add("story", "story", story[p.chapter].Title+": "+st.Title, nil, "")
			err = p.f.play(st, stepTimeout)
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		if err != nil {
			p.status, p.message = "stuck", "Waited for "+st.Wait+", and it did not happen: "+err.Error()+". The world log and the desktop app show where it stopped."
			return
		}
		p.step++
		if p.step == len(story[p.chapter].Steps) {
			p.chapter, p.step = p.chapter+1, 0
		}
		p.status = "ready"
		if p.chapter == len(story) {
			p.status = "finished"
		}
	}()
}

type stepView struct {
	Title string `json:"title"`
	Text  string `json:"text"`
	Wait  string `json:"wait"`
	State string `json:"state"` // done, current, todo
	Watch bool   `json:"watch"` // you only watch: the step has no action of yours
}

type chapterView struct {
	Title string     `json:"title"`
	Intro string     `json:"intro"`
	Steps []stepView `json:"steps"`
}

type storyView struct {
	Chapters []chapterView `json:"chapters"`
	Status   string        `json:"status"`
	Message  string        `json:"message"`
}

func (p *player) view() storyView {
	p.mu.Lock()
	defer p.mu.Unlock()
	v := storyView{Status: p.status, Message: p.message}
	for ci, ch := range story {
		cv := chapterView{Title: ch.Title, Intro: ch.Intro}
		for si, st := range ch.Steps {
			state := "todo"
			switch {
			case ci < p.chapter || (ci == p.chapter && si < p.step):
				state = "done"
			case ci == p.chapter && si == p.step:
				state = "current"
			}
			cv.Steps = append(cv.Steps, stepView{Title: st.Title, Text: st.Text, Wait: st.Wait, State: state, Watch: st.Do == nil})
		}
		v.Chapters = append(v.Chapters, cv)
	}
	return v
}

func (f *Fixture) pageRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(pageHTML))
	})
	mux.HandleFunc("GET /fixture/state", func(w http.ResponseWriter, r *http.Request) {
		since, _ := strconv.Atoi(r.URL.Query().Get("since"))
		writeJSON(w, map[string]any{
			"story":   f.player.view(),
			"log":     f.world.since(since),
			"harness": f.Server,
		})
	})
	mux.HandleFunc("POST /fixture/next", func(w http.ResponseWriter, r *http.Request) {
		f.player.next()
		w.WriteHeader(http.StatusNoContent)
	})
}

const pageHTML = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Harness fixture</title>
<style>
:root{--bg:#f4f3ef;--card:#fff;--fg:#1d1d20;--muted:#6c6c74;--line:#e3e1db;--soft:#f0efea;--accent:#2f6fde;
--you:#1f9d55;--harness:#6b7280;--ci:#0e9384;--provider:#8a3fd8;--story:#d9730d;--warn:#b42318}
@media (prefers-color-scheme:dark){:root{--bg:#141416;--card:#1c1c20;--fg:#ececef;--muted:#9b9ba5;--line:#2c2c33;--soft:#24242a;
--accent:#6ea0ff;--you:#4cc98a;--harness:#a3a9b5;--ci:#3cc7b5;--provider:#b98cff;--story:#ff9f4a;--warn:#ff7b72}}
*{box-sizing:border-box}
body{margin:0;font:14px/1.45 system-ui,-apple-system,sans-serif;background:var(--bg);color:var(--fg)}
header{display:flex;align-items:baseline;gap:14px;padding:12px 18px;border-bottom:1px solid var(--line);background:var(--card)}
header h1{font-size:17px;margin:0} header .muted{font-size:12px}
main{display:grid;grid-template-columns:420px minmax(0,1fr);gap:14px;padding:14px;height:calc(100vh - 50px)}
@media (max-width:1100px){main{grid-template-columns:1fr;height:auto}}
.col{min-height:0;overflow:auto;display:flex;flex-direction:column;gap:12px}
.card{background:var(--card);border:1px solid var(--line);border-radius:12px;padding:12px 14px}
h2{font-size:11px;letter-spacing:.08em;text-transform:uppercase;color:var(--muted);margin:0 0 8px}
.muted{color:var(--muted)} a{color:var(--accent)}
.ch{margin-bottom:10px} .ch>b{display:block;margin-bottom:2px}
.ch .intro{font-size:12px;color:var(--muted);margin-bottom:6px}
.st{display:flex;gap:8px;align-items:flex-start;padding:3px 0;font-size:13px}
.st i{flex:none;width:16px;height:16px;border-radius:50%;border:1.5px solid var(--line);margin-top:2px;font-style:normal;font-size:10px;display:grid;place-items:center}
.st.done i{background:var(--you);border-color:var(--you);color:#fff} .st.done i:after{content:"✓"}
.st.current{font-weight:650} .st.current i{border-color:var(--story);background:color-mix(in srgb,var(--story) 25%,transparent)}
.st.todo{color:var(--muted)}
.now{border-color:var(--story)} .now .t{font-weight:650;font-size:15px;margin-bottom:4px}
.now .x{font-size:13px;margin-bottom:10px} .now .w{font-size:12px;color:var(--muted);margin-bottom:10px}
.now .err{color:var(--warn);font-size:12px;margin:8px 0}
button{font:inherit;font-weight:600;border:0;border-radius:8px;padding:7px 16px;background:var(--fg);color:var(--bg);cursor:pointer}
button:disabled{opacity:.4;cursor:default}
.spin{display:inline-block;width:10px;height:10px;border-radius:50%;border:2px solid var(--muted);border-top-color:transparent;animation:s 1s linear infinite;margin-right:6px}
@keyframes s{to{transform:rotate(360deg)}}
details summary{cursor:pointer;color:var(--muted);font-size:12px}
pre{white-space:pre-wrap;word-break:break-word;background:var(--soft);border-radius:8px;padding:7px 9px;font:12px/1.4 ui-monospace,Menlo,monospace;margin:4px 0}
.log{font-size:12.5px}
.le{display:grid;grid-template-columns:56px 66px 1fr;gap:6px;padding:4px 0;border-bottom:1px solid var(--line)}
.le .tm{color:var(--muted);font-variant-numeric:tabular-nums}
.le .site{font-weight:650}
.site.you{color:var(--you)}
.site.provider{color:var(--provider)} .site.harness{color:var(--harness)} .site.story{color:var(--story)}
.le.story{background:color-mix(in srgb,var(--story) 10%,transparent)}
.le details{grid-column:3}
</style></head><body>
<header><h1>Harness fixture</h1><span class="muted">The story the dev harness plays, on the built-in platform: the app's Messaging, Issues and Repository pages show it. Reset on every start.</span><span class="muted" id="h"></span></header>
<main>
<section class="col"><div class="card now" id="now"></div><div class="card"><h2>The story</h2><div id="story"></div></div></section>
<section class="col"><div class="card log"><h2>World log</h2><div id="log"></div></div></section>
</main>
<script>
const $ = (id) => document.getElementById(id);
const esc = (s) => String(s ?? "").replace(/[&<>"]/g, (c) => ({"&":"&amp;","<":"&lt;",">":"&gt;",'"':"&quot;"})[c]);
let since = 0, open = new Set();
const keep = (root) => root.querySelectorAll("details[data-k]").forEach((d) => d.addEventListener("toggle", () => d.open ? open.add(d.dataset.k) : open.delete(d.dataset.k)));
const det = (k, label, body) => body ? '<details data-k="'+k+'"'+(open.has(k)?" open":"")+'><summary>'+label+'</summary><pre>'+esc(body)+'</pre></details>' : "";
function render(d) {
  $("h").textContent = "harness: " + d.harness;
  const s = d.story;
  let cur = null;
  $("story").innerHTML = s.chapters.map((c, ci) => '<div class="ch"><b>'+(ci+1)+'. '+esc(c.title)+'</b><div class="intro">'+esc(c.intro)+'</div>'+
    c.steps.map((st) => { if (st.state === "current") cur = {c, st}; return '<div class="st '+st.state+'"><i></i><span>'+esc(st.title)+'</span></div>'; }).join("")+'</div>').join("");
  if (s.status === "finished" || !cur) {
    $("now").innerHTML = '<div class="t">The end</div><div class="x">Every chapter played. Restart the app to play it again.</div>';
  } else {
    const running = s.status === "running";
    $("now").innerHTML = '<h2>'+esc(cur.c.title)+'</h2><div class="t">'+esc(cur.st.title)+'</div><div class="x">'+esc(cur.st.text)+'</div>'+
      (running ? '<div class="w"><span class="spin"></span>Waiting for '+esc(cur.st.wait)+'…</div>' : '<div class="w">'+(cur.st.watch ? "You only watch this step: Next waits for " : "Next does it, then waits for ")+esc(cur.st.wait)+'.</div>')+
      (s.message ? '<div class="err">'+esc(s.message)+'</div>' : '')+
      '<button id="next" '+(running?"disabled":"")+'>'+(s.status === "stuck" ? "Wait again" : "Next")+'</button>';
    $("next")?.addEventListener("click", () => fetch("/fixture/next", {method: "POST"}).then(load));
  }
  if (d.log.length) {
    since += d.log.length;
    $("log").insertAdjacentHTML("afterbegin", d.log.reverse().map((e) => '<div class="le '+e.site+'"><span class="tm">'+e.time+'</span><span class="site '+e.site+'">'+e.site+'</span><span>'+
      esc(e.text)+'</span>'+det("log"+e.id, "payload", e.raw)+'</div>').join(""));
  }
  keep(document);
}
async function load() { try { render(await (await fetch("/fixture/state?since=" + since)).json()); } catch (e) {} }
load(); setInterval(load, 1000);
</script></body></html>`
