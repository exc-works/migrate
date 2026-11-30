package script

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/dop251/goja"
	"github.com/dop251/goja/parser"
	migrationsource "github.com/exc-works/migrate/internal/source"
)

const hookEntrypointName = "run"

// HookScriptEvent contains sanitized scalar metadata passed to hook scripts as
// a read-only object: run(db, event).
type HookScriptEvent struct {
	Phase      string
	Direction  string
	Dialect    string
	SchemaName string
	DataSource string
	Version    string
	Filename   string
	Canceled   bool
	Error      string
}

// HookProgram is a compiled hook script that creates a fresh isolated Goja VM
// on every Execute call so multi-step hooks never share VM state.
type HookProgram struct {
	code     *goja.Program
	filename string
	options  Options
}

// CompileHook bundles and compiles a hook script without evaluating JavaScript.
func CompileHook(filename, source string, options Options, contexts ...*migrationsource.ModuleContext) (*HookProgram, error) {
	options, err := options.Normalize()
	if err != nil {
		return nil, err
	}
	if filepath.Base(filename) != filename || strings.ContainsAny(filename, "/\\") {
		return nil, errors.New("hook script filename must be a base filename")
	}
	if len(contexts) > 1 {
		return nil, errors.New("expected at most one module context")
	}
	var modules *migrationsource.ModuleContext
	if len(contexts) == 1 {
		modules = contexts[0]
	}
	switch strings.ToLower(filepath.Ext(filename)) {
	case migrationsource.ExtensionJS, migrationsource.ExtensionMJS, migrationsource.ExtensionTS:
	default:
		return nil, errors.New("unsupported hook script extension")
	}
	bundled, err := bundleModule(filename, source, modules)
	if err != nil {
		return nil, err
	}
	ast, err := parser.ParseFile(nil, filename, string(bundled), 0, parser.WithSourceMapLoader(func(string) ([]byte, error) { return nil, errors.New("external source maps disabled") }))
	if err != nil {
		return nil, fmt.Errorf("compile hook script %s: invalid source map", filename)
	}
	code, err := goja.CompileAST(ast, false)
	if err != nil {
		return nil, fmt.Errorf("compile hook script %s: unsupported JavaScript syntax", filename)
	}
	return &HookProgram{
		code:     code,
		filename: filename,
		options:  options,
	}, nil
}

// ValidateExports evaluates the hook module once in an isolated VM without DB
// access to verify that a synchronous `run` entrypoint is exported.
func (p *HookProgram) ValidateExports(ctx context.Context) error {
	_, err := p.instantiate(ctx)
	return err
}

// Execute instantiates a fresh isolated VM for the compiled hook program and
// invokes export function run(db, event).
func (p *HookProgram) Execute(ctx context.Context, db Database, dialect string, event HookScriptEvent) error {
	capability, supported := Capability(dialect)
	if !supported {
		return errors.New("script dialect is unsupported")
	}
	dialect = capability.Name
	if db == nil {
		return errors.New("script database is required")
	}
	inv, err := p.instantiate(ctx)
	if err != nil {
		return err
	}
	var failure error
	err = inv.guarded(ctx, func(runCtx context.Context) error {
		dbArg := inv.vm.ToValue(inv.newDatabaseBindings(runCtx, db, dialect, &failure))
		eventArg := buildFrozenHookEvent(inv.vm, event)
		result, callErr := inv.fn(goja.Undefined(), dbArg, eventArg)
		if callErr != nil {
			return callErr
		}
		if result != nil && result.ExportType() == reflect.TypeFor[*goja.Promise]() {
			return errors.New("entrypoint must be synchronous")
		}
		if len(inv.rejected) > 0 {
			return errors.New("unhandled promise rejection")
		}
		return nil
	})
	return errors.Join(err, failure)
}

func (p *HookProgram) instantiate(ctx context.Context) (*Invocation, error) {
	prog := &Program{
		code:      p.code,
		filename:  p.filename,
		direction: "hook",
		options:   p.options,
	}
	i := &Invocation{
		vm:          goja.New(),
		program:     prog,
		rejected:    make(map[*goja.Promise]bool),
		transaction: true,
	}
	i.vm.SetMaxCallStackSize(512)
	i.vm.SetParserOptions(parser.WithSourceMapLoader(func(string) ([]byte, error) { return nil, errors.New("external source maps disabled") }))
	i.vm.SetPromiseRejectionTracker(func(promise *goja.Promise, op goja.PromiseRejectionOperation) {
		if op == goja.PromiseRejectionReject {
			i.rejected[promise] = true
		} else {
			delete(i.rejected, promise)
		}
	})
	err := i.guarded(ctx, func(context.Context) error {
		if _, e := i.vm.RunProgram(p.code); e != nil {
			return e
		}
		var validateErr error
		if e := i.vm.Try(func() {
			exports := i.vm.Get("migration")
			if exports == nil || goja.IsUndefined(exports) || goja.IsNull(exports) {
				validateErr = errors.New("missing exports")
				return
			}
			module := exports.ToObject(i.vm)
			entry := module.Get(hookEntrypointName)
			var ok bool
			i.fn, ok = goja.AssertFunction(entry)
			if !ok {
				validateErr = errors.New("missing synchronous run entrypoint")
				return
			}
			constructor := entry.ToObject(i.vm).Get("constructor")
			if constructor == nil || goja.IsUndefined(constructor) || constructor.ToObject(i.vm).Get("name").String() != "Function" {
				validateErr = errors.New("entrypoint must be synchronous")
			}
		}); e != nil {
			return e
		}
		if validateErr != nil {
			return validateErr
		}
		if len(i.rejected) > 0 {
			return errors.New("unhandled promise rejection")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return i, nil
}

func buildFrozenHookEvent(vm *goja.Runtime, event HookScriptEvent) goja.Value {
	obj := vm.NewObject()
	setReadOnly := func(key string, val any) {
		_ = obj.DefineDataProperty(key, vm.ToValue(val), goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_TRUE)
	}
	setReadOnly("phase", event.Phase)
	setReadOnly("direction", event.Direction)
	setReadOnly("dialect", event.Dialect)
	setReadOnly("schemaName", event.SchemaName)
	setReadOnly("dataSource", event.DataSource)
	setReadOnly("version", event.Version)
	setReadOnly("filename", event.Filename)
	setReadOnly("canceled", event.Canceled)
	setReadOnly("error", event.Error)
	if objectCtor := vm.Get("Object"); objectCtor != nil && !goja.IsUndefined(objectCtor) {
		if freezeVal := objectCtor.ToObject(vm).Get("freeze"); freezeVal != nil {
			if freezeFn, ok := goja.AssertFunction(freezeVal); ok {
				_, _ = freezeFn(objectCtor, obj)
			}
		}
	}
	return obj
}
