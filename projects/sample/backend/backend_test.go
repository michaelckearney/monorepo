package backend

import "testing"

func TestTodos(t *testing.T) {
	var td Todos
	td.Add("  ")
	items := td.Add("Buy milk")
	items = td.Add("Call Sam")
	if len(items) != 2 || items[0].Text != "Buy milk" {
		t.Fatalf("after adding: %+v", items)
	}
	if items = td.Toggle(items[0].ID); !items[0].Done || items[1].Done {
		t.Fatalf("after toggling: %+v", items)
	}
	if items = td.Remove(items[0].ID); len(items) != 1 || items[0].Text != "Call Sam" {
		t.Fatalf("after removing: %+v", items)
	}
}
