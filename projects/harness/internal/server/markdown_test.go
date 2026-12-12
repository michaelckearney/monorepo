package server

import "testing"

// A card shows a description's first section and its video, not the rest.
func TestShort(t *testing.T) {
	body := "## What changes\n\nThe list says **Nothing to do yet**.\n\n## Evidence\n\n![After: the list](https://x/a.png)\n\nhttps://github.com/user-attachments/assets/v1\n\n## For review\n\nNothing else."
	text, files := short(body)
	if text != "The list says **Nothing to do yet**." || len(files) != 1 || files[0] != "https://github.com/user-attachments/assets/v1" {
		t.Fatalf("short: %q %v", text, files)
	}
	_, files = short("## What changes\n\nA label.\n\n## Evidence\n\n![Before](https://x/b.png)\n![After](https://x/a.png)")
	if len(files) != 1 || files[0] != "https://x/b.png" {
		t.Fatalf("without a video, the first image: %v", files)
	}
}
