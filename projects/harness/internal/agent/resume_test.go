package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	pngpkg "image/png"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/michaelckearney/monorepo/projects/harness/internal/api"
)

// The resume tests run each agent's pinned build, in a container, against
// a fake provider that answers every request with "noted" and keeps what
// it was sent. They check that the agent's sessions land in the harness's
// folder, that Transcript reads them, that the next run continues the
// last, and that a session Seed writes from another agent's turns is one
// the agent continues. Pinning a new version means these pass on it.
//
// They also check that an image the agent reads reaches the model.
//
// They need Docker, and download each pinned build once, into the temp
// folder. -short skips them.

type fakeProvider struct {
	URL  string
	mu   sync.Mutex
	sent []string
	// read is the file the model asks the agent to read, when a request
	// names it and has no tool result yet: tool is the agent's read tool,
	// and input its arguments.
	read, tool, input string
}

func newFakeProvider(t *testing.T) *fakeProvider {
	ln, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeProvider{URL: fmt.Sprintf("http://host.docker.internal:%d", ln.Addr().(*net.TCPAddr).Port)}
	srv := &http.Server{Handler: http.HandlerFunc(f.serve)}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return f
}

func (f *fakeProvider) serve(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.sent = append(f.sent, string(b))
	f.mu.Unlock()
	var in struct{ Stream bool }
	json.Unmarshal(b, &in)
	fl, _ := w.(http.Flusher)
	body := string(b)
	readNow := f.read != "" && strings.Contains(body, f.read) && !strings.Contains(body, "tool_result") && !strings.Contains(body, `"role":"tool"`) && !strings.Contains(body, "function_call_output")
	// The Responses API's stream: a reply of one item, then done.
	responses := func(item string) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, e := range [][2]string{
			{"response.created", `{"type":"response.created","response":{"id":"resp_1"}}`},
			{"response.output_item.done", `{"type":"response.output_item.done","output_index":0,"item":` + item + `}`},
			{"response.completed", `{"type":"response.completed","response":{"id":"resp_1","usage":{"input_tokens":1,"input_tokens_details":{"cached_tokens":0},"output_tokens":1,"output_tokens_details":{"reasoning_tokens":0},"total_tokens":2}}}`},
		} {
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e[0], e[1])
			fl.Flush()
		}
	}
	switch {
	case strings.EqualFold(r.Header.Get("Upgrade"), "websocket"):
		// As the harness's proxy does.
		http.Error(w, "HTTP only", http.StatusUpgradeRequired)
	case readNow && strings.HasSuffix(r.URL.Path, "/responses"):
		args, _ := json.Marshal(f.input)
		responses(`{"type":"function_call","id":"fc_1","call_id":"call_1","name":"` + f.tool + `","arguments":` + string(args) + `}`)
	case strings.HasSuffix(r.URL.Path, "/responses"):
		responses(`{"type":"message","id":"msg_1","role":"assistant","content":[{"type":"output_text","text":"noted"}]}`)
	case readNow && strings.HasSuffix(r.URL.Path, "/messages") && in.Stream:
		w.Header().Set("Content-Type", "text/event-stream")
		input, _ := json.Marshal(f.input)
		for _, e := range [][2]string{
			{"message_start", `{"type":"message_start","message":{"id":"msg_2","type":"message","role":"assistant","model":"claude-sonnet-4-5","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":1,"output_tokens":1}}}`},
			{"content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_1","name":"` + f.tool + `","input":{}}}`},
			{"content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":` + string(input) + `}}`},
			{"content_block_stop", `{"type":"content_block_stop","index":0}`},
			{"message_delta", `{"type":"message_delta","delta":{"stop_reason":"tool_use","stop_sequence":null},"usage":{"output_tokens":1}}`},
			{"message_stop", `{"type":"message_stop"}`},
		} {
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e[0], e[1])
			fl.Flush()
		}
	case readNow && strings.HasSuffix(r.URL.Path, "/chat/completions"):
		w.Header().Set("Content-Type", "text/event-stream")
		call, _ := json.Marshal(map[string]any{"id": "c2", "object": "chat.completion.chunk", "created": 1, "model": "m",
			"choices": []any{map[string]any{"index": 0, "delta": map[string]any{"role": "assistant", "tool_calls": []any{
				map[string]any{"index": 0, "id": "call_1", "type": "function", "function": map[string]any{"name": f.tool, "arguments": f.input}},
			}}, "finish_reason": nil}}})
		fmt.Fprintf(w, "data: %s\n\n", call)
		fmt.Fprintf(w, "data: %s\n\n", `{"id":"c2","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
		fmt.Fprint(w, "data: [DONE]\n\n")
	case strings.HasSuffix(r.URL.Path, "/messages") && in.Stream:
		w.Header().Set("Content-Type", "text/event-stream")
		for _, e := range [][2]string{
			{"message_start", `{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"claude-sonnet-4-5","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":1,"output_tokens":1}}}`},
			{"content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`},
			{"content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"noted"}}`},
			{"content_block_stop", `{"type":"content_block_stop","index":0}`},
			{"message_delta", `{"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":1}}`},
			{"message_stop", `{"type":"message_stop"}`},
		} {
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e[0], e[1])
			fl.Flush()
		}
	case strings.HasSuffix(r.URL.Path, "/messages"):
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"id":"msg_1","type":"message","role":"assistant","model":"claude-sonnet-4-5","content":[{"type":"text","text":"noted"}],"stop_reason":"end_turn","stop_sequence":null,"usage":{"input_tokens":1,"output_tokens":1}}`))
	case strings.HasSuffix(r.URL.Path, "/chat/completions"):
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: %s\n\n", `{"id":"c1","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"role":"assistant","content":"noted"},"finish_reason":null}]}`)
		fmt.Fprintf(w, "data: %s\n\n", `{"id":"c1","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
		fmt.Fprint(w, "data: [DONE]\n\n")
	default:
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{}`))
	}
}

