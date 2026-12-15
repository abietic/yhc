package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/engine/config"
	"github.com/abietic/yhc/engine/containment"
	promptctx "github.com/abietic/yhc/engine/context"
	"github.com/abietic/yhc/engine/notify"
	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/engine/provider"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/internal/identity"
	"github.com/abietic/yhc/tools"
)

// runtimeFlags is the shared model/runtime configuration accepted by all
// supported command entrypoints, including the desktop app server.
type runtimeFlags struct {
	profile                *plugins.RuntimeProfile
	provider               string
	model                  string
	modelProfile           string
	apiKey                 string
	baseURL                string
	fallbackModel          string
	preflight              bool
	yolo                   bool
	permissionMode         string
	approvalReviewShadow   bool
	approvalReviewProvider string
	approvalReviewModel    string
	approvalReviewAPIKey   string
	approvalReviewBaseURL  string
	approvalReviewTimeout  time.Duration
	approvalReviewAudit    bool
	approvalReviewAuditDir string
	maxTurns               int
	maxTurnsSet            bool
	tools                  []string
	toolsSet               bool
	sandbox                string
	sandboxSet             bool
}

func bindRuntimeFlags(flags *pflag.FlagSet, values *runtimeFlags) {
	flags.StringVar(&values.provider, "provider", "", "Model provider (anthropic/claude, openai, google/gemini, deepseek, glm/zhipu/zai, kimi/moonshot, qwen, ark)")
	flags.StringVar(&values.model, "model", "", "Model name")
	flags.StringVar(&values.modelProfile, "model-profile", "", "Configured user model profile")
	flags.StringVar(&values.apiKey, "api-key", "", "API key")
	flags.StringVar(&values.baseURL, "base-url", "", "Model provider base URL")
	flags.StringVar(&values.fallbackModel, "fallback-model", "", "Fallback model used after bounded overload retries")
	flags.BoolVar(&values.preflight, "provider-preflight", false, "Check provider connectivity and credentials during startup")
	flags.BoolVarP(&values.yolo, "yolo", "y", false, "Bypass all permission checks")
	flags.StringVar(&values.permissionMode, "permission-mode", "", "Permission mode (default, plan, acceptEdits, bypassPermissions)")
	flags.BoolVar(&values.approvalReviewShadow, "permission-review-shadow", false, "Run the separate permission reviewer in non-authoritative shadow mode")
	flags.StringVar(&values.approvalReviewProvider, "permission-review-provider", "", "Explicit provider for the separate permission reviewer")
	flags.StringVar(&values.approvalReviewModel, "permission-review-model", "", "Explicit model for the separate permission reviewer")
	flags.StringVar(&values.approvalReviewAPIKey, "permission-review-api-key", "", "API key for the separate permission reviewer")
	flags.StringVar(&values.approvalReviewBaseURL, "permission-review-base-url", "", "Base URL for the separate permission reviewer")
	flags.DurationVar(&values.approvalReviewTimeout, "permission-review-timeout", 8*time.Second, "Absolute timeout for one permission shadow review")
	flags.BoolVar(&values.approvalReviewAudit, "permission-review-audit", false, "Retain bounded local redacted permission reviewer measurements")
	flags.StringVar(&values.approvalReviewAuditDir, "permission-review-audit-dir", "", "Override the local permission reviewer audit directory")
	flags.IntVar(&values.maxTurns, "max-turns", 0, "Max conversation turns (0 = unlimited)")
	flags.StringSliceVar(&values.tools, "tools", nil, "Available built-in tools: empty disables all, default enables all, or provide a comma-separated list")
	flags.StringVar(&values.sandbox, "sandbox", "", "Sandbox profile (workspace-write or danger-full-access)")
}

func (flags *runtimeFlags) captureExplicit(cmd *cobra.Command) {
	flags.profile = commandRuntimeProfile(cmd)
	flags.maxTurnsSet = cmd.Flags().Changed("max-turns")
	flags.toolsSet = cmd.Flags().Changed("tools")
	flags.sandboxSet = cmd.Flags().Changed("sandbox")
}

func resolveSandboxSelection(flags runtimeFlags, appConfig *config.Config) (config.SandboxSelection, error) {
	var sandboxConfig *config.SandboxConfig
	if appConfig != nil {
		sandboxConfig = appConfig.Sandbox
	}
	return config.ResolveSandbox(config.SandboxSelectionInput{Config: sandboxConfig, CLIProfile: flags.sandbox, CLIProfileSet: flags.sandboxSet})
}

func resolveEngineSandboxSelection(flags runtimeFlags, appConfig *config.Config) (*engine.SandboxSelection, error) {
	selection, err := resolveSandboxSelection(flags, appConfig)
	if err != nil {
		return nil, err
	}
	return engine.NewSandboxSelection(containment.Profile(selection.GuestProfile), containment.SelectionSource(selection.Source), selection.ExtraReadRoots)
}

