package commands

import (
	"errors"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
)

// Register validates and atomically adds a permanent command and its aliases.
func (r *Registry) Register(cmd *Command) error {
	_, err := r.register(cmd)
	return err
}

var moduleCommandSequence atomic.Uint64

// RegisterModuleCommand registers one linked module's command. An operation
// prepared against a previous activation must not invoke its replacement.
func (r *Registry) RegisterModuleCommand(module string, cmd *Command) (func(), error) {
	if module == "" || cmd == nil {
		return nil, errors.New("a module command requires an owner and a command")
	}
	row := *cmd
	row.Source = "module:" + module
	row.Trust = CommandTrustConfigured
	row.definitionToken = strconv.FormatUint(moduleCommandSequence.Add(1), 10)
	record, err := r.register(&row)
	if err != nil {
		return nil, err
	}
	return sync.OnceFunc(func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.commands[record.Name] != record {
			return
		}
		for _, name := range commandKeys(record) {
			delete(r.commands, name)
		}
		if i := slices.Index(r.order, record.Name); i >= 0 {
			r.order = slices.Delete(r.order, i, i+1)
		}
	}), nil
}
