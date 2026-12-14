package agent

import (
	"bufio"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/api"

	_ "modernc.org/sqlite"
)

// State is where an agent keeps its sessions in the container: a folder
// on the host that the harness keeps, one per item for the implementer, so
// the next turn continues the last and the transcripts outlive the
// container.
const State = "/agent-state"

// workdir is where sessions run in the container: the clone.
const workdir = "/work"

// conversation is turns as plain messages, for an agent that did not make
// them: user and agent alternate, starting with the user, and a tool call
// and its answer are text, since each agent names its tools its own way.
func conversation(from string, turns []api.Turn) []api.Turn {
	out := []api.Turn{{Role: "user", Text: fmt.Sprintf("This session was moved here from %s. Its tool calls are shown as text.", from)}}
	add := func(role, text string, t time.Time) {
		if last := &out[len(out)-1]; last.Role == role {
			last.Text += "\n\n" + text
			return
		}
		out = append(out, api.Turn{Role: role, Text: text, Time: t})
	}
	for _, t := range turns {
		switch {
		case t.Role == "user" && t.Text != "":
			add("user", t.Text, t.Time)
		case t.Role == "agent" && t.Tool != "":
			add("agent", fmt.Sprintf("(called %s: %s)", t.Tool, t.Input), t.Time)
		case t.Role == "agent" && t.Text != "":
			add("agent", t.Text, t.Time)
		case t.Role == "tool":
			add("user", "(the tool answered: "+clip(t.Output, 4000)+")", t.Time)
		}
	}
	if out[len(out)-1].Role == "user" {
		out = append(out, api.Turn{Role: "agent", Text: "(The session ended here.)"})
	}
	return out
}

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

// Claude Code keeps each session as a JSON Lines file, under
// $CLAUDE_CONFIG_DIR/projects/<the working directory, as a name>/.

type claudeLine struct {
	Type        string          `json:"type"`
	UUID        string          `json:"uuid,omitempty"`
	ParentUUID  *string         `json:"parentUuid"`
	IsSidechain bool            `json:"isSidechain"`
	IsMeta      bool            `json:"isMeta,omitempty"`
	SessionID   string          `json:"sessionId,omitempty"`
	CWD         string          `json:"cwd,omitempty"`
	Version     string          `json:"version,omitempty"`
	UserType    string          `json:"userType,omitempty"`
	Timestamp   time.Time       `json:"timestamp"`
	Message     json.RawMessage `json:"message,omitempty"`
}

type claudeBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text,omitempty"`
	Name      string          `json:"name,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	Content   json.RawMessage `json:"content,omitempty"` // a tool result's: a string or blocks
	ID        string          `json:"id,omitempty"`
	ToolUseID string          `json:"tool_use_id,omitempty"`
}

func (claude) Transcript(state string) ([]api.Turn, error) {
	files, _ := filepath.Glob(filepath.Join(state, "projects", "*", "*.jsonl"))
	sort.Slice(files, func(i, j int) bool { return modTime(files[i]).Before(modTime(files[j])) })
	var turns []api.Turn
	for _, file := range files {
		f, err := os.Open(file)
		if err != nil {
			return nil, err
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 1<<20), 1<<26)
		for sc.Scan() {
			var l claudeLine
			if json.Unmarshal(sc.Bytes(), &l) != nil || l.IsSidechain || l.IsMeta || (l.Type != "user" && l.Type != "assistant") {
				continue
			}
			var m struct {
				Content json.RawMessage `json:"content"`
			}
			json.Unmarshal(l.Message, &m)
			var text string
			if json.Unmarshal(m.Content, &text) == nil {
				turns = append(turns, api.Turn{Role: "user", Text: text, Time: l.Timestamp})
				continue
			}
			var blocks []claudeBlock
			json.Unmarshal(m.Content, &blocks)
			for _, b := range blocks {
				switch {
				case b.Type == "text" && l.Type == "assistant":
					turns = append(turns, api.Turn{Role: "agent", Text: b.Text, Time: l.Timestamp})
				case b.Type == "text" && !strings.HasPrefix(b.Text, "<system-reminder>"):
					turns = append(turns, api.Turn{Role: "user", Text: b.Text, Time: l.Timestamp})
				case b.Type == "tool_use":
					turns = append(turns, api.Turn{Role: "agent", Tool: b.Name, Input: string(b.Input), Time: l.Timestamp})
				case b.Type == "tool_result":
					turns = append(turns, api.Turn{Role: "tool", Output: blockText(b.Content), Time: l.Timestamp})
				}
			}
		}
		f.Close()
		if err := sc.Err(); err != nil {
			return nil, err
		}
	}
	return turns, nil
}

// blockText is a tool result's text: a string, or text blocks.
func blockText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var bs []claudeBlock
	json.Unmarshal(raw, &bs)
	var parts []string
	for _, b := range bs {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func (c claude) Seed(state, from string, turns []api.Turn) error {
	dir := filepath.Join(state, "projects", strings.ReplaceAll(workdir, "/", "-"))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	session := uuid()
	var b strings.Builder
	var parent *string
	now := time.Now().UTC()
	for i, t := range conversation(from, turns) {
		id := uuid()
		l := claudeLine{Type: "user", UUID: id, ParentUUID: parent, SessionID: session, CWD: workdir,
			Version: c.Pin().Version, UserType: "external", Timestamp: now.Add(time.Duration(i) * time.Millisecond)}
		if t.Role == "user" {
			l.Message, _ = json.Marshal(map[string]any{"role": "user", "content": t.Text})
		} else {
			l.Type = "assistant"
			l.Message, _ = json.Marshal(map[string]any{"role": "assistant", "content": []claudeBlock{{Type: "text", Text: t.Text}}})
		}
		line, _ := json.Marshal(l)
		b.Write(line)
		b.WriteByte('\n')
		parent = &id
	}
	return os.WriteFile(filepath.Join(dir, session+".jsonl"), []byte(b.String()), 0o644)
}

// OpenCode keeps its sessions in a SQLite database,
// $XDG_DATA_HOME/opencode/opencode.db, and imports one from the JSON its
// export command writes.

func (opencode) Transcript(state string) ([]api.Turn, error) {
	path := filepath.Join(state, "opencode", "opencode.db")
	if _, err := os.Stat(path); err != nil {
		return nil, nil
	}
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.Query(`SELECT m.data, p.data, p.time_created FROM part p JOIN message m ON m.id = p.message_id
		JOIN session s ON s.id = m.session_id WHERE s.parent_id IS NULL
		ORDER BY s.time_created, m.time_created, m.id, p.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var turns []api.Turn
	for rows.Next() {
		var mdata, pdata string
		var at int64
		if err := rows.Scan(&mdata, &pdata, &at); err != nil {
			return nil, err
		}
		var m struct{ Role string }
		var p struct {
			Type, Text, Tool string
			Synthetic        bool
			State            struct {
				Input  json.RawMessage
				Output string
				Error  string
			}
		}
		json.Unmarshal([]byte(mdata), &m)
		json.Unmarshal([]byte(pdata), &p)
		when := time.UnixMilli(at)
		switch {
		case p.Type == "text" && m.Role == "user" && !p.Synthetic:
			turns = append(turns, api.Turn{Role: "user", Text: p.Text, Time: when})
		case p.Type == "text" && m.Role == "assistant":
			turns = append(turns, api.Turn{Role: "agent", Text: p.Text, Time: when})
		case p.Type == "tool":
			turns = append(turns, api.Turn{Role: "agent", Tool: p.Tool, Input: string(p.State.Input), Time: when},
				api.Turn{Role: "tool", Output: p.State.Output + p.State.Error, Time: when})
		}
	}
	return turns, rows.Err()
}

func (o opencode) Seed(state, from string, turns []api.Turn) error {
	if err := os.MkdirAll(state, 0o755); err != nil {
		return err
	}
	now := time.Now().UnixMilli()
	n := int64(0)
	id := func(prefix string) string {
		n++
		return fmt.Sprintf("%s_%012x%s", prefix, now<<12+n, base62(14))
	}
	session := id("ses")
	var messages []map[string]any
	parent := ""
	for _, t := range conversation(from, turns) {
		mid := id("msg")
		info := map[string]any{"id": mid, "sessionID": session, "time": map[string]any{"created": now}, "agent": "build"}
		if t.Role == "user" {
			info["role"] = "user"
			info["model"] = map[string]string{"providerID": "harness", "modelID": "harness"}
		} else {
			info["role"], info["parentID"], info["mode"] = "assistant", parent, "build"
			info["time"] = map[string]any{"created": now, "completed": now}
			info["modelID"], info["providerID"], info["finish"] = "harness", "harness", "stop"
			info["path"] = map[string]string{"cwd": workdir, "root": "/"}
			info["cost"] = 0
			info["tokens"] = map[string]any{"input": 0, "output": 0, "reasoning": 0, "cache": map[string]int{"read": 0, "write": 0}}
		}
		parent = mid
		messages = append(messages, map[string]any{"info": info,
			"parts": []map[string]any{{"id": id("prt"), "sessionID": session, "messageID": mid, "type": "text", "text": t.Text}}})
	}
	export := map[string]any{
		"info": map[string]any{"id": session, "slug": "moved-in", "projectID": "global", "directory": workdir,
			"title": "moved from " + from, "version": o.Pin().Version, "time": map[string]int64{"created": now, "updated": now}},
		"messages": messages,
	}
	b, err := json.Marshal(export)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(state, opencodeImport), b, 0o644)
}

// opencodeImport is a session Seed wrote, which the next run imports
// before it continues.
const opencodeImport = "import.json"

func modTime(path string) time.Time {
	fi, err := os.Stat(path)
	if err != nil {
		return time.Time{}
	}
	return fi.ModTime()
}

