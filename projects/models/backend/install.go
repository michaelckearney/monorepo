package backend

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

func (c *Control) Install(ctx context.Context, node, recipe string, version int, devices string) error {
	c.changes.Lock()
	defer c.changes.Unlock()
	n, err := c.get(node)
	if err != nil {
		return err
	}
	saved, err := c.recipe(recipe)
	if err != nil {
		return err
	}
	if saved.Version != version {
		return errors.New("Recipe changed. Open it again.")
	}
	cfg := saved.Settings
	cfg.RecipeID, cfg.Version, cfg.Devices, cfg.Policy = recipe, version, devices, "On demand"
	snapshot, err := n.call(ctx, Action{Op: "snapshot"})
	if err != nil {
		return err
	}
	if snapshot.State == nil {
		return errors.New("Node unavailable")
	}
	for _, installed := range snapshot.State.Models {
		if recipeID(node, installed) == recipe {
			if installed.Enabled || installed.Status != "Unloaded" {
				return errors.New("Withdraw and unload the installation before updating it")
			}
			if max(1, installed.Version) == version {
				return errors.New("Recipe already installed")
			}
			cfg.Key = installed.Key
			cfg.Alias = installed.Alias
			break
		}
	}
	_, err = n.call(ctx, Action{Op: "install", Config: cfg})
	if err == nil {
		err = n.update(ctx)
	}
	return err
}

func (m *Library) install(cfg Config) error {
	if err := validatePortable(cfg); err != nil {
		return err
	}
	if !digest.MatchString(cfg.RecipeID) || len(cfg.RecipeID) != 64 || cfg.Version < 1 || len(strings.Split(cfg.Devices, ",")) != cfg.Count {
		return errors.New("Select the required number of devices")
	}
	if _, err := m.Preview(cfg); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.hub == nil || m.engine == nil || m.draining || m.jobs[storageJob(cfg.ID)] != nil {
		return errors.New("Node unavailable or busy")
	}
	for _, v := range m.models {
		if v.RecipeID == cfg.RecipeID && v.Key != cfg.Key {
			return errors.New("Recipe already installed")
		}
	}
	if cfg.Key != "" {
		old := m.models[cfg.Key]
		if old == nil || old.Enabled || old.RecipeID != "" && old.RecipeID != cfg.RecipeID || m.free(cfg.Key) != nil {
			return errors.New("Unload and withdraw the installation first")
		}
	}
	key := storageJob(cfg.ID)
	m.downloads[cfg.ID] = &Download{ID: cfg.ID, Revision: cfg.Revision, RecipeID: cfg.RecipeID}
	m.job(key, "Install", func(ctx context.Context) error {
		m.mu.Lock()
		cached := m.cached(cfg.ID, cfg.Revision)
		m.mu.Unlock()
		if !cached {
			_, _, err := m.hub.download(ctx, cfg, func(n, total int64) {
				m.mu.Lock()
				defer m.mu.Unlock()
				d := m.downloads[cfg.ID]
				d.Progress, d.Total = n, total
				m.notify()
			})
			if err != nil {
				return err
			}
			if err := m.refresh(); err != nil {
				return err
			}
		}
		m.mu.Lock()
		m.downloads[cfg.ID].Image = true
		m.notify()
		m.mu.Unlock()
		if d, ok := m.engine.(docker); ok {
			ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
			defer cancel()
			if _, err := d.pin(ctx, cfg.Image); err != nil {
				return fmt.Errorf("Engine image: %w", err)
			}
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !m.cached(cfg.ID, cfg.Revision) {
			return errors.New("Revision unavailable")
		}
		v := &Model{Config: cfg, Commit: cfg.Revision, Status: "Unloaded", ImageLocal: true, KV: -1}
		if cfg.Key == "" {
			v.Key = randomID()
		} else {
			old := m.models[cfg.Key]
			if old == nil || old.Enabled || m.free(cfg.Key) != nil {
				return errors.New("Installation changed during update")
			}
			if err := m.clearGenerated(old); err != nil {
				return err
			}
		}
		return m.store(v)
	})
	return nil
}
