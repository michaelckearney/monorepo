package backend

import (
	"context"
	"testing"
)

func TestTodos(t *testing.T) {
	var td Todos
	ctx := context.Background()
	td.Add("  ")
	td.Add("Buy milk")
	td.Add("Call Sam")
	items := td.List(ctx)
	if len(items) != 2 || items[0].Text != "Buy milk" {
		t.Fatalf("after adding: %+v", items)
	}
	td.Toggle(items[0].ID)
	if items = td.List(ctx); !items[0].Done || items[1].Done {
		t.Fatalf("after toggling: %+v", items)
	}
	td.Remove(items[0].ID)
	if items = td.List(ctx); len(items) != 1 || items[0].Text != "Call Sam" {
		t.Fatalf("after removing: %+v", items)
	}
}
