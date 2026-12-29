package backend

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	desktop "github.com/michaelckearney/monorepo/framework"
	"gopkg.in/yaml.v3"
)

type SavedRecipe struct {
	ID       string `json:"id"`
	Version  int    `json:"version"`
	Settings Config `json:"settings"`
}

type recipeFile struct {
	Schema int `yaml:"schema"`
	Config `yaml:",inline"`
}

var aliasPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,191}$`)

func validAlias(name string) bool { return aliasPattern.MatchString(name) }

func (c *Control) routeFor(node, key string) Route {
	for _, r := range c.routes {
		if r.Node == node && r.Key == key {
			return r
		}
	}
	return Route{}
}

func recipeID(node string, v Model) string {
	if v.RecipeID != "" {
		return v.RecipeID
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(node+"\x00"+v.Key)))
}

func (c *Control) decorate(node string, models []Model) {
	for i := range models {
		v := &models[i]
		v.RecipeID = recipeID(node, *v)
		if v.Version == 0 {
			v.Version = 1
		}
		if v.Count == 0 {
			v.Count = len(strings.Split(v.Devices, ","))
		}
		route := c.routeFor(node, v.Key)
		v.Enabled = route.ID != ""
		if v.Enabled {
			v.Alias = route.ID
		}
	}
}

func portable(cfg Config) Config {
	cfg.Key, cfg.RecipeID, cfg.Alias, cfg.Devices, cfg.Policy = "", "", "", "", ""
	cfg.Version = 0
	return cfg
}

// Existing installations keep their original container keys, revision and API
// route. Remote agents can first appear months after the server was upgraded.
func (c *Control) adopt(node string, v Model) error {
	cfg := portable(v.Config)
	if cfg.Count == 0 {
		cfg.Count = len(strings.Split(v.Devices, ","))
	}
	cfg.Revision = v.Commit
	if typed, err := c.ParseOptions(cfg); err == nil && typed.validate() == nil {
		cfg = typed
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	result, err := c.db.Exec("INSERT OR IGNORE INTO recipes(id,version,settings) VALUES(?,?,?)", recipeID(node, v), max(1, v.Version), string(data))
	if err == nil {
		if n, _ := result.RowsAffected(); n > 0 {
			desktop.Changed("recipes")
		}
	}
	return err
}

func (c *Control) savedRecipes() ([]SavedRecipe, error) {
	rows, err := c.db.Query("SELECT id,version,settings FROM recipes ORDER BY json_extract(settings,'$.name') COLLATE NOCASE,id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []SavedRecipe
	for rows.Next() {
		var item SavedRecipe
		var data string
		if err := rows.Scan(&item.ID, &item.Version, &data); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(data), &item.Settings); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (c *Control) recipe(id string) (SavedRecipe, error) {
	var item SavedRecipe
	var data string
	item.ID = id
	err := c.db.QueryRow("SELECT version,settings FROM recipes WHERE id=?", id).Scan(&item.Version, &data)
	if err != nil {
		return item, errors.New("Recipe unavailable")
	}
	return item, json.Unmarshal([]byte(data), &item.Settings)
}

func (c *Control) ExportRecipe(id string) (string, error) {
	item, err := c.recipe(id)
	if err != nil {
		return "", err
	}
	data, err := yaml.Marshal(recipeFile{1, item.Settings})
	return string(data), err
}
func (c *Control) ImportRecipe(text string) (Config, error) {
	if len(text) > 256<<10 {
		return Config{}, errors.New("Recipe file is too large")
	}
	dec := yaml.NewDecoder(strings.NewReader(text))
	dec.KnownFields(true)
	var file recipeFile
	if err := dec.Decode(&file); err != nil {
		return Config{}, err
	}
	if file.Schema != 1 || dec.Decode(&struct{}{}) != io.EOF {
		return Config{}, errors.New("Expected one recipe with schema 1")
	}
	return file.Config, validatePortable(file.Config)
}

func validatePortable(cfg Config) error {
	if err := cfg.validate(); err != nil {
		return err
	}
	if cfg.Count < 1 || len(cfg.Revision) != 40 || !digest.MatchString(cfg.Revision) || !strings.Contains(cfg.Image, "@sha256:") {
		return errors.New("Choose a device count, commit and image digest")
	}
	if strings.ContainsAny(cfg.Hardware, "\n\r") || len(cfg.Hardware) > 120 {
		return errors.New("Check hardware description")
	}
	return validateOptions(cfg)
}

func (c *Control) SaveRecipe(ctx context.Context, item SavedRecipe) (string, error) {
	cfg := portable(item.Settings)
	cfg.Name = strings.TrimSpace(cfg.Name)
	if cfg.Count < 1 {
		return "", errors.New("Choose a device count")
	}
	if err := validateOptions(cfg); err != nil {
		return "", err
	}
	if err := cfg.validate(); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	if !digest.MatchString(cfg.Revision) || len(cfg.Revision) != 40 {
		h := &hub{base: "https://huggingface.co"}
		c.mu.RLock()
		if n := c.nodes["local"]; n != nil && n.local != nil && n.local.hub != nil {
			h = n.local.hub
		}
		c.mu.RUnlock()
		meta, err := h.metadata(ctx, cfg.ID, cfg.Revision)
		if err != nil {
			return "", fmt.Errorf("Resolve model revision: %w", err)
		}
		cfg.Revision = meta.Commit
	}
	if !strings.Contains(cfg.Image, "@") {
		if desktop.Mode() == "dev" {
			cfg.Image = strings.Split(cfg.Image, ":")[0] + "@sha256:" + strings.Repeat("a", 64)
		} else {
			pinned, err := resolveImage(ctx, cfg.Image)
			if err != nil {
				return "", fmt.Errorf("Resolve image digest: %w", err)
			}
			cfg.Image = pinned
		}
	}
	if err := validatePortable(cfg); err != nil {
		return "", err
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		return "", err
	}
	c.changes.Lock()
	defer c.changes.Unlock()
	if item.ID == "" {
		item.ID = randomID()
		_, err = c.db.Exec("INSERT INTO recipes(id,version,settings) VALUES(?,1,?)", item.ID, string(data))
	} else {
		result, e := c.db.Exec("UPDATE recipes SET settings=?,version=version+1 WHERE id=? AND version=?", string(data), item.ID, item.Version)
		if e != nil {
			return "", e
		}
		if n, _ := result.RowsAffected(); n != 1 {
			return "", errors.New("Recipe changed. Reopen it and try again.")
		}
	}
	if err != nil {
		return "", err
	}
	desktop.Changed("recipes")
	return item.ID, nil
}

// A server without Docker can resolve public Docker Hub tags without pulling
// an image. Other registries can be supplied as an immutable digest.
func resolveImage(ctx context.Context, tag string) (string, error) {
	repo, version, _ := strings.Cut(tag, ":")
	path := strings.TrimPrefix(repo, "docker.io/")
	if !strings.Contains(path, "/") {
		path = "library/" + path
	}
	if strings.Contains(strings.Split(path, "/")[0], ".") {
		return registryDigest(ctx, tag)
	}
	request, err := http.NewRequestWithContext(ctx, "GET", "https://auth.docker.io/token?service=registry.docker.io&scope="+url.QueryEscape("repository:"+path+":pull"), nil)
	if err != nil {
		return "", err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	var auth struct{ Token string }
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&auth); err != nil {
		return "", err
	}
	if auth.Token == "" {
		return "", errors.New("Registry authentication failed")
	}
	request, err = http.NewRequestWithContext(ctx, "HEAD", "https://registry-1.docker.io/v2/"+path+"/manifests/"+version, nil)
	if err != nil {
		return "", err
	}
	request.Header.Set("Authorization", "Bearer "+auth.Token)
	request.Header.Set("Accept", "application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json")
	result, err := http.DefaultClient.Do(request)
	if err != nil {
		return "", err
	}
	defer result.Body.Close()
	pinned := repo + "@" + result.Header.Get("Docker-Content-Digest")
	if result.StatusCode != 200 || !image.MatchString(pinned) {
		return "", fmt.Errorf("Check image tag or enter a digest (%s)", result.Status)
	}
	return pinned, nil
}
