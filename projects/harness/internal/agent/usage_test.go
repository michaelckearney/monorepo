package agent

import (
	"net/http"
	"testing"
	"time"
)

func TestClaudeUsageIsTheTighterWindow(t *testing.T) {
	h := http.Header{}
	h.Set("Anthropic-Ratelimit-Unified-5h-Utilization", "0.81")
	h.Set("Anthropic-Ratelimit-Unified-5h-Reset", "1765944000")
	h.Set("Anthropic-Ratelimit-Unified-7d-Utilization", "0.40")
	h.Set("Anthropic-Ratelimit-Unified-7d-Reset", "1766400000")
	left, resets, ok := claude{}.Usage(h)
	if !ok || left != 19 || !resets.Equal(time.Unix(1765944000, 0)) {
		t.Errorf("got %d%% left until %v (%v), want 19%% until the 5h window's reset", left, resets, ok)
	}

	h.Set("Anthropic-Ratelimit-Unified-7d-Utilization", "0.95")
	left, resets, _ = claude{}.Usage(h)
	if left != 5 || !resets.Equal(time.Unix(1766400000, 0)) {
		t.Errorf("got %d%% left until %v, want 5%% until the 7d window's reset", left, resets)
	}

	if _, _, ok := (claude{}).Usage(http.Header{}); ok {
		t.Error("a reply without utilization says nothing")
	}
}
