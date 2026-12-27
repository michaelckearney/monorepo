package artifacts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/michaelckearney/monorepo/projects/harness/internal/platform"
	"github.com/opencontainers/go-digest"
	"github.com/opencontainers/image-spec/specs-go"
	oci "github.com/opencontainers/image-spec/specs-go/v1"
	"oras.land/oras-go/v2/errdef"
	"oras.land/oras-go/v2/registry/remote"
	"oras.land/oras-go/v2/registry/remote/auth"
)

// Keep private evidence in a package separate from the public environment
// image. The agent never gets a registry credential or an unrestricted URL.
type Registry struct {
	repo    *remote.Repository
	mu      sync.Mutex
	checked time.Time
}

func GitHub(repo string, secret platform.Secret) (*Registry, error) {
	name := strings.ToLower(repo)
	r, err := remote.NewRepository("ghcr.io/" + name + "-artifacts")
	if err != nil {
		return nil, err
	}
	r.Client = &auth.Client{Cache: auth.NewCache(), Credential: func(ctx context.Context, host string) (auth.Credential, error) {
		if host != "ghcr.io" {
			return auth.EmptyCredential, nil
		}
		tok, err := secret("artifact_github_token")
		return auth.Credential{Username: strings.Split(name, "/")[0], Password: tok}, err
	}}
	return &Registry{repo: r}, nil
}

func layer(f File) oci.Descriptor {
	return oci.Descriptor{MediaType: "application/octet-stream", Size: f.Size, Digest: digest.Digest("sha256:" + f.Digest), Annotations: map[string]string{oci.AnnotationTitle: f.Path}}
}

func (r *Registry) pushBlob(ctx context.Context, name string, src io.ReadSeeker) (File, error) {
	f, err := describe(name, src)
	if err != nil {
		return f, err
	}
	d := layer(f)
	exists, err := r.repo.Exists(ctx, d)
	if err != nil {
		return f, err
	}
	if !exists {
		if err := r.repo.Push(ctx, d, src); err != nil && !errors.Is(err, errdef.ErrAlreadyExists) {
			return f, err
		}
	}
	return f, nil
}

func (r *Registry) Read(ctx context.Context, f File, dst io.Writer) error {
	if err := Verify(f); err != nil {
		return err
	}
	src, err := r.repo.Fetch(ctx, layer(f))
	if err != nil {
		return err
	}
	defer src.Close()
	_, err = io.Copy(dst, src)
	return err
}

func (r *Registry) publish(ctx context.Context, tag string, files []File) error {
	cfg := oci.Descriptor{MediaType: oci.MediaTypeImageConfig, Size: 2, Digest: digest.FromString("{}")}
	if err := r.repo.Push(ctx, cfg, strings.NewReader("{}")); err != nil && !errors.Is(err, errdef.ErrAlreadyExists) {
		return err
	}
	m := oci.Manifest{Versioned: specs.Versioned{SchemaVersion: 2}, MediaType: oci.MediaTypeImageManifest, Config: cfg}
	for _, f := range files {
		m.Layers = append(m.Layers, layer(f))
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return r.repo.PushReference(ctx, oci.Descriptor{MediaType: m.MediaType, Size: int64(len(raw)), Digest: digest.FromBytes(raw)}, bytes.NewReader(raw), tag)
}

// GHCR can inherit a public repository's visibility. Check anonymous
// access before sending bytes, even when authenticating would succeed.
func (r *Registry) checkPrivate(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if time.Since(r.checked) < time.Minute {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	query := url.Values{"service": {"ghcr.io"}, "scope": {"repository:" + r.repo.Reference.Repository + ":pull"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://ghcr.io/token?"+query.Encode(), nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		r.checked = time.Now()
		return nil
	case http.StatusOK:
		return fmt.Errorf("refusing to upload to public package %s", r.repo.Reference.Repository)
	default:
		return fmt.Errorf("checking package visibility: %s", resp.Status)
	}
}

// Standalone files need a manifest too, so registry garbage collection
// cannot discard a private attachment before its first read.
func (r *Registry) Put(ctx context.Context, name string, src io.ReadSeeker) (File, error) {
	if err := r.checkPrivate(ctx); err != nil {
		return File{}, err
	}
	f, err := r.pushBlob(ctx, name, src)
	if err != nil {
		return f, err
	}
	if strings.HasPrefix(name, "ci/") {
		return f, nil
	}
	return f, r.publish(ctx, "file-"+f.Digest, []File{f})
}

func (r *Registry) PublishRun(ctx context.Context, commit, run, project string, files []File) error {
	if err := r.checkPrivate(ctx); err != nil {
		return err
	}
	key, err := catalog(commit, project)
	if err != nil {
		return err
	}
	if err := r.publish(ctx, key+"-"+run, files); err != nil {
		return err
	}
	return r.publish(ctx, key, files)
}

func (r *Registry) Run(ctx context.Context, commit, project string) ([]File, error) {
	key, err := catalog(commit, project)
	if err != nil {
		return nil, err
	}
	_, src, err := r.repo.FetchReference(ctx, key)
	if errors.Is(err, errdef.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer src.Close()
	var m oci.Manifest
	if err := json.NewDecoder(io.LimitReader(src, 16<<20)).Decode(&m); err != nil {
		return nil, err
	}
	var files []File
	for _, d := range m.Layers {
		f := File{Path: d.Annotations[oci.AnnotationTitle], Size: d.Size, Digest: strings.TrimPrefix(string(d.Digest), "sha256:")}
		if err := Verify(f); err != nil {
			return nil, err
		}
		if !strings.HasPrefix(f.Path, "ci/"+project+"/"+commit+"/") {
			return nil, fmt.Errorf("unexpected CI artifact %s", f.Path)
		}
		files = append(files, f)
	}
	return files, nil
}
