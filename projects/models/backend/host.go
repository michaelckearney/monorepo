package backend

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net"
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
		ConnectionsOnly: true, Docker: false, Port: 7430, Serve: serve,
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
	if err != nil || p < 1024 || p > 65535 || p == 7430 || p == 7431 {
		return errors.New("Choose an inference port between 1024 and 65535 other than 7430 or 7431")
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
	if os.Getenv("DESKTOP_INSTANCE") == "node" {
		if os.Getenv("DESKTOP_TOKEN_FILE") == "" {
			panic("Node agent requires a token")
		}
		m := newManager(desktop.DB())
		m.initHost()
		if m.problem != "" {
			panic(m.problem)
		}
		agent = m
		desktop.OnUpgrade(m.drain, m.idle)
		return []desktop.Service{desktop.NewService(m)}
	}
	c := newControl(desktop.DB())
	desktop.OnUpgrade(c.drain, c.idle)
	return []desktop.Service{desktop.NewService(c)}
}

func (m *Library) initHost() {
	if runtime.GOOS != "linux" {
		m.problem = "Connect to a Linux server with Docker."
		return
	}
	check, cancelCheck := context.WithTimeout(m.ctx, 10*time.Second)
	defer cancelCheck()
	if _, err := command(check, "docker", "info", "--format", "{{.ServerVersion}}"); err != nil {
		m.problem = "Docker is unavailable on this machine."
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
	var saved string
	if err := m.db.QueryRow("SELECT cache FROM node_settings WHERE id=1").Scan(&saved); err == nil {
		h.Cache = saved
	} else if err != sql.ErrNoRows {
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
	m.data = data
	m.devices = detect(ctx)
	if err := m.refresh(); err != nil {
		m.problem = err.Error()
		return
	}

	if err := m.recover(ctx); err != nil {
		m.problem = err.Error()
		return
	}
	m.endpoint = "node"
	m.restorePinned()
	m.work.Add(2)
	go m.monitor()
	go m.watchStorage()
}

func (m *Library) ServiceShutdown() error {
	m.drain()
	m.cancel()
	if m.fixtureServer != nil {
		m.fixtureServer.Close()
	}
	m.work.Wait()
	return nil
}
