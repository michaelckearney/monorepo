package backend

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	desktop "github.com/michaelckearney/monorepo/framework"
)

type Config struct {
	ID           string `json:"id"`
	Revision     string `json:"revision"`
	Image        string `json:"image"`
	Quantization string `json:"quantization"`
	Context      int    `json:"context"`
	Memory       int    `json:"memory"`
	Policy       string `json:"policy"`
	Profile      string `json:"profile"`
}

type Model struct {
	Config
	Commit   string `json:"commit"`
	Bytes    int64  `json:"bytes"`
	Prepared bool   `json:"prepared"`
	Enabled  bool   `json:"enabled"`
	Status   string `json:"status"`
	Problem  string `json:"problem"`
	Progress int64  `json:"progress"`
	Total    int64  `json:"total"`
	Requests int    `json:"requests"`
	Started  string `json:"started"`
	Client   string `json:"client"`
}

type Event struct {
	Time    string `json:"time"`
	ID      string `json:"id"`
	Message string `json:"message"`
}

type State struct {
	Models   []Model `json:"models"`
	Activity []Event `json:"activity"`
	Endpoint string  `json:"endpoint"`
	Cache    string  `json:"cache"`
	GPU      string  `json:"gpu"`
	Problem  string  `json:"problem"`
	Draining bool    `json:"draining"`
	Queue    int     `json:"queue"`
}

type Library struct {
	mu                            sync.Mutex
	db                            *sql.DB
	ctx                           context.Context
	cancel                        context.CancelFunc
	work                          sync.WaitGroup
	models                        map[string]*Model
	running                       map[string]string
	jobs                          map[string]context.CancelFunc
	queue                         []*request
	changed                       chan struct{}
	switching, draining           bool
	engine                        engine
	hub                           *hub
	gateway                       *http.Server
	fixtureServer                 *http.Server
	endpoint, cache, gpu, problem string
}

func newManager(db *sql.DB) *Library {
	ctx, cancel := context.WithCancel(context.Background())
	m := &Library{db: db, ctx: ctx, cancel: cancel, models: map[string]*Model{}, running: map[string]string{}, jobs: map[string]context.CancelFunc{}, changed: make(chan struct{})}
	rows, err := db.Query("SELECT settings, commit_hash, bytes, prepared, enabled FROM models")
	if err != nil {
		panic(err)
	}
	defer rows.Close()
	for rows.Next() {
		v := &Model{Status: "Unloaded"}
		var settings string
		if err := rows.Scan(&settings, &v.Commit, &v.Bytes, &v.Prepared, &v.Enabled); err != nil {
			panic(err)
		}
		if err := json.Unmarshal([]byte(settings), &v.Config); err != nil {
			panic(err)
		}
		m.models[v.ID] = v
	}
	if err := rows.Err(); err != nil {
		panic(err)
	}
	return m
}

// All state changes, including queue admission, happen under mu. Closing
// changed wakes waiters without losing cancellation or an intervening update.
func (m *Library) notify() {
	close(m.changed)
	m.changed = make(chan struct{})
	desktop.Changed("models")
}

func (m *Library) record(id, message string) {
	_, err := m.db.Exec("INSERT INTO activity(model,message) VALUES(?,?)", id, message)
	if err != nil {
		m.problem = err.Error()
	}
	m.notify()
}

func (m *Library) Snapshot(ctx context.Context) (State, error) {
	desktop.Watch(ctx, "models")
	m.mu.Lock()
	defer m.mu.Unlock()
	s := State{Endpoint: m.endpoint, Cache: m.cache, GPU: m.gpu, Problem: m.problem, Draining: m.draining, Queue: len(m.queue), Models: []Model{}, Activity: []Event{}}
	for _, v := range m.models {
		s.Models = append(s.Models, *v)
	}
	sort.Slice(s.Models, func(i, j int) bool { return s.Models[i].ID < s.Models[j].ID })
	rows, err := m.db.Query("SELECT time,model,message FROM activity ORDER BY id DESC LIMIT 100")
	if err != nil {
		return s, err
	}
	defer rows.Close()
	for rows.Next() {
		var event Event
		if err := rows.Scan(&event.Time, &event.ID, &event.Message); err != nil {
			return s, err
		}
		s.Activity = append(s.Activity, event)
	}
	return s, rows.Err()
}

