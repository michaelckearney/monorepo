// Package build implements `harness build`: a production build of the app,
// one for each mode, for every platform desktop supports, written to build/
// in the project, a folder per platform:
//
//	build/darwin-arm64/Harbor.app   macOS: an .app bundle, so the app has its
//	                                own name and icon in the Dock and its own
//	                                settings
//	build/linux-amd64/harbor        Linux: a single executable
//	build/windows-amd64/harbor.exe  Windows: a single executable
//
// Every platform is built from any machine: the app is compiled with no cgo,
// using Wails' purego backend, which loads each system's UI libraries when
// the app starts. None of the builds is signed.
//
// Each binary embeds its platform's download of every dependency, so it
// needs nothing beside it: the app unpacks each one into its data folder
// the first time it asks.
package build

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"image"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"text/template"

	"github.com/michaelckearney/monorepo/framework/internal/deps"
	"github.com/michaelckearney/monorepo/framework/internal/generate"
	"github.com/michaelckearney/monorepo/framework/internal/gitversion"
	"github.com/michaelckearney/monorepo/framework/internal/icon"
	"github.com/michaelckearney/monorepo/framework/internal/pin"
	"github.com/michaelckearney/monorepo/framework/internal/project"
	"github.com/michaelckearney/monorepo/framework/internal/steps"
)

// Run builds the app in each mode for every platform and returns where it
// put them, relative to the project. A platform that fails does not stop
// the others: Run builds what it can, then returns an error that names each
// failure.
//
// version is the app's version, such as 0.5.0. With "", it is the one git
// gives HEAD (gitversion.Build), such as 0.5.0-dev.abc1234: only desktop
// release builds with a version of its own.
// One builds one app, instead of every mode for every platform: Mode, or
// the default mode, for Platform, such as darwin/arm64, moved into Out,
// with nothing else there. A harness running a branch on your computer
// builds this way, in a container, for your computer.
type One struct {
	Mode, Platform, Out string
}

