package backend

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

type Image struct {
	Digest string   `json:"digest"`
	Tag    string   `json:"tag"`
	UsedBy []string `json:"usedBy"`
	Size   int64    `json:"size"`
}

func registryDigest(ctx context.Context, tag string) (string, error) {
	if !image.MatchString(tag) || strings.Contains(tag, "@") {
		return "", errors.New("Enter a tagged image")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := command(ctx, "docker", "buildx", "imagetools", "inspect", tag)
	if err != nil {
		return "", fmt.Errorf("Check registry with Docker Buildx: %w", err)
	}
	repo, _, _ := strings.Cut(tag, ":")
	for _, line := range strings.Split(out, "\n") {
		if digest, ok := strings.CutPrefix(line, "Digest:"); ok {
			pinned := repo + "@" + strings.TrimSpace(digest)
			if image.MatchString(pinned) && strings.Contains(pinned, "@sha256:") {
				return pinned, nil
			}
			break
		}
	}
	return "", errors.New("Registry returned no digest")
}

func (m *Library) rememberImage(digest, tag string) error {
	if strings.Contains(tag, "@") {
		tag = ""
	}
	_, err := m.db.Exec("INSERT INTO engine_images(digest,tag) VALUES(?,?) ON CONFLICT(digest) DO UPDATE SET tag=excluded.tag WHERE excluded.tag<>''", digest, tag)
	return err
}

func (m *Library) images(ctx context.Context) ([]Image, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, v := range m.models {
		if err := m.rememberImage(v.Image, v.Image); err != nil {
			return nil, err
		}
	}
	rows, err := m.db.Query("SELECT digest,tag FROM engine_images ORDER BY digest")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Image
	for rows.Next() {
		var item Image
		if err := rows.Scan(&item.Digest, &item.Tag); err != nil {
			return nil, err
		}
		for _, v := range m.models {
			if v.Image == item.Digest {
				item.UsedBy = append(item.UsedBy, v.ID+" · "+v.Name)
			}
		}
		list = append(list, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if _, ok := m.engine.(docker); ok {
		for i := range list {
			out, err := command(ctx, "docker", "image", "inspect", "--format", "{{.Size}}", list[i].Digest)
			if err == nil {
				list[i].Size = int64(number(out))
			}
		}
	}
	return list, nil
}

func (m *Library) removeImage(ctx context.Context, digest string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !image.MatchString(digest) || !strings.Contains(digest, "@sha256:") {
		return errors.New("Select a pinned image")
	}
	for _, v := range m.models {
		if v.Image == digest {
			return errors.New("This image is in use")
		}
	}
	var known bool
	if err := m.db.QueryRow("SELECT EXISTS(SELECT 1 FROM engine_images WHERE digest=?)", digest).Scan(&known); err != nil {
		return err
	}
	if !known {
		return errors.New("Unknown image")
	}
	if _, ok := m.engine.(docker); ok {
		if _, err := command(ctx, "docker", "image", "rm", digest); err != nil {
			return err
		}
	}
	_, err := m.db.Exec("DELETE FROM engine_images WHERE digest=?", digest)
	if err == nil {
		m.record("", "Removed image "+digest)
	}
	return err
}
