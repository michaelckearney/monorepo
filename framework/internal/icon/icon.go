// Package icon renders SVG and PNG artwork for desktop and web.
package icon

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"
	"golang.org/x/image/draw"
)

// icnsTypes are the images an .icns holds, by the size of each: macOS picks
// the one that fits what it draws, at 1x and 2x.
var icnsTypes = []struct {
	kind string
	size int
}{
	{"icp4", 16},
	{"icp5", 32},
	{"ic11", 32}, // 16@2x
	{"ic12", 64}, // 32@2x
	{"ic07", 128},
	{"ic08", 256},
	{"ic13", 256}, // 128@2x
	{"ic09", 512},
	{"ic14", 512}, // 256@2x
	{"ic10", 1024},
}

// ICNS is img as a macOS .icns file: a PNG at every size macOS uses.
func ICNS(img image.Image) ([]byte, error) {
	pngs := map[int][]byte{}
	var body bytes.Buffer
	for _, t := range icnsTypes {
		data, ok := pngs[t.size]
		if !ok {
			var buf bytes.Buffer
			if err := png.Encode(&buf, resize(img, t.size)); err != nil {
				return nil, err
			}
			data = buf.Bytes()
			pngs[t.size] = data
		}
		body.WriteString(t.kind)
		binary.Write(&body, binary.BigEndian, uint32(8+len(data)))
		body.Write(data)
	}
	var out bytes.Buffer
	out.WriteString("icns")
	binary.Write(&out, binary.BigEndian, uint32(8+body.Len()))
	out.Write(body.Bytes())
	return out.Bytes(), nil
}

// resize scales img to size x size.
func resize(img image.Image, size int) image.Image {
	if b := img.Bounds(); b.Dx() == size && b.Dy() == size {
		return img
	}
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Src, nil)
	return dst
}

// WindowsInfo is what a Windows executable says about itself in Explorer.
type WindowsInfo struct {
	Name     string // the app's name in its mode
	Version  string // such as 1.2.0
	FileName string // such as harbor.exe
}

// WriteWindowsResources writes, for arch (amd64 or arm64), the object file
// that gives a Windows executable its icon, version information, and
// manifest. Go links any rsrc_windows_<arch>.syso in the package it builds.
// img may be nil, for no icon.
func WriteWindowsResources(w io.Writer, img image.Image, info WindowsInfo, arch string) error {
	rs := &winres.ResourceSet{}
	if img != nil {
		ico, err := winres.NewIconFromResizedImage(img, []int{256, 128, 64, 48, 32, 24, 16})
		if err != nil {
			return err
		}
		// Explorer shows the executable's first icon group.
		if err := rs.SetIcon(winres.ID(1), ico); err != nil {
			return err
		}
	}
	vi := version.Info{}
	vi.SetFileVersion(info.Version)
	vi.SetProductVersion(info.Version)
	for key, value := range map[string]string{
		version.ProductName:      info.Name,
		version.FileDescription:  info.Name,
		version.OriginalFilename: info.FileName,
	} {
		if err := vi.Set(version.LangDefault, key, value); err != nil {
			return err
		}
	}
	rs.SetVersionInfo(vi)
	// As Wails' own Windows template: sharp at any display scaling, and the
	// current look for the few native controls a window has.
	rs.SetManifest(winres.AppManifest{
		DPIAwareness:        winres.DPIPerMonitorV2,
		UseCommonControlsV6: true,
	})
	return rs.WriteObject(w, winres.Arch(arch))
}

// Size is the largest macOS representation.
const Size = 1024

func IsSVG(path string) bool { return strings.EqualFold(filepath.Ext(path), ".svg") }

func ReadSVG(r io.Reader) (*oksvg.SvgIcon, error) {
	svg, err := oksvg.ReadIconStream(r, oksvg.StrictErrorMode)
	if err != nil {
		return nil, fmt.Errorf("invalid SVG: %w", err)
	}
	if svg.ViewBox.W <= 0 || svg.ViewBox.W != svg.ViewBox.H {
		return nil, fmt.Errorf("SVG must have a positive square viewBox or square dimensions")
	}
	if len(svg.SVGPaths) == 0 {
		return nil, fmt.Errorf("SVG has no drawable shapes")
	}
	return svg, nil
}

// Load returns the full-resolution artwork for all platform outputs.
func Load(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if !IsSVG(path) {
		return png.Decode(f)
	}
	svg, err := ReadSVG(f)
	if err != nil {
		return nil, err
	}
	img := image.NewRGBA(image.Rect(0, 0, Size, Size))
	svg.SetTarget(0, 0, Size, Size)
	// oksvg scales path coordinates but leaves stroke widths in output pixels.
	for i := range svg.SVGPaths {
		svg.SVGPaths[i].LineWidth *= Size / svg.ViewBox.W
	}
	svg.Draw(rasterx.NewDasher(Size, Size, rasterx.NewScannerGV(Size, Size, img, img.Bounds())), 1)
	return img, nil
}

// PNG renders a square PNG for the running app or the site.
func PNG(path string, size int) ([]byte, error) {
	img, err := Load(path)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	err = png.Encode(&buf, resize(img, size))
	return buf.Bytes(), err
}

// EmbeddedPNG keeps an existing PNG intact and rasterizes vector artwork.
func EmbeddedPNG(path string) ([]byte, error) {
	if !IsSVG(path) {
		return os.ReadFile(path)
	}
	return PNG(path, Size)
}
