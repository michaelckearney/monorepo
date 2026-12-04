package github

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// The harness acts as a GitHub App, installed on the repository: its
// comments, PRs and merges are the App's bot, and its tokens last an hour.
// The App's id and private key are the host's secrets github_app_id and
// github_app_private_key. Each token is minted from them and kept until a
// few minutes before it expires.

// token is an installation token for the repository.
func (c *Client) token(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.tok != "" && time.Until(c.tokExp) > 5*time.Minute {
		return c.tok, nil
	}
	jwt, err := c.appJWT()
	if err != nil {
		return "", err
	}
	var inst struct {
		ID int64 `json:"id"`
	}
	if err := c.appDo(ctx, jwt, "GET", c.repo()+"/installation", &inst); err != nil {
		return "", fmt.Errorf("github: the App is not installed on %s: %v", c.Repo, err)
	}
	var out struct {
		Token     string    `json:"token"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	if err := c.appDo(ctx, jwt, "POST", fmt.Sprintf("/app/installations/%d/access_tokens", inst.ID), &out); err != nil {
		return "", err
	}
	if c.login == "" {
		var app struct {
			Slug string `json:"slug"`
		}
		if err := c.appDo(ctx, jwt, "GET", "/app", &app); err != nil {
			return "", err
		}
		c.login = app.Slug + "[bot]"
	}
	c.tok, c.tokExp = out.Token, out.ExpiresAt
	return c.tok, nil
}

// self is the login the harness acts as: the App's bot.
func (c *Client) self(ctx context.Context) string {
	c.token(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.login
}

// appJWT is the App's own short-lived credential, signed with its key,
// which only mints installation tokens.
func (c *Client) appJWT() (string, error) {
	id, err := c.Secret("github_app_id")
	if err != nil {
		return "", err
	}
	raw, err := c.Secret("github_app_private_key")
	if err != nil {
		return "", err
	}
	block, _ := pem.Decode([]byte(raw))
	if block == nil {
		return "", fmt.Errorf("github_app_private_key is not a PEM key")
	}
	var key *rsa.PrivateKey
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		key = k
	} else if k, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		key, _ = k.(*rsa.PrivateKey)
	}
	if key == nil {
		return "", fmt.Errorf("github_app_private_key is not an RSA key")
	}
	now := time.Now()
	enc := func(v any) string {
		b, _ := json.Marshal(v)
		return base64.RawURLEncoding.EncodeToString(b)
	}
	// iat is a minute back, for a clock a little ahead of GitHub's.
	unsigned := enc(map[string]string{"alg": "RS256", "typ": "JWT"}) + "." +
		enc(map[string]any{"iat": now.Add(-time.Minute).Unix(), "exp": now.Add(9 * time.Minute).Unix(), "iss": strings.TrimSpace(id)})
	sum := sha256.Sum256([]byte(unsigned))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return unsigned + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

func (c *Client) appDo(ctx context.Context, jwt, method, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, c.API+path, bytes.NewReader(nil))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+jwt)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return fmt.Errorf("github %s %s: %s: %s", method, path, resp.Status, strings.TrimSpace(string(raw)))
	}
	return json.Unmarshal(raw, out)
}
