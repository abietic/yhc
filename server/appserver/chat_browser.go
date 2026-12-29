package appserver

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/abietic/yhc/engine/mcp"
	"github.com/abietic/yhc/tools"
	"github.com/google/uuid"
)

// DesktopBrowserLaunch is supplied by the host when starting its backend.
// A renderer can select a port or a profile, never a command or environment.
type DesktopBrowserLaunch struct {
	Node, Preview, Npx, Chromium     string
	TextEdit, Computer, NativeDriver string
	ChromePreview                    string
	FloatingPreview                  bool
}

const (
	chatBrowserServer  = "yhc-chat-browser"
	chatComputerServer = "yhc-computer-use"
)

type chatBrowserRequest struct {
	Action   string  `json:"action,omitempty"`
	Epoch    *uint64 `json:"epoch,omitempty"`
	Kind     string  `json:"kind"`
	Port     int     `json:"port,omitempty"`
	Profile  string  `json:"profile,omitempty"`
	Document string  `json:"document,omitempty"`
	Window   string  `json:"window,omitempty"`
	ID       string  `json:"id,omitempty"`
}

type chatBrowserBinding struct {
	SupportedActions []string `json:"supportedActions,omitempty"`
	Session          string   `json:"session,omitempty"`
	Epoch            *uint64  `json:"epoch,omitempty"`
	ID               string   `json:"id,omitempty"`
	Kind             string   `json:"kind,omitempty"`
	State            string   `json:"state"`
	Origin           string   `json:"origin,omitempty"`
	Page             string   `json:"page,omitempty"`
	ResumeOrigin     string   `json:"resumeOrigin,omitempty"`
	ResumePage       string   `json:"resumePage,omitempty"`
	Floating         bool     `json:"floating,omitempty"`
	// Returned only to the trusted Desktop host for the private control socket.
	Directory string `json:"directory,omitempty"`
}

type capabilityMount struct {
	chatBrowserBinding
	control      *controlDirectory
	serverName   string
	handoffPage  chromeHandoffTarget // access serialized by turnAdmissionMu
	gate         *mcp.ToolCallGate
	cancel       context.CancelFunc
	done         chan struct{}
	connected    bool   // published by closing done
	origin, page string // initially selected Chrome target, published with connected
}

// Discovery may publish a client before the operator finishes Chrome consent.
// A new turn takes its tool snapshot once both mounts have settled.
func (binding *capabilityMount) turnGate() (*mcp.ToolCallGate, bool) {
	if binding == nil {
		return nil, true
	}
	select {
	case <-binding.done:
		return binding.gate, true
	default:
		return nil, false
	}
}

// turnParentLocked captures both attachment epochs under turnAdmissionMu,
// before a direct turn starts or a queued prompt or Goal is claimed.
func (s *session) turnParentLocked() (context.Context, bool) {
	browser, browserReady := s.browserUse.turnGate()
	computer, computerReady := s.computerUse.turnGate()
	if !browserReady || !computerReady {
		return nil, false
	}
	return computer.BindContext(browser.BindContext(s.rootCtx)), true
}

func (host DesktopBrowserLaunch) floating(kind string) bool {
	if !host.FloatingPreview || runtime.GOOS != "darwin" {
		return false
	}
	if kind == "chrome" {
		return filepath.IsAbs(host.ChromePreview)
	}
	return kind == "preview" || kind == "textedit" || kind == "computer"
}

