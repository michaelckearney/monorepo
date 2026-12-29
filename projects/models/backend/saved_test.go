package backend

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	desktop "github.com/michaelckearney/monorepo/framework"
)

func TestRecipeInstallations(t *testing.T) {
	m, e := library(t)
	m.devices = []Device{{ID: "0", Index: "0", Vendor: "NVIDIA"}, {ID: "1", Index: "1", Vendor: "NVIDIA"}}
	m.hub = &hub{cache: t.TempDir()}
	m.snapshots = []Snapshot{{ID: "test/A", Commit: strings.Repeat("a", 40), Complete: true}}
	c := &Control{db: desktop.TestDB(t), nodes: map[string]*node{"local": {id: "local", local: m}}, routes: map[string]Route{}}
	if _, err := c.db.Exec("INSERT INTO nodes(id,name) VALUES('local','Local')"); err != nil {
		t.Fatal(err)
	}
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || string(body["model"]) != `"test/A"` || string(body["seed"]) != "9223372036854775807" {
			t.Error("Incorrect request body", body, err)
		}
	}))
	defer engine.Close()
	e.address = engine.URL
	cfg := m.models["test/A"].Config
	cfg.Count = 1
	cfg.Revision = m.models["test/A"].Commit
	cfg.Image = "vllm/test@sha256:" + strings.Repeat("b", 64)
	cfg.Arguments = "--max-num-seqs=8\n--dtype bfloat16\n--other=custom"
	cfg, err := c.ParseOptions(cfg)
	if err != nil || cfg.MaxSequences != 8 || cfg.DType != "bfloat16" || cfg.Arguments != "--other=custom" {
		t.Fatal(cfg, err)
	}
	for i, alias := range []string{"chat", "reasoning"} {
		cfg.Name = alias
		id, err := c.SaveRecipe(t.Context(), SavedRecipe{Settings: cfg})
		if err != nil {
			t.Fatal(err)
		}
		text, err := c.ExportRecipe(id)
		if err != nil || strings.Contains(text, "devices:") || strings.Contains(text, "alias:") {
			t.Fatal(text, err)
		}
		imported, err := c.ImportRecipe(text)
		if err != nil || imported != portable(cfg) {
			t.Fatal(imported, err)
		}
		if _, err := c.ImportRecipe(text + "devices: 0\n"); err == nil {
			t.Fatal("accepted a node assignment")
		}
		if err := c.Install(t.Context(), "local", id, 1, "0,1"); err == nil {
			t.Fatal("wrong device count")
		}
		if err := c.Install(t.Context(), "local", id, 1, string(rune('0'+i))); err != nil {
			t.Fatal(err)
		}
		m.work.Wait()
		state, err := c.Snapshot(t.Context(), "local")
		if err != nil {
			t.Fatal(err)
		}
		var installed Model
		for _, v := range state.Models {
			if v.RecipeID == id {
				installed = v
			}
		}
		if installed.Version != 1 {
			t.Fatal("installation failed", state.Downloads)
		}
		if _, err := c.Act(t.Context(), "local", Action{Op: "enable", Key: installed.Key, Enabled: true, Value: alias}); err != nil {
			t.Fatal(err)
		}
		next := cfg
		next.Context = 4096
		if _, err := c.SaveRecipe(t.Context(), SavedRecipe{ID: id, Version: 1, Settings: next}); err != nil {
			t.Fatal(err)
		}
		if m.models[installed.Key].Context != cfg.Context {
			t.Fatal("edit modified an installation")
		}
	}
	if len(c.routes) != 2 {
		t.Fatal(c.routes)
	}
	for _, alias := range []string{"chat", "reasoning"} {
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"`+alias+`","seed":9223372036854775807}`))
		response := httptest.NewRecorder()
		c.serveAPI(response, req)
		if response.Code != 200 {
			t.Fatal(response.Code, response.Body.String())
		}
	}
	if e.starts.Load() != 2 || e.stops.Load() != 1 || len(m.running) != 1 {
		t.Fatal("expected one switch across disjoint devices")
	}
	restored := newManager(m.db)
	defer restored.ServiceShutdown()
	if restored.route("chat") == nil || restored.route("reasoning") == nil {
		t.Fatal("published aliases lost on restart")
	}
}

func TestAdoptExistingRecipe(t *testing.T) {
	m, _ := library(t)
	c := &Control{db: desktop.TestDB(t)}
	v := *m.models["test/A"]
	if err := c.adopt("local", v); err != nil {
		t.Fatal(err)
	}
	id := recipeID("local", v)
	saved, err := c.recipe(id)
	if err != nil || saved.Settings.Devices != "" || saved.Settings.Revision != v.Commit {
		t.Fatal(saved, err)
	}
	saved.Settings.Name = "Changed"
	saved.Settings.Image = "vllm/test@sha256:" + strings.Repeat("b", 64)
	if _, err := c.SaveRecipe(t.Context(), saved); err != nil {
		t.Fatal(err)
	}
	if err := c.adopt("local", v); err != nil {
		t.Fatal(err)
	}
	next, err := c.recipe(id)
	if err != nil || next.Version != 2 || next.Settings.Name != "Changed" {
		t.Fatal(next, err)
	}
}
