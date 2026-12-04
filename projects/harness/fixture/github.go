package fixture

import (
	"bytes"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cgi"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// gitHub is a fake GitHub, shaped like GitHub's REST API, with real
// repositories behind it: git clones and pushes over smart HTTP. A push to
// a PR's branch runs CI for real. The harness signs in as a GitHub App, with
// the fixture's own key, and polls for what changed.
type gitHub struct {
	base    string // http://127.0.0.1:<port>/github
	gitRoot string // bare repositories, as <owner>/<repo>.git
	appKey  *rsa.PrivateKey
	owner   string
	repo    string
	world   *world
	ci      *ci

	mu       sync.Mutex
	next     int
	ids      int // comment and review ids
	issues   map[int]*ghIssue
	pulls    map[int]*ghPull
	comments map[int][]ghComment // by issue or PR number
	statuses map[string]*ciRun   // by commit
	// attachments are files people added to comments, as github.com keeps
	// them under /user-attachments/assets/<id>, beside the clone URLs.
	attachments map[string][]byte
}

type ghIssue struct {
	Number   int      `json:"number"`
	Title    string   `json:"title"`
	Body     string   `json:"body"`
	State    string   `json:"state"`
	Labels   []string `json:"labels"`
	User     string   `json:"user"`
	Created  string   `json:"created"`
	Updated  string   `json:"updated"`
	Closed   string   `json:"closed"`
	ClosedBy string   `json:"closedBy"`
}

type ghPull struct {
	Number    int        `json:"number"`
	Title     string     `json:"title"`
	Body      string     `json:"body"`
	Head      string     `json:"head"` // branch
	Base      string     `json:"base"`
	Draft     bool       `json:"draft"`
	State     string     `json:"state"` // open, closed
	Merged    bool       `json:"merged"`
	Reviewers []string   `json:"reviewers"`
	Reviews   []ghReview `json:"reviews"`
	User      string     `json:"user"`
	Created   string     `json:"created"`
	Updated   string     `json:"updated"`
	Closed    string     `json:"closed"`
	ClosedBy  string     `json:"closedBy"`
	MergedBy  string     `json:"mergedBy"`
}

type ghReview struct {
	ID    int    `json:"id"`
	User  string `json:"user"`
	State string `json:"state"`
	Time  string `json:"time"`
}

type ghComment struct {
	ID   int    `json:"id"`
	User string `json:"user"`
	Body string `json:"body"`
	Time string `json:"time"`
}

// stamp is a time as GitHub's API writes it.
func stamp() string { return time.Now().UTC().Format(time.RFC3339) }

// The logins each token acts as.
var logins = map[string]string{githubToken: "harness[bot]", youToken: "alex"}

func (g *gitHub) bare() string { return filepath.Join(g.gitRoot, g.owner, g.repo+".git") }

func (g *gitHub) git(args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = g.bare()
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, errb.String())
	}
	return out.String(), nil
}

func (g *gitHub) sha(ref string) string {
	out, _ := g.git("rev-parse", "--verify", "--quiet", ref)
	return strings.TrimSpace(out)
}

func (g *gitHub) url(kind string, n int) string {
	return fmt.Sprintf("%s/%s/%s/%s/%d", g.base, g.owner, g.repo, kind, n)
}