// sentWith is whether the agent's last request to the model had want in it.
func (f *fakeProvider) lastHas(want string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.sent) - 1; i >= 0; i-- {
		if strings.Contains(f.sent[i], `"messages"`) || strings.Contains(f.sent[i], `"input"`) {
			return strings.Contains(f.sent[i], want)
		}
	}
	return false
}

// anyHas is whether any request the agent sent had want in it.
func (f *fakeProvider) anyHas(want string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, s := range f.sent {
		if strings.Contains(s, want) {
			return true
		}
	}
	return false
}

// run runs the agent once in a container on prompt, with state mounted,
// and shot.png, a red square, in its working folder.
func run(t *testing.T, r Runtime, agents, state, proxy, prompt string, cont bool) {
	t.Helper()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "prompt.md"), []byte(prompt), 0o644)
	work := t.TempDir()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	draw.Draw(img, img.Bounds(), &image.Uniform{color.RGBA{255, 0, 0, 255}}, image.Point{}, draw.Src)
	var png bytes.Buffer
	pngpkg.Encode(&png, img)
	os.WriteFile(filepath.Join(work, "shot.png"), png.Bytes(), 0o644)
	s := Session{Bot: "implementer", Prompt: "/session/prompt.md", Proxy: proxy, Token: "test", Model: "m",
		Program: "/agents/" + filepath.ToSlash(Path(r)), Continue: cont}
	args := []string{"run", "--rm", "--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		"--add-host", "host.docker.internal:host-gateway",
		"-v", agents + ":/agents:ro", "-v", dir + ":/session:ro", "-v", state + ":" + State, "-v", work + ":" + workdir, "-v", state + ":" + Output,
		"-w", workdir, "-e", "HOME=/tmp"}
	for _, e := range r.Env(s) {
		args = append(args, "-e", e)
	}
	args = append(append(args, "debian:12-slim"), r.Command(s)...)
	out, err := exec.Command("docker", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", r.Name(), err, out)
	}
}

func has(turns []api.Turn, role, text string) bool {
	for _, t := range turns {
		if t.Role == role && strings.Contains(t.Text, text) {
			return true
		}
	}
	return false
}

func TestResume(t *testing.T) {
	if testing.Short() {
		t.Skip("downloads each agent and runs it in Docker")
	}
	if exec.Command("docker", "info").Run() != nil {
		t.Skip("needs docker")
	}
	// The agents are kept between runs in the temp folder, which Docker can
	// mount: in CI, the tests run in a container that shares only the
	// temp folder and the checkout with the Docker that runs the agents.
	agents := filepath.Join(os.TempDir(), "harness-test-agents")
	for _, name := range []string{"claude-code", "opencode", "codex"} {
		t.Run(name, func(t *testing.T) {
			r, _ := Get(name)
			if err := Install(context.Background(), agents, r); err != nil {
				t.Fatal(err)
			}
			fake := newFakeProvider(t)
			proxy := fake.URL
			if name == "opencode" {
				proxy += "/v1"
			}

			// Its own session, kept and continued.
			state := t.TempDir()
			run(t, r, agents, state, proxy, "Remember the word pelican.", false)
			answer, err := r.FinalReply(state)
			if err != nil || answer != "noted" {
				t.Fatalf("final answer: %q, %v", answer, err)
			}
			turns, err := r.Transcript(state)
			if err != nil || !has(turns, "user", "pelican") || !has(turns, "agent", "noted") {
				t.Fatalf("transcript after one run: %+v %v", turns, err)
			}
			run(t, r, agents, state, proxy, "Which word?", true)
			if !fake.lastHas("pelican") {
				t.Fatal("the second run did not continue the first")
			}
			if turns, _ = r.Transcript(state); !has(turns, "user", "Which word?") {
				t.Fatalf("transcript after two runs: %+v", turns)
			}

			// Another agent's session, moved in.
			moved := t.TempDir()
			from := []api.Turn{
				{Role: "user", Text: "Remember the word albatross."},
				{Role: "agent", Tool: "bash", Input: `{"command":"ls"}`},
				{Role: "tool", Output: "README.md"},
				{Role: "agent", Text: "I will remember albatross."},
			}
			if err := r.Seed(moved, "another agent", from); err != nil {
				t.Fatal(err)
			}
			run(t, r, agents, moved, proxy, "Which word?", true)
			if !fake.lastHas("albatross") || !fake.lastHas("README.md") {
				t.Fatal("the run did not continue the moved session")
			}
			if turns, _ = r.Transcript(moved); !has(turns, "user", "albatross") || !has(turns, "user", "Which word?") {
				t.Fatalf("transcript of the moved session: %+v", turns)
			}

			// An image it reads reaches the model.
			fake.mu.Lock()
			fake.read = workdir + "/shot.png"
			fake.tool, fake.input = "Read", `{"file_path":"`+fake.read+`"}`
			switch name {
			case "opencode":
				fake.tool, fake.input = "read", `{"filePath":"`+fake.read+`"}`
			case "codex":
				fake.tool, fake.input = "view_image", `{"path":"`+fake.read+`"}`
			}
			fake.mu.Unlock()
			run(t, r, agents, t.TempDir(), proxy, "Look at "+fake.read+".", false)
			if !fake.anyHas("iVBORw0KGgo") {
				t.Fatal("the image it read did not reach the model")
			}
		})
	}
}
