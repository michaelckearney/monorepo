package server

import (
	"encoding/json"
	desktop "github.com/michaelckearney/monorepo/framework"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHandoffImportsOnlyOnce(t *testing.T) {
	db := desktop.TestDB(t)
	dir := t.TempDir()
	h := Handoff{Main: strings.Repeat("a", 40), Items: []*Item{{Issue: 4, PR: 5, State: "open", Branch: "work"}}, Tasks: []*Task{{ID: "t", ItemN: 4, Bot: "implementer", Band: "queued"}}, Seq: 6}
	raw, err := json.Marshal(h)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "handoff.json")
	for range 2 {
		if err := os.WriteFile(file, raw, 0600); err != nil {
			t.Fatal(err)
		}
		if err := importHandoff(db, dir); err != nil {
			t.Fatal(err)
		}
	}
	s := &Server{db: &store{db: db, changed: func() {}}}
	s.recover()
	if len(s.items) != 1 || len(s.tasks) != 1 || s.tasks[0].Item != s.items[0] || s.db.get("main") != h.Main || s.seq != 6 {
		t.Fatal("the handoff lost tracked work")
	}
}

func TestBadHandoffLeavesNoPartialState(t *testing.T) {
	db := desktop.TestDB(t)
	dir := t.TempDir()
	h := Handoff{Main: strings.Repeat("b", 40), Items: []*Item{{Issue: 4, PR: 5, State: "open", Branch: "work"}}, Tasks: []*Task{{ID: "t", ItemN: 7, Bot: "implementer", Band: "queued"}}}
	raw, _ := json.Marshal(h)
	if err := os.WriteFile(filepath.Join(dir, "handoff.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := importHandoff(db, dir); err == nil {
		t.Fatal("accepted an orphan task")
	}
	s := &store{db: db}
	if len(s.loadItems()) != 0 || s.get("main") != "" {
		t.Fatal("partial import")
	}
}