func (g *gitHub) routes(mux *http.ServeMux) {
	api := "/github/api/repos/{owner}/{repo}"
	mux.HandleFunc("GET /github/api/app", g.appAuth(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"id": 1, "slug": "harness"})
	}))
	mux.HandleFunc("GET "+api+"/installation", g.appAuth(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"id": 7})
	}))
	mux.HandleFunc("POST /github/api/app/installations/7/access_tokens", g.appAuth(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		writeJSON(w, map[string]any{"token": githubToken, "expires_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)})
	}))
	mux.HandleFunc("GET "+api+"/issues", g.auth(g.listIssues))
	mux.HandleFunc("GET "+api+"/issues/comments", g.auth(g.listAllComments))
	mux.HandleFunc("POST "+api+"/issues", g.auth(g.createIssue))
	mux.HandleFunc("GET "+api+"/issues/{n}", g.auth(g.getIssue))
	mux.HandleFunc("PATCH "+api+"/issues/{n}", g.auth(g.updateIssue))
	mux.HandleFunc("GET "+api+"/issues/{n}/comments", g.auth(g.listComments))
	mux.HandleFunc("POST "+api+"/issues/{n}/comments", g.auth(g.createComment))
	mux.HandleFunc("GET /github/api/search/issues", g.auth(g.search))
	mux.HandleFunc("POST "+api+"/pulls", g.auth(g.createPull))
	mux.HandleFunc("GET "+api+"/pulls/{n}", g.auth(g.getPull))
	mux.HandleFunc("PATCH "+api+"/pulls/{n}", g.auth(g.updatePull))
	mux.HandleFunc("POST "+api+"/pulls/{n}/requested_reviewers", g.auth(g.requestReviewers))
	mux.HandleFunc("GET "+api+"/pulls/{n}/reviews", g.auth(g.listReviews))
	mux.HandleFunc("PUT "+api+"/pulls/{n}/merge", g.auth(g.merge))
	mux.HandleFunc("GET "+api+"/commits/{sha}/check-runs", g.auth(g.checkRuns))
	mux.HandleFunc("GET "+api+"/contents/{path...}", g.auth(g.contents))
	mux.HandleFunc("GET /github/git/user-attachments/assets/{id}", g.auth(g.attachment))
	mux.HandleFunc("POST /github/api/graphql", g.auth(g.graphql))
	mux.Handle("/github/git/", g.gitHTTP())
	// An issue or PR link opens the story page at it.
	mux.HandleFunc("GET /github/"+g.owner+"/"+g.repo+"/{kind}/{n}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/#gh-"+r.PathValue("n"), http.StatusSeeOther)
	})
}

func (g *gitHub) auth(h func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := logins[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
		if !ok {
			http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
			return
		}
		if o, rp := r.PathValue("owner"), r.PathValue("repo"); o != "" && (o != g.owner || rp != g.repo) {
			http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
			return
		}
		g.mu.Lock()
		defer g.mu.Unlock()
		h(w, r, user)
	}
}

// appAuth checks the App's JWT, as GitHub does for the requests that mint
// installation tokens: signed RS256 with the App's key, and issued by it.
func (g *gitHub) appAuth(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), ".")
		ok := len(parts) == 3
		if ok {
			sig, err := base64.RawURLEncoding.DecodeString(parts[2])
			sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
			ok = err == nil && rsa.VerifyPKCS1v15(&g.appKey.PublicKey, crypto.SHA256, sum[:], sig) == nil
		}
		if ok {
			raw, _ := base64.RawURLEncoding.DecodeString(parts[1])
			var claims struct {
				Iss string `json:"iss"`
				Exp int64  `json:"exp"`
			}
			ok = json.Unmarshal(raw, &claims) == nil && claims.Iss == "1" && time.Now().Unix() < claims.Exp
		}
		if !ok {
			http.Error(w, `{"message":"A JSON web token could not be decoded"}`, http.StatusUnauthorized)
			return
		}
		h(w, r)
	}
}

func num(r *http.Request) int { n, _ := strconv.Atoi(r.PathValue("n")); return n }

func decode(r *http.Request, v any) { json.NewDecoder(r.Body).Decode(v) }

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func (g *gitHub) issueJSON(i *ghIssue) map[string]any {
	labels := []map[string]string{}
	for _, l := range i.Labels {
		labels = append(labels, map[string]string{"name": l})
	}
	return map[string]any{"number": i.Number, "title": i.Title, "body": i.Body, "state": i.State, "labels": labels,
		"html_url": g.url("issues", i.Number), "user": map[string]string{"login": i.User}, "created_at": i.Created,
		"updated_at": i.Updated, "closed_at": orNil(i.Closed), "closed_by": login(i.ClosedBy)}
}

// prIssueJSON is a PR as the issues API lists it.
func (g *gitHub) prIssueJSON(p *ghPull) map[string]any {
	return map[string]any{"number": p.Number, "title": p.Title, "body": p.Body, "state": p.State, "labels": []any{},
		"html_url": g.url("pull", p.Number), "pull_request": map[string]any{}, "user": map[string]string{"login": p.User},
		"created_at": p.Created, "updated_at": p.Updated, "closed_at": orNil(p.Closed), "closed_by": login(p.ClosedBy)}
}