type runtimeProfileKey struct{}

func commandRuntimeProfile(cmd *cobra.Command) *plugins.RuntimeProfile {
	if cmd.Context() == nil {
		return nil
	}
	profile, _ := cmd.Context().Value(runtimeProfileKey{}).(*plugins.RuntimeProfile)
	return profile
}

func envFlagEnabled(name identity.RuntimeEnvName) bool { return identity.EnvTruthy(name.Pair()) }

func resolveProviderInput(appConfig *config.Config, flags runtimeFlags) provider.ResolveInput {
	input := provider.ResolveInput{Explicit: provider.Config{Provider: provider.Provider(flags.provider), Model: flags.model, APIKey: flags.apiKey, BaseURL: flags.baseURL}}
	if appConfig != nil {
		input.Configured = provider.Config{Provider: provider.Provider(appConfig.Provider), Model: appConfig.Model, BaseURL: appConfig.APIBaseURL, ModelAliases: appConfig.ModelAliases}
	}
	return input
}

func resolveFallbackModel(appConfig *config.Config, flags runtimeFlags) string {
	if value := strings.TrimSpace(flags.fallbackModel); value != "" {
		return value
	}
	if value := strings.TrimSpace(os.Getenv("PROV_FALLBACK_MODEL")); value != "" {
		return value
	}
	if appConfig != nil {
		return strings.TrimSpace(appConfig.FallbackModel)
	}
	return ""
}

func explicitLegacyRuntimeFields(flags runtimeFlags) []string {
	fields := make([]string, 0, 5)
	if strings.TrimSpace(flags.provider) != "" {
		fields = append(fields, "--provider")
	}
	if strings.TrimSpace(flags.model) != "" {
		fields = append(fields, "--model")
	}
	if strings.TrimSpace(flags.apiKey) != "" {
		fields = append(fields, "--api-key")
	}
	if strings.TrimSpace(flags.baseURL) != "" {
		fields = append(fields, "--base-url")
	}
	if strings.TrimSpace(flags.fallbackModel) != "" {
		fields = append(fields, "--fallback-model")
	}
	return fields
}

func resolvePermissionMode(appConfig *config.Config, flags runtimeFlags) permission.Mode {
	if flags.yolo {
		return permission.ModeBypassPermissions
	}
	if flags.permissionMode != "" {
		return permission.Mode(flags.permissionMode)
	}
	if appConfig != nil && appConfig.PermissionMode != "" {
		return permission.Mode(appConfig.PermissionMode)
	}
	return permission.ModeDefault
}

func resolveMaxTurns(appConfig *config.Config, flags runtimeFlags) int {
	if flags.maxTurns != 0 || flags.maxTurnsSet {
		return flags.maxTurns
	}
	if value := os.Getenv("CLAUDE_MAX_TURNS"); value != "" {
		maxTurns, err := strconv.Atoi(value)
		if err != nil {
			return -1
		}
		return maxTurns
	}
	if appConfig != nil {
		return appConfig.MaxTurns
	}
	return 0
}

func resolveApprovalReviewer(ctx context.Context, flags runtimeFlags, stderr io.Writer) (*provider.ApprovalReviewerRuntime, error) {
	if !flags.approvalReviewShadow {
		return nil, nil
	}
	if strings.TrimSpace(flags.approvalReviewProvider) == "" || strings.TrimSpace(flags.approvalReviewModel) == "" {
		return nil, fmt.Errorf("permission review shadow requires explicit --permission-review-provider and --permission-review-model")
	}
	if flags.approvalReviewTimeout <= 0 {
		return nil, fmt.Errorf("permission review timeout must be positive")
	}
	runtime, err := provider.NewApprovalReviewer(ctx, provider.ApprovalReviewerOptions{Provider: provider.Provider(flags.approvalReviewProvider), Model: flags.approvalReviewModel, APIKey: flags.approvalReviewAPIKey, BaseURL: flags.approvalReviewBaseURL, Timeout: flags.approvalReviewTimeout})
	if err != nil {
		return nil, fmt.Errorf("initialize separate permission reviewer: %s", redactSensitiveText(err.Error(), flags.approvalReviewAPIKey))
	}
	if stderr != nil {
		fmt.Fprintf(stderr, "Permission reviewer shadow enabled (non-authoritative): provider=%s model=%s data_boundary=%s timeout=%s\n", runtime.Route.Provider, runtime.Route.Model, runtime.Route.DataBoundary, flags.approvalReviewTimeout)
	}
	return runtime, nil
}

