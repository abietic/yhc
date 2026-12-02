package appserver

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/abietic/yhc/engine/mcp"
	"github.com/abietic/yhc/tools"
)

// DesktopBrowserLaunch is supplied by the host when starting its backend.
// A renderer can select a port or a profile, never a command or environment.
type DesktopBrowserLaunch struct {
	Node, Preview, Npx, Chromium string
	TextEdit, TextEditDriver     string
	ChromePreview                string
	FloatingPreview              bool
}

const chatBrowserServer = "yhc-chat-browser"

type chatBrowserRequest struct {
	Kind     string `json:"kind"`
	Port     int    `json:"port,omitempty"`
	Profile  string `json:"profile,omitempty"`
	Document string `json:"document,omitempty"`
	ID       string `json:"id,omitempty"`
}

type chatBrowserBinding struct {
	ID       string `json:"id,omitempty"`
	Kind     string `json:"kind,omitempty"`
	State    string `json:"state"`
	Origin   string `json:"origin,omitempty"`
	Page     string `json:"page,omitempty"`
	Floating bool   `json:"floating,omitempty"`
	// Returned only to the trusted Desktop host for the private control socket.
	Directory string `json:"directory,omitempty"`
}

type sessionBrowser struct {
	chatBrowserBinding
	cancel       context.CancelFunc
	done         chan struct{}
	connected    bool   // published by closing done
	origin, page string // initially selected Chrome target, published with connected
}

func (host DesktopBrowserLaunch) floating(kind string) bool {
	if !host.FloatingPreview || runtime.GOOS != "darwin" {
		return false
	}
	if kind == "chrome" {
		return filepath.IsAbs(host.ChromePreview)
	}
	return kind == "preview" || kind == "textedit"
}

func (host DesktopBrowserLaunch) config(req chatBrowserRequest, dir string) (mcp.ServerConfig, error) {
	cfg := mcp.ServerConfig{Command: host.Node, Type: "stdio", CWD: dir}
	if !filepath.IsAbs(host.Node) {
		return cfg, errors.New("install Node.js and npm, then restart Desktop")
	}
	switch req.Kind {
	case "preview":
		if !filepath.IsAbs(host.Preview) || req.Port < 1 || req.Port > 65535 || req.Port == 80 || req.Profile != "" || req.Document != "" || req.ID != "" {
			return cfg, errors.New("choose an explicit local development port")
		}
		if runtime.GOOS == "windows" {
			return cfg, errors.New("local preview requires macOS or Linux")
		}
		cfg.Args = []string{host.Preview, "serve", "--origin", "http://127.0.0.1:" + strconv.Itoa(req.Port), "--control-dir", dir, "--open-home"}
		if host.floating(req.Kind) {
			cfg.Args = append(cfg.Args, "--floating-preview")
		}
		cfg.Env = map[string]string{"BROWSER_USE_CHROMIUM_EXECUTABLE": host.Chromium}
	case "chrome":
		base := filepath.Base(req.Profile)
		if !filepath.IsAbs(host.Npx) || !filepath.IsAbs(req.Profile) || filepath.Clean(req.Profile) != req.Profile || filepath.Dir(req.Profile) == req.Profile || strings.HasPrefix(base, "-") || strings.ContainsAny(req.Profile, "\x00\r\n") || req.Port != 0 || req.Document != "" || req.ID != "" {
			return cfg, errors.New("choose the Chrome profile directory")
		}
		cfg.Args = []string{host.Npx, "--yes", "@playwright/mcp@0.0.86", "--extension", "--background", "--browser", "chrome", "--user-data-dir", filepath.Dir(req.Profile), "--profile-dir-name", base, "--session-name", "YHC"}
		cfg.Env = map[string]string{}
		for _, key := range []string{"EXTENSION_TOKEN", "CDP_ENDPOINT", "CDP_HEADERS", "CONFIG", "EXECUTABLE_PATH", "ISOLATED", "USER_DATA_DIR", "INIT_PAGE", "INIT_SCRIPT"} {
			cfg.Env["PLAYWRIGHT_MCP_"+key] = ""
		}
		if host.floating(req.Kind) {
			cfg.Args = append(cfg.Args, "--init-page", host.ChromePreview)
			cfg.Env["YHC_CHROME_PREVIEW_DIR"] = dir
		} else {
			cfg.Env["YHC_CHROME_PREVIEW_DIR"] = ""
		}
	case "textedit":
		if runtime.GOOS != "darwin" || !filepath.IsAbs(host.TextEdit) || !filepath.IsAbs(host.TextEditDriver) ||
			!filepath.IsAbs(req.Document) || filepath.Clean(req.Document) != req.Document ||
			!strings.EqualFold(filepath.Ext(req.Document), ".txt") || strings.ContainsAny(req.Document, "\x00\r\n") ||
			req.Port != 0 || req.Profile != "" || req.ID != "" {
			return cfg, errors.New("select an approved plain TextEdit document on macOS")
		}
		cfg.Args = []string{host.TextEditDriver, "--helper", host.TextEdit, "--document", req.Document, "--control-dir", dir}
		cfg.Env = map[string]string{}
	default:
		return cfg, errors.New("unknown browser target")
	}
	if runtime.GOOS != "windows" {
		// Keep Playwright's local sockets inside this session even if Desktop
		// inherited a nested macOS TMPDIR or a shared runtime directory.
		cfg.Env["TMPDIR"] = dir
		cfg.Env["XDG_RUNTIME_DIR"] = dir
		cfg.Env["PWTEST_SOCKETS_DIR"] = ""
	}
	return cfg, nil
}

