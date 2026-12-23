package site

import (
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelckearney/monorepo/framework/internal/project"
	"github.com/michaelckearney/monorepo/framework/ui"
)

// repo writes a repository's projects folder: the site project, and the
// files given, each path relative to projects/. It returns the site
// project's folder.
func repo(t *testing.T, files map[string]string) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "projects")
	all := map[string]string{
		"site/project.yaml": "test:\n  command: true\n",
		"site/index.md":     "# The projects\n\nApps by one person.\n",
	}
	for k, v := range files {
		all[k] = v
	}
	for name, content := range all {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(root, "site")
}

// app is a product's files under projects/<slug>/, with its site pages.
func app(slug, name string, pages map[string]string) map[string]string {
	files := map[string]string{
		slug + "/project.yaml":         "framework:\n  name: " + name + "\n",
		slug + "/go.mod":               "module example.com/" + slug + "\n\ngo 1.26\n\nignore ./node_modules\n",
		slug + "/package.json":         "{}",
		slug + "/backend/app.go":       "package backend\n",
		slug + "/frontend/index.html":  "",
		slug + "/tests/prod/a_test.go": "package prod\n\nfunc TestSettings(t *testing.T) {}\n",
	}
	for k, v := range pages {
		files[slug+"/site/"+k] = v
	}
	return files
}

func merge(ms ...map[string]string) map[string]string {
	out := map[string]string{}
	for _, m := range ms {
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestBuildsTheFrontPageAndEachProductsPages(t *testing.T) {
	site := repo(t, merge(
		app("harbor", "Harbor", map[string]string{
			"index.md":        "# Harbor\n\nYour signed-in websites, for your programs.\n\n[Install it](docs/install.md), from [the latest release](release:).\n\n![Settings](gallery:TestSettings_appearance)\n",
			"docs/install.md": "# Install\n\nUnzip it. See [the overview](../index.md#harbor).\n",
			"docs/use.md":     "# Use\n\nOpen it.\n",
		}),
		app("other", "Another", map[string]string{"index.md": "# Another\n\nSomething else.\n"}),
		map[string]string{"sample/project.yaml": "framework:\n  name: Sample\n"},
	))
	shots := filepath.Join(filepath.Dir(site), "harbor", ".desktop", "gallery", "prod")
	os.MkdirAll(shots, 0o755)
	os.WriteFile(filepath.Join(shots, "TestSettings_appearance.png"), []byte("png"), 0o644)
	out := t.TempDir()
	releases := []Release{
		{Tag: "harbor/v1.9.0", URL: "https://example.com/harbor/v1.9.0"},
		{Tag: "harbor/v2.0.0", URL: "https://example.com/harbor/v2.0.0", Assets: []Asset{
			{Name: "harbor-desktop-linux-amd64", URL: "https://example.com/linux", Size: 235_389_193},
			{Name: "harbor-desktop-darwin-arm64.zip", URL: "https://example.com/mac", Size: 204_142_437},
			{Name: "harbor-dev-desktop-darwin-arm64.zip", URL: "https://example.com/dev"},
		}},
		{Tag: "harbor/v3.0.0-rc.1", URL: "https://example.com/rc"},
		{Tag: "harness/v9.0.0", URL: "https://example.com/harness"},
	}
	if err := Build(Options{Root: site, Out: out, Releases: releases}); err != nil {
		t.Fatal(err)
	}

	graphite, err := ui.Files.ReadFile("graphite.css")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(t, filepath.Join(out, "style.css")), string(graphite)) {
		t.Error("site stylesheet is missing the shared Graphite styles")
	}

	front := read(t, filepath.Join(out, "index.html"))
	for _, want := range []string{"<title>The projects</title>", `href="harbor/index.html"`, "Your signed-in websites, for your programs.", `href="other/index.html"`} {
		if !strings.Contains(front, want) {
			t.Errorf("the front page has no %q:\n%s", want, front)
		}
	}
	if strings.Contains(front, "Sample") {
		t.Error("the front page lists the sample, which has no site folder")
	}
	if strings.Index(front, "Another") > strings.Index(front, "Harbor</span>") {
		t.Error("the products are not in order of name")
	}

	index := read(t, filepath.Join(out, "harbor", "index.html"))
	for _, want := range []string{
		`href="../style.css"`, `href="docs/install.html"`, `href="https://example.com/harbor/v2.0.0"`,
		"Version 2.0.0", `href="https://example.com/mac"`, "Apple silicon · 204 MB", "Linux", `src="gallery/TestSettings_appearance.png"`,
	} {
		if !strings.Contains(index, want) {
			t.Errorf("Harbor's page has no %q:\n%s", want, index)
		}
	}
	if strings.Contains(index, "https://example.com/dev") {
		t.Error("Harbor's page offers the dev mode's download")
	}
	if strings.Index(index, `class="downloads"`) < strings.Index(index, "Your signed-in websites") ||
		strings.Index(index, `class="downloads"`) > strings.Index(index, "Install it") {
		t.Error("the downloads are not right after the first paragraph")
	}
	if strings.Index(index, ">Install<") > strings.Index(index, ">Use<") {
		t.Error("the pages index.md links to are not listed first")
	}
	if _, err := os.Stat(filepath.Join(out, "harbor", "gallery", "TestSettings_appearance.png")); err != nil {
		t.Error("the screenshot was not copied")
	}

	install := read(t, filepath.Join(out, "harbor", "docs", "install.html"))
	for _, want := range []string{`href="../../style.css"`, `href="../index.html#harbor"`, `<title>Install · Harbor</title>`, `href="../docs/use.html"`, `aria-current="page">Install<`} {
		if !strings.Contains(install, want) {
			t.Errorf("the install page has no %q:\n%s", want, install)
		}
	}
	if !strings.Contains(read(t, filepath.Join(out, "other", "index.html")), "Not released yet.") {
		t.Error("a product with no release does not say so")
	}
}

func TestCheckNeedsNoReleasesOrGallery(t *testing.T) {
	site := repo(t, app("harbor", "Harbor", map[string]string{
		"index.md": "# Harbor\n\nWebsites.\n\n[Latest](release:)\n\n![x](gallery:TestSettings_logins)\n",
	}))
	if err := Build(Options{Root: site, Out: t.TempDir(), Check: true}); err != nil {
		t.Fatal(err)
	}
}

func TestSaysWhatIsWrongWithAPage(t *testing.T) {
	for _, tc := range []struct {
		name, index, want string
		check             bool
	}{
		{"a missing page", "# Harbor\n\nWebsites.\n\n[Install](install.md)\n", "links to install.md, which isn't in", true},
		{"outside its folder", "# Harbor\n\nWebsites.\n\n[Up](../README.md)\n", "outside Harbor's site folder", true},
		{"no heading", "Websites.\n", "needs a heading", true},
		{"no paragraph", "# Harbor\n", "needs a paragraph under its heading", true},
		{"an unknown test", "# Harbor\n\nWebsites.\n\n![x](gallery:TestNothing)\n", "has no test TestNothing", true},
		{"a screenshot not taken", "# Harbor\n\nWebsites.\n\n![x](gallery:TestSettings)\n", "which isn't in", false},
		{"no release to link", "# Harbor\n\nWebsites.\n\n[Latest](release:)\n", "has no release yet", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			site := repo(t, app("harbor", "Harbor", map[string]string{"index.md": tc.index}))
			err := Build(Options{Root: site, Out: t.TempDir(), Check: tc.check})
			var perr *project.Error
			if !errors.As(err, &perr) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want an error saying %q", err, tc.want)
			}
		})
	}
}

