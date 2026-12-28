package backend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	desktop "github.com/michaelckearney/monorepo/framework"
)

type host struct {
	Cache string
	Port  string
}

func init() {
	desktop.RegisterHost(desktop.Host{
		ConnectionsOnly: true, Docker: true, Port: 7430, Serve: serve,
		Fields: []desktop.HostField{
			{Group: "Models", Key: "cache", Label: "Hugging Face cache", Default: "~/.cache/huggingface/hub", Required: true},
			{Group: "Models", Key: "port", Label: "Inference port", Default: "8000", Required: true},
			{Group: "Hugging Face", Key: "hf_token", Label: "Read token", Secret: true},
		},
		Config: func(values map[string]string, _ map[string]bool) (string, error) {
			h := host{Cache: values["cache"], Port: values["port"]}
			if err := h.validate(); err != nil {
				return "", err
			}
			b, err := json.Marshal(h)
			return string(b), err
		},
	})
}

func (h host) validate() error {
	p, err := strconv.Atoi(h.Port)
	if err != nil || p < 1024 || p > 65535 || p == 7430 {
		return errors.New("Choose an inference port between 1024 and 65535 other than 7430")
	}
	if !(filepath.IsAbs(h.Cache) || strings.HasPrefix(h.Cache, "~/")) || strings.ContainsAny(h.Cache, ":,\n\r") {
		return errors.New("Use an absolute cache path or a path starting with ~/")
	}
	return nil
}

func serve(ctx context.Context) error {
	addr := os.Getenv("DESKTOP_ADDRESS")
	if addr == "" {
		addr = "127.0.0.1:7430"
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	defer ln.Close()
	return desktop.Serve(ctx, ln)
}

func Services() []desktop.Service {
	m := newManager(desktop.DB())
	if desktop.Mode() == "dev" {
		m.fixture()
	} else {
		m.initHost()
	}
	desktop.OnUpgrade(m.drain, m.idle)
	return []desktop.Service{desktop.NewService(m)}
}

func (m *Library) initHost() {
	if runtime.GOOS != "linux" {
		m.problem = "Connect to a Linux server with an NVIDIA GPU."
		return
	}
	if os.Getenv("DESKTOP_TOKEN_FILE") == "" && os.Getenv("DESKTOP_ADDRESS") == "" {
		m.problem = "Connect to a Linux server with an NVIDIA GPU."
		return
	}
	h := host{Cache: "~/.cache/huggingface/hub", Port: "8000"}
	data := desktop.DataDir()
	b, err := os.ReadFile(filepath.Join(data, "models.yaml"))
	if err == nil {
		err = json.Unmarshal(b, &h)
	} else if os.IsNotExist(err) {
		err = nil
	}
	if err == nil {
		err = h.validate()
	}
	if err != nil {
		m.problem = err.Error()
		return
	}
	if rest, ok := strings.CutPrefix(h.Cache, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			m.problem = err.Error()
			return
		}
		h.Cache = filepath.Join(home, rest)
	}
	if err := os.MkdirAll(h.Cache, 0755); err != nil {
		m.problem = err.Error()
		return
	}
	m.cache = h.Cache
	m.engine = docker{cache: h.Cache, data: data}
	m.hub = &hub{cache: h.Cache, token: filepath.Join(data, "secrets", "hf_token"), base: "https://huggingface.co"}
	ctx, cancel := context.WithTimeout(m.ctx, 15*time.Second)
	defer cancel()
	if _, err := command(ctx, "nvidia-smi", "-L"); err != nil {
		m.problem = "Check NVIDIA GPU access: " + err.Error()
		return
	}
	ln, err := net.Listen("tcp", "127.0.0.1:"+h.Port)
	if err != nil {
		m.problem = fmt.Sprintf("Inference endpoint unavailable: %v", err)
		return
	}
	if err := m.recover(ctx); err != nil {
		ln.Close()
		m.problem = err.Error()
		return
	}
	m.listen(ln)
	m.restorePinned()
	m.work.Add(1)
	go m.monitor()
}

func (m *Library) listen(ln net.Listener) {
	m.endpoint = "http://" + ln.Addr().String() + "/v1"
	m.gateway = &http.Server{Handler: m, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 90 * time.Second}
	go m.gateway.Serve(ln)
}

func (m *Library) ServiceShutdown() error {
	m.drain()
	m.cancel()
	if m.gateway != nil {
		m.gateway.Close()
	}
	if m.fixtureServer != nil {
		m.fixtureServer.Close()
	}
	m.work.Wait()
	return nil
}