var (
	repoID   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,95}/[A-Za-z0-9][A-Za-z0-9_.-]{0,95}$`)
	revision = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)
	image    = regexp.MustCompile(`^[a-z0-9][a-z0-9._/-]*(?::[A-Za-z0-9_.-]+|@sha256:[a-f0-9]{64})$`)
)

func (c Config) validate() error {
	if !repoID.MatchString(c.ID) || strings.Contains(c.ID, "..") || strings.Contains(c.ID, "--") {
		return errors.New("Enter a Hugging Face ID such as Qwen/Qwen3-0.6B")
	}
	if !revision.MatchString(c.Revision) || !image.MatchString(c.Image) {
		return errors.New("Enter a revision and a tagged vLLM image or digest")
	}
	if c.Context < 1 || c.Context > 10000000 || c.Memory < 1 || c.Memory > 100 {
		return errors.New("Check context length and GPU memory percentage")
	}
	if c.Policy != "On demand" && c.Policy != "Keep loaded" && c.Policy != "Shared" {
		return errors.New("Choose a serving policy")
	}
	if c.Quantization != "" && !revision.MatchString(c.Quantization) {
		return errors.New("Invalid quantization")
	}
	if c.Profile != "" && c.Profile != "Spark Flash" && c.Profile != "Spark 35B" {
		return errors.New("Unknown profile")
	}
	if c.Profile == "Spark Flash" && c.ID != "nvidia/Qwen3.8-Flash-Next-FP4-Local" || c.Profile == "Spark 35B" && c.ID != "nvidia/Qwen3.6-35B-A3B-NVFP4" {
		return errors.New("This profile requires its matching model")
	}
	return nil
}

func (m *Library) store(v *Model) error {
	data, err := json.Marshal(v.Config)
	if err != nil {
		return err
	}
	_, err = m.db.Exec(`INSERT INTO models(id,settings,commit_hash,bytes,prepared,enabled)
        VALUES(?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET settings=excluded.settings,
        commit_hash=excluded.commit_hash,bytes=excluded.bytes,prepared=excluded.prepared,enabled=excluded.enabled`,
		v.ID, string(data), v.Commit, v.Bytes, v.Prepared, v.Enabled)
	if err == nil {
		m.models[v.ID] = v
	}
	return err
}

func (m *Library) Save(c Config) error {
	if err := c.validate(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.draining {
		return errors.New("Server is updating")
	}
	v := &Model{Config: c, Status: "Unloaded"}
	if old := m.models[c.ID]; old != nil {
		if err := m.free(c.ID); err != nil {
			return err
		}
		if old.Enabled {
			return errors.New("Disable the model before editing its configuration")
		}
		if old.Revision != c.Revision && old.Commit != "" {
			return errors.New("Remove the cached revision before changing it")
		}
		v.Bytes, v.Commit = old.Bytes, old.Commit
		v.Prepared = old.Prepared && c == old.Config
	}
	if err := m.store(v); err != nil {
		return err
	}
	m.record(c.ID, "Configuration saved")
	return nil
}

func (m *Library) free(id string) error {
	if m.draining || m.switching || m.jobs[id] != nil || m.running[id] != "" {
		return errors.New("Wait for work to finish and unload the model first")
	}
	for _, q := range m.queue {
		if q.id == id {
			return errors.New("Requests are waiting for this model")
		}
	}
	return nil
}

func (m *Library) Enable(id string, enabled bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	v := m.models[id]
	if v == nil {
		return errors.New("Unknown model")
	}
	if m.draining || m.switching || m.jobs[id] != nil {
		return errors.New("Wait for work to finish")
	}
	if m.endpoint == "" {
		return errors.New("Connect to a running Models server")
	}
	if enabled && !v.Prepared {
		return errors.New("Prepare the model before enabling it")
	}
	if !enabled && v.Requests > 0 {
		return errors.New("Requests are still running")
	}
	if enabled && v.Policy == "Keep loaded" {
		for _, other := range m.models {
			if other.ID != id && other.Enabled && other.Policy == "Keep loaded" {
				return fmt.Errorf("Disable %s before pinning another model", other.ID)
			}
		}
	}
	next := *v
	next.Enabled = enabled
	if err := m.store(&next); err != nil {
		return err
	}
	if enabled {
		m.record(id, "Enabled")
	} else {
		m.record(id, "Disabled")
	}
	if enabled && v.Policy == "Keep loaded" && m.running[id] == "" {
		return m.startJob(id, "Warm up")
	}
	return nil
}

func (m *Library) Delete(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.free(id); err != nil {
		return err
	}
	if v := m.models[id]; v == nil || v.Enabled || v.Commit != "" {
		return errors.New("Disable the model and remove its cache first")
	}
	if _, err := m.db.Exec("DELETE FROM models WHERE id=?", id); err != nil {
		return err
	}
	delete(m.models, id)
	m.record(id, "Removed from library")
	return nil
}

func (m *Library) drain() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.draining = true
	m.notify()
}

func (m *Library) idle() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.switching || len(m.jobs) > 0 || len(m.queue) > 0 {
		return false
	}
	for _, v := range m.models {
		if v.Requests > 0 {
			return false
		}
	}
	return true
}

func (m *Library) job(id, action string, run func(context.Context) error) {
	ctx, cancel := context.WithCancel(m.ctx)
	m.jobs[id] = cancel
	v := m.models[id]
	v.Problem = ""
	v.Status = action
	m.record(id, action)
	m.work.Add(1)
	go func() {
		defer m.work.Done()
		defer cancel()
		err := run(ctx)
		m.mu.Lock()
		defer m.mu.Unlock()
		delete(m.jobs, id)
		v := m.models[id]
		v.Progress, v.Total = 0, 0
		v.Status = "Unloaded"
		if m.running[id] != "" {
			v.Status = "Running"
		}
		if err != nil {
			v.Problem = err.Error()
			m.record(id, fmt.Sprintf("%s failed: %v", action, err))
		} else {
			m.record(id, action+" complete")
		}
	}()
}

func (m *Library) Run(id, action string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.startJob(id, action)
}

func (m *Library) startJob(id, action string) error {
	v := m.models[id]
	if v == nil {
		return errors.New("Unknown model")
	}
	if m.engine == nil || m.endpoint == "" {
		return errors.New("Connect to a running Models server")
	}
	if m.draining || m.jobs[id] != nil || m.switching {
		return errors.New("Server is busy")
	}
	switch action {
	case "Download", "Remove cache":
		if err := m.free(id); err != nil {
			return err
		}
		if v.Enabled {
			return errors.New("Disable the model first")
		}
		if action == "Download" && v.Commit != "" {
			return errors.New("Remove the existing revision before downloading again")
		}
		if action == "Remove cache" && v.Commit == "" {
			return errors.New("No cached revision")
		}
		m.job(id, action, func(ctx context.Context) error { return m.cacheJob(ctx, id, action) })
	case "Prepare", "Warm up", "Unload":
		if v.Commit == "" {
			return errors.New("Download the weights first")
		}
		if action == "Warm up" && !v.Prepared {
			return errors.New("Prepare the model first")
		}
		if action == "Unload" && m.running[id] == "" {
			return errors.New("Model is already unloaded")
		}
		if action != "Unload" && m.running[id] != "" {
			return errors.New("This model is already running")
		}
		if action != "Unload" {
			for other := range m.running {
				if p := m.models[other]; p.Policy == "Keep loaded" && p.Enabled {
					return fmt.Errorf("Unload %s before loading another model", other)
				}
			}
		}
		m.job(id, action, func(ctx context.Context) error {
			_, release, err := m.acquire(ctx, id, action)
			if err == nil {
				release()
			}
			return err
		})
	default:
		return errors.New("Unknown action")
	}
	return nil
}

func (m *Library) Cancel(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if cancel := m.jobs[id]; cancel != nil {
		cancel()
	}
}

func (m *Library) cacheJob(ctx context.Context, id, action string) error {
	m.mu.Lock()
	v := *m.models[id]
	m.mu.Unlock()
	if action == "Remove cache" {
		if err := m.hub.remove(v); err != nil {
			return err
		}
		v.Commit, v.Bytes, v.Prepared = "", 0, false
	} else {
		hash, bytes, err := m.hub.download(ctx, v.Config, func(n, total int64) {
			m.mu.Lock()
			defer m.mu.Unlock()
			m.models[id].Progress, m.models[id].Total = n, total
			m.notify()
		})
		if err != nil {
			return err
		}
		v.Commit, v.Bytes, v.Prepared = hash, bytes, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.store(&v)
}

func (m *Library) monitor() {
	defer m.work.Done()
	timer := time.NewTicker(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-timer.C:
			ctx, cancel := context.WithTimeout(m.ctx, 4*time.Second)
			gpu := m.engine.gpu(ctx)
			m.mu.Lock()
			if m.gpu != gpu {
				m.gpu = gpu
				m.notify()
			}
			var running []string
			for id := range m.running {
				running = append(running, id)
			}
			m.mu.Unlock()
			for _, id := range running {
				if m.engine.alive(ctx, id) {
					continue
				}
				m.mu.Lock()
				if v := m.models[id]; v != nil && m.running[id] != "" && !m.switching && m.jobs[id] == nil {
					delete(m.running, id)
					v.Status = "Unloaded"
					v.Started = ""
					v.Problem = "vLLM exited"
					m.record(id, v.Problem)
				}
				m.mu.Unlock()
			}
			cancel()
		}
	}
}