func TestInstallersUseEachProductsStableRelease(t *testing.T) {
	root := repo(t, merge(
		app("harbor", "Harbor", map[string]string{"index.md": "# Harbor\n\nApp."}),
		app("harness", "Harness", map[string]string{"index.md": "# Harness\n\nApp."}),
		app("unreleased", "Unreleased", map[string]string{"index.md": "# Unreleased\n\nApp."}),
		map[string]string{
			"site/install-macos.sh":    "install_app '@RELEASE@'",
			"site/install-windows.ps1": "$release = '@RELEASE@'",
		},
	))
	o := Options{Root: root, Out: t.TempDir(), Releases: []Release{
		{Tag: "harness/v9.0.0"}, {Tag: "harbor/v3.0.0", Draft: true},
		{Tag: "harbor/v2.0.0"}, {Tag: "harbor/v1.0.0"},
		{Tag: "harness/v10.0.0", Prerelease: true},
	}}
	if err := Build(o); err != nil {
		t.Fatal(err)
	}
	for product, tag := range map[string]string{"harbor": "harbor/v2.0.0", "harness": "harness/v9.0.0"} {
		for file, want := range map[string]string{
			"install.sh":  "install_app '" + tag + "'",
			"install.ps1": "$release = '" + tag + "'",
		} {
			if got := read(t, filepath.Join(o.Out, product, file)); got != want {
				t.Errorf("%s/%s: want %q, got %q", product, file, want, got)
			}
		}
	}
	for _, file := range []string{"install.sh", "install.ps1"} {
		if _, err := os.Stat(filepath.Join(o.Out, "unreleased", file)); !os.IsNotExist(err) {
			t.Errorf("expected no %s before the first release, got %v", file, err)
		}
	}
}

func TestCardUsesDefaultModeIcon(t *testing.T) {
	files := app("demo", "Demo", map[string]string{"index.md": "# Demo\n\nAn example.\n"})
	files["demo/project.yaml"] += `  icon: shared.svg
  default_mode: release
  modes:
    prod:
    release:
      id: com.example.demo.release
      name: Demo Release
      icon: release.svg
`
	files["demo/shared.svg"] = `<svg viewBox="0 0 16 16"><rect width="16" height="16" fill="blue"/></svg>`
	files["demo/release.svg"] = `<svg viewBox="0 0 16 16"><path d="M0 8H16" stroke="red" stroke-width="4"/></svg>`
	out := t.TempDir()
	if err := Build(Options{Root: repo(t, files), Out: out, Check: true}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(t, filepath.Join(out, "index.html")), `src="demo/icon.png"`) {
		t.Fatal("missing card icon")
	}
	img, err := png.Decode(strings.NewReader(read(t, filepath.Join(out, "demo", "icon.png"))))
	if err != nil {
		t.Fatal(err)
	}
	// One SVG unit off the centre is still inside the scaled stroke.
	if r, g, b, a := img.At(96, 108).RGBA(); r != 65535 || g != 0 || b != 0 || a != 65535 {
		t.Errorf("expected red stroke, got %v", img.At(96, 108))
	}
}
