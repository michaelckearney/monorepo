// Package slack is the Messaging adapter for Slack: its Web API, and its
// Events API webhooks.
package slack

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
)

// Client is one workspace. API is https://slack.com/api unless harness.yaml
// says otherwise.
type Client struct {
	API    string
	Secret platform.Secret
	HTTP   *http.Client
}

func New(api string, secret platform.Secret) *Client {
	if api == "" {
		api = "https://slack.com/api"
	}
	return &Client{API: strings.TrimRight(api, "/"), Secret: secret, HTTP: &http.Client{Timeout: 30 * time.Second}}
}

func (c *Client) call(ctx context.Context, method string, in map[string]any, out any) error {
	b, _ := json.Marshal(in)
	req, err := http.NewRequestWithContext(ctx, "POST", c.API+"/"+method, bytes.NewReader(b))
	if err != nil {
		return err
	}
	token, err := c.Secret("slack_token")
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var ok struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(raw, &ok); err != nil || !ok.OK {
		return fmt.Errorf("slack %s: %s %s", method, resp.Status, ok.Error)
	}
	if out != nil {
		return json.Unmarshal(raw, out)
	}
	return nil
}

func (c *Client) Post(ctx context.Context, channel, thread, text string) (platform.Message, error) {
	in := map[string]any{"channel": channel, "text": text}
	if thread != "" {
		in["thread_ts"] = thread
	}
	var out struct {
		TS string `json:"ts"`
	}
	err := c.call(ctx, "chat.postMessage", in, &out)
	return platform.Message{Channel: channel, TS: out.TS, Thread: thread, Text: text}, err
}

func (c *Client) History(ctx context.Context, channel, thread string) ([]platform.Message, error) {
	var out struct {
		Messages []struct {
			TS, User, Text, BotID string
			ThreadTS              string `json:"thread_ts"`
		} `json:"messages"`
	}
	if err := c.call(ctx, "conversations.replies", map[string]any{"channel": channel, "ts": thread}, &out); err != nil {
		return nil, err
	}
	var ms []platform.Message
	for _, m := range out.Messages {
		ms = append(ms, platform.Message{Channel: channel, TS: m.TS, Thread: m.ThreadTS, User: m.User, Text: m.Text, Link: c.Permalink(channel, m.TS)})
	}
	return ms, nil
}

// Search finds messages in every channel the harness is in.
func (c *Client) Search(ctx context.Context, query string) ([]platform.Message, error) {
	var out struct {
		Messages struct {
			Matches []struct {
				TS, User, Text, Permalink string
				ThreadTS                  string                `json:"thread_ts"`
				Channel                   struct{ Name string } `json:"channel"`
			} `json:"matches"`
		} `json:"messages"`
	}
	if err := c.call(ctx, "search.messages", map[string]any{"query": query}, &out); err != nil {
		return nil, err
	}
	var ms []platform.Message
	for _, m := range out.Messages.Matches {
		ms = append(ms, platform.Message{Channel: m.Channel.Name, TS: m.TS, Thread: m.ThreadTS, User: m.User, Text: m.Text, Link: m.Permalink})
	}
	return ms, nil
}

func (c *Client) base() string { return strings.TrimSuffix(c.API, "/api") }

// Permalink is a message's link: Slack takes its ts with the dot removed,
// after a p.
func (c *Client) Permalink(channel, ts string) string {
	return fmt.Sprintf("%s/archives/%s/p%s", c.base(), url.PathEscape(channel), strings.ReplaceAll(ts, ".", ""))
}

// ParseLink reads a permalink back into a channel and ts.
func (c *Client) ParseLink(link string) (string, string, bool) {
	rest, ok := strings.CutPrefix(link, c.base()+"/archives/")
	if !ok {
		return "", "", false
	}
	ch, p, ok := strings.Cut(rest, "/p")
	if !ok || len(p) < 7 {
		return "", "", false
	}
	if q, _, ok := strings.Cut(p, "?"); ok {
		p = q
	}
	return ch, p[:len(p)-6] + "." + p[len(p)-6:], true
}

// Webhook checks the request's signature with the signing secret, as Slack
// documents it, and answers the Events API's URL check.
func (c *Client) Webhook(r *http.Request, body []byte) ([]platform.Event, []byte, error) {
	secret, err := c.Secret("slack_signing_secret")
	if err != nil {
		return nil, nil, err
	}
	ts := r.Header.Get("X-Slack-Request-Timestamp")
	sec, _ := strconv.ParseInt(ts, 10, 64)
	if d := time.Since(time.Unix(sec, 0)); d > 5*time.Minute || d < -5*time.Minute {
		return nil, nil, fmt.Errorf("slack webhook: stale timestamp")
	}
	mac := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(mac, "v0:%s:%s", ts, body)
	want := "v0=" + hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(want), []byte(r.Header.Get("X-Slack-Signature"))) {
		return nil, nil, fmt.Errorf("slack webhook: bad signature")
	}
	var p struct {
		Type      string `json:"type"`
		Challenge string `json:"challenge"`
		Event     struct {
			Type     string `json:"type"`
			Channel  string `json:"channel"`
			User     string `json:"user"`
			Text     string `json:"text"`
			TS       string `json:"ts"`
			ThreadTS string `json:"thread_ts"`
			BotID    string `json:"bot_id"`
		} `json:"event"`
	}
	if err := json.Unmarshal(body, &p); err != nil {
		return nil, nil, err
	}
	if p.Type == "url_verification" {
		return nil, []byte(p.Challenge), nil
	}
	e := p.Event
	// Slack sends a message that mentions the app twice: as a message and
	// as an app_mention. Only the mention is for the harness.
	if p.Type != "event_callback" || e.Type != "app_mention" || e.BotID != "" {
		return nil, nil, nil
	}
	thread := e.ThreadTS
	if thread == "" {
		thread = e.TS
	}
	return []platform.Event{{ID: "slack-" + e.Channel + "-" + e.TS, Kind: platform.MessageCreated, Channel: e.Channel, Thread: thread, User: e.User,
		Text: e.Text, TS: e.TS, Link: c.Permalink(e.Channel, e.TS)}}, nil, nil
}
