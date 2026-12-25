// Command mockagent is the fixture's mock agent. Like a real agent it asks
// its model what to do next, turn by turn, and does it: the model is the
// fixture's fake provider, reached through the harness's provider proxy,
// and it answers from the story. The agent only ever writes git through
// the harness client.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/michaelckearney/monorepo/projects/harness/internal/agent"
	"github.com/michaelckearney/monorepo/projects/harness/internal/api"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Action is one thing the model asks for.
type Action struct {
	Reply string `json:"reply,omitempty"`
	Sh    string `json:"sh,omitempty"`    // a shell command, run in /work
	Stdin string `json:"stdin,omitempty"` // its input
	Write string `json:"write,omitempty"` // a file to write, with Text
	Text  string `json:"text,omitempty"`
	Fail  string `json:"fail,omitempty"` // crash, with this message
	Say   string `json:"say,omitempty"`  // what the agent says it is doing
}

// Step is an action done, and what came of it.
type Step struct {
	Action Action `json:"action"`
	Output string `json:"output"`
	Exit   int    `json:"exit"`
}

type turnReply struct {
	Action *Action `json:"action"`
	Done   bool    `json:"done"`
}

func main() {
	bot := flag.String("bot", "", "")
	promptPath := flag.String("prompt", "", "")
	ctxPath := flag.String("context", "", "")
	flag.Parse()
	prompt, err := os.ReadFile(*promptPath)
	check(err)
	ctxRaw, err := os.ReadFile(*ctxPath)
	check(err)
	url, token := os.Getenv("MOCK_PROVIDER_URL"), os.Getenv("MOCK_PROVIDER_TOKEN")
	fmt.Printf("mock agent: the %s, with a %d-byte prompt\n", *bot, len(prompt))
	var history []api.Turn
	path := filepath.Join(agent.State, "history.json")
	if raw, err := os.ReadFile(path); err == nil {
		check(json.Unmarshal(raw, &history))
	} else if !os.IsNotExist(err) {
		check(err)
	}
	var answer string
	var steps []Step
	for turn := 0; turn < 40; turn++ {
		body, _ := json.Marshal(map[string]any{"bot": *bot, "prompt": string(prompt), "context": json.RawMessage(ctxRaw), "steps": steps, "history": history})
		req, _ := http.NewRequest("POST", url+"/v1/turn", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		check(err)
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 {
			check(fmt.Errorf("the provider answered %s: %s", resp.Status, strings.TrimSpace(string(raw))))
		}
		var r turnReply
		check(json.Unmarshal(raw, &r))
		if r.Done || r.Action == nil {
			history = append(history, api.Turn{Role: "user", Text: string(prompt), Time: time.Now()})
			if answer != "" {
				history = append(history, api.Turn{Role: "agent", Text: answer, Time: time.Now()})
			}
			raw, err := json.Marshal(history)
			check(err)
			check(os.WriteFile(path, raw, 0o600))
			check(os.WriteFile(filepath.Join(agent.Output, "answer"), []byte(answer), 0o600))
			fmt.Println("mock agent: done")
			return
		}
		if r.Action.Reply != "" {
			answer = r.Action.Reply
		}
		steps = append(steps, do(*r.Action))
	}
	check(fmt.Errorf("the model kept going past 40 turns"))
}

func do(a Action) Step {
	if a.Say != "" {
		fmt.Println("mock agent:", a.Say)
	}
	switch {
	case a.Fail != "":
		check(fmt.Errorf("%s", a.Fail))
	case a.Write != "":
		os.MkdirAll(filepath.Dir(a.Write), 0o755)
		if err := os.WriteFile(a.Write, []byte(a.Text), 0o644); err != nil {
			return Step{Action: a, Output: err.Error(), Exit: 1}
		}
		fmt.Printf("$ write %s\n", a.Write)
		return Step{Action: a}
	case a.Sh != "":
		cmd := exec.Command("/bin/sh", "-c", a.Sh)
		cmd.Stdin = strings.NewReader(a.Stdin)
		var out bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &out
		start := time.Now()
		err := cmd.Run()
		exit := 0
		if e, ok := err.(*exec.ExitError); ok {
			exit = e.ExitCode()
		} else if err != nil {
			exit = 127
		}
		fmt.Printf("$ %s\n%s", a.Sh, out.String())
		if exit != 0 {
			fmt.Printf("(exit %d after %s)\n", exit, time.Since(start).Round(time.Millisecond))
		}
		return Step{Action: a, Output: out.String(), Exit: exit}
	}
	return Step{Action: a}
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "mock agent:", err)
		os.Exit(1)
	}
}