func Run(ctx context.Context, dir, version string, one *One) ([]string, error) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		return nil, steps.Fail("harness build supports macOS and Linux; this is %s", runtime.GOOS)
	}
	if err := steps.CheckTools(); err != nil {
		return nil, err
	}
	root, err := project.Find(dir)
	if err != nil {
		return nil, err
	}
	p, err := project.Load(root)
	if err != nil {
		return nil, err
	}
	if version == "" {
		if version, err = gitversion.Build(ctx, root); err != nil {
			return nil, err
		}
	}
	steps.Logf("building version %s", version)
	if err := steps.Packages(ctx, p); err != nil {
		return nil, err
	}
	wails, err := steps.Wails3(ctx)
	if err != nil {
		return nil, err
	}
	paths, err := steps.Prepare(ctx, p, wails)
	if err != nil {
		return nil, err
	}

	// build/ is desktop's alone, and emptied first, so nothing in it is left
	// from an earlier build, as a platform that failed this time would be.
	out := filepath.Join(root, "build")
	if err := os.RemoveAll(out); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return nil, err
	}
	// Like .desktop/, build/ keeps itself out of git, so a client repository
	// needs no .gitignore entry for it.
	if err := os.WriteFile(filepath.Join(out, ".gitignore"), []byte("*\n"), 0o644); err != nil {
		return nil, err
	}
	defer generate.EmptyEmbeddedDeps(paths)
	steps.Logf("building the desktop shell")
	if err := steps.ViteShellBuild(ctx, p, paths); err != nil {
		return nil, err
	}
	releases := releasesRepo(ctx, root)
	modes, platforms := p.Config.ModeNames(), project.Platforms
	if one != nil {
		if one.Mode == "" {
			one.Mode = p.Config.DefaultMode
		}
		if !slices.Contains(modes, one.Mode) {
			return nil, steps.Fail("%s has no mode %s; it has %s", p.Config.Name, one.Mode, strings.Join(modes, ", "))
		}
		if !slices.Contains(platforms, one.Platform) {
			return nil, steps.Fail("harness build builds for %s, not %q", strings.Join(platforms, ", "), one.Platform)
		}
		modes, platforms = []string{one.Mode}, []string{one.Platform}
		// A build for one computer does not update itself.
		releases = ""
	}
	var targets, failed []string
	for _, name := range modes {
		mode := p.Config.Mode(name)
		steps.Logf("building the frontend (%s)", name)
		if err := steps.ViteBuild(ctx, p, paths, mode); err != nil {
			return targets, err
		}
		art, err := loadIcon(mode)
		if err != nil {
			return targets, err
		}
		// Each platform builds in a copy of the app of its own, which
		// embeds that platform's downloads, so the platforms build side by
		// side, as many at once as there are CPUs.
		type result struct {
			target string
			err    error
		}
		results := make([]result, len(platforms))
		sem := make(chan struct{}, runtime.NumCPU())
		var wg sync.WaitGroup
		for i, platform := range platforms {
			wg.Add(1)
			go func() {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				steps.Logf("building the backend (%s, %s)", name, platform)
				// Only the default mode updates itself: the release's
				// desktop app is that mode's.
				repo := ""
				if name == p.Config.DefaultMode {
					repo = releases
				}
				target, err := buildTarget(ctx, p, paths, mode, version, repo, platform, art, out)
				results[i] = result{target, err}
			}()
		}
		wg.Wait()
		for i, r := range results {
			platform := platforms[i]
			if r.err != nil {
				if ctx.Err() != nil {
					return targets, ctx.Err()
				}
				var pe *project.Error
				if !errors.As(r.err, &pe) {
					return targets, r.err
				}
				steps.Logf("%s for %s failed: %s", mode.Name, platform, pe.Msg)
				failed = append(failed, mode.Name+" for "+platform)
				continue
			}
			rel, _ := filepath.Rel(root, r.target)
			targets = append(targets, rel)
		}
	}
	if len(failed) > 0 {
		return targets, steps.Fail("built %d of %d; these failed, for the reasons above: %s",
			len(targets), len(targets)+len(failed), strings.Join(failed, ", "))
	}
	if one != nil && len(targets) == 1 {
		if err := os.MkdirAll(one.Out, 0o755); err != nil {
			return nil, err
		}
		to := filepath.Join(one.Out, filepath.Base(targets[0]))
		if err := os.RemoveAll(to); err != nil {
			return nil, err
		}
		if err := moveTree(filepath.Join(root, targets[0]), to); err != nil {
			return nil, err
		}
		return []string{to}, nil
	}
	return targets, nil
}

// releasesRepo is the GitHub repository the app's releases are in, such as
// owner/monorepo, which the desktop app looks in for a newer version of
// itself: GITHUB_REPOSITORY, as CI sets it, or else where git's origin
// points. With neither, the app never looks.
func releasesRepo(ctx context.Context, root string) string {
	if r := os.Getenv("GITHUB_REPOSITORY"); r != "" {
		return r
	}
	out, err := exec.CommandContext(ctx, "git", "-C", root, "remote", "get-url", "origin").Output()
	if err != nil {
		return ""
	}
	u := strings.TrimSuffix(strings.TrimSpace(string(out)), ".git")
	for _, prefix := range []string{"https://github.com/", "git@github.com:", "ssh://git@github.com/"} {
		if r, ok := strings.CutPrefix(u, prefix); ok {
			return r
		}
	}
	return ""
}

// art is a mode's icon, in each form a platform reads it.
type art struct {
	img  image.Image
	icns []byte
}

func loadIcon(mode project.Mode) (art, error) {
	if mode.Icon == "" {
		return art{}, nil
	}
	img, err := icon.Load(mode.Icon)
	if err != nil {
		return art{}, err
	}
	icns, err := icon.ICNS(img)
	return art{img: img, icns: icns}, err
}

