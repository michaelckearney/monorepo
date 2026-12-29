package backend

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	desktop "github.com/michaelckearney/monorepo/framework"
)

func TestNodeRouting(t *testing.T) {
	local, e := library(t)
	remote, other := library(t)
	for _, item := range []struct {
		e    *testEngine
		name string
	}{{e, "local"}, {other, "remote"}} {
		name := item.name
		engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "" || r.Header.Get("X-Models-Configuration") != "" || r.Header.Get("Cookie") != "" {
				t.Error("forwarded private headers")
			}
			fmt.Fprint(w, name)
		}))
		defer engine.Close()
		item.e.address = engine.URL
	}
	remote.hub = &hub{cache: t.TempDir()}
	remote.snapshots = []Snapshot{{ID: "test/A", Commit: remote.models["test/A"].Commit, Complete: true}}
	agent := httptest.NewServer(agentHandler(remote, func(r *http.Request) bool { return r.Header.Get("Authorization") == "Bearer internal" }))
	defer agent.Close()
	worker := &node{id: "remote", name: "Remote", link: connection{address: agent.URL, token: "internal"}}
	if err := worker.update(t.Context()); err != nil {
		t.Fatal(err)
	}
	db := desktop.TestDB(t)
	if _, err := db.Exec("INSERT INTO nodes(id,name) VALUES('local','Local'),('remote','Remote')"); err != nil {
		t.Fatal(err)
	}
	c := &Control{db: db, nodes: map[string]*node{"local": {id: "local", name: "Local", local: local}, "remote": worker}, routes: map[string]Route{}, api: API{Network: true, Token: "key"}}
	request := func(token string, code int, body string) {
		t.Helper()
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"test/A"}`))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Cookie", "secret")
		response := httptest.NewRecorder()
		c.serveAPI(response, req)
		if response.Code != code || !strings.Contains(response.Body.String(), body) {
			t.Fatalf("got %d %s", response.Code, response.Body.String())
		}
	}
	request("wrong", 401, "API key")
	request("key", 404, "disabled")
	for _, name := range []string{"local", "remote", "local"} {
		if _, err := c.Act(t.Context(), name, Action{Op: "enable", Key: "test/A", Enabled: true}); err != nil {
			t.Fatal(err)
		}
		request("key", 200, name)
		if len(c.routes) != 1 {
			t.Fatal("duplicate route")
		}
		var selected string
		if err := db.QueryRow("SELECT node FROM routes WHERE model='test/A'").Scan(&selected); err != nil || selected != name {
			t.Fatal("missing durable selection", err)
		}
	}
	if _, err := c.Act(t.Context(), "remote", Action{Op: "enable", Key: "test/A", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	worker.mu.Lock()
	worker.link = connection{}
	worker.mu.Unlock()
	request("key", 503, "unavailable")
	if _, err := c.Act(t.Context(), "local", Action{Op: "enable", Key: "test/A", Enabled: true}); err == nil {
		t.Fatal("expected warning about unreachable previous node")
	}
	request("key", 200, "local")
	if err := c.Withdraw(t.Context(), c.routes["test/A"]); err != nil {
		t.Fatal(err)
	}
	request("key", 404, "disabled")
	if err := c.RemoveNode(t.Context(), "remote", false, false); err != nil {
		t.Fatal(err)
	}
	if _, err := c.get("remote"); err == nil {
		t.Fatal("Offline node remains registered")
	}
}
func TestNodeAuthentication(t *testing.T) {
	m, _ := library(t)
	h := agentHandler(m, func(r *http.Request) bool { return r.Header.Get("Authorization") == "Bearer agent" })
	for _, path := range []string{"/node/action", "/node/v1/models"} {
		req := httptest.NewRequest("POST", path, strings.NewReader(`{"op":"snapshot"}`))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != 401 {
			t.Fatal(w.Code)
		}
	}
}

func TestShardDiscovery(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	one, two := "model-00001-of-00002.safetensors", "model-00002-of-00002.safetensors"
	write(one, "a")
	if completeWeights(dir, []string{filepath.Join(dir, one)}) {
		t.Fatal("accepted one shard")
	}
	write(two, "b")
	weights := []string{filepath.Join(dir, one), filepath.Join(dir, two)}
	if !completeWeights(dir, weights) {
		t.Fatal("rejected complete shards")
	}
	write("model.safetensors.index.json", `{"weight_map":{"a":"missing.safetensors"}}`)
	if completeWeights(dir, weights) {
		t.Fatal("accepted missing indexed shard")
	}
}

func TestNodeMigration(t *testing.T) {
	db := desktop.TestDB(t)
	if _, err := db.Exec("INSERT INTO configurations(key,model,revision,name,settings,enabled) VALUES('one','test/A','abc','Default','{}',1)"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("DROP TABLE routes; DROP TABLE nodes; DROP TABLE api"); err != nil {
		t.Fatal(err)
	}
	sql, err := os.ReadFile("../database/003_nodes.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(context.Background(), string(sql)); err != nil {
		t.Fatal(err)
	}
	var node, key string
	if err = db.QueryRow("SELECT node,configuration FROM routes WHERE model='test/A'").Scan(&node, &key); err != nil || node != "local" || key != "one" {
		t.Fatal(node, key, err)
	}
}