func resolveApprovalReviewAudit(flags runtimeFlags, stderr io.Writer) (*permission.ReviewAuditStore, error) {
	if !flags.approvalReviewAudit {
		if strings.TrimSpace(flags.approvalReviewAuditDir) != "" {
			return nil, fmt.Errorf("--permission-review-audit-dir requires --permission-review-audit")
		}
		return nil, nil
	}
	if !flags.approvalReviewShadow {
		return nil, fmt.Errorf("--permission-review-audit requires --permission-review-shadow")
	}
	store, err := permission.NewReviewAuditStore(permission.ReviewAuditStoreOptions{Dir: flags.approvalReviewAuditDir})
	if err != nil {
		return nil, fmt.Errorf("initialize permission review audit store: local store unavailable")
	}
	if stderr != nil {
		fmt.Fprintln(stderr, "Permission reviewer audit enabled (local redacted size-window; non-authoritative)")
	}
	return store, nil
}

func buildEngineConfig(ctx context.Context, flags runtimeFlags, stderr io.Writer) (engine.QueryEngineConfig, provider.ResolvedConfig, *config.Config, error) {
	return buildEngineConfigForCWD(ctx, flags, mustCwd(), stderr)
}

func buildEngineConfigForCWD(ctx context.Context, flags runtimeFlags, cwd string, stderr io.Writer) (engine.QueryEngineConfig, provider.ResolvedConfig, *config.Config, error) {
	if strings.TrimSpace(cwd) == "" {
		return engine.QueryEngineConfig{}, provider.ResolvedConfig{}, nil, errors.New("engine CWD is required")
	}
	if stderr == nil {
		stderr = io.Discard
	}
	if err := flags.profile.ValidateInstalledMCP(cwd); err != nil {
		return engine.QueryEngineConfig{}, provider.ResolvedConfig{}, nil, err
	}
	configSources, err := config.LoadConfigSources(cwd)
	if err != nil {
		return engine.QueryEngineConfig{}, provider.ResolvedConfig{}, nil, fmt.Errorf("load config: %w", err)
	}
	appConfig := configSources.Effective
	sandboxSelection, err := resolveEngineSandboxSelection(flags, appConfig)
	if err != nil {
		return engine.QueryEngineConfig{}, provider.ResolvedConfig{}, appConfig, err
	}
	for _, diagnostic := range configSources.SandboxDiagnostics {
		fmt.Fprintf(stderr, "Warning [%s]: %s", diagnostic.Code, diagnostic.Message)
		if len(diagnostic.Keys) > 0 {
			fmt.Fprintf(stderr, " (keys: %s)", strings.Join(diagnostic.Keys, ", "))
		}
		fmt.Fprintln(stderr)
	}
	maxTurns := resolveMaxTurns(appConfig, flags)
	if maxTurns < 0 {
		return engine.QueryEngineConfig{}, provider.ResolvedConfig{}, appConfig, fmt.Errorf("max turns must be zero (unlimited) or positive")
	}
	fallbackModel := resolveFallbackModel(appConfig, flags)
	factories := flags.profile.Factories()
	runtime, err := factories.NewModelRuntime(ctx, provider.ConfiguredRuntimeOptions{Sources: configSources, ExplicitModelProfile: flags.modelProfile, ExplicitLegacyFields: explicitLegacyRuntimeFields(flags), LegacyFallbackModel: fallbackModel, Resolution: resolveProviderInput(appConfig, flags), Preflight: flags.preflight || envFlagEnabled(identity.RuntimeEnvProviderPreflight)})
	if err != nil {
		safeErr := redactSensitiveText(err.Error(), flags.apiKey)
		fmt.Fprintf(stderr, "Model init error: %s\n", safeErr)
		fmt.Fprintln(stderr, "\nSupported providers: anthropic/claude, openai, google/gemini, deepseek, glm/zhipu/zai, kimi/moonshot, qwen, ark")
		fmt.Fprintln(stderr, "Set provider-specific variables or PROV, PROV_API_KEY, PROV_MODEL; flags have highest priority")
		return engine.QueryEngineConfig{}, provider.ResolvedConfig{}, appConfig, errors.New(safeErr)
	}
	provCfg := runtime.Main
	chatModel := runtime.ChatModel
	for _, diagnostic := range runtime.PortfolioDiagnostics() {
		fmt.Fprintf(stderr, "Warning [%s]: %s", diagnostic.Code, diagnostic.Message)
		if len(diagnostic.Keys) > 0 {
			fmt.Fprintf(stderr, " (keys: %s)", strings.Join(diagnostic.Keys, ", "))
		}
		if diagnostic.Path != "" {
			fmt.Fprintf(stderr, " (path: %q)", diagnostic.Path)
		}
		fmt.Fprintln(stderr)
	}
	if runtime.UsesNamedPortfolio() {
		inventory := runtime.InventorySnapshot()
		for _, entry := range inventory.Entries {
			if !strings.EqualFold(entry.Selector, inventory.Default) {
				continue
			}
			fmt.Fprintf(stderr, "Selected model profile %s (%s:%s)\n", entry.Selector, entry.Provider, entry.APIModel)
			break
		}
	}
	if fallbackModel != "" && !runtime.UsesNamedPortfolio() {
		fallbackConfig, prepareErr := runtime.PrepareModel(ctx, fallbackModel)
		if prepareErr != nil {
			return engine.QueryEngineConfig{}, provCfg, appConfig, fmt.Errorf("fallback model %q: %w", fallbackModel, prepareErr)
		}
		if fallbackConfig.Provider == provCfg.Provider && fallbackConfig.Model == provCfg.Model {
			return engine.QueryEngineConfig{}, provCfg, appConfig, fmt.Errorf("fallback model cannot resolve to the same provider and model as the main model")
		}
	}
	approvalReviewer, err := resolveApprovalReviewer(ctx, flags, stderr)
	if err != nil {
		return engine.QueryEngineConfig{}, provCfg, appConfig, err
	}
	approvalReviewAudit, err := resolveApprovalReviewAudit(flags, stderr)
	if err != nil {
		return engine.QueryEngineConfig{}, provCfg, appConfig, err
	}
	reg, err := flags.profile.NewToolRegistry()
	if err != nil {
		return engine.QueryEngineConfig{}, provCfg, appConfig, err
	}
	var toolSelection *tools.ToolSelection
	if flags.toolsSet {
		parsed := tools.ParseToolSelection(flags.tools)
		toolSelection = &parsed
	}
	permMode := resolvePermissionMode(appConfig, flags)
	systemPrompt := promptctx.BaseIdentityPrompt
	if appConfig.CustomSystemPrompt != "" {
		systemPrompt = appConfig.CustomSystemPrompt
	}
	hookExec := factories.NewHooks()
	notifyMgr := notify.NewNotificationManager()
	notifyMgr.AddHandler(&notify.TerminalBellHandler{})
	notifyMgr.AddHandler(&notify.OSNotifyHandler{})
	catalogPath, legacyCatalogPath := session.DefaultCatalogPaths()
	engineCfg := engine.QueryEngineConfig{RuntimeProfile: flags.profile, CWD: cwd, CustomSystemPrompt: systemPrompt, MaxTurns: maxTurns, ChatModel: chatModel, ToolRegistry: reg, ToolSelection: toolSelection, SimpleTools: envFlagEnabled(identity.RuntimeEnvSimple), MemoryProjectRoot: cwd, EnablePersistentMemory: !envFlagEnabled(identity.RuntimeEnvSimple), Model: provCfg.Model, FallbackModel: fallbackModel, ModelResolver: runtime, PromptCapabilityResolver: engine.DefaultPromptCapabilityResolver(), PermissionMode: permMode, SandboxSelection: sandboxSelection, HookExecutor: hookExec, NotifyManager: notifyMgr, WebFetchModel: chatModel, SessionCatalogPath: catalogPath, LegacySessionCatalogPath: legacyCatalogPath, GoalCapability: goalCapabilityConfig(appConfig)}
	if approvalReviewer != nil {
		engineCfg.ApprovalReviewShadow = true
		engineCfg.ApprovalReviewer = approvalReviewer.Reviewer
		engineCfg.ApprovalReviewerRoute = approvalReviewer.Route
		engineCfg.ApprovalReviewTimeout = flags.approvalReviewTimeout
	}
	if approvalReviewAudit != nil {
		engineCfg.ApprovalReviewAudit = approvalReviewAudit
	}
	return engineCfg, provCfg, appConfig, nil
}

func goalCapabilityConfig(appConfig *config.Config) *engine.GoalCapabilityConfig {
	capability := &engine.GoalCapabilityConfig{Enabled: true}
	if appConfig == nil || appConfig.Goal == nil {
		return capability
	}
	if appConfig.Goal.Enabled != nil {
		capability.Enabled = *appConfig.Goal.Enabled
	}
	if appConfig.Goal.DefaultTokenBudget != nil {
		budget := *appConfig.Goal.DefaultTokenBudget
		capability.DefaultTokenBudget = &budget
	}
	return capability
}

func mustCwd() string {
	d, err := os.Getwd()
	if err != nil {
		return "/tmp"
	}
	return d
}

// Execute runs the root command.
func Execute() error {
	return ExecuteContext(context.Background())
}

// ExecuteContext constructs a fresh command tree and runs it with ctx.
func ExecuteContext(ctx context.Context) error {
	return newRootCommand().ExecuteContext(ctx)
}

// ExecuteWithProfile runs the normal CLI with a host's compiled-in modules.
func ExecuteWithProfile(ctx context.Context, profile *plugins.RuntimeProfile) error {
	return ExecuteContext(context.WithValue(ctx, runtimeProfileKey{}, profile))
}
