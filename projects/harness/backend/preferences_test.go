package backend

import "testing"

func TestPreferences(t *testing.T) {
	dir := t.TempDir()
	p := newPreferences(dir)
	l, err := p.Look()
	if err != nil || l.Mode != "system" || l.Theme != "" || len(l.Themes) != 0 {
		t.Fatalf("at first: %+v %v", l, err)
	}
	if err := p.SetMode("dark"); err != nil {
		t.Fatal(err)
	}
	if err := p.SetMode("sepia"); err == nil {
		t.Fatal("set the mode to sepia")
	}
	tokens := `{"light":{"primary":"#000"},"dark":{"primary":"#fff"}}`
	if err := p.SaveTheme("", "Mine", tokens); err != nil {
		t.Fatal(err)
	}
	if err := p.SaveTheme("", "Mine", tokens); err == nil {
		t.Fatal("saved a second theme by the same name")
	}
	if err := p.SaveTheme("", "Bare", `{"light":{}}`); err == nil {
		t.Fatal("saved a theme with no colours")
	}
	if err := p.SaveTheme("Mine", "Ours", tokens); err != nil {
		t.Fatal(err)
	}

	// Kept, and read again.
	l, err = newPreferences(dir).Look()
	if err != nil || l.Mode != "dark" || l.Theme != "Ours" || len(l.Themes) != 1 || l.Themes[0].Name != "Ours" {
		t.Fatalf("after renaming: %+v %v", l, err)
	}
	if err := p.UseTheme("Nord"); err != nil {
		t.Fatal(err)
	}
	if err := p.UseTheme("Ours"); err != nil {
		t.Fatal(err)
	}
	if err := p.DeleteTheme("Ours"); err != nil {
		t.Fatal(err)
	}
	if l, _ = p.Look(); l.Theme != "" || len(l.Themes) != 0 {
		t.Fatalf("after deleting the theme in use: %+v", l)
	}
}
