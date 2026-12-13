package server

import (
	"path/filepath"
	"testing"
)

func TestHist(t *testing.T) {
	st, err := openStore(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	thread := "https://chat/t/1"
	// The thread that led to the item, then another thread, then the item.
	st.audit(entry{Actor: "you", Platform: "messaging", Text: "Add **dates**", Link: thread})
	st.audit(entry{Actor: "chat", Platform: "messaging", Text: "On it.\n\nI'll open an item.", Link: thread})
	st.audit(entry{Actor: "you", Platform: "messaging", Text: "something else", Link: "https://chat/t/2"})
	st.audit(entry{Actor: "chat", Platform: "issues", Item: 7, Text: "opened #7 Dates, from your ask"})
	st.audit(entry{Actor: "impl", Platform: "issues", Item: 7, Text: "commented: Done.\n\n- one\n- two"})
	st.audit(entry{Actor: "ci", Platform: "git", Item: 7, Text: "CI passed on #8"})
	// Later in the same thread, after the item opened: not what led to it.
	st.audit(entry{Actor: "you", Platform: "messaging", Text: "thanks", Link: thread})

	got := st.hist(&Item{Issue: 7, Thread: &Thread{Link: thread}})
	type h struct {
		actor, text string
		said        bool
	}
	want := []h{
		{"you", "Add **dates**", true},
		{"chat", "On it.\n\nI'll open an item.", true},
		{"chat", "opened #7 Dates, from your ask", false},
		{"impl", "Done.\n\n- one\n- two", true},
		{"ci", "CI passed on #8", false},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d entries, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		if g := (h{got[i].Actor, got[i].Text, got[i].Said}); g != w {
			t.Errorf("entry %d is %+v, want %+v", i, g, w)
		}
		if got[i].Time == "" || got[i].Time[4] != '-' {
			t.Errorf("entry %d's time is %q, want a date and time", i, got[i].Time)
		}
	}

	// An item from discovery has no thread.
	if got := st.hist(&Item{Issue: 7}); len(got) != 3 {
		t.Errorf("without a thread, got %d entries, want 3", len(got))
	}
}
