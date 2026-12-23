package generated

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/image/draw"
)

// installDesktop registers this exact build, including its mode, for the current user.
func installDesktop(a App) error {
	dir := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(dir) {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		dir = filepath.Join(home, ".local", "share")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return writeDesktop(dir, exe, a)
}

func writeDesktop(dir, exe string, a App) error {
	if strings.ContainsAny(exe, "\r\n") {
		return fmt.Errorf("cannot install a desktop entry for a path containing a newline")
	}
	// Exec has two escaping passes, desktop string escaping and command quoting.
	quote := strings.NewReplacer(`\`, `\\\\`, `"`, `\\"`, "$", "\\\\$", "`", "\\\\`", "%", "%%")
	name := strings.NewReplacer(`\`, `\\`, "\n", `\n`, "\r", `\r`).Replace(a.Name)
	entry := fmt.Sprintf("[Desktop Entry]\nType=Application\nName=%s\nExec=\"%s\"\nStartupWMClass=%s\n", name, quote.Replace(exe), a.ID)
	if len(a.Icon) > 0 {
		img, err := png.Decode(bytes.NewReader(a.Icon))
		if err != nil {
			return err
		}
		dst := image.NewNRGBA(image.Rect(0, 0, 512, 512))
		draw.CatmullRom.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Src, nil)
		var buf bytes.Buffer
		if err := png.Encode(&buf, dst); err != nil {
			return err
		}
		icons := filepath.Join(dir, "icons", "hicolor", "512x512", "apps")
		if err := os.MkdirAll(icons, 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(icons, a.ID+".png"), buf.Bytes(), 0o644); err != nil {
			return err
		}
		entry += "Icon=" + a.ID + "\n"
	}
	apps := filepath.Join(dir, "applications")
	if err := os.MkdirAll(apps, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(apps, a.ID+".desktop"), []byte(entry), 0o644)
}
