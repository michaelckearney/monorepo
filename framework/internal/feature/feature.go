// Package feature is the native features an app adds to its desktop app:
// Go in the app's backend that runs in the desktop app, on the computer in
// front of you, which the page of the server shown asks for through the
// bridge, as it asks for the framework's own. Package desktop adds them, and
// the shell offers them.
package feature

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"sync"
)

// Func is a feature: what it does with the page's arguments, and its
// answer, which the page gets as JSON.
type Func func(ctx context.Context, sh Shell, args json.RawMessage) (any, error)

// Shell is what a feature may ask of the desktop app.
type Shell interface {
	// Get fetches path from the server shown, with its token.
	Get(path string) (*http.Response, error)
	// Confirm asks in a dialog over the window, and says whether the
	// answer was button, not Cancel.
	Confirm(title, message, button string) bool
}

var (
	mu    sync.Mutex
	funcs = map[string]Func{}
	quits []func()
)

// AtQuit adds f to what runs when the desktop app quits, such as stopping
// what a feature started.
func AtQuit(f func()) {
	mu.Lock()
	defer mu.Unlock()
	quits = append(quits, f)
}

// Quit runs what AtQuit added, last added first.
func Quit() {
	mu.Lock()
	fs := quits
	quits = nil
	mu.Unlock()
	for i := len(fs) - 1; i >= 0; i-- {
		fs[i]()
	}
}

// Add adds a feature called name. A name the framework uses is refused by
// the shell, which calls Reserved.
func Add(name string, f Func) {
	mu.Lock()
	defer mu.Unlock()
	if _, ok := funcs[name]; ok {
		panic(fmt.Sprintf("desktop: the feature %s is added twice", name))
	}
	funcs[name] = f
}

// Get is the feature called name.
func Get(name string) (Func, bool) {
	mu.Lock()
	defer mu.Unlock()
	f, ok := funcs[name]
	return f, ok
}

// Names are the features added, in order.
func Names() []string {
	mu.Lock()
	defer mu.Unlock()
	names := make([]string, 0, len(funcs))
	for n := range funcs {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}