func orNil(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func login(user string) any {
	if user == "" {
		return nil
	}
	return map[string]string{"login": user}
}

func (g *gitHub) pullJSON(p *ghPull) map[string]any {
	return map[string]any{"number": p.Number, "node_id": fmt.Sprintf("PR_%d", p.Number), "title": p.Title, "body": p.Body,
		"state": p.State, "draft": p.Draft, "merged": p.Merged, "html_url": g.url("pull", p.Number),
		"head": map[string]any{"ref": p.Head, "sha": g.sha("refs/heads/" + p.Head)}, "base": map[string]any{"ref": p.Base},
		"user": map[string]string{"login": p.User}, "created_at": p.Created, "updated_at": p.Updated,
		"closed_at": orNil(p.Closed), "merged_by": login(p.MergedBy)}
}

func (g *gitHub) createIssue(w http.ResponseWriter, r *http.Request, user string) {
	var in struct {
		Title, Body string
		Labels      []string
	}
	decode(r, &in)
	g.next++
	i := &ghIssue{Number: g.next, Title: in.Title, Body: in.Body, State: "open", Labels: in.Labels, User: user, Created: stamp(), Updated: stamp()}
	g.issues[i.Number] = i
	g.world.add("github", user, fmt.Sprintf("opened issue #%d %s", i.Number, i.Title), in, fmt.Sprintf("gh-%d", i.Number))
	w.WriteHeader(http.StatusCreated)
	writeJSON(w, g.issueJSON(i))
}

func (g *gitHub) getIssue(w http.ResponseWriter, r *http.Request, user string) {
	if i := g.issues[num(r)]; i != nil {
		writeJSON(w, g.issueJSON(i))
		return
	}
	if p := g.pulls[num(r)]; p != nil {
		writeJSON(w, g.prIssueJSON(p))
		return
	}
	http.NotFound(w, r)
}

// listIssues lists issues and PRs, as the issues API does, updated since a
// time: what the harness polls for closes and reviews.
func (g *gitHub) listIssues(w http.ResponseWriter, r *http.Request, user string) {
	since := r.URL.Query().Get("since")
	out := []map[string]any{}
	for n := 1; n <= g.next; n++ {
		if i := g.issues[n]; i != nil && i.Updated >= since {
			out = append(out, g.issueJSON(i))
		} else if p := g.pulls[n]; p != nil && p.Updated >= since {
			out = append(out, g.prIssueJSON(p))
		}
	}
	writeJSON(w, out)
}

// listAllComments lists every issue's and PR's comments updated since a
// time, oldest first.
func (g *gitHub) listAllComments(w http.ResponseWriter, r *http.Request, user string) {
	since := r.URL.Query().Get("since")
	out := []map[string]any{}
	for n := 1; n <= g.next; n++ {
		for _, c := range g.comments[n] {
			if c.Time >= since {
				out = append(out, map[string]any{"id": c.ID, "body": c.Body, "user": map[string]string{"login": c.User}, "created_at": c.Time,
					"issue_url": fmt.Sprintf("%s/api/repos/%s/%s/issues/%d", g.base, g.owner, g.repo, n), "html_url": g.url("issues", n)})
			}
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a]["created_at"].(string) < out[b]["created_at"].(string) })
	writeJSON(w, out)
}

func (g *gitHub) updateIssue(w http.ResponseWriter, r *http.Request, user string) {
	i := g.issues[num(r)]
	if i == nil {
		http.NotFound(w, r)
		return
	}
	var in struct{ State, Title *string }
	decode(r, &in)
	if in.Title != nil {
		i.Title = *in.Title
	}
	if in.State != nil && *in.State != i.State {
		i.State, i.Updated = *in.State, stamp()
		g.world.add("github", user, fmt.Sprintf("%s issue #%d", map[string]string{"closed": "closed", "open": "reopened"}[i.State], i.Number), in, fmt.Sprintf("gh-%d", i.Number))
		if i.State == "closed" {
			i.Closed, i.ClosedBy = i.Updated, user
		}
	}
	writeJSON(w, g.issueJSON(i))
}

