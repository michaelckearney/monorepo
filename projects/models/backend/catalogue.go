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
	Alias        string `json:"alias" yaml:"-"`
	RecipeID     string `json:"recipeID" yaml:"-"`
	Version      int    `json:"version" yaml:"-"`
	Hardware     string `json:"hardware" yaml:"hardware,omitempty"`
	Count        int    `json:"count" yaml:"count"`
	Tensor       int    `json:"tensor" yaml:"tensorParallel,omitempty"`
	Pipeline     int    `json:"pipeline" yaml:"pipelineParallel,omitempty"`
	MaxSequences int    `json:"maxSequences" yaml:"maxSequences,omitempty"`
	MaxRequests  int    `json:"maxRequests" yaml:"maxRequests,omitempty"`
	DType        string `json:"dtype" yaml:"dtype,omitempty"`
	Key          string `json:"key" yaml:"-"`
	ID           string `json:"id" yaml:"id,omitempty"`
	Name         string `json:"name" yaml:"name,omitempty"`
	Revision     string `json:"revision" yaml:"revision,omitempty"`
	Engine       string `json:"engine" yaml:"engine,omitempty"`
	Image        string `json:"image" yaml:"image,omitempty"`
	Quantization string `json:"quantization" yaml:"quantization,omitempty"`
	Context      int    `json:"context" yaml:"context,omitempty"`
	Memory       int    `json:"memory" yaml:"memory,omitempty"`
	Policy       string `json:"policy" yaml:"-"`
	Devices      string `json:"devices" yaml:"-"`
	Arguments    string `json:"arguments" yaml:"arguments,omitempty"`
	Environment  string `json:"environment" yaml:"environment,omitempty"`
	HostIPC      bool   `json:"hostIPC" yaml:"hostIPC,omitempty"`
	Unconfined   bool   `json:"unconfined" yaml:"unconfined,omitempty"`
	Source       string `json:"source" yaml:"source,omitempty"`
}

type Model struct {
	Config
	Commit     string  `json:"commit"`
	Tested     bool    `json:"tested"`
	Enabled    bool    `json:"enabled"`
	Status     string  `json:"status"`
	Problem    string  `json:"problem"`
	Requests   int     `json:"requests"`
	Started    string  `json:"started"`
	Client     string  `json:"client"`
	Generated  int64   `json:"generated"`
	ImageBytes int64   `json:"imageBytes"`
	ImageLocal bool    `json:"imageLocal"`
	Latency    int64   `json:"latency"`
	Tokens     float64 `json:"tokens"`
	KV         float64 `json:"kv"`
}

type Download struct {
	RecipeID    string `json:"recipeID"`
	Image       bool   `json:"image"`
	ID          string `json:"id"`
	Revision    string `json:"revision"`
	Progress    int64  `json:"progress"`
	Total       int64  `json:"total"`
	Problem     string `json:"problem"`
	Repair      bool   `json:"repair"`
	NeedsRepair bool   `json:"needsRepair"`
}
type Update struct {
	Dismissed string `json:"dismissed"`
	ID        string `json:"id"`
	Branch    string `json:"branch"`
	Current   string `json:"current"`
	Latest    string `json:"latest"`
	Changes   string `json:"changes"`
	Problem   string `json:"problem"`
}
type Event struct {
	Node    string `json:"node"`
	NodeID  string `json:"nodeID"`
	Time    string `json:"time"`
	ID      string `json:"id"`
	Message string `json:"message"`
}

type State struct {
	NodeID     string     `json:"nodeID"`
	Models     []Model    `json:"models"`
	Activity   []Event    `json:"activity"`
	Revisions  []Snapshot `json:"revisions"`
	Downloads  []Download `json:"downloads"`
	Updates    []Update   `json:"updates"`
	Devices    []Device   `json:"devices"`
	History    []Usage    `json:"history"`
	Workloads  []Workload `json:"workloads"`
	Endpoint   string     `json:"endpoint"`
	Cache      string     `json:"cache"`
	CacheBytes int64      `json:"cacheBytes"`
	Problem    string     `json:"problem"`
	Draining   bool       `json:"draining"`
	Queue      int        `json:"queue"`
}
type Library struct {
	mu                       sync.Mutex
	db                       *sql.DB
	ctx                      context.Context
	cancel                   context.CancelFunc
	work                     sync.WaitGroup
	models                   map[string]*Model
	running                  map[string]string
	jobs                     map[string]context.CancelFunc
	queue                    []*request
	changed                  chan struct{}
	switching, draining      bool
	engine                   engine
	hub                      *hub
	fixtureServer            *http.Server
	endpoint, cache, problem string
	devices                  []Device
	history                  []Usage
	workloads                []Workload
	snapshots                []Snapshot
	cacheBytes               int64
	downloads                map[string]*Download
	updates                  []Update
	scanMu                   sync.Mutex
	data                     string
}

