package backend

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type hub struct{ base, cache, token string }

type result struct {
	ID    string `json:"id"`
	Gated any    `json:"gated"`
}
type file struct {
	Name string `json:"rfilename"`
	Size int64  `json:"size"`
	Blob string `json:"blobId"`
	LFS  *struct {
		Hash string `json:"sha256"`
	} `json:"lfs"`
}

var digest = regexp.MustCompile(`^[a-f0-9]{40}([a-f0-9]{24})?$`)

func (m *Library) Search(ctx context.Context, query string) ([]result, error) {
	if m.hub == nil {
		return nil, errors.New("Connect to a Models server")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var matches []result
	err := m.hub.json(ctx, "/api/models?limit=20&search="+url.QueryEscape(query), &matches)
	return matches, err
}

func (h *hub) get(ctx context.Context, path string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", h.base+path, nil)
	if err != nil {
		return nil, err
	}
	token, err := os.ReadFile(h.token)
	if err == nil && len(token) > 0 {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
	} else if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	client := http.Client{CheckRedirect: func(next *http.Request, via []*http.Request) error {
		if len(via) > 10 || next.URL.Scheme != "https" {
			return errors.New("Invalid Hugging Face redirect")
		}
		if next.URL.Host != via[0].URL.Host {
			next.Header.Del("Authorization")
		}
		return nil
	}}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		resp.Body.Close()
		return nil, fmt.Errorf("Hugging Face returned %s", resp.Status)
	}
	return resp.Body, nil
}

func (h *hub) json(ctx context.Context, path string, out any) error {
	body, err := h.get(ctx, path)
	if err != nil {
		return err
	}
	defer body.Close()
	return json.NewDecoder(io.LimitReader(body, 32<<20)).Decode(out)
}

func (h *hub) repo(id string) string {
	return filepath.Join(h.cache, "models--"+strings.ReplaceAll(id, "/", "--"))
}

func (h *hub) download(ctx context.Context, c Config, progress func(int64, int64)) (string, int64, error) {
	var metadata struct {
		Commit string `json:"sha"`
		Files  []file `json:"siblings"`
	}
	if err := h.json(ctx, "/api/models/"+c.ID+"/revision/"+c.Revision+"?blobs=true", &metadata); err != nil {
		return "", 0, err
	}
	if len(metadata.Commit) != 40 || !digest.MatchString(metadata.Commit) || len(metadata.Files) == 0 {
		return "", 0, errors.New("Missing revision or files")
	}
	repo := h.repo(c.ID)
	snapshot := filepath.Join(repo, "snapshots", metadata.Commit)
	var done, total int64
	for _, f := range metadata.Files {
		if !filepath.IsLocal(f.Name) || filepath.Clean(f.Name) != f.Name || f.Name == "." || strings.Contains(f.Name, "\\") || f.Size < 0 {
			return "", 0, errors.New("Invalid file in model repository")
		}
		total += f.Size
	}
	progress(0, total)
	for _, f := range metadata.Files {
		if ctx.Err() != nil {
			return "", 0, ctx.Err()
		}
		key := f.Blob
		if f.LFS != nil {
			key = f.LFS.Hash
		}
		if !digest.MatchString(key) {
			return "", 0, fmt.Errorf("Missing checksum for %s", f.Name)
		}
		blob := filepath.Join(repo, "blobs", key)
		if err := os.MkdirAll(filepath.Dir(blob), 0755); err != nil {
			return "", 0, err
		}
		if err := h.fetch(ctx, c.ID, metadata.Commit, f, blob, func(n int64) { progress(done+n, total) }); err != nil {
			return "", 0, err
		}
		link := filepath.Join(snapshot, f.Name)
		if err := os.MkdirAll(filepath.Dir(link), 0755); err != nil {
			return "", 0, err
		}
		if _, err := os.Lstat(link); os.IsNotExist(err) {
			rel, err := filepath.Rel(filepath.Dir(link), blob)
			if err != nil {
				return "", 0, err
			}
			if err := os.Symlink(rel, link); err != nil {
				return "", 0, err
			}
		}
		target, err := os.Stat(link)
		if err != nil {
			return "", 0, err
		}
		file, err := os.Stat(blob)
		if err != nil || !os.SameFile(target, file) {
			return "", 0, fmt.Errorf("Unexpected cache entry for %s", f.Name)
		}
		done += f.Size
		progress(done, total)
	}
	return metadata.Commit, total, nil
}

func (h *hub) fetch(ctx context.Context, id, commit string, f file, blob string, progress func(int64)) error {
	var sum hash.Hash = sha256.New()
	if f.LFS == nil {
		sum = sha1.New()
		fmt.Fprintf(sum, "blob %d\x00", f.Size)
	}
	source, err := os.Open(blob)
	var tmp *os.File
	if os.IsNotExist(err) {
		path := id + "/resolve/" + commit + "/" + strings.ReplaceAll(url.PathEscape(f.Name), "%2F", "/")
		body, err := h.get(ctx, "/"+path)
		if err != nil {
			return err
		}
		defer body.Close()
		tmp, err = os.CreateTemp(filepath.Dir(blob), ".download-")
		if err != nil {
			return err
		}
		defer os.Remove(tmp.Name())
		defer tmp.Close()

		return copyVerified(ctx, body, tmp, sum, blob, f.Size, progress)
	}
	if err != nil {
		return err
	}
	defer source.Close()
	return copyVerified(ctx, source, nil, sum, blob, f.Size, progress)
}

func copyVerified(ctx context.Context, source io.Reader, tmp *os.File, sum hash.Hash, blob string, size int64, progress func(int64)) error {
	var writer io.Writer = sum
	if tmp != nil {
		writer = io.MultiWriter(tmp, sum)
	}
	buf := make([]byte, 1<<20)
	var n int64
	last := time.Now()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		count, err := source.Read(buf)
		if count > 0 {
			n += int64(count)
			if n > size {
				return errors.New("File exceeds expected size")
			}
			if _, err := writer.Write(buf[:count]); err != nil {
				return err
			}
			if time.Since(last) > 500*time.Millisecond {
				progress(n)
				last = time.Now()
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	if n != size || hex.EncodeToString(sum.Sum(nil)) != filepath.Base(blob) {
		return fmt.Errorf("Checksum mismatch for %s", filepath.Base(blob))
	}
	if tmp != nil {
		if err := tmp.Close(); err != nil {
			return err
		}
		return os.Rename(tmp.Name(), blob)
	}
	return nil
}

// A blob may belong to several revisions. Only remove links in the chosen
// snapshot, then reclaim blobs that no remaining snapshot references.
func (h *hub) remove(v Model) error {
	if v.Commit == "" || !digest.MatchString(v.Commit) || !repoID.MatchString(v.ID) {
		return errors.New("No cached revision")
	}
	repo := h.repo(v.ID)
	snapshots := filepath.Join(repo, "snapshots")
	selected := filepath.Join(snapshots, v.Commit)
	files := map[string]bool{}
	err := filepath.WalkDir(snapshots, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type()&os.ModeSymlink == 0 {
			return nil
		}
		link, err := os.Readlink(path)
		if err != nil {
			return err
		}
		target := filepath.Join(filepath.Dir(path), link)
		if filepath.Dir(target) != filepath.Join(repo, "blobs") {
			return nil
		}
		if !strings.HasPrefix(path, selected+"/") {
			files[target] = false
		} else if _, ok := files[target]; !ok {
			files[target] = true
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := os.RemoveAll(selected); err != nil {
		return err
	}
	for path, unused := range files {
		if unused {
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
	}
	return nil
}
