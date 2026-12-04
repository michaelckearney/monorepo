package fixture

import (
	"encoding/base64"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/api"
)

func basic(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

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
			"slack":   f.slack.threads(),
			"github":  f.github.view(),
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
main{display:grid;grid-template-columns:380px minmax(0,1fr) 420px;gap:14px;padding:14px;height:calc(100vh - 50px)}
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
.thread{padding:6px 0;border-bottom:1px solid var(--line)} .thread:last-child{border:0}
.msg{font-size:13px} .msg b{font-weight:650} .rep{margin:3px 0 0 18px;font-size:13px;color:var(--muted)} .rep b{color:var(--fg)}
.gh{padding:7px 0;border-bottom:1px solid var(--line);font-size:13px} .gh:last-child{border:0}
.gh .h{display:flex;gap:6px;align-items:baseline;flex-wrap:wrap}
.tag{font-size:11px;border-radius:8px;padding:0 7px;background:var(--soft);white-space:nowrap}
.tag.open,.tag.success{background:color-mix(in srgb,var(--you) 22%,transparent)}
.tag.merged{background:color-mix(in srgb,var(--provider) 22%,transparent)}
.tag.failure{background:color-mix(in srgb,var(--warn) 22%,transparent)}
.tag.draft,.tag.closed,.tag.pending{background:var(--soft)}
.sub{font-size:12px;color:var(--muted);margin-top:2px}
details summary{cursor:pointer;color:var(--muted);font-size:12px}
pre{white-space:pre-wrap;word-break:break-word;background:var(--soft);border-radius:8px;padding:7px 9px;font:12px/1.4 ui-monospace,Menlo,monospace;margin:4px 0}
.hl{outline:2px solid var(--story);outline-offset:3px;border-radius:6px}
.log{font-size:12.5px}
.le{display:grid;grid-template-columns:56px 66px 1fr;gap:6px;padding:4px 0;border-bottom:1px solid var(--line)}
.le .tm{color:var(--muted);font-variant-numeric:tabular-nums}
.le .site{font-weight:650}
.site.you{color:var(--you)} .site.slack,.site.github,.site.git{color:var(--accent)} .site.ci{color:var(--ci)}
.site.provider{color:var(--provider)} .site.harness{color:var(--harness)} .site.story{color:var(--story)}
.le.story{background:color-mix(in srgb,var(--story) 10%,transparent)}
.le details{grid-column:3}
</style></head><body>
<header><h1>Harness fixture</h1><span class="muted">The fake world the dev harness works in. Reset on every start.</span><span class="muted" id="h"></span></header>
<main>
<section class="col"><div class="card now" id="now"></div><div class="card"><h2>The story</h2><div id="story"></div></div></section>
<section class="col"><div class="card"><h2>Slack · #general</h2><div id="slack"></div></div>
<div class="card"><h2>GitHub · alex/sample</h2><div id="gh"></div></div>
<div class="card"><h2>main</h2><div id="main"></div></div>
<div class="card"><h2>CI</h2><div id="ci"></div></div></section>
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
  $("slack").innerHTML = d.slack.length ? d.slack.map((t) => '<div class="thread" id="thread-'+t.id+'"><div class="msg"><b>'+esc(t.user)+'</b> '+esc(t.text)+'</div>'+
    t.replies.map((r) => '<div class="rep"><b>'+esc(r.user)+'</b> '+esc(r.text)+'</div>').join("")+'</div>').join("") : '<div class="muted">No messages yet.</div>';
  const g = d.github;
  $("gh").innerHTML = g.items.length ? g.items.map((i) => '<div class="gh" id="'+(i.kind==="pr"?"gh-":"gh-")+i.number+'"><div class="h"><span class="tag">'+i.kind+'</span><b>#'+i.number+' '+esc(i.title)+'</b><span class="tag '+i.state+'">'+i.state+'</span>'+
    (i.kind==="pr" ? '<span class="tag '+i.ci+'">CI '+i.ci+'</span>' : '')+i.labels.map((l) => '<span class="tag">'+esc(l)+'</span>').join("")+'</div>'+
    (i.branch ? '<div class="sub">'+esc(i.branch)+(i.reviews.length ? ' · '+i.reviews.map((r) => esc(r.user)+': '+r.state.toLowerCase().replace("_"," ")).join(", ") : '')+'</div>' : '')+
    i.comments.map((c) => '<div class="rep"><b>'+esc(c.user)+'</b> '+esc(c.body)+'</div>').join("")+det("diff"+i.number, "diff", i.diff)+'</div>').join("") : '<div class="muted">No issues or PRs yet.</div>';
  $("main").innerHTML = '<pre>'+esc(g.main.join("\n"))+'</pre>'+det("readme", "README.md", g.readme);
  $("ci").innerHTML = g.ci.length ? g.ci.map((r) => '<div class="gh"><div class="h"><b>'+r.sha.slice(0,7)+'</b><span class="muted">PR #'+r.pr+'</span><span class="tag '+r.state+'">'+r.state+'</span>'+(r.took?'<span class="muted">'+r.took+'</span>':'')+'</div>'+det("ci"+r.sha, "log", r.log)+'</div>').join("") : '<div class="muted">No runs yet.</div>';
  if (d.log.length) {
    since += d.log.length;
    $("log").insertAdjacentHTML("afterbegin", d.log.reverse().map((e) => '<div class="le '+e.site+'"><span class="tm">'+e.time+'</span><span class="site '+e.site+'">'+e.site+'</span><span>'+
      (e.ref ? '<a href="#'+e.ref+'">'+esc(e.text)+'</a>' : esc(e.text))+'</span>'+det("log"+e.id, "payload", e.raw)+'</div>').join(""));
  }
  keep(document);
  if (location.hash) { const el = document.querySelector(location.hash); if (el && !el.classList.contains("hl")) { document.querySelectorAll(".hl").forEach((x) => x.classList.remove("hl")); el.classList.add("hl"); el.scrollIntoView({block: "nearest"}); } }
}
async function load() { try { render(await (await fetch("/fixture/state?since=" + since)).json()); } catch (e) {} }
window.addEventListener("hashchange", () => { document.querySelectorAll(".hl").forEach((x) => x.classList.remove("hl")); load(); });
load(); setInterval(load, 1000);
</script></body></html>`