func (g *gitHub) listComments(w http.ResponseWriter, r *http.Request, user string) {
	out := []map[string]any{}
	for _, c := range g.comments[num(r)] {
		out = append(out, map[string]any{"body": c.Body, "user": map[string]string{"login": c.User}, "created_at": c.Time})
	}
	writeJSON(w, out)
}

func (g *gitHub) createComment(w http.ResponseWriter, r *http.Request, user string) {
	var in struct{ Body string }
	decode(r, &in)
	if g.issues[num(r)] == nil && g.pulls[num(r)] == nil {
		http.NotFound(w, r)
		return
	}
	g.addComment(num(r), user, in.Body)
	w.WriteHeader(http.StatusCreated)
	writeJSON(w, map[string]any{"body": in.Body, "user": map[string]string{"login": user}})
}

// addComment is a comment on an issue or a PR, as GitHub keeps them: in one
// list per number. Called with the lock held.
func (g *gitHub) addComment(n int, user, body string) {
	g.ids++
	g.comments[n] = append(g.comments[n], ghComment{ID: g.ids, User: user, Body: body, Time: stamp()})
	g.world.add("github", user, fmt.Sprintf("commented on #%d: %s", n, firstLine(body)), body, fmt.Sprintf("gh-%d", n))
	if i := g.issues[n]; i != nil {
		i.Updated = stamp()
	} else if p := g.pulls[n]; p != nil {
		p.Updated = stamp()
	}
}

func firstLine(s string) string {
	l, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return l
}

// search answers GitHub's issue search for the qualifiers the harness
// uses (repo:, is:open, is:closed, is:issue, is:pr), and matches every
// other word against the title, body and comments.
func (g *gitHub) search(w http.ResponseWriter, r *http.Request, user string) {
	q := r.URL.Query().Get("q")
	var words []string
	want := map[string]bool{}
	for _, f := range strings.Fields(q) {
		switch {
		case strings.HasPrefix(f, "repo:"):
		case strings.HasPrefix(f, "is:"):
			want[strings.TrimPrefix(f, "is:")] = true
		default:
			words = append(words, f)
		}
	}
	items := []map[string]any{}
	for n := 1; n <= g.next; n++ {
		var doc, state string
		var item map[string]any
		isPR := false
		if i := g.issues[n]; i != nil {
			doc, state, item = i.Title+" "+i.Body, i.State, g.issueJSON(i)
		} else if p := g.pulls[n]; p != nil {
			doc, state, isPR = p.Title+" "+p.Body, p.State, true
			item = map[string]any{"number": n, "title": p.Title, "body": p.Body, "state": p.State, "html_url": g.url("pull", n),
				"pull_request": map[string]any{}, "labels": []any{}}
		} else {
			continue
		}
		for _, c := range g.comments[n] {
			doc += " " + c.Body
		}
		if (want["open"] && state != "open") || (want["closed"] && state != "closed") || (want["issue"] && isPR) || (want["pr"] && !isPR) {
			continue
		}
		if len(words) > 0 && !matchAll(doc, strings.Join(words, " ")) {
			continue
		}
		items = append(items, item)
	}
	g.world.add("github", user, fmt.Sprintf("searched issues for %q: %d found", q, len(items)), nil, "")
	writeJSON(w, map[string]any{"total_count": len(items), "items": items})
}

func (g *gitHub) createPull(w http.ResponseWriter, r *http.Request, user string) {
	var in struct {
		Title, Body, Head, Base string
		Draft                   bool
	}
	decode(r, &in)
	if g.sha("refs/heads/"+in.Head) == "" {
		http.Error(w, `{"message":"Validation Failed: head does not exist"}`, http.StatusUnprocessableEntity)
		return
	}
	if g.sha("refs/heads/"+in.Head) == g.sha("refs/heads/"+in.Base) {
		http.Error(w, `{"message":"Validation Failed: No commits between base and head"}`, http.StatusUnprocessableEntity)
		return
	}
	g.next++
	p := &ghPull{Number: g.next, Title: in.Title, Body: in.Body, Head: in.Head, Base: in.Base, Draft: in.Draft, State: "open", User: user, Created: stamp(), Updated: stamp()}
	g.pulls[p.Number] = p
	g.world.add("github", user, fmt.Sprintf("opened draft PR #%d %s, from %s", p.Number, p.Title, p.Head), in, fmt.Sprintf("gh-%d", p.Number))
	w.WriteHeader(http.StatusCreated)
	writeJSON(w, g.pullJSON(p))
}

