package slack

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
)

func secret(name string) (string, error) {
	return map[string]string{"slack_token": "xoxb-t", "slack_signing_secret": "shh"}[name], nil
}

// Post and History speak the Web API with the bot's token.
func TestPostAndHistory(t *testing.T) {
	var got []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer xoxb-t" {
			w.Write([]byte(`{"ok":false,"error":"not_authed"}`))
			return
		}
		var in map[string]any
		json.NewDecoder(r.Body).Decode(&in)
		in["method"] = strings.TrimPrefix(r.URL.Path, "/api/")
		got = append(got, in)
		switch in["method"] {
		case "chat.postMessage":
			w.Write([]byte(`{"ok":true,"ts":"1700000000.000200"}`))
		case "conversations.replies":
			w.Write([]byte(`{"ok":true,"messages":[{"ts":"1700000000.000100","user":"U1","text":"hi"},{"ts":"1700000000.000200","thread_ts":"1700000000.000100","bot_id":"B1","text":"hello"}]}`))
		default:
			w.Write([]byte(`{"ok":false,"error":"unknown_method"}`))
		}
	}))
	defer srv.Close()
	c := New(srv.URL+"/api", secret)
	m, err := c.Post(context.Background(), "C1", "1700000000.000100", "hello")
	if err != nil || m.TS != "1700000000.000200" {
		t.Fatalf("post: %+v %v", m, err)
	}
	if got[0]["thread_ts"] != "1700000000.000100" || got[0]["channel"] != "C1" {
		t.Fatalf("post sent %v", got[0])
	}
	ms, err := c.History(context.Background(), "C1", "1700000000.000100")
	if err != nil || len(ms) != 2 || ms[0].Text != "hi" {
		t.Fatalf("history: %+v %v", ms, err)
	}
	if ch, ts, ok := c.ParseLink(ms[1].Link); !ok || ch != "C1" || ts != "1700000000.000200" {
		t.Fatalf("link %s read back as %s %s %v", ms[1].Link, ch, ts, ok)
	}
}

// A webhook counts only when Slack signed it, and only a mention of the
// app is a message for the harness.
func TestWebhook(t *testing.T) {
	c := New("", secret)
	send := func(body string, sign bool) ([]platform.Event, []byte, error) {
		r := httptest.NewRequest("POST", "/webhooks/slack", strings.NewReader(body))
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		mac := hmac.New(sha256.New, []byte("shh"))
		fmt.Fprintf(mac, "v0:%s:%s", ts, body)
		r.Header.Set("X-Slack-Request-Timestamp", ts)
		if sign {
			r.Header.Set("X-Slack-Signature", "v0="+hex.EncodeToString(mac.Sum(nil)))
		}
		return c.Webhook(r, []byte(body))
	}
	if _, _, err := send(`{"type":"url_verification","challenge":"x"}`, false); err == nil {
		t.Fatal("an unsigned webhook was taken")
	}
	if _, reply, err := send(`{"type":"url_verification","challenge":"x"}`, true); err != nil || string(reply) != "x" {
		t.Fatalf("url check: %q %v", reply, err)
	}
	mention := `{"type":"event_callback","event":{"type":"app_mention","channel":"C1","user":"U1","text":"hi","ts":"1.000100"}}`
	es, _, err := send(mention, true)
	if err != nil || len(es) != 1 || es[0].Kind != platform.MessageCreated || es[0].Thread != "1.000100" || es[0].Text != "hi" {
		t.Fatalf("mention: %+v %v", es, err)
	}
	plain := strings.Replace(mention, "app_mention", "message", 1)
	if es, _, _ := send(plain, true); len(es) != 0 {
		t.Fatalf("a plain message became %+v", es)
	}
}
