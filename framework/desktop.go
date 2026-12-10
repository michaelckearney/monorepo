// Package desktop is the only Go package a desktop backend imports.
//
// It exists so that a backend never imports Wails directly. The Wails version
// is desktop's choice, and a backend that named Wails types would have to
// change whenever desktop moved to a newer one.
package desktop

import (
	"context"
	"encoding/json"
	"net"
	"net/http"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/michaelckearney/monorepo/framework/internal/appstate"
	"github.com/michaelckearney/monorepo/framework/internal/feature"
	"github.com/michaelckearney/monorepo/framework/internal/pin"
	"github.com/michaelckearney/monorepo/framework/internal/server"
)

// WailsVersion is the Wails release this version of desktop is built against.
const WailsVersion = pin.Wails

// Service is a value the frontend can call methods on.
type Service = application.Service

// NewService makes the exported methods of service callable from the
// frontend, through the generated `@backend` module.
//
// It has to be generic, and the argument has to be a pointer to a concrete
// type. Wails finds services by reading the code, not by running it: it
// follows the type parameter from here back to each call site. A backend that
// built its services from values typed `any` would compile and then produce no
// bindings at all.
func NewService[T any](service *T) Service {
	return application.NewService(service)
}

// Client is the page load a call came from: one load of the UI in one
// window or browser tab. A service method that takes a context.Context as
// its first argument gets one that carries it. It is "" outside a call.
func Client(ctx context.Context) string { return server.Client(ctx) }

// Authorized is whether a request to one of the app's own routes may do
// what the app's UI may: the server runs with no token, as a headless one
// does, or the request carries it, as a page's cookie or as
// Authorization: Bearer.
func Authorized(r *http.Request) bool { return server.Authorized(r) }

// Serve serves the app headless, with no token, on each listener until ctx
// ends, then stops its services: what `<app> serve` does. It is for a
// backend with commands of its own, which serves from one of them, as
// Harness's start does. It works only in the app the framework built.
func Serve(ctx context.Context, listeners ...net.Listener) error {
	appstate.UseServeData()
	return server.Serve(ctx, "", listeners...)
}

// File is a file on the server: one the desktop app uploaded for the UI,
// from pickFiles in @desktop, or one the app offers for saveFile.
type File struct {
	ID   string
	Name string
	Size int64
	// Path is where it is on the server's disk.
	Path string
}

// Upload is the file pickFiles uploaded, by the ID it gave the UI.
func Upload(id string) (File, error) {
	f, err := server.Lookup(id)
	return File(f), err
}

// Offer makes the file at path, called name, one the UI can save with
// saveFile in @desktop, and returns it with its ID.
func Offer(path, name string) (File, error) {
	f, err := server.Offer(path, name)
	return File(f), err
}

// Feature is a native feature of the app's own: Go that runs in the desktop
// app, on the computer in front of you, which the page of the server shown
// asks for with feature in @desktop, as it asks for the framework's own
// native features. Harness runs a branch on your computer with one.
//
// The page may be a remote server's, so a feature that does anything a
// server should not do unasked asks first, with Shell's Confirm.
type Feature func(ctx context.Context, sh Shell, args json.RawMessage) (any, error)

// Shell is what a Feature may ask of the desktop app.
type Shell = feature.Shell

// AddFeature adds a native feature called name, which @desktop's feature
// asks for. Call it from an init in the backend. The headless server never
// calls it; only the desktop app does.
func AddFeature(name string, f Feature) {
	feature.Add(name, feature.Func(f))
}

// AtQuit runs f when the desktop app quits: for a feature that started
// something to stop, such as a process.
func AtQuit(f func()) { feature.AtQuit(f) }
