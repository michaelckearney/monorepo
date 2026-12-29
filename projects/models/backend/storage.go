package backend

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Snapshot struct {
	ID           string `json:"id"`
	Commit       string `json:"commit"`
	Bytes        int64  `json:"bytes"`
	Reclaim      int64  `json:"reclaim"`
	Complete     bool   `json:"complete"`
	Verified     bool   `json:"verified"`
	Offline      bool   `json:"offline"`
	privateBytes int64
}

type manifest struct {
	Commit string `json:"sha"`
	Files  []file `json:"siblings"`
}

func (m *Library) cached(id, commit string) bool {
	if m.hub == nil {
		return true
	}
	for _, s := range m.snapshots {
		if s.ID == id && s.Commit == commit {
			return s.Complete
		}
	}
	return false
}

func (h *hub) metadata(ctx context.Context, id, ref string) (manifest, error) {
	var value manifest
	err := h.json(ctx, "/api/models/"+id+"/revision/"+url.PathEscape(ref)+"?blobs=true", &value)
	if err != nil {
		return value, err
	}
	if len(value.Commit) != 40 || !digest.MatchString(value.Commit) || len(value.Files) == 0 {
		return value, errors.New("Missing revision or files")
	}
	if len(ref) == 40 && digest.MatchString(ref) && value.Commit != ref {
		return value, errors.New("Hugging Face returned a different commit")
	}
	return value, nil
}

func (h *hub) manifestPath(id, hash string) string {
	return filepath.Join(h.repo(id), ".models", hash+".json")
}

