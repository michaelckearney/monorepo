// Package backend is the sample's one service: a to-do list, kept in memory
// while the app runs.
package backend

import (
	"context"
	"strings"
	"sync"

	desktop "github.com/michaelckearney/monorepo/framework"
)

func Services() []desktop.Service {
	return []desktop.Service{desktop.NewService(&Todos{})}
}

// Item is one thing to do.
type Item struct {
	ID   int    `json:"id"`
	Text string `json:"text"`
	Done bool   `json:"done"`
}

// Todos is the list, oldest first.
type Todos struct {
	mu    sync.Mutex
	items []Item
	next  int
}

// List is every item. A page watches it with useLive, and gets the new list
// whenever it changes.
func (t *Todos) List(ctx context.Context) []Item {
	desktop.Watch(ctx, "todos")
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]Item{}, t.items...)
}

// changed tells the pages watching List.
func (t *Todos) changed() { desktop.Changed("todos") }

// Add adds an item, unless its text is blank.
func (t *Todos) Add(text string) {
	t.mu.Lock()
	if text = strings.TrimSpace(text); text != "" {
		t.next++
		t.items = append(t.items, Item{ID: t.next, Text: text})
	}
	t.mu.Unlock()
	t.changed()
}

// Toggle marks an item done, or not done again.
func (t *Todos) Toggle(id int) {
	t.mu.Lock()
	for i := range t.items {
		if t.items[i].ID == id {
			t.items[i].Done = !t.items[i].Done
		}
	}
	t.mu.Unlock()
	t.changed()
}

// Remove takes an item off the list.
func (t *Todos) Remove(id int) {
	t.mu.Lock()
	for i := range t.items {
		if t.items[i].ID == id {
			t.items = append(t.items[:i], t.items[i+1:]...)
			break
		}
	}
	t.mu.Unlock()
	t.changed()
}
