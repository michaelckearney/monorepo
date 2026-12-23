package generated

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesktopEntry(t *testing.T) {
	dir := t.TempDir()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 16, 16))); err != nil {
		t.Fatal(err)
	}
	for _, a := range []App{{Name: "Demo Dev", ID: "org.example.demo.dev", Icon: buf.Bytes()}, {Name: "Demo", ID: "org.example.demo"}} {
		if err := writeDesktop(dir, "/home/A B/100%/"+a.Name, a); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(dir, "applications", a.ID+".desktop"))
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range []string{"Name=" + a.Name, `Exec="/home/A B/100%%/` + a.Name + `"`, "StartupWMClass=" + a.ID} {
			if !strings.Contains(string(data), "\n"+line+"\n") {
				t.Errorf("missing %q in %s", line, data)
			}
		}
		icon, err := os.ReadFile(filepath.Join(dir, "icons", "hicolor", "512x512", "apps", a.ID+".png"))
		if a.Icon == nil {
			if !os.IsNotExist(err) || strings.Contains(string(data), "Icon=") {
				t.Fatal("expected system default")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(icon))
		if err != nil || cfg.Width != 512 || cfg.Height != 512 || !strings.Contains(string(data), "\nIcon="+a.ID+"\n") {
			t.Fatalf("bad icon %v %v %s", cfg, err, data)
		}
	}
}