func (g *gitHub) getPull(w http.ResponseWriter, r *http.Request, user string) {
	p := g.pulls[num(r)]
	if p == nil {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, g.pullJSON(p))
}

func (g *gitHub) updatePull(w http.ResponseWriter, r *http.Request, user string) {
	p := g.pulls[num(r)]
	if p == nil {
		http.NotFound(w, r)
		return
	}
	var in struct{ Title, Body, State *string }
	decode(r, &in)
	if in.Title != nil && *in.Title != p.Title {
		p.Title = *in.Title
		g.world.add("github", user, fmt.Sprintf("retitled PR #%d: %s", p.Number, p.Title), in, fmt.Sprintf("gh-%d", p.Number))
	}
	if in.Body != nil {
		p.Body = *in.Body
	}
	if in.State != nil && *in.State == "closed" && p.State == "open" {
		g.closePull(p, user)
	}
	writeJSON(w, g.pullJSON(p))
}

func (g *gitHub) closePull(p *ghPull, user string) {
	p.State, p.Updated = "closed", stamp()
	p.Closed, p.ClosedBy = p.Updated, user
	g.world.add("github", user, fmt.Sprintf("closed PR #%d", p.Number), nil, fmt.Sprintf("gh-%d", p.Number))
}

func (g *gitHub) requestReviewers(w http.ResponseWriter, r *http.Request, user string) {
	p := g.pulls[num(r)]
	if p == nil {
		http.NotFound(w, r)
		return
	}
	var in struct{ Reviewers []string }
	decode(r, &in)
	for _, u := range in.Reviewers {
		if !slices.Contains(p.Reviewers, u) {
			p.Reviewers = append(p.Reviewers, u)
		}
	}
	g.world.add("github", user, fmt.Sprintf("requested review on PR #%d from %s", p.Number, strings.Join(in.Reviewers, ", ")), in, fmt.Sprintf("gh-%d", p.Number))
	w.WriteHeader(http.StatusCreated)
	writeJSON(w, g.pullJSON(p))
}

func (g *gitHub) listReviews(w http.ResponseWriter, r *http.Request, user string) {
	p := g.pulls[num(r)]
	if p == nil {
		http.NotFound(w, r)
		return
	}
	out := []map[string]any{}
	for _, rv := range p.Reviews {
		out = append(out, map[string]any{"id": rv.ID, "user": map[string]string{"login": rv.User}, "state": rv.State, "submitted_at": rv.Time})
	}
	writeJSON(w, out)
}

// checkRuns is CI on a commit, as GitHub Actions reports it: one check run.
func (g *gitHub) checkRuns(w http.ResponseWriter, r *http.Request, user string) {
	run := g.statuses[r.PathValue("sha")]
	out := map[string]any{"total_count": 0, "check_runs": []any{}}
	if run != nil {
		cr := map[string]any{"name": "ci", "status": "in_progress", "conclusion": nil}
		if run.State != "pending" {
			cr["status"], cr["conclusion"] = "completed", run.State
			cr["output"] = map[string]string{"title": "", "summary": run.Description}
		}
		out["total_count"], out["check_runs"] = 1, []any{cr}
	}
	writeJSON(w, out)
}

// contents serves a file from a branch, raw, as the contents API does with
// Accept: application/vnd.github.raw.
func (g *gitHub) contents(w http.ResponseWriter, r *http.Request, user string) {
	ref := r.URL.Query().Get("ref")
	if ref == "" {
		ref = "main"
	}
	out, err := g.git("show", ref+":"+r.PathValue("path"))
	if err != nil {
		http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType([]byte(out)))
	w.Write([]byte(out))
}

