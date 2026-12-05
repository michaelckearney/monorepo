package discord

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"

	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
)

// Limits on what one message holds: an embed's text, its title, the
// embeds, and the files, as a server that is not boosted takes them.
const (
	embedLimit  = 4096
	titleLimit  = 256
	maxEmbeds   = 10
	maxFiles    = 10
	maxFileSize = 10 << 20
	// captionLimit keeps a message's embeds within the 6000 characters
	// Discord takes for all of them.
	captionLimit = 150
)

// Show posts a card, and the thread under it if it has one, or replaces
// the card id names, files and all: its images show in embeds that name them by
// attachment, so an edit that kept the old files would leave them showing
// nothing.
func (c *Client) Show(ctx context.Context, channel, id string, card platform.Card) (string, error) {
	chID, err := c.id(ctx, channel)
	if err != nil {
		return "", err
	}
	payload := map[string]any{"embeds": embeds(card), "components": components(card.Button), "allowed_mentions": map[string]any{"parse": []string{}}}
	var files []platform.File
	for _, f := range card.Files {
		if len(files) < maxFiles && len(f.Data) <= maxFileSize {
			files = append(files, f)
		}
	}
	if id == "" {
		var out message
		if err := c.multipart(ctx, "POST", "/channels/"+chID+"/messages", payload, files, &out); err != nil {
			return "", err
		}
		if !card.Thread {
			return out.ID, nil
		}
		return out.ID, c.startThread(ctx, chID, out.ID)
	}
	payload["attachments"] = []any{}
	return id, c.multipart(ctx, "PATCH", "/channels/"+chID+"/messages/"+id, payload, files, nil)
}

func embeds(card platform.Card) []embed {
	title := card.Title
	if r := []rune(title); len(r) > titleLimit {
		title = string(r[:titleLimit-1]) + "…"
	}
	text := card.Text
	if r := []rune(text); len(r) > embedLimit {
		text = string(r[:embedLimit-1]) + "…"
	}
	out := []embed{{Title: title, URL: card.URL, Description: text, Color: card.Color}}
	for _, f := range card.Files {
		if len(out) >= maxEmbeds || !strings.HasPrefix(f.ContentType, "image/") || len(f.Data) > maxFileSize {
			continue
		}
		caption := f.Caption
		if r := []rune(caption); len(r) > captionLimit {
			caption = string(r[:captionLimit-1]) + "…"
		}
		e := embed{Title: caption, Color: card.Color}
		e.Image = &struct {
			URL string `json:"url"`
		}{"attachment://" + f.Name}
		out = append(out, e)
	}
	return out
}

func components(b *platform.Button) []any {
	if b == nil {
		return []any{}
	}
	return []any{map[string]any{"type": 1, "components": []any{
		map[string]any{"type": 2, "style": 3, "label": b.Label, "custom_id": b.ID, "disabled": b.Disabled},
	}}}
}

// multipart sends a message with files, as Discord takes them: the
// message as payload_json, and each file as files[n].
func (c *Client) multipart(ctx context.Context, method, path string, payload map[string]any, files []platform.File, out any) error {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	var att []map[string]any
	for i, f := range files {
		att = append(att, map[string]any{"id": i, "filename": f.Name})
	}
	if len(att) > 0 {
		payload["attachments"] = att
	}
	pj, _ := json.Marshal(payload)
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", `form-data; name="payload_json"`)
	h.Set("Content-Type", "application/json")
	part, _ := w.CreatePart(h)
	part.Write(pj)
	for i, f := range files {
		h := textproto.MIMEHeader{}
		h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="files[%d]"; filename=%q`, i, f.Name))
		h.Set("Content-Type", f.ContentType)
		part, _ := w.CreatePart(h)
		part.Write(f.Data)
	}
	w.Close()
	for {
		req, err := http.NewRequestWithContext(ctx, method, c.API+path, bytes.NewReader(body.Bytes()))
		if err != nil {
			return err
		}
		token, err := c.Secret("discord_bot_token")
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bot "+token)
		req.Header.Set("Content-Type", w.FormDataContentType())
		resp, err := c.HTTP.Do(req)
		if err != nil {
			return err
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if wait, ok := rateLimited(resp, raw); ok {
			if err := sleep(ctx, wait); err != nil {
				return err
			}
			continue
		}
		if resp.StatusCode >= 300 {
			e := &apiError{Status: resp.StatusCode}
			json.Unmarshal(raw, e)
			if e.Message == "" {
				e.Message = strings.TrimSpace(string(raw))
			}
			return e
		}
		if out != nil {
			return json.Unmarshal(raw, out)
		}
		return nil
	}
}

// Owner mentions the server's owner.
func (c *Client) Owner(ctx context.Context) (string, error) {
	if err := c.channels(ctx); err != nil {
		return "", err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return "<@" + c.ownerID + ">", nil
}
