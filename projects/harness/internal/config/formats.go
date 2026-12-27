package config

import (
	"context"
	"embed"
	"github.com/michaelckearney/monorepo/framework/typescript"
	"io/fs"
)

//go:embed repository/*.ts host/*.ts
var sources embed.FS

func entries(dir string) typescript.Entries {
	files, err := fs.Sub(sources, dir)
	if err != nil {
		panic(err)
	}
	return typescript.Bundle(files)
}

var hosts = entries("host")
var repositories = entries("repository")

type Layout struct{ Directory, File string }

func (r *Repo) Layout() (Layout, error) {
	var l Layout
	err := repositories.Version(context.Background(), r.Version, "layout", nil, &l)
	return l, err
}
