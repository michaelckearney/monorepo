package generated

import (
	"context"
	"flag"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/michaelckearney/monorepo/framework"
	"github.com/michaelckearney/monorepo/framework/internal/appstate"
	"github.com/michaelckearney/monorepo/framework/internal/server"
	"github.com/michaelckearney/monorepo/framework/internal/shell"
)

// Submenu is one of the app's own menus from project.yaml.
type Submenu = shell.Submenu

// MenuItem is one item. An empty Label is a separator.
type MenuItem = shell.MenuItem

// App is what the generated main package knows about the app.
type App struct {
	Name, ID, Title string
	Width, Height   int
	Icon            []byte
	Menus           []Submenu
	// UI is the app's built frontend, and ShellUI the shell's.
	UI, ShellUI fs.FS
	// Services is the backend's Services; Routes and Command its own
	// routes and commands, if it has them.
	Services func() []application.Service
	Routes   func(mux *http.ServeMux)
	Command  func(args []string) (int, bool)
}

// Main runs the app as its arguments say:
//
//	<app>          the desktop app: the shell, and the server on this
//	               computer while it is shown
//	<app> serve    the server alone, headless, with no token
//	<app> <other>  the backend's own Command, if it has one
func Main(a App) {
	server.Register(server.App{
		Name:    a.Name,
		Version: appstate.Version,
		Services: func() []application.Service {
			return append(a.Services(), Services()...)
		},
		Routes: a.Routes,
		UI:     a.UI,
		Files:  desktop.DataDir,
	})
	args := os.Args[1:]
	if runtime.GOOS == "linux" && len(args) == 1 && args[0] == "--install-desktop" {
		if err := installDesktop(a); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	// macOS once passed a process serial number to an app it opened.
	if len(args) > 0 && strings.HasPrefix(args[0], "-psn_") {
		args = args[1:]
	}
	if a.Command != nil {
		if code, ok := a.Command(args); ok {
			os.Exit(code)
		}
	}
	if len(args) == 1 && args[0] == "manage" {
		if err := shell.Manage(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(args) > 0 && args[0] == "serve" {
		os.Exit(serve(a.Name, args[1:]))
	}
	if len(args) > 0 {
		fmt.Fprintf(os.Stderr, "usage: %s [serve [-addr host:port]]\n\nWith no arguments it is the desktop app. serve runs the server alone, with no window and no token, for the machines that reach it.\n", filepath.Base(os.Args[0]))
		os.Exit(2)
	}
	shell.Run(shell.Options{
		Name: a.Name, ID: a.ID, Title: Title(a.Title), Width: a.Width, Height: a.Height, Icon: a.Icon,
		Menus: a.Menus, UI: a.ShellUI,
	})
}

// serve is `<app> serve`: the server alone, on the address -addr gives, or
// the one in the file address in its data folder.
func serve(name string, args []string) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	addr := fs.String("addr", "", "the address to serve on, such as 127.0.0.1:7400")
	if fs.Parse(args) != nil {
		return 2
	}
	if len(args) == 0 {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if handled, err := desktop.ServeHost(ctx); handled {
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
			return 0
		}
	}
	appstate.UseServeData()
	if *addr == "" {
		*addr = os.Getenv("DESKTOP_ADDRESS")
	}
	if *addr == "" {
		b, err := os.ReadFile(filepath.Join(desktop.DataDir(), "address"))
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s serve: say where to serve, with -addr host:port, or in %s\n", name, filepath.Join(desktop.DataDir(), "address"))
			return 2
		}
		*addr = strings.TrimSpace(string(b))
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s serve: %v\n", name, err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	fmt.Fprintf(os.Stderr, "%s: serving on http://%s, data in %s\n", name, ln.Addr(), desktop.DataDir())
	if err := server.Serve(ctx, "", ln); err != nil {
		fmt.Fprintf(os.Stderr, "%s serve: %v\n", name, err)
		return 1
	}
	return 0
}