func (h *hub) saveManifest(id string, value manifest) error {
	path := h.manifestPath(id, value.Commit)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".verified-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

var shardName = regexp.MustCompile(`^(.+-)([0-9]+)-of-([0-9]+)(\.(safetensors|bin|pt))$`)

// External snapshots can be partial downloads. Check the files named by
// the weight index and numbered shard sets even when the index is missing.
func completeWeights(root string, weights []string) bool {
	if len(weights) == 0 {
		return false
	}
	checkedSets := map[string]bool{}
	for _, file := range weights {
		parts := shardName.FindStringSubmatch(filepath.Base(file))
		if parts == nil {
			continue
		}
		set := filepath.Join(filepath.Dir(file), parts[1]+"of-"+parts[3]+parts[4])
		if checkedSets[set] {
			continue
		}
		checkedSets[set] = true
		total, err := strconv.Atoi(parts[3])
		if err != nil || total < 1 || total > len(weights) {
			return false
		}
		for i := 1; i <= total; i++ {
			name := fmt.Sprintf("%s%0*d-of-%s%s", parts[1], len(parts[2]), i, parts[3], parts[4])
			info, err := os.Stat(filepath.Join(filepath.Dir(file), name))
			if err != nil || info.Size() == 0 {
				return false
			}
		}
	}
	for _, name := range []string{"model.safetensors.index.json", "pytorch_model.bin.index.json"} {
		data, err := os.ReadFile(filepath.Join(root, name))
		if os.IsNotExist(err) {
			continue
		}
		var index struct {
			Weights map[string]string `json:"weight_map"`
		}
		if err != nil || json.Unmarshal(data, &index) != nil || len(index.Weights) == 0 {
			return false
		}
		checked := map[string]bool{}
		for _, file := range index.Weights {
			if checked[file] {
				continue
			}
			if !filepath.IsLocal(file) {
				return false
			}
			info, err := os.Stat(filepath.Join(root, file))
			if err != nil || info.Size() == 0 {
				return false
			}
			checked[file] = true
		}
	}
	return true
}

func (h *hub) scan() ([]Snapshot, error) {
	repos, err := os.ReadDir(h.cache)
	if err != nil {
		return nil, err
	}
	var all []Snapshot
	for _, entry := range repos {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "models--") {
			continue
		}
		id := strings.ReplaceAll(strings.TrimPrefix(entry.Name(), "models--"), "--", "/")
		if !validID(id) {
			continue
		}
		dir := filepath.Join(h.repo(id), "snapshots")
		snapshots, err := os.ReadDir(dir)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		repoRoot, err := filepath.EvalSymlinks(h.repo(id))
		if err != nil {
			return nil, err
		}
		refs := map[string]int{}
		sizes := map[string]int64{}
		paths := map[string]map[string]bool{}
		start := len(all)
		for _, snapshot := range snapshots {
			hash := snapshot.Name()
			if !snapshot.IsDir() || len(hash) != 40 || !digest.MatchString(hash) {
				continue
			}
			root := filepath.Join(dir, hash)
			s := Snapshot{ID: id, Commit: hash, Complete: true}
			paths[hash] = map[string]bool{}
			var weights []string
			err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if entry.IsDir() {
					return nil
				}
				info, err := os.Stat(path)
				if err != nil {
					s.Complete = false
					return nil
				}
				s.Bytes += info.Size()
				if info.Size() > 0 && (strings.HasSuffix(path, ".safetensors") || strings.HasSuffix(path, ".bin") || strings.HasSuffix(path, ".pt")) {
					weights = append(weights, path)
				}
				target, err := filepath.EvalSymlinks(path)
				if err != nil {
					s.Complete = false
					return nil
				}
				if !paths[hash][target] {
					refs[target]++
					paths[hash][target] = true
					sizes[target] = info.Size()
				}
				return nil
			})
			if err != nil {
				return nil, err
			}
			data, err := os.ReadFile(h.manifestPath(id, hash))
			var value manifest
			if err == nil && json.Unmarshal(data, &value) == nil && value.Commit == hash && len(value.Files) > 0 {
				s.Verified = true
				for _, f := range value.Files {
					if !filepath.IsLocal(f.Name) {
						s.Complete = false
						break
					}
					info, err := os.Stat(filepath.Join(root, f.Name))
					if err != nil || info.Size() != f.Size {
						s.Complete = false
						break
					}
				}
			} else {
				// External caches have no manifest. Require a model definition and
				// weights before offering a launch and expose verification separately.
				_, err := os.Stat(filepath.Join(root, "config.json"))
				s.Complete = s.Complete && err == nil && completeWeights(root, weights)
			}
			s.Verified = s.Verified && s.Complete
			all = append(all, s)
		}
		counted := map[string]bool{}
		for i := start; i < len(all); i++ {
			for path := range paths[all[i].Commit] {
				if strings.HasPrefix(path, filepath.Join(repoRoot, "blobs")+"/") || strings.HasPrefix(path, filepath.Join(repoRoot, "snapshots")+"/") {
					if refs[path] == 1 {
						all[i].Reclaim += sizes[path]
					}
					if !counted[path] {
						all[i].privateBytes += sizes[path]
						counted[path] = true
					}
				}
			}
		}
	}
	return all, nil
}