func newManager(db *sql.DB) *Library {
	ctx, cancel := context.WithCancel(context.Background())
	m := &Library{db: db, ctx: ctx, cancel: cancel, models: map[string]*Model{}, running: map[string]string{}, jobs: map[string]context.CancelFunc{}, changed: make(chan struct{}), downloads: map[string]*Download{}}
	rows, err := db.Query("SELECT settings,revision,tested,enabled FROM configurations")
	if err != nil {
		panic(err)
	}
	defer rows.Close()
	for rows.Next() {
		v := &Model{Status: "Unloaded", KV: -1}
		var settings string
		if err := rows.Scan(&settings, &v.Commit, &v.Tested, &v.Enabled); err != nil {
			panic(err)
		}
		if err := json.Unmarshal([]byte(settings), &v.Config); err != nil {
			panic(err)
		}
		v.Policy = "On demand"
		if v.Commit != "" {
			v.Revision = v.Commit
		}
		m.models[v.Key] = v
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
	s := State{Endpoint: m.endpoint, Cache: m.cache, CacheBytes: m.cacheBytes, Problem: m.problem, Draining: m.draining, Queue: len(m.queue), Revisions: append([]Snapshot{}, m.snapshots...), Updates: append([]Update{}, m.updates...), Devices: append([]Device{}, m.devices...), History: append([]Usage{}, m.history...), Workloads: append([]Workload{}, m.workloads...)}
	for _, v := range m.models {
		item := *v
		if item.Status == "Unloaded" {
			for _, q := range m.queue {
				if q.id == v.Key {
					item.Status = "Queued"
					break
				}
			}
		}
		s.Models = append(s.Models, item)
	}
	for _, d := range m.downloads {
		s.Downloads = append(s.Downloads, *d)
	}
	sort.Slice(s.Models, func(i, j int) bool { return s.Models[i].ID+s.Models[i].Name < s.Models[j].ID+s.Models[j].Name })
	if _, ok := m.engine.(fixtureEngine); ok {
		for _, v := range s.Models {
			if v.Status == "Running" {
				s.Workloads = append(s.Workloads, Workload{Name: v.Name, Key: v.Key, CPU: 1, Memory: 1 << 30, GPUBytes: 12 << 30})
			}
		}
	}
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
	repoID   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,95}(/[A-Za-z0-9][A-Za-z0-9_.-]{0,95})?$`)
	revision = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)
	image    = regexp.MustCompile(`^[a-z0-9][a-z0-9._/-]*(?::[A-Za-z0-9_.-]+|@sha256:[a-f0-9]{64})$`)
)

func (c Config) validate() error {
	if !validID(c.ID) || !revision.MatchString(c.Revision) {
		return errors.New("Check the Hugging Face ID and revision")
	}
	if c.Engine != "vLLM" && c.Engine != "SGLang" {
		return errors.New("Choose an engine")
	}
	if !image.MatchString(c.Image) {
		return errors.New("Enter an image tag or digest")
	}
	if c.Context < 0 || c.Context > 10000000 || c.Memory < 1 || c.Memory > 100 {
		return errors.New("Check context length and memory percentage")
	}
	if c.Count < 0 || c.Count > 1024 || c.Tensor < 0 || c.Pipeline < 0 || c.MaxSequences < 0 || c.MaxRequests < 0 || c.Tensor > 1024 || c.Pipeline > 1024 || c.Tensor > 0 && c.Pipeline > 0 && c.Tensor*c.Pipeline > c.Count || max(c.Tensor, c.Pipeline) > c.Count || c.Engine == "SGLang" && c.MaxSequences != 0 || c.Engine == "vLLM" && c.MaxRequests != 0 || c.DType != "" && !revision.MatchString(c.DType) {
		return errors.New("Check device count, parallelism and engine limits")
	}
	if c.Quantization != "" && !revision.MatchString(c.Quantization) {
		return errors.New("Invalid quantization")
	}
	if strings.TrimSpace(c.Name) == "" || len(c.Name) > 90 {
		return errors.New("Enter a configuration name")
	}
	return nil
}

func validID(id string) bool {
	return repoID.MatchString(id) && !strings.Contains(id, "..") && !strings.Contains(id, "--") && !strings.HasSuffix(id, ".")
}

func (m *Library) store(v *Model) error {
	if v.Key == "" {
		v.Key = v.ID
	}
	for _, other := range m.models {
		if other.Key != v.Key && other.ID == v.ID && other.Commit == v.Commit && other.Name == v.Name && v.RecipeID == "" {
			return errors.New("Configuration name already used")
		}
	}
	data, err := json.Marshal(v.Config)
	if err != nil {
		return err
	}
	_, err = m.db.Exec(`INSERT INTO configurations(key,model,revision,name,settings,enabled,tested)
 VALUES(?,?,?,?,?,?,?) ON CONFLICT(key) DO UPDATE SET model=excluded.model,revision=excluded.revision,name=excluded.name,settings=excluded.settings,enabled=excluded.enabled,tested=excluded.tested`,
		v.Key, v.ID, v.Commit, v.Name, string(data), v.Enabled, v.Tested)
	if err == nil {
		m.models[v.Key] = v
	}
	return err
}

func (m *Library) Save(ctx context.Context, c Config) (string, error) {
	if err := c.validate(); err != nil {
		return "", err
	}
	if len(c.Revision) != 40 || !digest.MatchString(c.Revision) {
		return "", errors.New("Select a downloaded revision")
	}
	if _, err := m.Preview(c); err != nil {
		return "", err
	}
	m.mu.Lock()
	d, ok := m.engine.(docker)
	m.mu.Unlock()
	if ok {
		ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
		defer cancel()
		original := c.Image
		pinned, err := d.pin(ctx, c.Image)
		if err != nil {
			return "", err
		}
		c.Image = pinned
		if err := m.rememberImage(pinned, original); err != nil {
			return "", err
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.draining || m.jobs[storageJob(c.ID)] != nil {
		return "", errors.New("Wait for work to finish")
	}
	if !m.cached(c.ID, c.Revision) {
		return "", errors.New("Download or verify this revision first")
	}
	v := &Model{Config: c, Commit: c.Revision, Status: "Unloaded", KV: -1, ImageLocal: true}
	if c.Key == "" {
		v.Key = fmt.Sprintf("%x", time.Now().UnixNano())
	} else {
		old := m.models[c.Key]
		if old == nil || old.RecipeID != c.RecipeID || c.RecipeID == "" && (old.ID != c.ID || old.Commit != c.Revision) {
			return "", errors.New("Unknown configuration")
		}
		if err := m.free(c.Key); err != nil {
			return "", err
		}
		if old.Enabled {
			return "", errors.New("Disable this configuration before editing it")
		}
		v.Tested = old.Tested && old.Config == c
		v.Generated = old.Generated
	}
	if err := m.store(v); err != nil {
		return "", err
	}
	m.record(c.ID, "Saved "+v.Name)
	return v.Key, nil
}

func (m *Library) free(id string) error {
	if m.draining || m.switching || m.jobs[id] != nil || m.running[id] != "" || m.models[id] != nil && m.models[id].Requests > 0 {
		return errors.New("Wait for work to finish and unload the model first")
	}
	for _, q := range m.queue {
		if q.id == id {
			return errors.New("Requests are waiting for this model")
		}
	}
	return nil
}

func (v *Model) apiName() string {
	if v.Alias != "" {
		return v.Alias
	}
	return v.ID
}
func (m *Library) route(id string) *Model {
	for _, v := range m.models {
		if v.apiName() == id && v.Enabled {
			return v
		}
	}
	return nil
}
func (m *Library) Enable(key string, enabled bool) error { return m.publish(key, enabled, "") }
func (m *Library) publish(key string, enabled bool, alias string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	v := m.models[key]
	if v == nil {
		return errors.New("Unknown configuration")
	}
	if m.draining || m.switching || m.jobs[key] != nil || m.jobs[storageJob(v.ID)] != nil {
		return errors.New("Wait for work to finish")
	}
	if enabled && !m.cached(v.ID, v.Commit) {
		return errors.New("Download or verify the revision first")
	}
	if alias == "" {
		alias = v.apiName()
	}
	if !validAlias(alias) {
		return errors.New("Enter a valid API name")
	}
	// Each installation has one name. Changing the selection leaves active leases intact.
	tx, err := m.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	previous := m.route(alias)
	if enabled && previous != nil && previous != v {
		if _, err = tx.Exec("UPDATE configurations SET enabled=0 WHERE key=?", previous.Key); err != nil {
			return err
		}
	}
	config := v.Config
	if enabled {
		config.Alias = alias
	}
	data, err := json.Marshal(config)
	if err != nil {
		return err
	}
	if _, err = tx.Exec("UPDATE configurations SET enabled=?,settings=? WHERE key=?", enabled, string(data), key); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if enabled && previous != nil {
		previous.Enabled = false
	}
	v.Config = config
	v.Enabled = enabled
	if enabled {
		m.record(v.ID, "Published "+alias)
	} else {
		m.record(v.ID, "Withdrew "+alias)
	}
	return nil
}

func (m *Library) Delete(key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.free(key); err != nil {
		return err
	}
	v := m.models[key]
	if v == nil || v.Enabled {
		return errors.New("Disable the configuration first")
	}
	if m.jobs[storageJob(v.ID)] != nil {
		return errors.New("Wait for storage work to finish")
	}
	if err := m.clearGenerated(v); err != nil {
		return err
	}
	if _, err := m.db.Exec("DELETE FROM configurations WHERE key=?", key); err != nil {
		return err
	}
	delete(m.models, key)
	m.record(v.ID, "Removed "+v.Name)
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

func (m *Library) job(key, action string, run func(context.Context) error) {
	ctx, cancel := context.WithCancel(m.ctx)
	m.jobs[key] = cancel
	v := m.models[key]
	id := strings.TrimPrefix(key, "storage:")
	if v != nil {
		v.Problem = ""
		v.Status = action
		id = v.ID
	}
	m.record(id, action)
	m.work.Add(1)
	go func() {
		defer m.work.Done()
		defer cancel()
		err := run(ctx)
		m.mu.Lock()
		defer m.mu.Unlock()
		delete(m.jobs, key)
		if v != nil {
			v.Status = "Unloaded"
			if m.running[key] != "" {
				v.Status = "Running"
			}
			if err != nil {
				v.Problem = err.Error()
			}
		}
		if d := m.downloads[id]; d != nil && (action == "Download" || action == "Install") {
			if err != nil {
				d.Problem = err.Error()
				d.NeedsRepair = errors.Is(err, cachedCorrupt)
			} else {
				delete(m.downloads, id)
			}
		}
		if err != nil {
			m.record(id, fmt.Sprintf("%s failed: %v", action, err))
		} else {
			m.record(id, action+" complete")
		}
	}()
}
func (m *Library) Run(key, action string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.startJob(key, action)
}
func (m *Library) startJob(key, action string) error {
	v := m.models[key]
	if v == nil {
		return errors.New("Unknown configuration")
	}
	if m.engine == nil || m.endpoint == "" {
		return errors.New("Connect to a running Models server")
	}
	if m.draining || m.jobs[key] != nil || m.switching || m.jobs[storageJob(v.ID)] != nil {
		return errors.New("Server is busy")
	}
	switch action {
	case "Start", "Unload":
		if action == "Start" && !m.cached(v.ID, v.Commit) {
			return errors.New("Download or verify the revision first")
		}
		if (action == "Unload") != (m.running[key] != "") {
			return errors.New("The model has changed state")
		}
		m.job(key, action, func(ctx context.Context) error {
			_, release, err := m.acquire(ctx, key, action)
			if err == nil {
				release()
			}
			return err
		})
	case "Clear generated files":
		if err := m.free(key); err != nil {
			return err
		}
		if v.Enabled {
			return errors.New("Disable this configuration first")
		}
		if err := m.clearGenerated(v); err != nil {
			return err
		}
		m.record(v.ID, "Cleared generated files for "+v.Name)
	default:
		return errors.New("Unknown action")
	}
	return nil
}
func (m *Library) Cancel(id string) {
	if validID(id) {
		id = storageJob(id)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if cancel := m.jobs[id]; cancel != nil {
		cancel()
	} else if d := m.downloads[strings.TrimPrefix(id, "storage:")]; d != nil && d.Problem != "" {
		delete(m.downloads, d.ID)
		m.notify()
	}
}