func (host DesktopBrowserLaunch) config(req chatBrowserRequest, dir string) (mcp.ServerConfig, error) {
	cfg := mcp.ServerConfig{Command: host.Node, Type: "stdio", CWD: dir}
	if req.Kind != "computer" && req.Kind != "textedit" && !filepath.IsAbs(host.Node) {
		return cfg, errors.New("install Node.js and npm, then restart Desktop")
	}
	if req.Kind != "computer" && req.Window != "" {
		return cfg, errors.New("unexpected window selection")
	}
	switch req.Kind {
	case "preview":
		if !filepath.IsAbs(host.NativeDriver) || !filepath.IsAbs(host.Preview) || req.Port < 1 || req.Port > 65535 || req.Port == 80 || req.Profile != "" || req.Document != "" || req.ID != "" {
			return cfg, errors.New("choose an explicit local development port")
		}
		if runtime.GOOS == "windows" {
			return cfg, errors.New("local preview requires macOS or Linux")
		}
		cfg.Command = host.NativeDriver
		cfg.Args = []string{"serve", "browser-preview", "--node", host.Node, "--driver", host.Preview, "--origin", "http://127.0.0.1:" + strconv.Itoa(req.Port), "--control-dir", dir, "--open-home"}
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
	case "computer":
		if runtime.GOOS != "darwin" || !filepath.IsAbs(host.Computer) || !filepath.IsAbs(host.NativeDriver) ||
			!validWindowToken(req.Window) || req.Port != 0 || req.Profile != "" || req.Document != "" || req.ID != "" {
			return cfg, errors.New("choose a window in the macOS window picker")
		}
		cfg.Command = host.NativeDriver
		cfg.Args = []string{"serve", "native-use", "--helper", host.Computer, "--window", req.Window, "--control-dir", dir}
		cfg.Env = map[string]string{}
	case "textedit":
		if runtime.GOOS != "darwin" || !filepath.IsAbs(host.TextEdit) || !filepath.IsAbs(host.NativeDriver) ||
			!filepath.IsAbs(req.Document) || filepath.Clean(req.Document) != req.Document ||
			!strings.EqualFold(filepath.Ext(req.Document), ".txt") || strings.ContainsAny(req.Document, "\x00\r\n") ||
			req.Port != 0 || req.Profile != "" || req.ID != "" {
			return cfg, errors.New("select an approved plain TextEdit document on macOS")
		}
		cfg.Command = host.NativeDriver
		cfg.Args = []string{"serve", "native-use", "--helper", host.TextEdit, "--document", req.Document, "--control-dir", dir}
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

// The trusted picker identifies a process instance and a window within it.
func validWindowToken(token string) bool {
	parts := strings.Split(token, ":")
	if len(parts) != 3 {
		return false
	}
	for i, bits := range []int{31, 32, 63} {
		value, err := strconv.ParseUint(parts[i], 10, bits)
		if err != nil || value == 0 || strconv.FormatUint(value, 10) != parts[i] {
			return false
		}
	}
	return true
}

func (s *Server) handleDesktopCapability(w http.ResponseWriter, r *http.Request) {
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
	capability := r.PathValue("capability")
	slot, name := &owned.browserUse, chatBrowserServer
	switch capability {
	case "computer-use":
		slot, name = &owned.computerUse, chatComputerServer
	case "browser-use":
	case "":
		// Existing clients expect the TextEdit pilot in the old tool namespace.
		if owned.computerUse != nil && owned.computerUse.serverName == chatBrowserServer || req.Kind == "textedit" {
			slot = &owned.computerUse
		}
	default:
		writeError(w, 404, "unknown_capability", "unknown desktop capability")
		return
	}
	if r.Method == http.MethodPost {
		isBrowser := req.Kind == "chrome" || req.Kind == "preview"
		isNative := req.Kind == "computer" || req.Kind == "textedit"
		if capability == "browser-use" && !isBrowser || capability == "computer-use" && !isNative || capability == "" && !isBrowser && req.Kind != "textedit" {
			writeError(w, 400, "invalid_request", "unsupported target for this capability")
			return
		}
		// A connecting legacy pilot may have reserved the browser namespace
		// before the MCP manager publishes its client.
		if name == chatBrowserServer && ((slot != &owned.browserUse && owned.browserUse != nil) ||
			(slot != &owned.computerUse && owned.computerUse != nil && owned.computerUse.serverName == name)) {
			writeError(w, 409, "browser_busy", "disconnect the existing legacy connection first")
			return
		}
	}
	binding := *slot
	if r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, browserStatus(binding, manager))
		return
	}
	if r.Method == http.MethodPatch {
		if binding == nil || binding.gate == nil || req.ID != binding.ID || req.Epoch == nil || (req.Action != "pause" && req.Action != "resume") || req.Kind != "" || req.Port != 0 || req.Document != "" || req.Profile != "" || req.Window != "" {
			writeError(w, 409, "browser_changed", "refresh the current capability connection")
			return
		}
		current := browserStatus(binding, manager)
		if (req.Action == "pause" && current.State != "ready") || (req.Action == "resume" && current.State != "paused") {
			writeError(w, 409, "browser_changed", "capability control state changed")
			return
		}
		// The private Playwright hook identifies the Page object independently
		// of its URL, title, contents and current foreground window.
		var selected chromeHandoffTarget
		if binding.Kind == "chrome" && binding.Floating {
			selected = selectedChromePage(r.Context(), binding.Directory)
			if req.Action == "resume" && (selected.Page == "" || selected.Page != binding.handoffPage.Page) {
				writeError(w, 409, "chrome_target_changed", "restore the approved tab or reconnect Chrome")
				return
			}
		}
		if err := binding.gate.Transition(req.Action, *req.Epoch); err != nil {
			writeError(w, 409, "browser_changed", "capability control state changed")
			return
		}
		if req.Action == "pause" {
			binding.handoffPage = selected
		} else {
			binding.handoffPage = chromeHandoffTarget{}
		}
		writeJSON(w, http.StatusOK, browserStatus(binding, manager))
		return
	}
	if req.Action != "" || req.Epoch != nil {
		writeError(w, 400, "invalid_request", "unexpected control fields")
		return
	}
	if r.Method == http.MethodDelete {
		if binding == nil || req.ID != binding.ID || req.Kind != "" || req.Port != 0 || req.Profile != "" || req.Document != "" || req.Window != "" {
			writeError(w, 409, "browser_changed", "refresh the current browser")
			return
		}
		// Cancel a pending handshake before removing its exact client.
		binding.cancel()
		<-binding.done
		// Revocation is allowed even when a turn is using this browser.
		if _, err := manager.ServerStatus(binding.serverName); err == nil {
			if err := manager.DisconnectServer(binding.serverName); err != nil {
				writeError(w, 503, "browser_disconnect_failed", "could not confirm browser shutdown")
				return
			}
		}
		if err := binding.control.release(); err != nil {
			writeError(w, 503, "browser_disconnect_failed", err.Error())
			return
		}
		*slot = nil
		writeJSON(w, 200, chatBrowserBinding{State: "none"})
		return
	}
	if active || binding != nil {
		writeError(w, 409, "browser_busy", "finish the turn and disconnect this capability first")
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
	control, err := reserveControlDirectory(temporaryRoot)
	if err != nil {
		writeError(w, 503, "browser_setup", "private browser directory unavailable")
		return
	}
	dir := control.path
	defer func() {
		if *slot == nil {
			_ = control.release()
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
	if req.Kind == "chrome" {
		cfg.ToolGate = mcp.NewToolCallGate("browser_snapshot")
	}
	if req.Kind == "computer" {
		cfg.ToolGate = mcp.NewToolCallGate("observe")
	}
	cfg.Name = name
	if _, err := manager.ServerStatus(cfg.Name); err == nil {
		writeError(w, 409, "browser_collision", "a configured MCP server already owns this name")
		return
	}
	// Network setup and the extension consent screen may take time. Reserve the
	// slot before returning, so the operator can still see or cancel setup.
	ctx, cancel := context.WithTimeout(owned.rootCtx, 2*time.Minute)
	binding = &capabilityMount{
		chatBrowserBinding: chatBrowserBinding{
			ID: id, Kind: req.Kind, State: "connecting", Directory: dir,
			Floating: s.desktopBrowser.floating(req.Kind),
		},
		control: control, serverName: name, gate: cfg.ToolGate, cancel: cancel, done: make(chan struct{}),
	}
	if req.Kind == "preview" || req.Kind == "computer" || req.Kind == "textedit" {
		control.bindControlOwner(cfg.Env)
	}
	// Keep this closure attached to the immutable private directory. The stdio
	// transport invokes it only after an established peer's tree is closed; the
	// binding intentionally remains so status continues to report unavailable.
	cfg.OnClose = func() { _ = control.release() }
	*slot = binding
	owned.wg.Add(1)
	go func() {
		defer owned.wg.Done()
		// Publish success, failure or cancellation before waking a deferred claim.
		defer owned.signalRuntimeDrain()
		defer close(binding.done)
		defer cancel()
		defer func() {
			// Build/start failures and handshake cancellation have no established
			// runtime transport callback, so release the reserved directory here.
			if !binding.connected {
				_ = control.release()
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

// done publishes handshake results; the gate is bound to this exact attachment.
func browserStatus(binding *capabilityMount, manager *tools.MCPToolManager) chatBrowserBinding {
	if binding == nil {
		return chatBrowserBinding{State: "none"}
	}
	reply := binding.chatBrowserBinding
	select {
	case <-binding.done:
		if status, err := manager.ServerStatus(binding.serverName); !binding.connected || err != nil || status != mcp.StatusConnected {
			reply.State = "unavailable"
		} else if binding.gate != nil {
			state, epoch := binding.gate.Status()
			if binding.Kind == "chrome" && binding.Floating && state == mcp.ToolGatePaused && binding.handoffPage.Page == "" {
				state = "unavailable"
			} else if state == mcp.ToolGatePaused {
				reply.ResumeOrigin, reply.ResumePage = binding.handoffPage.Origin, binding.handoffPage.Path
			} else if state == mcp.ToolGateActive {
				state = "ready"
			}
			reply.State, reply.Session, reply.Epoch = state, reply.ID, &epoch
			if !binding.Floating {
				reply.Origin, reply.Page = binding.origin, binding.page
			}
		} else {
			reply.State = "active"
		}
	default:
	}
	if reply.State == "active" || reply.State == "ready" {
		reply.SupportedActions = desktopActions(binding.Kind, manager.ServerTools(binding.serverName))
	}
	return reply
}

// Project a stable subset of the mounted provider's inventory, never arbitrary
// tool labels, screenshot support, or an authorization to call the tools.
func desktopActions(kind string, toolsForTarget []*tools.MCPToolInfo) []string {
	var allowed []string
	switch kind {
	case "preview":
		allowed = []string{"observe", "click", "type", "select_text", "insert_text", "drag", "scroll"}
	case "computer":
		allowed = []string{"observe", "press", "type_text", "scroll", "press_key"}
	case "textedit":
		allowed = []string{"observe_document", "append_text"}
	default:
		return nil
	}
	var actions []string
	for _, name := range allowed {
		for _, tool := range toolsForTarget {
			if tool.ToolName == name {
				actions = append(actions, name)
				break
			}
		}
	}
	return actions
}

type chromeHandoffTarget struct {
	Page   string `json:"page"` // opaque identity used for the control decision
	Origin string `json:"origin"`
	Path   string `json:"path"`
}

// Only the Page identity admits a handback. The bounded location, when
// available, helps the operator find that tab after a rejected handback.
func selectedChromePage(ctx context.Context, directory string) chromeHandoffTarget {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	deadline, _ := ctx.Deadline()
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "unix", filepath.Join(directory, "browser-use.sock"))
	if err != nil {
		return chromeHandoffTarget{}
	}
	defer conn.Close()
	if err := conn.SetDeadline(deadline); err != nil {
		return chromeHandoffTarget{}
	}
	socket, ok := conn.(*net.UnixConn)
	if !ok {
		return chromeHandoffTarget{}
	}
	if _, err := io.WriteString(socket, `{"action":"current-page"}`); err != nil {
		return chromeHandoffTarget{}
	}
	if err := socket.CloseWrite(); err != nil {
		return chromeHandoffTarget{}
	}
	var reply chromeHandoffTarget
	if err := json.NewDecoder(io.LimitReader(socket, 4096)).Decode(&reply); err != nil {
		return chromeHandoffTarget{}
	}
	id, err := uuid.Parse(reply.Page)
	if err != nil {
		return chromeHandoffTarget{}
	}
	reply.Page = id.String()
	u, err := url.Parse(reply.Origin + reply.Path)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.Hostname() == "" ||
		u.Scheme+"://"+u.Host != reply.Origin || len(u.Host) > 255 || !strings.HasPrefix(reply.Path, "/") ||
		strings.HasPrefix(reply.Path, "//") || len(reply.Path) > 1024 || u.EscapedPath() != reply.Path {
		reply.Origin, reply.Path = "", ""
	}
	return reply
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
