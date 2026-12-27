package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
)

// A handoff moves only live work into a fresh server. The last observed
// main lets the normal poller process the changes made during the outage.
type Handoff struct {
	Main  string
	Items []*Item
	Tasks []*Task
	Seq   int
}

var commitID = regexp.MustCompile("^[a-f0-9]{40}$")

func importHandoff(db *sql.DB, dir string) error {
	path := filepath.Join(dir, "handoff.json")
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var h Handoff
	if err := json.Unmarshal(b, &h); err != nil {
		return fmt.Errorf("handoff: %w", err)
	}
	if !commitID.MatchString(h.Main) {
		return errors.New("handoff needs the last observed main commit")
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var seen int
	if err := tx.QueryRow("SELECT count(*) FROM meta WHERE key='handoff'").Scan(&seen); err != nil {
		return err
	}
	if seen != 0 {
		return os.Remove(path)
	}
	var existing int
	if err := tx.QueryRow("SELECT (SELECT count(*) FROM items)+(SELECT count(*) FROM tasks)+(SELECT count(*) FROM meta WHERE key='main')").Scan(&existing); err != nil {
		return err
	}
	if existing != 0 {
		return errors.New("handoff requires an empty server")
	}
	open := map[int]bool{}
	for _, it := range h.Items {
		if it == nil || it.State != "open" || it.Issue <= 0 || it.PR <= 0 || it.Branch == "" || open[it.Issue] {
			return errors.New("invalid open item in handoff")
		}
		open[it.Issue] = true
		raw, err := json.Marshal(it)
		if err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO items(issue,data) VALUES(?,?)", it.Issue, string(raw)); err != nil {
			return err
		}
	}
	for _, t := range h.Tasks {
		if t == nil || t.ID == "" || t.Band != "queued" || t.ItemN != 0 && !open[t.ItemN] {
			return errors.New("invalid queued task in handoff")
		}
		raw, err := json.Marshal(t)
		if err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO tasks(id,data) VALUES(?,?)", t.ID, string(raw)); err != nil {
			return err
		}
	}
	for key, value := range map[string]string{"main": h.Main, "seq": fmt.Sprint(h.Seq), "handoff": h.Main} {
		if _, err := tx.Exec("INSERT INTO meta(key,value) VALUES(?,?)", key, value); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return os.Remove(path)
}
