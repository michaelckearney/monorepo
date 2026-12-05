package server

import "testing"

func TestShown(t *testing.T) {
	for _, c := range []struct{ text, file, want string }{
		{"[After: the panel]", "shots/01.png", "![After: the panel]"},
		{"![After: the panel]", "shots/01.PNG", "![After: the panel]"},
		{"[the report]", "report.txt", "[the report]"},
		{"[]", "video.webm", "[]"},
	} {
		if got := shown(c.text, c.file); got != c.want {
			t.Errorf("shown(%q, %q) = %q, want %q", c.text, c.file, got, c.want)
		}
	}
}
