package agent

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Each CLI writes its current answer separately from diagnostics. The
// output directory is new for each turn, even when the agent resumes.
func (codex) FinalReply(output string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(output, "answer"))
	return string(raw), err
}

func (claude) FinalReply(output string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(output, "answer"))
	if err != nil {
		return "", err
	}
	var reply struct {
		Result  string `json:"result"`
		IsError bool   `json:"is_error"`
	}
	if err := json.Unmarshal(raw, &reply); err != nil {
		return "", err
	}
	if reply.IsError {
		return "", fmt.Errorf("Claude Code: %s", reply.Result)
	}
	return reply.Result, nil
}

func (opencode) FinalReply(output string) (string, error) {
	f, err := os.Open(filepath.Join(output, "answer"))
	if err != nil {
		return "", err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<16), 1<<26)
	var answer strings.Builder
	for sc.Scan() {
		var event struct {
			Type string
			Part struct{ Text string }
		}
		if err := json.Unmarshal(sc.Bytes(), &event); err != nil {
			return "", err
		}
		switch event.Type {
		case "step_start", "tool_use":
			answer.Reset()
		case "text":
			answer.WriteString(event.Part.Text)
		case "error":
			return "", fmt.Errorf("OpenCode: %s", sc.Text())
		}
	}
	return answer.String(), sc.Err()
}

func (mock) FinalReply(output string) (string, error) {
	return codex{}.FinalReply(output)
}
