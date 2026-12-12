package server

import "testing"

// A card shows a description's first section and its video, not the rest.
func TestShort(t *testing.T) {
	body := "## What changes\n\nThe list says **Nothing to do yet**.\n\n## Evidence\n\n![After: the list](https://x/a.png)\n\nhttps://github.com/user-attachments/assets/v1\n\n## For review\n\nNothing else."
	text, files := short(body)
	if text != "The list says **Nothing to do yet**." || len(files) != 1 || files[0] != "https://github.com/user-attachments/assets/v1" {
		t.Fatalf("short: %q %v", text, files)
	}
	// Uploaded images have the same kind of address as videos.
	_, files = short("## What changes\n\nA label.\n\n## Evidence\n\n![Before](https://github.com/user-attachments/assets/b)\n\n![After](https://github.com/user-attachments/assets/a)")
	if len(files) != 1 || files[0] != "https://github.com/user-attachments/assets/b" {
		t.Fatalf("without a video, the first image: %v", files)
	}
}

// GitHub's attachments have no extension in their link: a video is still
// named .webm, so Discord plays it.
func TestExtFor(t *testing.T) {
	if extFor("video/webm") != ".webm" || extFor("image/png") != ".png" || fileName("https://github.com/user-attachments/assets/abc", "video/webm") != "abc.webm" {
		t.Fatal("no extension for a video")
	}
}
