package shell

import (
	"os"
	"path/filepath"
	"testing"
)

func TestServersAlwaysHaveThisComputer(t *testing.T) {
	dir := t.TempDir()
	l := loadServers(dir)
	if got := l.list(); len(got) != 1 || got[0].ID != Local {
		t.Fatalf("a new list: %+v, want only this computer", got)
	}
	if l.selected().ID != Local {
		t.Fatalf("selected %q, want this computer", l.selected().ID)
	}
	if err := l.remove(Local); err == nil {
		t.Fatal("this computer was removed")
	}
	if err := l.add(Server{Name: "spark", URL: "https://spark.example"}); err != nil {
		t.Fatal(err)
	}
	if got := l.selected(); got.Name != "spark" {
		t.Fatalf("selected %+v after adding a server, want it", got)
	}

	// Saved, and read again: this computer comes first, once, whatever
	// the file says.
	l2 := loadServers(dir)
	got := l2.list()
	if len(got) != 2 || got[0].ID != Local || got[1].Name != "spark" || l2.selected().Name != "spark" {
		t.Fatalf("read again: %+v, selected %+v", got, l2.selected())
	}
	if err := l2.remove(got[1].ID); err != nil {
		t.Fatal(err)
	}
	if l2.selected().ID != Local {
		t.Fatalf("removing the selected server selected %q, want this computer", l2.selected().ID)
	}

	// A file from before, without this computer, and one selected that is
	// gone.
	os.WriteFile(filepath.Join(dir, "servers.json"), []byte(`{"servers":[{"id":"a","name":"A","url":"https://a.example"}],"selected":"b"}`), 0o600)
	l3 := loadServers(dir)
	if got := l3.list(); len(got) != 2 || got[0].ID != Local || got[1].ID != "a" || l3.selected().ID != Local {
		t.Fatalf("an old file: %+v, selected %q", got, l3.selected().ID)
	}
}
