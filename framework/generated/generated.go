// Package generated is called by the main package desktop generates. A
// backend never imports it.
package generated

import (
	"io/fs"
	"os"

	"github.com/michaelckearney/monorepo/framework/internal/appstate"
)

// A harness running a branch of the project on your computer names the
// app's data folder and what it runs in its own words: HARNESS_DATA, a new
// empty folder, so the branch never touches your data, and HARNESS_RUN,
// for the window's title.
func init() {
	for env, harness := range map[string]string{appstate.EnvData: "HARNESS_DATA", appstate.EnvRun: "HARNESS_RUN"} {
		if v := os.Getenv(harness); v != "" && os.Getenv(env) == "" {
			os.Setenv(env, v)
		}
	}
}

// Start hands package desktop what only the generated main package has: the
// mode's migrations, at the top of migrations, and the dependencies. It runs
// before the backend's Services, which is the earliest the backend can use
// the database.
func Start(migrations, deps fs.FS) {
	d, err := fs.Sub(deps, "deps")
	if err != nil {
		panic(err)
	}
	appstate.Start(migrations, d)
}

// Title is the window's title: the mode's, then, in `harness run`, what it
// runs, so a branch's window is never taken for the app it was started from.
func Title(title string) string {
	if run := os.Getenv(appstate.EnvRun); run != "" {
		return title + " — " + run
	}
	return title
}

// Mode is the mode desktop built the app in.
func Mode() string { return appstate.Mode }
