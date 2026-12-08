package backend

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// open is harness open, for a project's host command: it opens what the
// container made, the way this system opens it, and waits until it is
// closed, which is when the run ends.
//
//   - an app (a macOS .app) or a program: runs it, with the run's
//     environment, and waits for it to exit
//   - an address, or any other file: opens it in the browser or the app
//     the system picks, and waits until the run is stopped
func open(ctx context.Context, target string) error {
	if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") {
		return openWith(ctx, target)
	}
	fi, err := os.Stat(target)
	if err != nil {
		return fmt.Errorf("there is nothing at %s", target)
	}
	if fi.IsDir() && runtime.GOOS == "darwin" && strings.HasSuffix(target, ".app") {
		// The bundle's own program, so the app gets the run's environment,
		// which macOS's open would not pass on.
		bins, _ := filepath.Glob(filepath.Join(target, "Contents", "MacOS", "*"))
		if len(bins) != 1 {
			return fmt.Errorf("%s has no one program in Contents/MacOS", target)
		}
		return runProgram(ctx, bins[0])
	}
	if !fi.IsDir() && (fi.Mode()&0o111 != 0 || strings.HasSuffix(strings.ToLower(target), ".exe")) {
		return runProgram(ctx, target)
	}
	return openWith(ctx, target)
}

func runProgram(ctx context.Context, bin string) error {
	cmd := exec.CommandContext(ctx, bin)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil && ctx.Err() == nil {
		return err
	}
	return nil
}

// openWith hands target to the system, then waits until the run stops.
func openWith(ctx context.Context, target string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", target)
	case "windows":
		cmd = exec.Command("cmd", "/C", "start", "", target)
	default:
		cmd = exec.Command("xdg-open", target)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("opening %s: %v: %s", target, err, strings.TrimSpace(string(out)))
	}
	fmt.Fprintf(os.Stderr, "harness: opened %s; stop the run to end it\n", target)
	<-ctx.Done()
	return nil
}
