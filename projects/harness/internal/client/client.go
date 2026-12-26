// Package client is the harness as bots see it: the commands of the
// session's bot, sent over HTTP to the host with the session token, and
// the harness tools, which run here in the container.
package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/config"
)

// Commands is GET /cmd: the bot's commands and its harness tool folders.
type Commands struct {
	Bot      string   `json:"bot"`
	Commands []string `json:"commands"`
	Tools    []string `json:"tools"`
}

// Run runs one bot command. Flags are --name value; --name-file - reads the
// value from stdin, for long text such as a summary. --json prints the
// result as JSON.
func Run(url, token string, args []string) int {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" || args[0] == "help" {
		return help(url, token)
	}
	if args[0] == "test" {
		return test(url, token, args[1:])
	}
	if args[0] == "tool" {
		return tool(url, token, args[1:])
	}
	name, rest := args[0], args[1:]
	call := struct {
		Flags map[string]string `json:"flags"`
		Args  []string          `json:"args"`
		Dir   string            `json:"dir"`
	}{Flags: map[string]string{}, Args: []string{}}
	// Local links in markdown are relative to where the command runs, in
	// the clone at /work.
	if wd, err := os.Getwd(); err == nil {
		if rel, err := filepath.Rel("/work", wd); err == nil && !strings.HasPrefix(rel, "..") {
			call.Dir = filepath.ToSlash(rel)
		}
	}
	asJSON := false
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		if a == "--json" {
			asJSON = true
			continue
		}
		if !strings.HasPrefix(a, "--") {
			call.Args = append(call.Args, a)
			continue
		}
		key, val, ok := strings.Cut(strings.TrimPrefix(a, "--"), "=")
		if !ok {
			if i+1 >= len(rest) {
				fmt.Fprintf(os.Stderr, "harness %s: --%s needs a value\n", name, key)
				return 2
			}
			i++
			val = rest[i]
		}
		if k, isFile := strings.CutSuffix(key, "-file"); isFile {
			var raw []byte
			var err error
			if val == "-" {
				raw, err = io.ReadAll(os.Stdin)
			} else {
				raw, err = os.ReadFile(val)
			}
			if err != nil {
				fmt.Fprintf(os.Stderr, "harness %s: %v\n", name, err)
				return 2
			}
			key, val = k, string(raw)
		}
		call.Flags[key] = val
	}
	body, _ := json.Marshal(call)
	req, _ := http.NewRequest("POST", url+"/cmd/"+name, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	if asJSON {
		req.Header.Set("Accept", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fmt.Fprintf(os.Stderr, "harness %s: %v\n", name, err)
		return 1
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		fmt.Fprintf(os.Stderr, "harness %s: %s", name, out)
		return 1
	}
	os.Stdout.Write(out)
	return 0
}

func commands(url, token string) (Commands, error) {
	var c Commands
	req, _ := http.NewRequest("GET", url+"/cmd", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return c, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return c, fmt.Errorf("no session for this token")
	}
	return c, json.NewDecoder(resp.Body).Decode(&c)
}

func help(url, token string) int {
	c, err := commands(url, token)
	if err != nil {
		fmt.Fprintln(os.Stderr, "harness:", err)
		return 1
	}
	fmt.Printf("Your commands, as the %s:\n", c.Bot)
	for _, l := range c.Commands {
		fmt.Println("  harness " + l)
	}
	if c.Bot == "implementer" || c.Bot == "discovery" {
		fmt.Println("  harness test [project]   run test.local")
	}
	fmt.Println("  harness tool [name] [args]   list your harness tools, or run one")
	fmt.Println("\nAdd --json to a command for JSON. Git is for reading; these commands are how you write.")
	return 0
}

// tool lists the harness tools in the bot's tool folders, or runs one. A
// tool runs here, in the container, and gets no credentials.
func tool(url, token string, args []string) int {
	c, err := commands(url, token)
	if err != nil {
		fmt.Fprintln(os.Stderr, "harness tool:", err)
		return 1
	}
	// A name can be in several folders, such as each project's build: then
	// you run the one you mean by its path.
	tools := map[string][]string{}
	for _, dir := range c.Tools {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if !e.IsDir() && e.Name() != "test" && e.Name() != "record" {
				tools[e.Name()] = append(tools[e.Name()], filepath.Join(dir, e.Name()))
			}
		}
	}
	if len(args) == 0 {
		if len(tools) == 0 {
			fmt.Println("no harness tools for you here")
			return 0
		}
		names := make([]string, 0, len(tools))
		for n := range tools {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			fmt.Printf("%s   %s\n", n, strings.Join(tools[n], "  "))
		}
		return 0
	}
	paths := tools[args[0]]
	switch len(paths) {
	case 0:
		fmt.Fprintf(os.Stderr, "harness tool: no tool %s; harness tool lists yours\n", args[0])
		return 2
	case 1:
	default:
		fmt.Fprintf(os.Stderr, "harness tool: %s is in more than one project; run the one you mean by its path: %s\n", args[0], strings.Join(paths, ", "))
		return 2
	}
	cmd := exec.Command(paths[0], args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		if e, ok := err.(*exec.ExitError); ok {
			return e.ExitCode()
		}
		fmt.Fprintln(os.Stderr, "harness tool:", err)
		return 1
	}
	return 0
}

// Run only the local command in the agent's container. The server selects
// the allowed projects, and the current checkout supplies their commands.
func test(url, token string, args []string) int {
	c, err := commands(url, token)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	var names []string
	for _, dir := range c.Tools {
		if strings.HasPrefix(dir, "/work/projects/") {
			names = append(names, filepath.Base(filepath.Dir(filepath.Dir(dir))))
		}
	}
	if len(args) == 0 && len(names) == 1 {
		args = names
	}
	if len(args) != 1 || !slices.Contains(names, args[0]) {
		fmt.Fprintln(os.Stderr, "harness test <project> · choose one of:", strings.Join(names, ", "))
		return 2
	}
	dir := filepath.Join("/work/projects", args[0])
	raw, err := os.ReadFile(filepath.Join(dir, "project.yaml"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	p, err := config.ParseProject(args[0], raw)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if p.Test == nil {
		fmt.Fprintln(os.Stderr, "no test.local for", args[0])
		return 1
	}
	evidence := filepath.Join(dir, ".desktop", "evidence", "run-"+time.Now().UTC().Format("20060102-150405.000000000"))
	if err := os.MkdirAll(evidence, 0755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	log, err := os.Create(filepath.Join(evidence, "local-tests.log"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer log.Close()
	fmt.Println("Local test output:", log.Name())
	cmd := exec.Command("sh", "-ec", p.Test.Local)
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = io.MultiWriter(os.Stdout, log), io.MultiWriter(os.Stderr, log)
	if err := cmd.Run(); err != nil {
		if e, ok := err.(*exec.ExitError); ok {
			return e.ExitCode()
		}
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}