// attachment serves a file a person attached to a comment.
func (g *gitHub) attachment(w http.ResponseWriter, r *http.Request, user string) {
	data, ok := g.attachments[r.PathValue("id")]
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(data))
	w.Write(data)
}

// attach keeps a file as an attachment, as dropping it into a comment on
// github.com does, and returns its link.
func (g *gitHub) attach(data []byte) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	sum := sha256.Sum256(data)
	id := hex.EncodeToString(sum[:8])
	g.attachments[id] = data
	return g.base + "/git/user-attachments/assets/" + id
}

// graphql answers the one mutation the harness uses.
func (g *gitHub) graphql(w http.ResponseWriter, r *http.Request, user string) {
	var in struct {
		Query     string
		Variables map[string]string
	}
	decode(r, &in)
	if !strings.Contains(in.Query, "markPullRequestReadyForReview") {
		writeJSON(w, map[string]any{"errors": []map[string]string{{"message": "the fixture supports only markPullRequestReadyForReview"}}})
		return
	}
	n, _ := strconv.Atoi(strings.TrimPrefix(in.Variables["id"], "PR_"))
	p := g.pulls[n]
	if p == nil {
		writeJSON(w, map[string]any{"errors": []map[string]string{{"message": "no such pull request"}}})
		return
	}
	p.Draft = false
	g.world.add("github", user, fmt.Sprintf("marked PR #%d ready for review", n), in, fmt.Sprintf("gh-%d", n))
	writeJSON(w, map[string]any{"data": map[string]any{"markPullRequestReadyForReview": map[string]any{"pullRequest": map[string]bool{"isDraft": false}}}})
}