func (s *Server) handleChatBrowser(w http.ResponseWriter, r *http.Request) {
	principal, ok := requestPrincipalFromContext(r.Context())
	if !ok || !principal.bearer {
		writeError(w, 403, "bearer_required", "Desktop host required")
		return
	}
	if r.URL.RawQuery != "" {
		writeError(w, 400, "invalid_request", "unexpected query")
		return
	}
	owned, ok := s.getSession(r.PathValue("session_id"))
	if !ok {
		writeError(w, 404, "session_not_found", "session not found")
		return
	}
	var req chatBrowserRequest
	if r.Method != http.MethodGet {
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, 400, "invalid_request", "invalid browser request")
			return
		}
	}
	owned.turnAdmissionMu.Lock()
	defer owned.turnAdmissionMu.Unlock()
	owned.mu.Lock()
	closed, active := owned.closed, owned.activeTurnID != ""
	owned.mu.Unlock()
	if closed {
		writeError(w, 404, "session_not_found", "session closed")
		return
	}
	host, ok := owned.engine.(interface{ GetMCPManager() *tools.MCPToolManager })
	if !ok || host.GetMCPManager() == nil {
		writeError(w, 501, "browser_unavailable", "session does not support browser tools")
		return
	}
	manager := host.GetMCPManager()
	binding := owned.chatBrowser
	if r.Method == http.MethodGet {
		reply := chatBrowserBinding{State: "none"}
		if binding != nil {
			reply = binding.chatBrowserBinding
			select {
			case <-binding.done:
				if status, err := manager.ServerStatus(chatBrowserServer); !binding.connected || err != nil || status != mcp.StatusConnected {
					reply.State = "unavailable"
				} else if binding.Kind == "chrome" {
					reply.State = "ready"
					reply.Origin, reply.Page = binding.origin, binding.page
				} else {
					reply.State = "active"
				}
			default:
			}
		}
		writeJSON(w, 200, reply)
		return
	}
	if r.Method == http.MethodDelete {
		if binding == nil || req.ID != binding.ID || req.Kind != "" || req.Port != 0 || req.Profile != "" || req.Document != "" {
			writeError(w, 409, "browser_changed", "refresh the current browser")
			return
		}
		// Cancel a pending handshake before removing its exact client.
		binding.cancel()
		<-binding.done
		// Revocation is allowed even when a turn is using this browser.
		if _, err := manager.ServerStatus(chatBrowserServer); err == nil {
			if err := manager.DisconnectServer(chatBrowserServer); err != nil {
				writeError(w, 503, "browser_disconnect_failed", "could not confirm browser shutdown")
				return
			}
		}
		owned.chatBrowser = nil
		_ = os.RemoveAll(binding.Directory)
		writeJSON(w, 200, chatBrowserBinding{State: "none"})
		return
	}
	if active || binding != nil {
		writeError(w, 409, "browser_busy", "finish the turn and disconnect any attached browser first")
		return
	}
	if req.Kind == "preview" && r.Host == "127.0.0.1:"+strconv.Itoa(req.Port) {
		writeError(w, 400, "browser_setup", "choose the project port")
		return
	}
	temporaryRoot := ""
	if runtime.GOOS != "windows" {
		temporaryRoot = "/tmp"
	}
	dir, err := os.MkdirTemp(temporaryRoot, "yhc-b-")
	if err != nil {
		writeError(w, 503, "browser_setup", "private browser directory unavailable")
		return
	}
	defer func() {
		if owned.chatBrowser == nil {
			_ = os.RemoveAll(dir)
		}
	}()
	cfg, err := s.desktopBrowser.config(req, dir)
	if err != nil {
		writeError(w, 400, "browser_setup", err.Error())
		return
	}
	id, err := generateToken()
	if err != nil {
		writeError(w, 503, "browser_setup", "browser identity unavailable")
		return
	}
	cfg.Name = chatBrowserServer
	if _, err := manager.ServerStatus(cfg.Name); err == nil {
		writeError(w, 409, "browser_collision", "a configured MCP server already owns this name")
		return
	}
	// Network setup and the extension consent screen may take time. Reserve the
	// slot before returning, so the operator can still see or cancel setup.
	ctx, cancel := context.WithTimeout(owned.rootCtx, 2*time.Minute)
	binding = &sessionBrowser{
		chatBrowserBinding: chatBrowserBinding{
			ID: id, Kind: req.Kind, State: "connecting", Directory: dir,
			Floating: s.desktopBrowser.floating(req.Kind),
		},
		cancel: cancel, done: make(chan struct{}),
	}
	// Keep this closure attached to the immutable private directory. The stdio
	// transport invokes it only after an established peer's tree is closed; the
	// binding intentionally remains so status continues to report unavailable.
	cfg.OnClose = func() { _ = os.RemoveAll(dir) }
	owned.chatBrowser = binding
	owned.wg.Add(1)
	go func() {
		defer owned.wg.Done()
		defer close(binding.done)
		defer cancel()
		defer func() {
			// Build/start failures and handshake cancellation have no established
			// runtime transport callback, so release the reserved directory here.
			if !binding.connected {
				_ = os.RemoveAll(dir)
			}
		}()
		if err := manager.ConnectServer(ctx, cfg.Name, &cfg); err != nil {
			return
		}
		if req.Kind == "chrome" {
			// Selecting this mode explicitly requests the extension's tab picker.
			// Listing tabs starts consent even on versions that discover tools lazily.
			list, err := chromeHandshake(ctx, manager)
			if err != nil {
				return
			}
			binding.origin, binding.page = initialChromePage(list)
		}
		binding.connected = true
	}()
	writeJSON(w, http.StatusAccepted, binding.chatBrowserBinding)
}

