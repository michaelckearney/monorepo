// Package site builds the repository's website: a front page, from the
// site project's index.md, and a page for each product, a project with a
// site/ folder, from that folder's Markdown. A product's page has its
// downloads, from its latest release, after the first paragraph of its
// index.md, and lists its other pages beside it.
//
// In a page's Markdown, besides links to its other pages and files:
//   - [the latest release](release:) is the product's latest release on GitHub
//   - ![Settings](gallery:TestSettings_appearance) is a screenshot from the
//     product's gallery, which its e2e tests make in its default mode
package site

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"golang.org/x/mod/semver"

	"github.com/michaelckearney/monorepo/framework/internal/icon"
	"github.com/michaelckearney/monorepo/framework/internal/project"
	"github.com/michaelckearney/monorepo/framework/ui"
)

//go:embed layout.html style.css
var files embed.FS

var layout = template.Must(template.ParseFS(files, "layout.html"))

// Release is one of the repository's published releases.
type Release struct {
	Tag        string  `json:"tag_name"`
	URL        string  `json:"html_url"`
	Draft      bool    `json:"draft"`
	Prerelease bool    `json:"prerelease"`
	Assets     []Asset `json:"assets"`
}

// Asset is a file of a release.
type Asset struct {
	Name   string `json:"name"`
	URL    string `json:"browser_download_url"`
	Size   int64  `json:"size"`
	Digest string `json:"digest"`
}

// Options say what to build.
type Options struct {
	// Root is the site project's folder, projects/site in the repository.
	Root string
	// Out is where the site goes. It is emptied first.
	Out string
	// Releases are the repository's releases.
	Releases []Release
	// Check builds without the releases or the gallery, to find what is
	// wrong with the pages: each product's page says it isn't released yet,
	// and a screenshot need only name one of the product's tests.
	Check bool
}

// product is a project with a site/ folder.
type product struct {
	slug, name string
	dir        string // projects/<slug>
	icon       string // its icon's path, or ""
	gallery    string // .desktop/gallery/<default mode>
	tests      string
	release    *Release
	pages      []*page // index.md first
}

// page is one Markdown file of a site.
type page struct {
	src    string // the file, relative to its site folder, such as docs/install.md
	out    string // the page it makes, such as docs/install.html
	title  string
	doc    ast.Node
	source []byte
}

var md = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithParserOptions(parser.WithAutoHeadingID()),
)

func fail(format string, args ...any) error {
	return &project.Error{Msg: fmt.Sprintf(format, args...)}
}

// Build builds the site.
func Build(o Options) error {
	if err := os.RemoveAll(o.Out); err != nil {
		return err
	}
	if err := os.MkdirAll(o.Out, 0o755); err != nil {
		return err
	}
	graphite, err := ui.Files.ReadFile("graphite.css")
	if err != nil {
		return err
	}
	css, _ := files.ReadFile("style.css")
	if err := os.WriteFile(filepath.Join(o.Out, "style.css"), append(graphite, css...), 0o644); err != nil {
		return err
	}
	front, err := parse(filepath.Join(o.Root, "index.md"), "index.md")
	if err != nil {
		return err
	}
	if front.title == "" {
		return fail("%s needs a heading, # and the site's name, on its first line", filepath.Join(o.Root, "index.md"))
	}
	products, err := find(filepath.Dir(o.Root), o)
	if err != nil {
		return err
	}
	for _, p := range products {
		if err := buildProduct(p, front.title, o); err != nil {
			return err
		}
	}
	return buildFront(front, products, o)
}