// buildTarget builds mode for platform, such as linux/arm64, into its
// folder in out, and returns what it made. It builds in a copy of the app,
// beside it so the module's relative replaces still hold, which it removes
// after: the copy embeds this platform's downloads, and another platform's
// build may be running in its own copy at the same time.
func buildTarget(ctx context.Context, p *project.Project, paths generate.Paths, mode project.Mode, version, releases, platform string, a art, out string) (string, error) {
	goos, goarch, _ := strings.Cut(platform, "/")
	own := paths
	own.AppDir = paths.AppDir + "-" + goos + "-" + goarch
	own.EmbeddedDepsDir = filepath.Join(own.AppDir, filepath.Base(paths.EmbeddedDepsDir))
	if err := os.RemoveAll(own.AppDir); err != nil {
		return "", err
	}
	defer os.RemoveAll(own.AppDir)
	if err := copyApp(paths.AppDir, own.AppDir, paths.EmbeddedDepsDir); err != nil {
		return "", err
	}
	if err := embedDeps(ctx, p, own, platform); err != nil {
		return "", err
	}
	if goos == "windows" {
		syso := filepath.Join(own.AppDir, "rsrc_windows_"+goarch+".syso")
		if err := writeWindowsResources(syso, mode, version, a, goarch); err != nil {
			return "", err
		}
	}
	bin := steps.AppBinary(paths, mode, "-"+goos+"-"+goarch)
	build := steps.Build{Mode: mode, Tags: []string{"production"}, Release: true, Platform: platform,
		Version: version, Releases: releases, Project: filepath.Base(p.Root)}
	if err := steps.GoBuild(ctx, p, own.AppDir, bin, build); err != nil {
		return "", err
	}
	dir := filepath.Join(out, goos+"-"+goarch)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	switch goos {
	case "darwin":
		app, err := bundle(mode, version, bin, dir, a.icns)
		if err != nil {
			return "", err
		}
		return app, sign(ctx, app)
	case "windows":
		target := filepath.Join(dir, project.Slug(mode.Name)+".exe")
		return target, os.Rename(bin, target)
	default:
		target := filepath.Join(dir, project.Slug(mode.Name))
		return target, os.Rename(bin, target)
	}
}

// sign signs a macOS app ad hoc, with rcodesign, which runs on Linux too:
// with no certificate, but sealed, as macOS needs to run it on Apple
// silicon and to keep its settings and permissions from one version to the
// next.
func sign(ctx context.Context, app string) error {
	d, ok := pin.Rcodesign[deps.Platform()]
	if !ok {
		return steps.Fail("harness build can't sign a macOS app on %s", deps.Platform())
	}
	dir, err := deps.Pinned(ctx, "rcodesign", d)
	if err != nil {
		return err
	}
	bins, _ := filepath.Glob(filepath.Join(dir, "*", "rcodesign"))
	if len(bins) == 0 {
		return steps.Fail("the rcodesign download in %s has no rcodesign", dir)
	}
	out, err := exec.CommandContext(ctx, bins[0], "sign", app).CombinedOutput()
	if err != nil {
		os.Stderr.Write(out)
		return steps.Fail("could not sign %s; see rcodesign's output above", filepath.Base(app))
	}
	return nil
}

// copyApp copies the app's folder, from to to, all but its embedded
// downloads folder, skip, and any platform's Windows resources: the copy's
// build puts in its own.
func copyApp(from, to, skip string) error {
	return filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == skip {
			return fs.SkipDir
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		dst := filepath.Join(to, rel)
		switch {
		case d.IsDir():
			return os.MkdirAll(dst, 0o755)
		case strings.HasSuffix(d.Name(), ".syso"):
			return nil
		case d.Type().IsRegular():
			return copyFile(path, dst)
		}
		return nil
	})
}

