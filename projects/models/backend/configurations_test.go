package backend

import (
	"crypto/sha256"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestConfigurationSwitch(t *testing.T) {
	m, e := library(t)
	m.devices = []Device{{ID: "0", Index: "0", Vendor: "NVIDIA", Name: "H100"}}
	c := m.models["test/A"].Config
	c.Key = ""
	c.Name = "Second"
	c.Engine = "SGLang"
	c.Revision = strings.Repeat("b", 40)
	key, err := m.Save(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.Save(t.Context(), c); err == nil {
		t.Fatal("duplicate name accepted")
	}
	_, release, err := m.acquire(t.Context(), key, "Start")
	if err != nil {
		t.Fatal(err)
	}
	if m.route(c.ID).Key == key {
		t.Fatal("private start changed route")
	}
	if err = m.Enable(key, true); err != nil {
		t.Fatal(err)
	}
	if m.route(c.ID).Key != key || m.models[c.ID].Enabled {
		t.Fatal("multiple gateway routes")
	}
	release()
	_, done, err := m.acquire(t.Context(), key, "Unload")
	if err != nil {
		t.Fatal(err)
	}
	done()
	if e.stops.Load() != 1 || len(m.running) != 0 {
		t.Fatal("unload targeted the wrong container")
	}
	if !m.models[key].Enabled {
		t.Fatal("unload disabled gateway")
	}
	restored := newManager(m.db)
	defer restored.ServiceShutdown()
	if restored.route(c.ID).Key != key || restored.models[key].Commit != c.Revision {
		t.Fatal("selection did not survive restart")
	}
	if err = m.Enable(c.ID, true); err != nil {
		t.Fatal(err)
	}
	if m.route(c.ID).Commit != strings.Repeat("a", 40) {
		t.Fatal("rollback changed original revision")
	}
}

func TestLegacySettings(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	apply := func(name string) {
		data, err := os.ReadFile(filepath.Join("..", "database", name))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec(string(data)); err != nil {
			t.Fatal(err)
		}
	}
	apply("001_catalogue.sql")
	_, err = db.Exec(`INSERT INTO models(id,settings,commit_hash,enabled,prepared) VALUES('test/A','{"id":"test/A","profile":"Spark Flash","revision":"main","image":"test:1"}',?,1,1)`, strings.Repeat("a", 40))
	if err != nil {
		t.Fatal(err)
	}
	apply("002_configurations.sql")
	m := newManager(db)
	defer m.ServiceShutdown()
	v := m.route("test/A")
	if v == nil || !v.HostIPC || !v.Unconfined || !v.Tested || !strings.Contains(v.Arguments, "--moe-backend=b12x") {
		t.Fatal("legacy settings lost")
	}
}

func TestRecipes(t *testing.T) {
	m, _ := library(t)
	c := m.models["test/A"].Config
	c.ID = "nvidia/Qwen3.6-35B-A3B-NVFP4"
	c.Engine = "SGLang"
	c.Revision = strings.Repeat("a", 40)
	m.devices = []Device{{ID: "0", Index: "0", Vendor: "NVIDIA", Name: "NVIDIA GB10"}}
	recipes, err := m.Recommend(t.Context(), c)
	if err != nil || len(recipes) == 0 {
		t.Fatalf("missing GB10 recipe: %v", err)
	}
	if recipes[0].Settings.Memory != 80 {
		t.Fatal("memory value not imported")
	}
	preview, err := m.Preview(recipes[0].Settings)
	if err != nil || !strings.Contains(preview, "serve --enable-metrics --model-path "+c.ID) {
		t.Fatal(preview, err)
	}
	m.devices[0].Name = "NVIDIA H100"
	recipes, err = m.Recommend(t.Context(), c)
	if err != nil || slices.ContainsFunc(recipes, func(r Recipe) bool { return r.Hardware == "RTX Spark" }) {
		t.Fatal("wrong hardware")
	}
	c.Engine = "vLLM"
	recipe := launchRecipe{Argv: []string{"vllm", "serve", c.ID, "--gpu-memory-utilization", "0.5", "--max-model-len", "262144", "--trust-remote-code", "--tensor-parallel-size", "1"}, Env: map[string]string{"VLLM_USE_RUST_FRONTEND": "1"}}
	settings, ok := recipe.config(c, 1, "NVIDIA")
	if !ok || settings.Memory != 50 || settings.Context != 262144 || settings.Environment != "VLLM_USE_RUST_FRONTEND=1" {
		t.Fatal(settings)
	}
	settings.Arguments += "\n--port=9000"
	if _, err = m.Preview(settings); err == nil {
		t.Fatal("managed option accepted")
	}
	recipe.Argv[2] = "test/other"
	if _, ok = recipe.config(c, 1, "NVIDIA"); ok {
		t.Fatal("wrong model accepted")
	}
}

func TestBranchUpdateKeepsPreviousRevision(t *testing.T) {
	m, _ := library(t)
	old, newHash := strings.Repeat("a", 40), strings.Repeat("b", 40)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			commit := newHash
			if strings.HasSuffix(r.URL.Path, old) {
				commit = old
			}
			fmt.Fprintf(w, `{"sha":"%s","siblings":[{"rfilename":"model.safetensors","size":7,"lfs":{"sha256":"%x"}}]}`, commit, sha256.Sum256([]byte("weights")))
			return
		}
		fmt.Fprint(w, "weights")
	}))
	defer server.Close()
	m.hub = &hub{base: server.URL, cache: t.TempDir()}
	download := func(ref string) {
		t.Helper()
		if err := m.Download("test/A", ref); err != nil {
			t.Fatal(err)
		}
		deadline := time.After(3 * time.Second)
		for {
			m.mu.Lock()
			ch := m.changed
			done := m.jobs[storageJob("test/A")] == nil
			failure := m.downloads["test/A"]
			m.mu.Unlock()
			if done {
				if failure != nil {
					t.Fatal(failure.Problem)
				}
				return
			}
			select {
			case <-ch:
			case <-deadline:
				t.Fatal("waiting for download")
			}
		}
	}
	download(old)
	if _, err := m.db.Exec("INSERT INTO follows(model,branch,revision) VALUES('test/A','main',?),('test/A','stable',?)", old, old); err != nil {
		t.Fatal(err)
	}
	if err := m.CheckUpdates(t.Context()); err != nil {
		t.Fatal(err)
	}
	if m.updates[0].Latest != newHash {
		t.Fatal("missing update")
	}
	if err := m.follow(Action{Op: "dismiss", ID: "test/A", Value: "main", Revision: newHash, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := m.CheckUpdates(t.Context()); err != nil || m.updates[0].Dismissed != newHash {
		t.Fatal("Dismissal lost", err)
	}
	m.updates[1].Latest = old
	download(newHash)
	if len(m.snapshots) != 2 || m.cacheBytes != 7 || m.snapshots[0].Reclaim != 0 {
		t.Fatal(m.snapshots)
	}
	if m.updates[0].Current != newHash || m.updates[1].Current != old || m.route("test/A").Commit != old {
		t.Fatal("changed unrelated branch or active selection")
	}
	if err := m.KeepOffline("test/A", newHash, true); err != nil {
		t.Fatal(err)
	}
	if m.RemoveRevision("test/A", newHash) == nil || m.RemoveRevision("test/A", old) == nil {
		t.Fatal("removed protected or enabled revision")
	}
}

func TestExternalCache(t *testing.T) {
	h := hub{cache: t.TempDir()}
	s := filepath.Join(h.repo("test/other"), "snapshots", strings.Repeat("b", 40))
	if err := os.MkdirAll(s, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s, "config.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	items, err := h.scan()
	if err != nil || len(items) != 1 || items[0].Complete {
		t.Fatal(items, err)
	}
	if err := os.WriteFile(filepath.Join(s, "model.safetensors"), []byte("weight"), 0600); err != nil {
		t.Fatal(err)
	}
	items, err = h.scan()
	if err != nil || len(items) != 1 || !items[0].Complete || items[0].Verified || items[0].Reclaim != 8 {
		t.Fatal(items, err)
	}
	if err := os.RemoveAll(s); err != nil {
		t.Fatal(err)
	}
	items, err = h.scan()
	if err != nil || len(items) != 0 {
		t.Fatal(items, err)
	}
}
