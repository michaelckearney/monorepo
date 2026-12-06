package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"reflect"
)

// methods are the services' exported methods, by the ID Wails' bindings
// generator gives each, the FNV-1a hash of <package path>.<type>.<method>,
// and by that name.
type methods struct {
	byID   map[uint32]*method
	byName map[string]*method
}

type method struct {
	name     string
	fn       reflect.Value
	ctx      bool
	variadic bool
}

func newMethods() *methods {
	return &methods{byID: map[uint32]*method{}, byName: map[string]*method{}}
}

// lifecycle are the methods Wails calls itself, which a page can't.
var lifecycle = map[string]bool{"ServiceName": true, "ServiceStartup": true, "ServiceShutdown": true, "ServeHTTP": true}

var (
	ctxType = reflect.TypeFor[context.Context]()
	errType = reflect.TypeFor[error]()
)

// ID is the ID Wails' bindings generator gives the method named name, as
// <package path>.<type>.<method>.
func ID(name string) uint32 {
	h := fnv.New32a()
	h.Write([]byte(name))
	return h.Sum32()
}

func (ms *methods) add(service any) error {
	v := reflect.ValueOf(service)
	if v.Kind() != reflect.Pointer || v.Elem().Kind() != reflect.Struct {
		return fmt.Errorf("a service must be a pointer to a struct, not %T", service)
	}
	t := v.Type()
	for i := range t.NumMethod() {
		m := t.Method(i)
		if lifecycle[m.Name] {
			continue
		}
		fn := v.Method(i)
		ft := fn.Type()
		name := fmt.Sprintf("%s.%s.%s", t.Elem().PkgPath(), t.Elem().Name(), m.Name)
		bm := &method{name: name, fn: fn, variadic: ft.IsVariadic(),
			ctx: ft.NumIn() > 0 && ft.In(0) == ctxType}
		ms.byID[ID(name)] = bm
		ms.byName[name] = bm
	}
	return nil
}

// CallError is a call that failed, as Wails reports one: Kind is
// ReferenceError for a method there is none of, TypeError for arguments it
// can't take, and RuntimeError for an error the method returned, whose
// Cause is that error as JSON, as a page can read a typed error's fields.
type CallError struct {
	Message string
	Kind    string
	Cause   json.RawMessage
}

func (e *CallError) Error() string { return e.Message }

// cause is an error as JSON, as Wails gives it: its exported fields, or {}.
func cause(err error) json.RawMessage {
	b, jerr := json.Marshal(&err)
	if jerr != nil {
		return nil
	}
	return b
}

// call calls a method by ID, or by name if name is set, with its arguments
// as JSON, as Wails does: a context first if the method takes one, an error
// last if it returns one, and more than one other result as an array.
func (ms *methods) call(ctx context.Context, id uint32, name string, args []json.RawMessage) (result any, err error) {
	m := ms.byID[id]
	if name != "" {
		m = ms.byName[name]
	}
	if m == nil {
		if name == "" {
			name = fmt.Sprint(id)
		}
		return nil, &CallError{Message: "there is no method " + name, Kind: "ReferenceError"}
	}
	defer func() {
		if p := recover(); p != nil {
			result, err = nil, &CallError{Message: fmt.Sprintf("%s: panic: %v", m.name, p), Kind: "RuntimeError"}
		}
	}()
	ft := m.fn.Type()
	var in []reflect.Value
	if m.ctx {
		in = append(in, reflect.ValueOf(ctx))
	}
	if len(in)+len(args) != ft.NumIn() {
		return nil, &CallError{Message: fmt.Sprintf("%s takes %d arguments, not %d", m.name, ft.NumIn()-len(in), len(args)), Kind: "TypeError"}
	}
	for i, a := range args {
		p := reflect.New(ft.In(len(in)))
		if err := json.Unmarshal(a, p.Interface()); err != nil {
			return nil, &CallError{Message: fmt.Sprintf("%s: argument %d: %v", m.name, i+1, err), Kind: "TypeError"}
		}
		in = append(in, p.Elem())
	}
	var out []reflect.Value
	if m.variadic {
		out = m.fn.CallSlice(in)
	} else {
		out = m.fn.Call(in)
	}
	var values []any
	var errs []error
	for _, o := range out {
		if o.Type() == errType {
			if !o.IsNil() {
				errs = append(errs, o.Interface().(error))
			}
			continue
		}
		values = append(values, o.Interface())
	}
	if len(errs) > 0 {
		ce := &CallError{Message: errors.Join(errs...).Error(), Kind: "RuntimeError"}
		if len(errs) == 1 {
			ce.Cause = cause(errs[0])
		} else {
			all := make([]json.RawMessage, len(errs))
			for i, e := range errs {
				all[i] = cause(e)
			}
			ce.Cause, _ = json.Marshal(all)
		}
		return nil, ce
	}
	switch len(values) {
	case 0:
		return nil, nil
	case 1:
		return values[0], nil
	default:
		return values, nil
	}
}
