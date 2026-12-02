// Package storage providers run only after explicit selection. One child owns
// one transaction. The host keeps a separate lock while its codec is accessing
// the projection, even if the child dies and releases its database transaction.
package plugins

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/abietic/yhc/engine/internal/filelease"
	"github.com/abietic/yhc/engine/internal/processtree"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/transcript"
)

const storageProtocolVersion = 1

type storageDeclaration struct {
	ProtocolVersion int    `json:"protocolVersion"`
	Runtime         string `json:"runtime"`
	Entry           string `json:"entry"`
}

type storageProcess struct {
	name    string
	source  []byte
	timeout time.Duration
}

func (pkg *Plugin) storageModule(module string, spec storageDeclaration, capture bool) (RuntimeModule, error) {
	if spec.ProtocolVersion != storageProtocolVersion || spec.Runtime != "python3" {
		return RuntimeModule{}, fmt.Errorf("package %q needs storage protocol 1 and runtime python3", pkg.Name)
	}
	name := pluginKey(pkg.Name)
	if err := validateSelectionName(name); err != nil || !filepath.IsLocal(name) {
		return RuntimeModule{}, errors.New("invalid storage package name")
	}
	if !filepath.IsLocal(spec.Entry) || filepath.Base(spec.Entry) != spec.Entry ||
		strings.ContainsAny(spec.Entry, "\\/:\x00") || filepath.Ext(spec.Entry) != ".py" {
		return RuntimeModule{}, fmt.Errorf("package %q needs a package-local Python entry file", name)
	}
	provider := &storageProcess{name: name, timeout: 30 * time.Second}
	// Live panel inspection reads descriptors only. Its catalog cannot be used
	// to start sessions. Full profiles capture the bytes under package authority.
	if capture {
		authority, err := reopenPluginAuthority(pkg)
		if err != nil {
			return RuntimeModule{}, err
		}
		defer authority.Close()
		info, err := authority.root.Lstat(spec.Entry)
		if err != nil {
			return RuntimeModule{}, fmt.Errorf("storage entry: %w", err)
		}
		if !info.Mode().IsRegular() {
			return RuntimeModule{}, errors.New("storage entry must be a regular file")
		}
		provider.source, err = authority.readStableRegularFile(spec.Entry, 1<<20)
		if err != nil {
			return RuntimeModule{}, fmt.Errorf("storage entry: %w", err)
		}
		if len(provider.source) == 0 {
			return RuntimeModule{}, errors.New("storage entry is empty")
		}
	}
	m := NewSessionStorageModule(module, session.NewVolumeStorage(name, provider.transact))
	m.core.externalStorage = provider
	return m, nil
}

// ProbePersistence checks the selected executable and protocol without opening a store.
func (p *RuntimeProfile) ProbePersistence(ctx context.Context) error {
	if s := p.compiled().providers.externalStorage; s != nil {
		return s.run(ctx, "", false, nil)
	}
	return nil
}

// SessionDataDirectory gives the engine's independently owned media and work
// state the same namespace on initial startup, fork, and resume.
func (p *RuntimeProfile) SessionDataDirectory(dir string) (string, error) {
	if s := p.compiled().providers.externalStorage; s != nil {
		return session.VolumeDirectory(s.name, dir)
	}
	return dir, nil
}

// SessionCatalogRoot keeps the shared project catalog independent of a provider's private files.
func (p *RuntimeProfile) SessionCatalogRoot(dir string) string {
	s := p.compiled().providers.externalStorage
	if s != nil && filepath.Base(dir) == s.name && filepath.Base(filepath.Dir(dir)) == ".yhc-storage" {
		return filepath.Dir(filepath.Dir(dir))
	}
	return dir
}

func (p *storageProcess) transact(ctx context.Context, dir string, write bool, apply func() error) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	guard, err := p.lockVolume(ctx, dir)
	if err != nil {
		return fmt.Errorf("storage %s: %w", p.name, err)
	}
	defer guard.Close()
	return p.run(ctx, dir, write, apply)
}