func uuid() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func base62(n int) string {
	const chars = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	b := make([]byte, n)
	for i := range b {
		k, _ := rand.Int(rand.Reader, big.NewInt(int64(len(chars))))
		b[i] = chars[k.Int64()]
	}
	return string(b)
}

// Codex keeps each session as a JSON Lines file,
// $CODEX_HOME/sessions/YYYY/MM/DD/rollout-<time>-<id>.jsonl: a session_meta
// line, then the items sent to and from the model, each a response_item.

type codexLine struct {
	Timestamp time.Time       `json:"timestamp"`
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
}

type codexItem struct {
	Type      string          `json:"type"`
	Role      string          `json:"role,omitempty"`
	Content   []codexContent  `json:"content,omitempty"`
	Name      string          `json:"name,omitempty"`
	Arguments string          `json:"arguments,omitempty"`
	Input     string          `json:"input,omitempty"`
	CallID    string          `json:"call_id,omitempty"`
	Output    json.RawMessage `json:"output,omitempty"` // a string, or content items
}

type codexContent struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
}

// codexContext marks the messages Codex adds to a session itself: its
// instructions, the AGENTS.md files and the environment, not the user's.
var codexContext = []string{"<environment_context>", "<user_instructions>", "# AGENTS.md", "<permissions", "<INSTRUCTIONS>", "<skills_instructions>", "<turn_aborted>"}

func (codex) Transcript(state string) ([]api.Turn, error) {
	files, _ := filepath.Glob(filepath.Join(state, "sessions", "*", "*", "*", "rollout-*.jsonl"))
	sort.Slice(files, func(i, j int) bool { return modTime(files[i]).Before(modTime(files[j])) })
	var turns []api.Turn
	for _, file := range files {
		f, err := os.Open(file)
		if err != nil {
			return nil, err
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 1<<20), 1<<26)
		for sc.Scan() {
			var l codexLine
			var it codexItem
			if json.Unmarshal(sc.Bytes(), &l) != nil || l.Type != "response_item" || json.Unmarshal(l.Payload, &it) != nil {
				continue
			}
			switch it.Type {
			case "message":
				for _, c := range it.Content {
					switch {
					case it.Role == "assistant" && c.Type == "output_text":
						turns = append(turns, api.Turn{Role: "agent", Text: c.Text, Time: l.Timestamp})
					case it.Role == "user" && c.Type == "input_text" && !slices.ContainsFunc(codexContext, func(p string) bool { return strings.HasPrefix(strings.TrimSpace(c.Text), p) }):
						turns = append(turns, api.Turn{Role: "user", Text: c.Text, Time: l.Timestamp})
					}
				}
			case "function_call":
				turns = append(turns, api.Turn{Role: "agent", Tool: it.Name, Input: it.Arguments, Time: l.Timestamp})
			case "custom_tool_call":
				turns = append(turns, api.Turn{Role: "agent", Tool: it.Name, Input: it.Input, Time: l.Timestamp})
			case "function_call_output", "custom_tool_call_output":
				turns = append(turns, api.Turn{Role: "tool", Output: codexOutput(it.Output), Time: l.Timestamp})
			}
		}
		f.Close()
		if err := sc.Err(); err != nil {
			return nil, err
		}
	}
	return turns, nil
}

// codexOutput is a tool call's output: a string, or content items.
func codexOutput(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var cs []codexContent
	json.Unmarshal(raw, &cs)
	var parts []string
	for _, c := range cs {
		if c.Text != "" {
			parts = append(parts, c.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func (c codex) Seed(state, from string, turns []api.Turn) error {
	now := time.Now().UTC()
	dir := filepath.Join(state, "sessions", now.Format("2006"), now.Format("01"), now.Format("02"))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	id := uuid()
	var b strings.Builder
	write := func(t time.Time, typ string, payload any) {
		p, _ := json.Marshal(payload)
		line, _ := json.Marshal(codexLine{Timestamp: t, Type: typ, Payload: p})
		b.Write(line)
		b.WriteByte('\n')
	}
	write(now, "session_meta", map[string]any{
		"session_id": id, "id": id, "timestamp": now.Format(time.RFC3339), "cwd": workdir,
		"originator": "codex_exec", "cli_version": c.Pin().Version, "source": "exec", "model_provider": "harness",
	})
	for i, t := range conversation(from, turns) {
		it := codexItem{Type: "message", Role: "user", Content: []codexContent{{Type: "input_text", Text: t.Text}}}
		if t.Role == "agent" {
			it = codexItem{Type: "message", Role: "assistant", Content: []codexContent{{Type: "output_text", Text: t.Text}}}
		}
		write(now.Add(time.Duration(i+1)*time.Millisecond), "response_item", it)
	}
	name := fmt.Sprintf("rollout-%s-%s.jsonl", now.Format("2006-01-02T15-04-05"), id)
	return os.WriteFile(filepath.Join(dir, name), []byte(b.String()), 0o644)
}