func writeWindowsResources(path string, mode project.Mode, version string, a art, arch string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	info := icon.WindowsInfo{Name: mode.Name, Version: gitversion.Core(version), FileName: project.Slug(mode.Name) + ".exe"}
	if err := icon.WriteWindowsResources(f, a.img, info, arch); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// embedDeps puts each dependency's download for platform where the
// generated main embeds it, as <name>/<sha256>/<file name>, replacing the
// last platform's.
func embedDeps(ctx context.Context, p *project.Project, paths generate.Paths, platform string) error {
	if err := generate.EmptyEmbeddedDeps(paths); err != nil {
		return err
	}
	downloads, err := deps.Downloads(ctx, p, platform)
	if err != nil {
		return err
	}
	for _, d := range downloads {
		to := filepath.Join(paths.EmbeddedDepsDir, d.Name, d.Sum, d.FileName)
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		// A link costs nothing; a copy is for a project on another disk
		// from ~/.harness/desktop.
		if err := os.Link(d.Path, to); err != nil {
			if err := copyFile(d.Path, to); err != nil {
				return err
			}
		}
	}
	return nil
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(to)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// iconFile is the icon's name in a bundle's Resources folder.
const iconFile = "icon.icns"

// bundle lays out <Name>.app around the binary, in dir. macOS takes only
// numbers for a bundle's version, so a build such as 0.5.0-dev.abc1234 is
// 0.5.0 there.
func bundle(mode project.Mode, version, bin, dir string, icns []byte) (string, error) {
	app := filepath.Join(dir, mode.Name+".app")
	macos := filepath.Join(app, "Contents", "MacOS")
	if err := os.MkdirAll(macos, 0o755); err != nil {
		return "", err
	}
	exe := project.Slug(mode.Name)
	if err := os.Rename(bin, filepath.Join(macos, exe)); err != nil {
		return "", err
	}
	plistIcon := ""
	if icns != nil {
		resources := filepath.Join(app, "Contents", "Resources")
		if err := os.MkdirAll(resources, 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(resources, iconFile), icns, 0o644); err != nil {
			return "", err
		}
		plistIcon = iconFile
	}
	var plist bytes.Buffer
	err := infoPlist.Execute(&plist, map[string]string{
		"Name":       mode.Name,
		"Executable": exe,
		"ID":         mode.ID,
		"Version":    gitversion.Core(version),
		"Icon":       plistIcon,
	})
	if err != nil {
		return "", err
	}
	return app, os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), plist.Bytes(), 0o644)
}

var infoPlist = template.Must(template.New("Info.plist").Funcs(template.FuncMap{
	"x": func(s string) (string, error) {
		var b bytes.Buffer
		err := xml.EscapeText(&b, []byte(s))
		return b.String(), err
	},
}).Parse(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundlePackageType</key>
	<string>APPL</string>
	<key>CFBundleName</key>
	<string>{{x .Name}}</string>
	<key>CFBundleDisplayName</key>
	<string>{{x .Name}}</string>
	<key>CFBundleExecutable</key>
	<string>{{x .Executable}}</string>
	<key>CFBundleIdentifier</key>
	<string>{{x .ID}}</string>
	<key>CFBundleVersion</key>
	<string>{{x .Version}}</string>
	<key>CFBundleShortVersionString</key>
	<string>{{x .Version}}</string>
{{- if .Icon}}
	<key>CFBundleIconFile</key>
	<string>{{x .Icon}}</string>
{{- end}}
	<key>LSMinimumSystemVersion</key>
	<string>12.0.0</string>
	<key>NSHighResolutionCapable</key>
	<true/>
</dict>
</plist>
`))

// moveTree moves a file or folder, copying it when it moves to another
// disk, as from a container's folder into one mounted from the host.
func moveTree(from, to string) error {
	if err := os.Rename(from, to); err == nil {
		return nil
	}
	if err := copyTree(from, to); err != nil {
		return err
	}
	return os.RemoveAll(from)
}

// copyTree copies a folder, keeping its files' modes and its links.
func copyTree(from, to string) error {
	return filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, path)
		dst := filepath.Join(to, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			return os.MkdirAll(dst, info.Mode().Perm()|0o700)
		case d.Type()&fs.ModeSymlink != 0:
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(link, dst)
		default:
			in, err := os.Open(path)
			if err != nil {
				return err
			}
			defer in.Close()
			out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, in); err != nil {
				out.Close()
				return err
			}
			return out.Close()
		}
	})
}
