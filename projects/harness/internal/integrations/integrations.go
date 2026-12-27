// Package integrations is the catalog shared by the control plane and the
// desktop's provisioning form. Only built-in modules can name capabilities.
package integrations

import (
	"context"
	"embed"
	"io/fs"
	"slices"
	"strings"

	"github.com/michaelckearney/monorepo/framework/typescript"
)

//go:embed *.ts
var sources embed.FS
var entries = typescript.Bundle(sources)

func Call(ctx context.Context, id, method string, input, output any) error {
	return entries.Call(ctx, id, method, input, output)
}

type Field struct {
	Key, Label        string
	Secret, Multiline bool
}
type Provider struct {
	ID, Title string
	Roles     []string
	Fields    []Field
}

var All = providers()

func providers() []Provider {
	names, err := fs.Glob(sources, "*.ts")
	if err != nil {
		panic(err)
	}
	var all []Provider
	for _, name := range names {
		var p Provider
		if err := entries.Call(context.Background(), strings.TrimSuffix(name, ".ts"), "define", nil, &p); err != nil {
			panic(err)
		}
		all = append(all, p)
	}
	return all
}
func Supports(id, role string) bool {
	for _, p := range All {
		if p.ID == id {
			return slices.Contains(p.Roles, role)
		}
	}
	return false
}

func Options(role string) []string {
	var out []string
	for _, p := range All {
		if slices.Contains(p.Roles, role) {
			out = append(out, p.ID)
		}
	}
	return out
}
