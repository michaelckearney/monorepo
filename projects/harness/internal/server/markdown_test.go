package server

import "testing"

// GitHub's attachments have no extension in their link: a video is still
// named .webm, so Discord plays it.
func TestExtFor(t *testing.T) {
	if extFor("video/webm") != ".webm" || extFor("image/png") != ".png" || fileName("https://github.com/user-attachments/assets/abc", "video/webm") != "abc.webm" {
		t.Fatal("no extension for a video")
	}
}