func (m *Library) refresh() error {
	m.scanMu.Lock()
	defer m.scanMu.Unlock()
	items, err := m.hub.scan()
	if err != nil {
		return err
	}
	// Count each referenced blob once, including shared files.
	var cacheBytes int64
	for _, s := range items {
		cacheBytes += s.privateBytes
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cacheBytes = cacheBytes
	for i := range items {
		err := m.db.QueryRow("SELECT EXISTS(SELECT 1 FROM offline WHERE model=? AND revision=?)", items[i].ID, items[i].Commit).Scan(&items[i].Offline)
		if err != nil {
			return err
		}
	}
	m.snapshots = items
	m.notify()
	return nil
}
func (m *Library) Refresh() error {
	if m.hub == nil {
		return errors.New("Connect to a server")
	}
	return m.refresh()
}

func validRef(ref string) bool {
	if len(ref) > 180 {
		return false
	}
	for _, part := range strings.Split(ref, "/") {
		if !revision.MatchString(part) || strings.Contains(part, "..") {
			return false
		}
	}
	return true
}

func storageJob(id string) string { return "storage:" + id }

func (m *Library) Download(id, ref string) error {
	return m.download(id, ref, false)
}
func (m *Library) download(id, ref string, repair bool) error {
	if !validID(id) || !validRef(ref) {
		return errors.New("Check the model ID and revision")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.hub == nil || m.draining || m.jobs[storageJob(id)] != nil {
		return errors.New("Server is busy")
	}
	if repair {
		for _, v := range m.models {
			if v.ID == id && (v.Enabled || m.free(v.Key) != nil) {
				return errors.New("Remove this model from the API and unload it before repair")
			}
		}
	}
	m.downloads[id] = &Download{ID: id, Revision: ref, Repair: repair}
	m.job(storageJob(id), "Download", func(ctx context.Context) error {
		hash, _, err := m.hub.transfer(ctx, Config{ID: id, Revision: ref}, func(n, total int64) {
			m.mu.Lock()
			defer m.mu.Unlock()
			d := m.downloads[id]
			d.Progress, d.Total = n, total
			m.notify()
		}, repair)
		if err != nil {
			if errors.Is(err, corrupt) {
				m.refresh()
			}
			return err
		}
		if err := m.refresh(); err != nil {
			return err
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		if repair {
			return nil
		}
		isBranch := len(ref) != 40 || !digest.MatchString(ref)
		if isBranch {
			_, err = m.db.Exec("INSERT INTO follows(model,branch,revision) VALUES(?,?,?) ON CONFLICT(model,branch) DO UPDATE SET revision=excluded.revision,dismissed=''", id, ref, hash)
		}
		if err != nil {
			return err
		}
		for i, u := range m.updates {
			if u.ID == id && u.Branch == ref {
				isBranch = false
			}
			if u.ID == id && (u.Latest == hash || ref == u.Branch) {
				if _, err = m.db.Exec("UPDATE follows SET revision=?,dismissed='' WHERE model=? AND branch=?", hash, id, u.Branch); err != nil {
					return err
				}
				m.updates[i] = Update{ID: id, Branch: u.Branch, Current: hash, Latest: hash}
			}
		}
		if isBranch {
			m.updates = append(m.updates, Update{ID: id, Branch: ref, Current: hash, Latest: hash})
		}
		return nil
	})
	return nil
}

func (m *Library) KeepOffline(id, hash string, keep bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.jobs[storageJob(id)] != nil || !m.cached(id, hash) {
		return errors.New("Revision is unavailable")
	}
	stmt := "DELETE FROM offline WHERE model=? AND revision=?"
	if keep {
		stmt = "INSERT OR IGNORE INTO offline(model,revision) VALUES(?,?)"
	}
	if _, err := m.db.Exec(stmt, id, hash); err != nil {
		return err
	}
	for i, s := range m.snapshots {
		if s.ID == id && s.Commit == hash {
			m.snapshots[i].Offline = keep
		}
	}
	m.notify()
	return nil
}

func (m *Library) RemoveRevision(id, hash string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.hub == nil || m.draining || m.jobs[storageJob(id)] != nil {
		return errors.New("Server is busy")
	}
	found := false
	for _, s := range m.snapshots {
		if s.ID == id && s.Commit == hash {
			if s.Offline {
				return errors.New("Turn off Keep offline first")
			}
			found = true
		}
	}
	if !found {
		return errors.New("Unknown revision")
	}
	for _, v := range m.models {
		if v.ID == id && v.Commit == hash {
			if v.Enabled {
				return errors.New("Disable the configuration first")
			}
			if err := m.free(v.Key); err != nil {
				return err
			}
		}
	}
	m.job(storageJob(id), "Delete revision", func(ctx context.Context) error {
		err := m.hub.remove(Model{Config: Config{ID: id}, Commit: hash})
		if err != nil {
			return err
		}
		if err := m.refresh(); err != nil {
			return err
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		_, err = m.db.Exec("DELETE FROM follows WHERE model=? AND revision=?", id, hash)
		if err == nil {
			m.updates = slices.DeleteFunc(m.updates, func(u Update) bool { return u.ID == id && u.Current == hash })
		}
		return err
	})
	return nil
}

func (m *Library) CheckUpdates(ctx context.Context) error {
	if m.hub == nil {
		return errors.New("Connect to a server")
	}
	rows, err := m.db.Query("SELECT model,branch,revision,dismissed FROM follows ORDER BY model,branch")
	if err != nil {
		return err
	}
	var updates []Update
	for rows.Next() {
		var u Update
		if err := rows.Scan(&u.ID, &u.Branch, &u.Current, &u.Dismissed); err != nil {
			rows.Close()
			return err
		}
		updates = append(updates, u)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for i := range updates {
		u := &updates[i]
		check, cancel := context.WithTimeout(ctx, 20*time.Second)
		latest, err := m.hub.metadata(check, u.ID, u.Branch)
		if err != nil {
			u.Problem = err.Error()
		} else {
			u.Latest = latest.Commit
			if u.Latest != u.Current {
				old, err := m.hub.metadata(check, u.ID, u.Current)
				if err == nil {
					u.Changes = changes(old, latest)
				}
			}
		}
		cancel()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, u := range updates {
		err := m.db.QueryRow("SELECT revision,dismissed FROM follows WHERE model=? AND branch=?", u.ID, u.Branch).Scan(&updates[i].Current, &updates[i].Dismissed)
		if err == sql.ErrNoRows {
			updates[i].Current = ""
		}
		if err != nil && err != sql.ErrNoRows {
			return err
		}
	}
	m.updates = nil
	for _, u := range updates {
		if u.Current != "" {
			m.updates = append(m.updates, u)
		}
	}
	m.notify()
	return nil
}
func (m *Library) follow(a Action) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !validID(a.ID) || !validRef(a.Value) || m.jobs[storageJob(a.ID)] != nil {
		return errors.New("Check the branch and wait for downloads to finish")
	}
	i := slices.IndexFunc(m.updates, func(u Update) bool { return u.ID == a.ID && u.Branch == a.Value })
	switch a.Op {
	case "unfollow":
		if _, err := m.db.Exec("DELETE FROM follows WHERE model=? AND branch=?", a.ID, a.Value); err != nil {
			return err
		}
		if i >= 0 {
			m.updates = slices.Delete(m.updates, i, i+1)
		}
	case "dismiss":
		if i < 0 || m.updates[i].Latest != a.Revision {
			return errors.New("The update changed")
		}
		revision := ""
		if a.Enabled {
			revision = a.Revision
		}
		if _, err := m.db.Exec("UPDATE follows SET dismissed=? WHERE model=? AND branch=?", revision, a.ID, a.Value); err != nil {
			return err
		}
		m.updates[i].Dismissed = revision
	case "follow":
		if !m.cached(a.ID, a.Revision) {
			return errors.New("Choose a downloaded revision")
		}
		if _, err := m.db.Exec("INSERT INTO follows(model,branch,revision) VALUES(?,?,?) ON CONFLICT(model,branch) DO UPDATE SET revision=excluded.revision,dismissed=''", a.ID, a.Value, a.Revision); err != nil {
			return err
		}
		u := Update{ID: a.ID, Branch: a.Value, Current: a.Revision, Latest: a.Revision}
		if i < 0 {
			m.updates = append(m.updates, u)
		} else {
			m.updates[i] = u
		}
	}
	m.notify()
	return nil
}
func changes(old, next manifest) string {
	before := map[string]string{}
	for _, f := range old.Files {
		before[f.Name] = f.Blob
	}
	var names []string
	for _, f := range next.Files {
		if previous, exists := before[f.Name]; !exists || previous != f.Blob {
			names = append(names, f.Name)
		}
		delete(before, f.Name)
	}
	for name := range before {
		names = append(names, "Removed "+name)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}
func (m *Library) watchStorage() {
	defer m.work.Done()
	scan := time.NewTicker(time.Minute)
	check := time.NewTicker(6 * time.Hour)
	defer scan.Stop()
	defer check.Stop()
	m.CheckUpdates(m.ctx)
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-scan.C:
			if err := m.refresh(); err != nil {
				m.mu.Lock()
				m.record("", fmt.Sprintf("Cache scan failed: %v", err))
				m.mu.Unlock()
			}
		case <-check.C:
			m.CheckUpdates(m.ctx)
		}
	}
}
