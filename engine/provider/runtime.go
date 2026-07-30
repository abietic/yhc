package provider

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	engineconfig "github.com/abietic/yhc/engine/config"
)

type (
	modelFactory   func(context.Context, Config) (model.BaseChatModel, error)
	preflightCheck func(context.Context, ResolvedConfig, time.Duration) error
)

// RuntimeOptions configures provider resolution, lazy provider routing, and an
// optional connectivity/authentication preflight.
type RuntimeOptions struct {
	Resolution       ResolveInput
	Preflight        bool
	PreflightTimeout time.Duration

	factory   modelFactory
	preflight preflightCheck
}

// Runtime owns the provider-aware chat model and its resolved main config.
// The router lazily initializes additional providers when a fallback or TUI
// model switch selects a model owned by another provider.
type Runtime struct {
	ChatModel model.BaseChatModel
	Main      ResolvedConfig
	routes    *routeRegistry
	portfolio *engineconfig.PortfolioSnapshot
	inventory RuntimeInventorySnapshot
}

// NewRuntime resolves and initializes the main provider route.
func NewRuntime(ctx context.Context, opts RuntimeOptions) (*Runtime, error) {
	mainConfig, err := ResolveConfig(opts.Resolution)
	if err != nil {
		return nil, err
	}
	factory := opts.factory
	if factory == nil {
		factory = newBaseChatModel
	}
	check := opts.preflight
	if check == nil {
		check = defaultPreflightCheck
	}
	routes := &routeRegistry{
		resolution: opts.Resolution,
		main:       mainConfig,
		preflight:  opts.Preflight,
		timeout:    opts.PreflightTimeout,
		factory:    factory,
		check:      check,
		models:     make(map[RouteIdentity]model.BaseChatModel),
	}
	if _, _, err := routes.route(ctx, mainConfig.Config.Model); err != nil {
		return nil, err
	}
	portfolio, err := compileLegacyPortfolio(opts.Resolution, "")
	if err != nil {
		return nil, err
	}
	inventory, err := newRuntimeInventory(portfolio, nil)
	if err != nil {
		return nil, err
	}
	router := &routingChatModel{routes: routes}
	return &Runtime{ChatModel: router, Main: mainConfig, routes: routes, inventory: inventory}, nil
}

// ResolveModel resolves a model spec using the runtime's provider policy
// without creating a network client.
func (r *Runtime) ResolveModel(modelSpec string) (ResolvedConfig, error) {
	if r == nil || r.routes == nil {
		return ResolvedConfig{}, fmt.Errorf("provider runtime is not initialized")
	}
	return r.routes.resolveModel(modelSpec)
}

// PrepareModel resolves and initializes a model route. It is used to fail fast
// for configured fallbacks while ordinary TUI model switches remain lazy.
func (r *Runtime) PrepareModel(ctx context.Context, modelSpec string) (ResolvedConfig, error) {
	if r == nil || r.routes == nil {
		return ResolvedConfig{}, fmt.Errorf("provider runtime is not initialized")
	}
	config, _, err := r.routes.route(ctx, modelSpec)
	return config, err
}

// PortfolioDiagnostics returns detached non-secret compiler/runtime
// diagnostics without constructing any unused route.
func (r *Runtime) PortfolioDiagnostics() []engineconfig.PortfolioDiagnostic {
	if r == nil || r.portfolio == nil {
		return nil
	}
	result := make([]engineconfig.PortfolioDiagnostic, len(r.portfolio.Diagnostics))
	for index, diagnostic := range r.portfolio.Diagnostics {
		diagnostic.Keys = append([]string(nil), diagnostic.Keys...)
		result[index] = diagnostic
	}
	return result
}

// UsesNamedPortfolio reports whether startup selected a user-owned named
// profile rather than the legacy compatibility compiler.
func (r *Runtime) UsesNamedPortfolio() bool {
	return r != nil &&
		r.portfolio != nil &&
		!strings.HasPrefix(string(r.portfolio.Default), "legacy.")
}

type routeRegistry struct {
	mu              sync.Mutex
	resolution      ResolveInput
	main            ResolvedConfig
	preflight       bool
	timeout         time.Duration
	factory         modelFactory
	check           preflightCheck
	models          map[RouteIdentity]model.BaseChatModel
	portfolio       *engineconfig.PortfolioSnapshot
	getenv          func(string) string
	namedCredential NamedCredentialLookup
	accountRoutes   map[engineconfig.AccountID]RouteIdentity
}