func (p *storageProcess) lockVolume(ctx context.Context, dir string) (*os.File, error) {
	base := filepath.Dir(filepath.Dir(dir))
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir || filepath.Base(filepath.Dir(dir)) != ".yhc-storage" || filepath.Base(dir) != p.name {
		return nil, errors.New("invalid storage namespace")
	}
	if err := os.MkdirAll(base, 0o700); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	for _, part := range []string{".yhc-storage", filepath.Join(".yhc-storage", p.name)} {
		if err = root.Mkdir(part, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		info, err := root.Lstat(part)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, errors.New("invalid storage namespace directory")
		}
	}
	volume, err := root.OpenRoot(filepath.Join(".yhc-storage", p.name))
	if err != nil {
		return nil, err
	}
	defer volume.Close()
	const guardName = ".host.lock"
	f, err := volume.OpenFile(guardName, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if errors.Is(err, os.ErrExist) {
		info, e := volume.Lstat(guardName)
		if e != nil {
			return nil, e
		}
		if !info.Mode().IsRegular() {
			return nil, errors.New("invalid storage lock")
		}
		f, err = volume.OpenFile(guardName, os.O_RDWR|metadataReadFlags, 0)
	}
	if err != nil {
		return nil, err
	}
	wait, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()
	for {
		ok, e := filelease.TryExclusive(f)
		if e != nil {
			f.Close()
			return nil, e
		}
		if ok {
			pathInfo, err := os.Lstat(filepath.Join(dir, guardName))
			fileInfo, statErr := f.Stat()
			if err != nil || statErr != nil || !pathInfo.Mode().IsRegular() || !os.SameFile(pathInfo, fileInfo) {
				f.Close()
				return nil, errors.New("storage lock identity changed")
			}
			return f, nil
		}
		select {
		case <-wait.Done():
			f.Close()
			return nil, wait.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}

type storageRequest struct {
	Version   int    `json:"version"`
	Op        string `json:"op"`
	Directory string `json:"directory,omitempty"`
	Write     *bool  `json:"write,omitempty"`
}

type storageChild struct {
	in      io.WriteCloser
	out     io.ReadCloser
	reader  *bufio.Reader
	timeout time.Duration
}

func (c *storageChild) exchange(ctx context.Context, request storageRequest) error {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	// Closing the pipes interrupts a peer that stops reading or never replies.
	stopped := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { c.in.Close(); c.out.Close(); close(stopped) })
	defer func() {
		if !stop() {
			<-stopped
		}
	}()
	request.Version = storageProtocolVersion
	if err := json.NewEncoder(c.in).Encode(request); err != nil {
		return fmt.Errorf("storage %s request failed: %w", request.Op, errors.Join(ctx.Err(), err))
	}
	line, err := c.reader.ReadSlice('\n')
	if err != nil {
		return fmt.Errorf("storage %s reply failed: %w", request.Op, errors.Join(ctx.Err(), err))
	}
	var reply struct {
		Version      int
		Status, Code string
	}
	if json.Unmarshal(line, &reply) != nil || reply.Version != storageProtocolVersion {
		return errors.New("incompatible storage protocol reply")
	}
	if reply.Status != "ok" {
		switch reply.Code {
		case "incompatible_format", "busy", "invalid_projection", "invalid_request", "unsafe_path", "storage_error":
			return fmt.Errorf("storage %s: %s", request.Op, reply.Code)
		default:
			return fmt.Errorf("storage %s rejected by provider", request.Op)
		}
	}
	return nil
}

func (p *storageProcess) run(ctx context.Context, dir string, write bool, apply func() error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(p.source) == 0 {
		return errors.New("storage provider source is unavailable")
	}
	python, err := exec.LookPath("python3")
	if err != nil || !filepath.IsAbs(python) {
		return errors.New("storage provider requires python3 in an absolute PATH directory")
	}
	tmp, err := os.MkdirTemp("", "yhc-storage-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	script := filepath.Join(tmp, "backend.py")
	if err := os.WriteFile(script, p.source, 0o600); err != nil {
		return err
	}
	// Keep the helper and database transaction alive while a host callback is
	// unwinding. Protocol operations observe ctx; the owning defer reaps the tree.
	cmd := exec.CommandContext(context.WithoutCancel(ctx), python, "-I", "-B", "-S", script)
	cmd.Dir = tmp
	cmd.Env = []string{}
	if runtime.GOOS == "windows" {
		cmd.Env = append(cmd.Env, "SystemRoot="+os.Getenv("SystemRoot"))
	}
	if err := processtree.Configure(cmd); err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	defer out.Close()
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	defer in.Close()
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start storage process: %w", err)
	}
	tree, err := processtree.Attach(cmd)
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return err
	}
	defer func() { in.Close(); _ = tree.Kill(); _ = tree.Close(); _ = cmd.Wait() }()
	child := storageChild{in: in, out: out, reader: bufio.NewReaderSize(out, 8192), timeout: p.timeout}
	if err := child.exchange(ctx, storageRequest{Op: "hello"}); err != nil {
		return err
	}
	if apply == nil {
		return nil
	}
	if err := child.exchange(ctx, storageRequest{Op: "begin", Directory: dir, Write: &write}); err != nil {
		return err
	}
	if err := apply(); err != nil {
		// Killing or closing the process also aborts an uncommitted transaction.
		_ = child.exchange(ctx, storageRequest{Op: "abort"})
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	err = child.exchange(ctx, storageRequest{Op: "commit"})
	if err != nil && write {
		return &transcript.DurabilityUncertainError{Operation: "storage commit", Err: err}
	}
	return err
}