// merge squash-merges: one commit on the base with the head's tree merged
// in, as GitHub's squash does.
func (g *gitHub) merge(w http.ResponseWriter, r *http.Request, user string) {
	p := g.pulls[num(r)]
	if p == nil || p.State != "open" {
		http.Error(w, `{"message":"Pull Request is not mergeable"}`, http.StatusMethodNotAllowed)
		return
	}
	var in struct {
		CommitTitle string `json:"commit_title"`
		SHA         string
	}
	decode(r, &in)
	head := g.sha("refs/heads/" + p.Head)
	if in.SHA != "" && in.SHA != head {
		http.Error(w, `{"message":"Head branch was modified. Review and try the merge again."}`, http.StatusConflict)
		return
	}
	base := g.sha("refs/heads/" + p.Base)
	tree, err := g.git("merge-tree", "--write-tree", base, head)
	if err != nil {
		http.Error(w, `{"message":"Merge conflict"}`, http.StatusMethodNotAllowed)
		return
	}
	commit, err := g.git("-c", "user.name=GitHub", "-c", "user.email=noreply@github.localhost",
		"commit-tree", strings.Fields(tree)[0], "-p", base, "-m", in.CommitTitle)
	if err == nil {
		_, err = g.git("update-ref", "refs/heads/"+p.Base, strings.TrimSpace(commit), base)
	}
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"message":%q}`, err.Error()), http.StatusInternalServerError)
		return
	}
	sha := strings.TrimSpace(commit)
	p.State, p.Merged, p.Updated = "closed", true, stamp()
	p.Closed, p.ClosedBy, p.MergedBy = p.Updated, user, user
	g.world.add("github", user, fmt.Sprintf("squash-merged PR #%d to main: %s", p.Number, in.CommitTitle), in, fmt.Sprintf("gh-%d", p.Number))
	writeJSON(w, map[string]any{"merged": true, "sha": sha})
}

// gitHTTP serves clone and push with git's own http-backend. After a push it
// runs CI on the new head of a PR's branch.
func (g *gitHub) gitHTTP() http.Handler {
	h := &cgi.Handler{
		Path: gitPath(),
		Args: []string{"http-backend"},
		Env:  []string{"GIT_PROJECT_ROOT=" + g.gitRoot, "GIT_HTTP_EXPORT_ALL=1"},
	}
	users := map[string]string{}
	for tok, user := range logins {
		users["Basic "+base64.StdEncoding.EncodeToString([]byte("x-access-token:"+tok))] = user
	}
	return http.StripPrefix("/github/git", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, ok := users[r.Header.Get("Authorization")]
		if !ok {
			w.Header().Set("WWW-Authenticate", `Basic realm="GitHub"`)
			http.Error(w, "Bad credentials", http.StatusUnauthorized)
			return
		}
		if !strings.HasSuffix(r.URL.Path, "/git-receive-pack") {
			h.ServeHTTP(w, r)
			return
		}
		before := g.refs()
		h.ServeHTTP(w, r)
		g.pushed(before, g.refs(), user)
	}))
}

func (g *gitHub) refs() map[string]string {
	out, _ := g.git("for-each-ref", "--format=%(refname) %(objectname)", "refs/heads/")
	refs := map[string]string{}
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		if ref, sha, ok := strings.Cut(l, " "); ok {
			refs[ref] = sha
		}
	}
	return refs
}

func (g *gitHub) pushed(before, after map[string]string, user string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	var refs []string
	for ref := range after {
		refs = append(refs, ref)
	}
	sort.Strings(refs)
	for _, ref := range refs {
		sha := after[ref]
		if before[ref] == sha {
			continue
		}
		branch := strings.TrimPrefix(ref, "refs/heads/")
		subject, _ := g.git("log", "-1", "--format=%s", sha)
		var pr *ghPull
		for _, p := range g.pulls {
			if p.Head == branch && p.State == "open" {
				pr = p
			}
		}
		refID := ""
		if pr != nil {
			refID = fmt.Sprintf("gh-%d", pr.Number)
		}
		g.world.add("git", user, fmt.Sprintf("pushed %s to %s: %s", short(sha), branch, strings.TrimSpace(subject)), nil, refID)
		if pr != nil {
			g.ci.start(sha, pr.Number)
		}
	}
}

func short(s string) string {
	if len(s) > 7 {
		return s[:7]
	}
	return s
}

func gitPath() string {
	p, err := exec.LookPath("git")
	if err != nil {
		return "git"
	}
	return p
}

// Your actions, which the story takes as Alex.

func (g *gitHub) review(pr int, state string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	p := g.pulls[pr]
	if p == nil || p.State != "open" {
		return fmt.Errorf("PR #%d is not open", pr)
	}
	g.ids++
	p.Reviews = append(p.Reviews, ghReview{ID: g.ids, User: g.owner, State: state, Time: stamp()})
	p.Updated = stamp()
	words := map[string]string{"APPROVED": "approved", "CHANGES_REQUESTED": "requested changes on"}[state]
	g.world.add("you", "alex", fmt.Sprintf("%s PR #%d", words, pr), nil, fmt.Sprintf("gh-%d", pr))
	return nil
}

func (g *gitHub) comment(n int, body string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.addComment(n, g.owner, body)
}

func (g *gitHub) closeAsYou(pr int) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	p := g.pulls[pr]
	if p == nil || p.State != "open" {
		return fmt.Errorf("PR #%d is not open", pr)
	}
	g.closePull(p, g.owner)
	return nil
}

// pushMain commits files to main as Alex, as a person pushing straight to
// main would.
func (g *gitHub) pushMain(files map[string]string, message string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	before := g.sha("refs/heads/main")
	idx := filepath.Join(os.TempDir(), fmt.Sprintf("fixture-index-%d", os.Getpid()))
	defer os.Remove(idx)
	env := append(os.Environ(), "GIT_INDEX_FILE="+idx)
	run := func(stdin string, args ...string) (string, error) {
		cmd := exec.Command("git", append([]string{"-c", "user.name=Alex Morgan", "-c", "user.email=alex@example.localhost"}, args...)...)
		cmd.Dir, cmd.Env, cmd.Stdin = g.bare(), env, strings.NewReader(stdin)
		out, err := cmd.Output()
		return strings.TrimSpace(string(out)), err
	}
	if _, err := run("", "read-tree", "main"); err != nil {
		return err
	}
	for path, text := range files {
		blob, err := run(text, "hash-object", "-w", "--stdin")
		if err != nil {
			return err
		}
		if _, err := run("", "update-index", "--add", "--cacheinfo", "100644,"+blob+","+path); err != nil {
			return err
		}
	}
	tree, err := run("", "write-tree")
	if err != nil {
		return err
	}
	commit, err := run("", "commit-tree", tree, "-p", before, "-m", message)
	if err != nil {
		return err
	}
	if _, err := run("", "update-ref", "refs/heads/main", commit, before); err != nil {
		return err
	}
	g.world.add("you", "alex", fmt.Sprintf("pushed %s to main: %s", short(commit), message), nil, "")
	return nil
}

// seedRepo makes the sample monorepo's bare repository from the seed
// files, as one commit on main.
func (g *gitHub) seedRepo(files map[string][]byte) error {
	work, err := os.MkdirTemp("", "fixture-seed-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	for name, b := range files {
		p := filepath.Join(work, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		mode := os.FileMode(0o644)
		if strings.Contains(name, "/harness/tools/") || strings.HasPrefix(name, "harness/tools/") {
			mode = 0o755
		}
		if err := os.WriteFile(p, b, mode); err != nil {
			return err
		}
	}
	run := func(dir string, args ...string) error {
		cmd := exec.Command("git", append([]string{"-c", "user.name=Alex Morgan", "-c", "user.email=alex@example.localhost", "-c", "init.defaultBranch=main"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, out)
		}
		return nil
	}
	os.MkdirAll(filepath.Dir(g.bare()), 0o755)
	for _, step := range [][]string{
		{g.gitRoot, "init", "--quiet", "--bare", g.bare()},
		{g.bare(), "config", "http.receivepack", "true"},
		{work, "init", "--quiet"},
		{work, "add", "-A"},
		{work, "commit", "--quiet", "-m", "chore: start the sample monorepo"},
		{work, "push", "--quiet", g.bare(), "HEAD:refs/heads/main"},
	} {
		if err := run(step[0], step[1:]...); err != nil {
			return err
		}
	}
	return nil
}

// view is the fake GitHub as the story page shows it.
type ghView struct {
	Main   []string `json:"main"`
	Readme string   `json:"readme"`
	Items  []ghItem `json:"items"`
	CI     []*ciRun `json:"ci"`
}

type ghItem struct {
	Number   int         `json:"number"`
	Kind     string      `json:"kind"` // issue, pr
	Title    string      `json:"title"`
	State    string      `json:"state"` // open, closed, merged, draft
	Labels   []string    `json:"labels"`
	Branch   string      `json:"branch,omitempty"`
	CI       string      `json:"ci,omitempty"`
	Reviews  []ghReview  `json:"reviews"`
	Comments []ghComment `json:"comments"`
	Diff     string      `json:"diff,omitempty"`
}

func (g *gitHub) view() ghView {
	g.mu.Lock()
	defer g.mu.Unlock()
	log, _ := g.git("log", "--format=%h %s", "-n", "12", "main")
	readme, _ := g.git("show", "main:README.md")
	v := ghView{Main: strings.Split(strings.TrimSpace(log), "\n"), Readme: readme, Items: []ghItem{}, CI: g.ci.recent()}
	for n := g.next; n >= 1; n-- {
		cs := append([]ghComment{}, g.comments[n]...)
		if i := g.issues[n]; i != nil {
			v.Items = append(v.Items, ghItem{Number: n, Kind: "issue", Title: i.Title, State: i.State, Labels: append([]string{}, i.Labels...), Reviews: []ghReview{}, Comments: cs})
		}
		if p := g.pulls[n]; p != nil {
			st := p.State
			if p.Merged {
				st = "merged"
			} else if p.Draft && st == "open" {
				st = "draft"
			}
			head := g.sha("refs/heads/" + p.Head)
			ci := "pending"
			if run := g.statuses[head]; run != nil {
				ci = run.State
			}
			diff := ""
			if p.State == "open" {
				diff, _ = g.git("diff", "main..."+head)
				if len(diff) > 3000 {
					diff = diff[:3000] + "\n…"
				}
			}
			v.Items = append(v.Items, ghItem{Number: n, Kind: "pr", Title: p.Title, State: st, Labels: []string{}, Branch: p.Head, CI: ci,
				Reviews: append([]ghReview{}, p.Reviews...), Comments: cs, Diff: diff})
		}
	}
	return v
}
