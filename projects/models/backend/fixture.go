package backend

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	desktop "github.com/michaelckearney/monorepo/framework"
)

type fixtureEngine struct{ address string }

func (f fixtureEngine) start(ctx context.Context, model Model) (string, error) {
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-time.After(200 * time.Millisecond):
		return f.address, nil
	}
}
func (f fixtureEngine) alive(context.Context, string) bool { return true }
func (f fixtureEngine) stop(context.Context, string) error { return nil }
func (f fixtureEngine) gpu(context.Context) string         { return "Simulated GPU · 128 GB" }
func (f fixtureEngine) recover(context.Context, map[string]*Model) (map[string]string, error) {
	return map[string]string{}, nil
}

// Dev mode runs the real catalogue, download and gateway against loopback
// services. Its database and cache are separate from the production app.
func (m *Library) fixture() {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/models", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode([]result{{ID: "Qwen/Qwen3-0.6B"}, {ID: "Qwen/Qwen3-8B"}})
	})
	mux.HandleFunc("/api/models/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"sha":"%s","siblings":[{"rfilename":"weights","size":7,"lfs":{"sha256":"%x"}}]}`, strings.Repeat("a", 40), sha256.Sum256([]byte("weights")))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/") {
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"Hello"}}]}`)
			return
		}
		fmt.Fprint(w, "weights")
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		m.problem = err.Error()
		return
	}
	m.fixtureServer = &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go m.fixtureServer.Serve(ln)
	address := "http://" + ln.Addr().String()
	m.engine = fixtureEngine{address}
	m.gpu = m.engine.gpu(m.ctx)
	m.cache = desktop.DataDir() + "/cache"
	m.hub = &hub{base: address, cache: m.cache}
	gateway, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		m.problem = err.Error()
		return
	}
	m.listen(gateway)
	m.restorePinned()
}
