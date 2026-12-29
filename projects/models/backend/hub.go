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
	"strconv"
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

type Reference struct {
	Name        string `json:"name"`
	Commit      string `json:"commit"`
	Description string `json:"description"`
}

func (m *Library) References(ctx context.Context, id string) ([]Reference, error) {
	if m.hub == nil || !validID(id) {
		return nil, errors.New("Enter a Hugging Face model ID")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	type ref struct {
		Name         string
		TargetCommit string
	}
	var metadata struct{ Branches, Tags []ref }
	base := "/api/models/" + id
	if err := m.hub.json(ctx, base+"/refs", &metadata); err != nil {
		return nil, err
	}
	var refs []Reference
	for _, branch := range metadata.Branches {
		refs = append(refs, Reference{branch.Name, branch.TargetCommit, "Branch"})
	}
	for _, tag := range metadata.Tags {
		refs = append(refs, Reference{tag.TargetCommit, tag.TargetCommit, "Tag " + tag.Name})
	}
	var history []struct{ ID, Title, Date string }
	if err := m.hub.json(ctx, base+"/commits/main", &history); err == nil {
		for _, c := range history {
			refs = append(refs, Reference{c.ID, c.ID, strings.Split(c.Date, "T")[0] + " · " + c.Title})
		}
	}
	return refs, nil
}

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
	body, _, err := h.open(ctx, path, 0)
	return body, err
}

func (h *hub) open(ctx context.Context, path string, offset int64) (io.ReadCloser, bool, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", h.base+path, nil)
	if err != nil {
		return nil, false, err
	}
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	token, err := os.ReadFile(h.token)
	if h.token != "" && err == nil && len(token) > 0 {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
	} else if h.token != "" && err != nil && !os.IsNotExist(err) {
		return nil, false, err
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
		return nil, false, err
	}
	if resp.StatusCode == 200 {
		return resp.Body, false, nil
	}
	if offset > 0 && resp.StatusCode == 206 && strings.HasPrefix(resp.Header.Get("Content-Range"), "bytes "+strconv.FormatInt(offset, 10)+"-") {
		return resp.Body, true, nil
	}
	resp.Body.Close()
	return nil, false, fmt.Errorf("Hugging Face returned %s", resp.Status)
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
	return h.transfer(ctx, c, progress, false)
}
func (h *hub) transfer(ctx context.Context, c Config, progress func(int64, int64), repair bool) (string, int64, error) {
	metadata, err := h.metadata(ctx, c.ID, c.Revision)
	if err != nil {
		return "", 0, err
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
		if !digest.MatchString(key) || f.LFS == nil && len(key) != 40 || f.LFS != nil && len(key) != 64 {
			return "", 0, fmt.Errorf("Missing checksum for %s", f.Name)
		}
		blob := filepath.Join(repo, "blobs", key)
		if err := os.MkdirAll(filepath.Dir(blob), 0755); err != nil {
			return "", 0, err
		}
		if err := h.fetch(ctx, c.ID, metadata.Commit, f, blob, func(n int64) { progress(done+n, total) }, repair); err != nil {
			if errors.Is(err, corrupt) {
				os.Remove(h.manifestPath(c.ID, metadata.Commit))
			}
			return "", 0, fmt.Errorf("%s: %w", f.Name, err)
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
	if err := h.saveManifest(c.ID, metadata); err != nil {
		return "", 0, err
	}
	return metadata.Commit, total, nil
}

var corrupt = errors.New("Checksum mismatch")
var cachedCorrupt = fmt.Errorf("%w in cached file", corrupt)

func (h *hub) fetch(ctx context.Context, id, commit string, f file, blob string, progress func(int64), repair bool) error {
	checksum := func() hash.Hash {
		if f.LFS != nil {
			return sha256.New()
		}
		sum := sha1.New()
		fmt.Fprintf(sum, "blob %d\x00", f.Size)
		return sum
	}
	existing, err := os.Open(blob)
	if err == nil {
		sum := checksum()
		n, err := copyBytes(ctx, sum, existing, 0, f.Size, progress)
		existing.Close()
		if err != nil && !errors.Is(err, corrupt) {
			return err
		}
		if err == nil && n == f.Size && hex.EncodeToString(sum.Sum(nil)) == filepath.Base(blob) {
			return nil
		}
		if !repair {
			return cachedCorrupt
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	// Keep interrupted bytes outside the published snapshot. The content
	// hash identifies the same file even if the requested branch moves.
	part := blob + ".partial"
	if info, err := os.Lstat(part); err == nil && !info.Mode().IsRegular() {
		return errors.New("Unexpected partial file")
	}
	tmp, err := os.OpenFile(part, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer tmp.Close()
	sum := checksum()
	n, err := copyBytes(ctx, sum, tmp, 0, f.Size, progress)
	if err != nil && !errors.Is(err, corrupt) {
		return err
	}
	if err != nil || n == f.Size && hex.EncodeToString(sum.Sum(nil)) != filepath.Base(blob) {
		if err := tmp.Truncate(0); err != nil {
			return err
		}
		if _, err := tmp.Seek(0, 0); err != nil {
			return err
		}
		n = 0
		sum = checksum()
	}
	if n < f.Size {
		path := id + "/resolve/" + commit + "/" + strings.ReplaceAll(url.PathEscape(f.Name), "%2F", "/")
		body, resumed, err := h.open(ctx, "/"+path, n)
		if err != nil {
			return err
		}
		defer body.Close()
		if !resumed && n > 0 {
			if err := tmp.Truncate(0); err != nil {
				return err
			}
			if _, err := tmp.Seek(0, 0); err != nil {
				return err
			}
			n = 0
			sum = checksum()
		}
		n, err = copyBytes(ctx, io.MultiWriter(tmp, sum), body, n, f.Size, progress)
		if err != nil {
			return err
		}
	}
	if n < f.Size {
		return io.ErrUnexpectedEOF
	}
	if hex.EncodeToString(sum.Sum(nil)) != filepath.Base(blob) {
		tmp.Close()
		os.Remove(part)
		return corrupt
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(part, blob)
}

func copyBytes(ctx context.Context, w io.Writer, source io.Reader, n, size int64, progress func(int64)) (int64, error) {
	buf := make([]byte, 1<<20)
	last := time.Now()
	for {
		if err := ctx.Err(); err != nil {
			return n, err
		}
		count, err := source.Read(buf)
		if count > 0 {
			n += int64(count)
			if n > size {
				return n, corrupt
			}
			if _, err := w.Write(buf[:count]); err != nil {
				return n, err
			}
			if time.Since(last) > 500*time.Millisecond {
				progress(n)
				last = time.Now()
			}
		}
		if err == io.EOF {
			return n, nil
		}
		if err != nil {
			return n, err
		}
	}
}

// A blob may belong to several revisions. Only remove links in the chosen
// snapshot, then reclaim blobs that no remaining snapshot references.
func (h *hub) remove(v Model) error {
	if len(v.Commit) != 40 || !digest.MatchString(v.Commit) || !validID(v.ID) {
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
		if !strings.HasPrefix(target, filepath.Join(repo, "blobs")+"/") || !digest.MatchString(filepath.Base(target)) {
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
	if err := os.Remove(h.manifestPath(v.ID, v.Commit)); err != nil && !os.IsNotExist(err) {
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