// chromeHandshake joins transport teardown before releasing this attachment's
// reservation. This also interrupts a pending extension picker on setup timeout.
func chromeHandshake(ctx context.Context, manager *tools.MCPToolManager) (string, error) {
	stopped := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(stopped)
		_ = manager.DisconnectServer(chatBrowserServer)
	})
	list, err := manager.CallServerTool(ctx, chatBrowserServer, "browser_tabs", map[string]any{"action": "list"})
	if !stop() {
		<-stopped
		return "", ctx.Err()
	}
	if err != nil || ctx.Err() != nil {
		_ = manager.DisconnectServer(chatBrowserServer)
		if err == nil {
			err = ctx.Err()
		}
		return "", err
	}
	return list, nil
}

// Only display an unambiguous HTTP(S) target from the pinned extension's tab
// list. Page titles, query parameters, fragments and the other tabs stay out.
var selectedTabLine = regexp.MustCompile(`(?m)^- [0-9]+: \(current\) \[[^\r\n]*\]\((https?://[^\r\n ]+)\)\r?$`)

func initialChromePage(list string) (string, string) {
	rows := selectedTabLine.FindAllStringSubmatch(list, 2)
	if len(rows) != 1 {
		return "", ""
	}
	u, err := url.Parse(rows[0][1])
	if err != nil || u.Hostname() == "" || u.User != nil || len(u.Host) > 255 || len(u.EscapedPath()) > 1024 {
		return "", ""
	}
	return u.Scheme + "://" + u.Host, u.EscapedPath()
}