// find loads each product: each project beside the site project with a
// site/index.md, in order of name.
func find(projects string, o Options) ([]*product, error) {
	indexes, _ := filepath.Glob(filepath.Join(projects, "*", "site", "index.md"))
	var out []*product
	for _, index := range indexes {
		dir := filepath.Dir(filepath.Dir(index))
		pr, err := project.Load(dir)
		if err != nil {
			return nil, err
		}
		p := &product{slug: filepath.Base(dir), name: pr.Config.Name, dir: dir, icon: pr.Config.Mode(pr.Config.DefaultMode).Icon,
			gallery: filepath.Join(pr.DesktopDir, "gallery", pr.Config.DefaultMode), tests: pr.TestsDir}
		if !o.Check {
			p.release = latest(o.Releases, p.slug)
		}
		if err := loadPages(p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out, nil
}

// latest is the newest release tagged slug/v<version>, or nil.
func latest(releases []Release, slug string) *Release {
	var best *Release
	for i, r := range releases {
		v, ok := strings.CutPrefix(r.Tag, slug+"/")
		if !ok || r.Draft || r.Prerelease || !semver.IsValid(v) || semver.Prerelease(v) != "" {
			continue
		}
		if best == nil || semver.Compare(v, strings.TrimPrefix(best.Tag, slug+"/")) > 0 {
			best = &releases[i]
		}
	}
	return best
}

// loadPages reads every Markdown file in the product's site/ folder, index.md
// first, then in the order index.md links to them, then the rest by name.
func loadPages(p *product) error {
	root := filepath.Join(p.dir, "site")
	var rest []*page
	err := filepath.WalkDir(root, func(file string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(file) != ".md" {
			return err
		}
		rel, _ := filepath.Rel(root, file)
		pg, err := parse(file, filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		if pg.title == "" {
			return fail("%s needs a heading, # and the page's title, on its first line", file)
		}
		if pg.src == "index.md" {
			p.pages = append([]*page{pg}, p.pages...)
		} else {
			rest = append(rest, pg)
		}
		return nil
	})
	if err != nil {
		return err
	}
	order := map[string]int{}
	ast.Walk(p.pages[0].doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if l, ok := n.(*ast.Link); ok && entering {
			target, _, _ := strings.Cut(string(l.Destination), "#")
			if _, seen := order[target]; !seen {
				order[target] = len(order)
			}
		}
		return ast.WalkContinue, nil
	})
	sort.SliceStable(rest, func(i, j int) bool {
		oi, iok := order[rest[i].src]
		oj, jok := order[rest[j].src]
		switch {
		case iok && jok:
			return oi < oj
		case iok != jok:
			return iok
		}
		return rest[i].src < rest[j].src
	})
	p.pages = append(p.pages, rest...)
	return nil
}

func parse(file, src string) (*page, error) {
	source, err := os.ReadFile(file)
	if err != nil {
		return nil, fail("could not read %s: %v", file, err)
	}
	pg := &page{src: src, out: strings.TrimSuffix(src, ".md") + ".html", source: source}
	pg.doc = md.Parser().Parse(text.NewReader(source))
	for n := pg.doc.FirstChild(); n != nil; n = n.NextSibling() {
		if h, ok := n.(*ast.Heading); ok && h.Level == 1 {
			pg.title = plain(h, source)
			break
		}
	}
	return pg, nil
}

// plain is a node's text, without its formatting.
func plain(n ast.Node, source []byte) string {
	var b strings.Builder
	ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if t, ok := c.(*ast.Text); ok && entering {
			b.Write(t.Segment.Value(source))
		}
		return ast.WalkContinue, nil
	})
	return b.String()
}

// up is the way from a page back to its site's top, such as ../ for
// docs/install.html.
func up(out string) string {
	return strings.Repeat("../", strings.Count(out, "/"))
}

type navLink struct {
	Title, Href string
	Current     bool
}

type view struct {
	Title, Site, Root    string
	Product, ProductRoot string
	Icon                 string
	Nav                  []navLink
	Body                 template.HTML
}

