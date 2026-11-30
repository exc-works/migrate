package script

import (
	"context"

	"github.com/dop251/goja"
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

// CompileHook compiles a script with the run(db, event) entrypoint.
func CompileHook(filename, source string, options Options, contexts ...*migrationsource.ModuleContext) (*Program, error) {
	return compile(filename, source, hookEntrypointName, options, contexts)
}

// ExecuteHook calls the hook entrypoint with a database binding and a read-only event.
func (i *Invocation) ExecuteHook(ctx context.Context, db Database, dialect string, event HookScriptEvent) error {
	return i.execute(ctx, db, dialect, &event)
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
