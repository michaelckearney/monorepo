// Package shell is the desktop shell's own frontend: its welcome screen,
// its list of servers, and the page for a server it can't reach. desktop
// copies it into a project's .desktop/shell, builds it with the project's
// packages, as it builds @ui, and the app embeds what it builds.
package shell

import "embed"

// Files are its files, by their path in this folder.
//
//go:embed index.html *.ts *.vue *.css
var Files embed.FS
