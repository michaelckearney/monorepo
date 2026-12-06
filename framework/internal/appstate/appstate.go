// Package appstate is what the CLI tells a running app, and what the
// generated main package tells package desktop, about where things are.
//
// The CLI imports it for the environment variable names. It imports nothing
// that would link Wails or a SQLite driver into the CLI.
package appstate

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
)

// The CLI sets these for the app it starts. The built app has none of them,
// and falls back to its configured data folder and its embedded dependencies.
const (
	// EnvData is the data folder: .desktop/data/<mode> for `harness run`, a
	// new temporary folder for each test or recording.
	EnvData = "DESKTOP_DATA_DIR"
	// EnvDeps is the folder of dependencies, .desktop/deps.
	EnvDeps = "DESKTOP_DEPS_DIR"
	// EnvMigrations is the folder of the mode's migrations, rendered, for
	// the program `harness cli` runs. It has no generated main to embed
	// them.
	EnvMigrations = "DESKTOP_MIGRATIONS_DIR"
	// EnvRun is what `harness run` runs, for the window's title: the pull
	// request, such as "#18 Fix the sidebar · harness/17", or the branch.
	EnvRun = "DESKTOP_RUN"
	// EnvVite is the Vite dev server's address under harness run. The
	// desktop app then runs its server on this computer, and shows it, and
	// the server sends the UI's requests to Vite, hot reload and all.
	EnvVite = "DESKTOP_VITE_URL"
)

// The environment harness test sets for the e2e tests, which package
// desktop/e2e reads.
const (
	// EnvE2EURL is the running app's address.
	EnvE2EURL = "DESKTOP_E2E_URL"
	// EnvE2EViewport is the window size from project.yaml, as 1280x820.
	EnvE2EViewport = "DESKTOP_E2E_VIEWPORT"
	// EnvE2EResults is where a failed test's trace and screenshot go.
	EnvE2EResults = "DESKTOP_E2E_RESULTS"
	// EnvE2EGallery is the mode's gallery folder, .desktop/gallery/<mode>:
	// every test that opens the app leaves a screenshot of its page there.
	EnvE2EGallery = "DESKTOP_E2E_GALLERY"
)

// DBFile is the database's file name in the data folder.
const DBFile = "app.db"

// The CLI sets these when it links the app, with -ldflags -X, so they are in
// place before any package's init runs.
var (
	// DataDefault is the built app's data folder in its mode, such as
	// ~/.harbor/data/prod.
	DataDefault string
	// Mode is the mode the app was built in, such as dev.
	Mode string
	// Version is the build's version, such as 0.5.0, or 0.5.0-dev.abc1234
	// between releases. It is empty under harness run.
	Version string
	// Releases is where the desktop app looks for a newer version of
	// itself: the GitHub repository, such as owner/monorepo, whose releases
	// are tagged <Project>/v<version>. Empty, it never looks.
	Releases string
	// Project is the project's name in the repository, such as harbor: the
	// first part of its release tags and of its assets' names.
	Project string
)

// UseServeData makes the data folder, unless the environment names one,
// the headless server's: serve/<mode> beside the desktop app's data/<mode>,
// so a server in the desktop app and a headless one on the same machine
// never share a database.
func UseServeData() {
	if os.Getenv(EnvData) != "" || DataDefault == "" {
		return
	}
	d := filepath.ToSlash(DataDefault)
	dir := path.Join(path.Dir(path.Dir(d)), "serve", path.Base(d))
	if rest, ok := strings.CutPrefix(dir, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			dir = filepath.Join(home, rest)
		}
	}
	os.Setenv(EnvData, dir)
}

var (
	mu         sync.Mutex
	started    bool
	migrations fs.FS
	deps       fs.FS
)

// Start records that the generated main has begun, with the migrations and
// dependencies it embeds.
func Start(m, d fs.FS) {
	mu.Lock()
	defer mu.Unlock()
	started, migrations, deps = true, m, d
}

// EmbeddedDeps returns the dependencies the app embeds: for each, a folder
// named after it holding one file, <sha256>/<file name from its URL>. It is
// empty except in a built app, and nil before Start.
func EmbeddedDeps() fs.FS {
	mu.Lock()
	defer mu.Unlock()
	return deps
}

// Migrations returns the migrations: those the app embeds, or, in the
// program harness cli runs, those in EnvMigrations. It returns false in an
// app before Start.
func Migrations() (fs.FS, bool) {
	mu.Lock()
	defer mu.Unlock()
	if !started {
		if dir := os.Getenv(EnvMigrations); dir != "" {
			return os.DirFS(dir), true
		}
	}
	return migrations, started
}
