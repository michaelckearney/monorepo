// Package typescript runs bundled, versioned app entry points. A fresh VM
// gets only the data and host functions the caller passes to it.
package typescript

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
	"time"

	"github.com/dop251/goja"
	"github.com/evanw/esbuild/pkg/api"
)

type Entries struct {
	programs map[string]*goja.Program
}

func Bundle(files fs.FS) Entries {
	programs := map[string]*goja.Program{}
	names, err := fs.Glob(files, "*.ts")
	if err != nil {
		panic(err)
	}
	for _, name := range names {
		src, err := fs.ReadFile(files, name)
		if err != nil {
			panic(err)
		}
		result := api.Build(api.BuildOptions{
			Stdin:  &api.StdinOptions{Contents: string(src), Sourcefile: name, Loader: api.LoaderTS},
			Bundle: true, Format: api.FormatIIFE, GlobalName: "entry", Target: api.ES2017,
			Plugins: []api.Plugin{{Name: "embedded", Setup: func(b api.PluginBuild) {
				b.OnResolve(api.OnResolveOptions{Filter: ".*"}, func(a api.OnResolveArgs) (api.OnResolveResult, error) {
					if !strings.HasPrefix(a.Path, "./") || strings.Contains(a.Path[2:], "/") {
						return api.OnResolveResult{}, fmt.Errorf("invalid import %q", a.Path)
					}
					return api.OnResolveResult{Path: a.Path[2:] + ".ts", Namespace: "embedded"}, nil
				})
				b.OnLoad(api.OnLoadOptions{Filter: ".*", Namespace: "embedded"}, func(a api.OnLoadArgs) (api.OnLoadResult, error) {
					data, err := fs.ReadFile(files, a.Path)
					s := string(data)
					return api.OnLoadResult{Contents: &s, Loader: api.LoaderTS}, err
				})
			}}},
		})
		if len(result.Errors) > 0 {
			panic(result.Errors[0].Text)
		}
		prog, err := goja.Compile(name, string(result.OutputFiles[0].Contents), true)
		if err != nil {
			panic(err)
		}
		programs[strings.TrimSuffix(name, ".ts")] = prog
	}
	return Entries{programs}
}

func (e Entries) Version(ctx context.Context, version int, method string, input, output any) error {
	return e.Call(ctx, "v"+strconv.Itoa(version), method, input, output)
}

func (e Entries) Call(ctx context.Context, name, method string, input, output any) error {
	prog := e.programs[name]
	if prog == nil {
		return fmt.Errorf("unsupported entry point %q", name)
	}
	vm := goja.New()
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { vm.Interrupt(ctx.Err()) })
	defer stop()
	if _, err := vm.RunProgram(prog); err != nil {
		return err
	}
	obj := vm.Get("entry").ToObject(vm)
	fn, ok := goja.AssertFunction(obj.Get(method))
	if !ok {
		return fmt.Errorf("%s has no %s", name, method)
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return err
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return err
	}
	result, err := fn(goja.Undefined(), vm.ToValue(value))
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	bytes, err := json.Marshal(result.Export())
	if err != nil {
		return err
	}
	return json.Unmarshal(bytes, output)
}