func buildProduct(p *product, site string, o Options) error {
	out := filepath.Join(o.Out, p.slug)
	if err := copyFiles(filepath.Join(p.dir, "site"), out); err != nil {
		return err
	}
	if p.icon != "" {
		if err := os.MkdirAll(out, 0o755); err != nil {
			return err
		}
		data, err := icon.PNG(p.icon, 192)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(out, "icon.png"), data, 0o644); err != nil {
			return err
		}
	}
	for _, pg := range p.pages {
		if err := links(p, pg, out, o); err != nil {
			return err
		}
	}
	for _, pg := range p.pages {
		var body bytes.Buffer
		down := pg.src == "index.md"
		for n := pg.doc.FirstChild(); n != nil; n = n.NextSibling() {
			if err := md.Renderer().Render(&body, pg.source, n); err != nil {
				return err
			}
			if _, ok := n.(*ast.Paragraph); ok && down {
				body.WriteString(string(downloads(p.release, p.slug)))
				down = false
			}
		}
		if down {
			return fail("%s needs a paragraph under its heading, saying what %s is", filepath.Join(p.dir, "site", "index.md"), p.name)
		}
		v := view{Title: pg.title, Site: site, Root: "../" + up(pg.out), Product: p.name, ProductRoot: up(pg.out),
			Body: template.HTML(body.String())}
		if pg.src == "index.md" {
			v.Title = p.name
		} else {
			v.Title = pg.title + " · " + p.name
		}
		if p.icon != "" {
			v.Icon = up(pg.out) + "icon.png"
		}
		for _, other := range p.pages {
			title := other.title
			if other.src == "index.md" {
				title = "Overview"
			}
			v.Nav = append(v.Nav, navLink{Title: title, Href: relPath(pg.out, other.out), Current: other == pg})
		}
		if err := write(filepath.Join(out, filepath.FromSlash(pg.out)), v); err != nil {
			return err
		}
	}
	if p.release == nil {
		return nil
	}
	// Pin each optional installer to the release used by the download buttons.
	for _, installer := range []struct{ source, output string }{
		{"install-macos.sh", "install.sh"},
		{"install-windows.ps1", "install.ps1"},
	} {
		script, err := os.ReadFile(filepath.Join(o.Root, installer.source))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if !installerTag.MatchString(p.release.Tag) {
			return fail("invalid installer release tag %q", p.release.Tag)
		}
		script = bytes.ReplaceAll(script, []byte("@RELEASE@"), []byte(p.release.Tag))
		if err := os.WriteFile(filepath.Join(out, installer.output), script, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// Only substitute shell-safe release tags into executable code.
var installerTag = regexp.MustCompile(`^[a-z0-9-]+/v[0-9]+\.[0-9]+\.[0-9]+$`)

// relPath is the link from one page to another of the same site.
func relPath(from, to string) string {
	return up(from) + to
}

var galleryName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// links rewrites a page's links and images: release: to the latest release,
// gallery: to the screenshot, which it copies, and a .md file to its page.
// A link to a file in the site folder has to be to one that is there.
func links(p *product, pg *page, out string, o Options) error {
	where := filepath.Join(p.dir, "site", filepath.FromSlash(pg.src))
	return ast.Walk(pg.doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch l := n.(type) {
		case *ast.Link:
			dest, err := link(p, pg, string(l.Destination), where, o, true)
			if err != nil {
				return ast.WalkStop, err
			}
			l.Destination = []byte(dest)
		case *ast.Image:
			dest := string(l.Destination)
			if name, ok := strings.CutPrefix(dest, "gallery:"); ok {
				shot, err := screenshot(p, name, where, out, o)
				if err != nil {
					return ast.WalkStop, err
				}
				l.Destination = []byte(up(pg.out) + shot)
				return ast.WalkContinue, nil
			}
			dest, err := link(p, pg, dest, where, o, false)
			if err != nil {
				return ast.WalkStop, err
			}
			l.Destination = []byte(dest)
		}
		return ast.WalkContinue, nil
	})
}

var scheme = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*:`)

func link(p *product, pg *page, dest, where string, o Options, page bool) (string, error) {
	switch {
	case dest == "release:":
		if p.release == nil {
			if o.Check {
				return "#release", nil
			}
			return "", fail("%s links to %s's latest release, but %s has no release yet", where, p.name, p.name)
		}
		return p.release.URL, nil
	case scheme.MatchString(dest), strings.HasPrefix(dest, "#"), strings.HasPrefix(dest, "//"), dest == "":
		return dest, nil
	}
	file, frag, _ := strings.Cut(dest, "#")
	target := path.Join(path.Dir(pg.src), file)
	if strings.HasPrefix(target, "../") || target == ".." || strings.HasPrefix(file, "/") {
		return "", fail("%s links to %s, outside %s's site folder; link to a page or file in it", where, dest, p.name)
	}
	if _, err := os.Stat(filepath.Join(p.dir, "site", filepath.FromSlash(target))); err != nil {
		return "", fail("%s links to %s, which isn't in %s", where, dest, filepath.Join(p.dir, "site"))
	}
	if page && strings.HasSuffix(file, ".md") {
		file = strings.TrimSuffix(file, ".md") + ".html"
	}
	if frag != "" {
		return file + "#" + frag, nil
	}
	return file, nil
}

// screenshot copies a screenshot from the product's gallery into its site,
// and is where it went, from the site's top. In a check it only makes sure
// the product has the test that takes it.
func screenshot(p *product, name, where, out string, o Options) (string, error) {
	if !galleryName.MatchString(name) {
		return "", fail("%s shows gallery:%s; name a screenshot as its file in the gallery has it, without .png, such as gallery:TestSettings_appearance", where, name)
	}
	shot := "gallery/" + name + ".png"
	if o.Check {
		test, _, _ := strings.Cut(name, "_")
		if !hasTest(p.tests, test) {
			return "", fail("%s shows gallery:%s, but %s has no test %s to take it", where, name, p.name, test)
		}
		return shot, nil
	}
	src := filepath.Join(p.gallery, name+".png")
	if _, err := os.Stat(src); err != nil {
		return "", fail("%s shows gallery:%s, which isn't in %s; %s's e2e tests take it", where, name, p.gallery, p.name)
	}
	return shot, copyFile(src, filepath.Join(out, filepath.FromSlash(shot)))
}

// hasTest is whether a Go test of that name is among the e2e tests.
func hasTest(dir, test string) bool {
	found := false
	filepath.WalkDir(dir, func(file string, d fs.DirEntry, err error) error {
		if err != nil || found || d.IsDir() || !strings.HasSuffix(file, "_test.go") {
			return nil
		}
		data, _ := os.ReadFile(file)
		found = bytes.Contains(data, []byte("func "+test+"(t *testing.T)"))
		return nil
	})
	return found
}

// file is a download, as its button shows it.
type file struct {
	OS, Arch, Size, URL string
}

var desktopAsset = regexp.MustCompile(`^(.+)-desktop-(darwin|windows|linux)-(arm64|amd64)(\.zip|\.exe)?$`)

var platforms = []struct{ os, arch, name, archName string }{
	{"darwin", "arm64", "macOS", "Apple silicon"},
	{"darwin", "amd64", "macOS", "Intel"},
	{"windows", "amd64", "Windows", "x64"},
	{"windows", "arm64", "Windows", "Arm"},
	{"linux", "amd64", "Linux", "x64"},
	{"linux", "arm64", "Linux", "Arm"},
}

var downloadsBlock = template.Must(template.New("").Parse(`<section class="downloads" aria-label="Downloads">
{{- if .Version}}
<ul>{{range .Files}}<li><a class="download" href="{{.URL}}"><span class="os">{{.OS}}</span><span class="arch">{{.Arch}} · {{.Size}}</span></a></li>{{end}}</ul>
<p class="version">Version {{.Version}} · <a href="{{.URL}}">All files and checksums</a></p>
{{if .Linux}}<h2>Install on Linux</h2>
<p>Use a 64-bit x86 or Arm desktop with GTK 4 and WebKitGTK 6.0 (Debian 12 or Ubuntu 24.04 and later). You’ll need curl and GNU coreutils.{{if .Docker}} Install and start <a href="https://docs.docker.com/get-docker/">Docker</a> for bots and CI.{{end}}</p>
<p>Paste this into your terminal to verify the release with SHA-256 and install it in <strong>~/.local/bin</strong>. Run <strong>~/.local/bin/{{.Slug}}</strong> to open it.</p>
<button type="button" onclick="navigator.clipboard.writeText(document.getElementById('linux-command').textContent).then(() => this.textContent = 'Copied!', () => this.nextElementSibling.open = true)">Copy Linux command</button>
<details><summary>Show command</summary><pre><code id="linux-command">{{.Linux}}</code></pre></details>{{end}}
{{- else}}
<p class="version">Not released yet.</p>
{{- end}}
</section>
`))

// downloads is a product's download buttons: its desktop app for each
// platform, from its latest release.
func downloads(r *Release, slug string) template.HTML {
	data := struct {
		Version, URL string
		Linux, Slug  string
		Docker       bool
		Files        []file
	}{}
	if r != nil {
		data.Version = strings.TrimPrefix(r.Tag, slug+"/v")
		data.URL = r.URL
		data.Linux, data.Slug, data.Docker = linuxCommand(r, slug), slug, slug == "harness"
		for _, pl := range platforms {
			for _, a := range r.Assets {
				m := desktopAsset.FindStringSubmatch(a.Name)
				if m != nil && m[1] == slug && m[2] == pl.os && m[3] == pl.arch {
					data.Files = append(data.Files, file{OS: pl.name, Arch: pl.archName,
						Size: fmt.Sprintf("%d MB", (a.Size+500_000)/1_000_000), URL: a.URL})
				}
			}
		}
	}
	var b bytes.Buffer
	downloadsBlock.Execute(&b, data)
	return template.HTML(b.String())
}

var cards = template.Must(template.New("").Parse(`<ul class="products">
{{- range .}}
<li><a href="{{.Href}}">{{with .Icon}}<img src="{{.}}" alt="">{{end}}<span class="name">{{.Name}}</span><span class="summary">{{.Summary}}</span></a></li>
{{- end}}
</ul>
`))

func buildFront(front *page, products []*product, o Options) error {
	var body bytes.Buffer
	if err := md.Renderer().Render(&body, front.source, front.doc); err != nil {
		return err
	}
	type card struct{ Name, Href, Icon, Summary string }
	var list []card
	for _, p := range products {
		c := card{Name: p.name, Href: p.slug + "/index.html"}
		if p.icon != "" {
			c.Icon = p.slug + "/icon.png"
		}
		index := p.pages[0]
		for n := index.doc.FirstChild(); n != nil; n = n.NextSibling() {
			if _, ok := n.(*ast.Paragraph); ok {
				c.Summary = plain(n, index.source)
				break
			}
		}
		list = append(list, c)
	}
	if err := cards.Execute(&body, list); err != nil {
		return err
	}
	return write(filepath.Join(o.Out, "index.html"), view{Title: front.title, Site: front.title, Root: "", Body: template.HTML(body.String())})
}

func write(file string, v view) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	var b bytes.Buffer
	if err := layout.Execute(&b, v); err != nil {
		return err
	}
	return os.WriteFile(file, b.Bytes(), 0o644)
}

// copyFiles copies what in a site folder isn't Markdown, such as pictures.
func copyFiles(from, to string) error {
	return filepath.WalkDir(from, func(file string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(file) == ".md" {
			return err
		}
		rel, _ := filepath.Rel(from, file)
		return copyFile(file, filepath.Join(to, rel))
	})
}

func copyFile(from, to string) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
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
