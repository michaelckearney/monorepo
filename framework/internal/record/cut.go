package record

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/michaelckearney/monorepo/framework/internal/generate"
	"github.com/michaelckearney/monorepo/framework/internal/steps"
)

// A recording keeps the app it ran and its steps, in app and steps.json,
// so a cut can play them again after the code has changed.
func keep(s *state, out string) error {
	raw, err := json.MarshalIndent(s.Steps, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(out, "steps.json"), raw, 0o644); err != nil {
		return err
	}
	in, err := os.Open(s.Server)
	if err != nil {
		return err
	}
	defer in.Close()
	f, err := os.OpenFile(filepath.Join(out, "app"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, in); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// part is one entry of a cut list: some steps of a recording, under a title.
type part struct {
	Recording string `yaml:"recording"`
	Steps     string `yaml:"steps"`
	Title     string `yaml:"title"`
}

// span reads "3", "2-4" or "" (every step) as the first and last step,
// counted from 1.
func span(s string, n int) (int, int, error) {
	if strings.TrimSpace(s) == "" {
		return 1, n, nil
	}
	a, b, ok := strings.Cut(s, "-")
	if !ok {
		b = a
	}
	from, err1 := strconv.Atoi(strings.TrimSpace(a))
	to, err2 := strconv.Atoi(strings.TrimSpace(b))
	if err1 != nil || err2 != nil || from < 1 || to < from || to > n {
		return 0, 0, fmt.Errorf("steps %q: give one step or a range such as 2-4, of the recording's 1-%d", s, n)
	}
	return from, to, nil
}

// Cut plays the parts a cut list names into one video, each under its
// title: each part's recording on the app it was recorded on, with fresh
// data. A part's earlier steps run under its title, to set the app up;
// its own steps run at the replay's pace.
func Cut(ctx context.Context, dir, list string) error {
	p, err := loadProject(dir)
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(list)
	if err != nil {
		return err
	}
	var parts []part
	if err := yaml.Unmarshal(raw, &parts); err != nil {
		return steps.Fail("%s: a cut list is a list of recording, steps and title: %v", list, err)
	}
	if len(parts) == 0 {
		return steps.Fail("%s lists no parts", list)
	}
	type planned struct {
		part
		app      string
		all      []step
		from, to int
	}
	var plan []planned
	for i, pt := range parts {
		rec := pt.Recording
		if !filepath.IsAbs(rec) {
			rec = filepath.Join(p.Root, rec)
		}
		var all []step
		raw, err := os.ReadFile(filepath.Join(rec, "steps.json"))
		if err == nil {
			err = json.Unmarshal(raw, &all)
		}
		if err != nil {
			return steps.Fail("part %d: %s is not a recording harness record stop finished: %v", i+1, pt.Recording, err)
		}
		from, to, err := span(pt.Steps, len(all))
		if err != nil {
			return steps.Fail("part %d: %v", i+1, err)
		}
		plan = append(plan, planned{pt, filepath.Join(rec, "app"), all, from, to})
	}

	out := filepath.Join(p.DesktopDir, "recordings", time.Now().Format("2006-01-02-150405")+"-cut")
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	c, err := newCLI(ctx, p, sessionName(p)+"-cut")
	if err != nil {
		return err
	}
	if err := writeConfig(p, "replay"); err != nil {
		return err
	}
	port, err := steps.FreePort()
	if err != nil {
		return err
	}
	video := filepath.Join(out, "video.webm")
	pid := 0
	defer func() { stopServer(pid) }()
	defer c.run(context.WithoutCancel(ctx), "close")
	for i, pt := range plan {
		dataDir, err := steps.TempDataDir(generate.PathsFor(p))
		if err != nil {
			return err
		}
		defer os.RemoveAll(dataDir)
		stopServer(pid)
		if pid, err = startServer(p, pt.app, port, dataDir); err != nil {
			return err
		}
		if i == 0 {
			if r := c.run(ctx, "open", url(port), "--config=cli.config.json"); r.failed {
				steps.PrintBlock("[playwright] ", []byte(r.out))
				return steps.Fail("could not open the app for the cut")
			}
			c.run(ctx, "video-start", video, fmt.Sprintf("--size=%dx%d", p.Config.Window.Width, p.Config.Window.Height))
			c.run(ctx, "video-show-actions", "--duration=800")
		} else if r := c.runCode(ctx, "await page.reload();"); r.failed {
			return steps.Fail("part %d: could not open its app: %s", i+1, r.errorText())
		}
		if pt.Title != "" {
			c.run(ctx, "video-chapter", pt.Title, "--duration=2000")
		}
		restart := func() error {
			stopServer(pid)
			pid, err = startServer(p, pt.app, port, dataDir)
			return err
		}
		for j := 0; j < pt.to; j++ {
			if pt.all[j].Kind == "shot" {
				continue
			}
			if detail, ok := c.play(ctx, pt.all, j, restart); !ok {
				c.run(ctx, "video-stop")
				return steps.Fail("part %d, step %d (%s): %s", i+1, j+1, describe(pt.all[j]), detail)
			}
			if j+1 >= pt.from {
				time.Sleep(pace)
			}
		}
		time.Sleep(pace)
	}
	c.run(ctx, "video-stop")
	steps.Logf("video:  %s", rel(p, video))
	return nil
}