func (r *routeRegistry) route(ctx context.Context, modelSpec string) (ResolvedConfig, model.BaseChatModel, error) {
	if legacySelector, legacy := splitLegacySelector(modelSpec); legacy {
		return r.routeLegacySelector(ctx, legacySelector)
	}
	if r.portfolio != nil {
		return r.routePortfolioSelector(ctx, modelSpec)
	}
	config, err := r.resolveModel(modelSpec)
	if err != nil {
		return ResolvedConfig{}, nil, err
	}
	identity, err := legacyRouteIdentity(config)
	if err != nil {
		return ResolvedConfig{}, nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if existing := r.models[identity]; existing != nil {
		return config, existing, nil
	}
	if r.preflight {
		if err := r.check(ctx, config, r.timeout); err != nil {
			return ResolvedConfig{}, nil, redactRouteError(err, config.APIKey)
		}
	}
	chatModel, err := r.factory(ctx, config.Config)
	if err != nil {
		return ResolvedConfig{}, nil, fmt.Errorf(
			"initialize %s model %q: %w",
			config.Provider,
			config.Model,
			redactRouteError(err, config.APIKey),
		)
	}
	r.models[identity] = chatModel
	return config, chatModel, nil
}

func redactRouteError(err error, secrets ...string) error {
	if err == nil {
		return nil
	}
	message := err.Error()
	for _, secret := range secrets {
		if secret == "" {
			continue
		}
		message = strings.ReplaceAll(message, secret, "[REDACTED]")
		digest := fmt.Sprintf("%x", sha256.Sum256([]byte(secret)))
		message = strings.ReplaceAll(message, digest, "[REDACTED]")
	}
	return errors.New(message)
}

func (r *routeRegistry) resolveModel(modelSpec string) (ResolvedConfig, error) {
	if legacySelector, legacy := splitLegacySelector(modelSpec); legacy {
		return r.resolveLegacySelector(legacySelector)
	}
	if r.portfolio != nil {
		return r.resolvePortfolioSelector(modelSpec)
	}
	trimmed := strings.TrimSpace(modelSpec)
	if trimmed == "" || trimmed == r.main.Config.Model {
		return r.main, nil
	}
	resolvedTarget := resolveAlias(trimmed, r.main.Config.ModelAliases)
	targetProvider, resolvedTarget, err := splitProviderModel(resolvedTarget)
	if err != nil {
		return ResolvedConfig{}, err
	}
	if targetProvider == "" {
		targetProvider = providerFromModel(resolvedTarget)
	}
	if targetProvider == "" || targetProvider == r.main.Config.Provider {
		input := r.resolution
		input.Explicit = Config{
			Provider:     r.main.Config.Provider,
			Model:        trimmed,
			APIKey:       r.main.Config.APIKey,
			BaseURL:      r.main.Config.BaseURL,
			MaxTokens:    r.main.Config.MaxTokens,
			ModelAliases: r.main.Config.ModelAliases,
		}
		return ResolveConfig(input)
	}

	input := r.resolution
	input.Explicit = Config{Model: trimmed, ModelAliases: r.main.Config.ModelAliases}
	input.Configured = Config{ModelAliases: r.main.Config.ModelAliases}
	input.Getenv = withoutGenericProviderEnv(input.Getenv)
	return ResolveConfig(input)
}

func withoutGenericProviderEnv(getenv func(string) string) func(string) string {
	if getenv == nil {
		getenv = os.Getenv
	}
	return func(name string) string {
		switch name {
		case "PROV", "PROV_MODEL", "PROV_API_KEY", "PROV_BASE_URL":
			return ""
		default:
			return getenv(name)
		}
	}
}

type routingChatModel struct {
	routes *routeRegistry
	tools  []*schema.ToolInfo
}

func (r *routingChatModel) WithTools(tools []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	clone := *r
	clone.tools = append([]*schema.ToolInfo(nil), tools...)
	return &clone, nil
}

func (r *routingChatModel) Generate(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	chatModel, routedOpts, err := r.prepareRoute(ctx, opts)
	if err != nil {
		return nil, err
	}
	if len(r.tools) > 0 {
		if toolModel, ok := chatModel.(model.ToolCallingChatModel); ok {
			chatModel, err = toolModel.WithTools(r.tools)
			if err != nil {
				return nil, fmt.Errorf("bind routed tools: %w", err)
			}
		}
	}
	return chatModel.Generate(ctx, input, routedOpts...)
}

func (r *routingChatModel) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	chatModel, routedOpts, err := r.prepareRoute(ctx, opts)
	if err != nil {
		return nil, err
	}
	if len(r.tools) > 0 {
		if toolModel, ok := chatModel.(model.ToolCallingChatModel); ok {
			chatModel, err = toolModel.WithTools(r.tools)
			if err != nil {
				return nil, fmt.Errorf("bind routed tools: %w", err)
			}
		}
	}
	return chatModel.Stream(ctx, input, routedOpts...)
}

func (r *routingChatModel) prepareRoute(ctx context.Context, opts []model.Option) (model.BaseChatModel, []model.Option, error) {
	common := model.GetCommonOptions(nil, opts...)
	modelSpec := r.routes.main.Config.Model
	if common.Model != nil && strings.TrimSpace(*common.Model) != "" {
		modelSpec = *common.Model
	}
	config, chatModel, err := r.routes.route(ctx, modelSpec)
	if err != nil {
		return nil, nil, err
	}
	return chatModel, replaceModelOption(opts, config.Config.Model), nil
}

func replaceModelOption(opts []model.Option, modelName string) []model.Option {
	result := make([]model.Option, 0, len(opts)+1)
	for _, opt := range opts {
		if model.GetCommonOptions(nil, opt).Model != nil {
			continue
		}
		result = append(result, opt)
	}
	return append(result, model.WithModel(modelName))
}

func newBaseChatModel(ctx context.Context, config Config) (model.BaseChatModel, error) {
	agenticModel, err := newAgenticModel(ctx, config)
	if err != nil {
		return nil, err
	}
	return wrapAgenticModel(agenticModel), nil
}

func defaultPreflightCheck(ctx context.Context, config ResolvedConfig, timeout time.Duration) error {
	result := engineconfig.CheckConnectivity(providerID(config.Config.Provider), config.Config.APIKey, &engineconfig.ConnectivityCheckOptions{
		Context: ctx,
		Timeout: timeout,
		BaseURL: config.Config.BaseURL,
	})
	if result.IsOK() {
		return nil
	}
	return fmt.Errorf("provider preflight failed for %s (%s): %s", config.Config.Provider, result.Status, result.Message)
}
