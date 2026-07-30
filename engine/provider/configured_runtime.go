package provider

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/cloudwego/eino/components/model"
	engineauth "github.com/abietic/yhc/engine/auth"
	engineconfig "github.com/abietic/yhc/engine/config"
	enginemodel "github.com/abietic/yhc/engine/model"
)

// NamedCredentialLookup resolves one opaque user-owned credential reference.
// Implementations must not retain or include the returned value in errors.
type NamedCredentialLookup func(name string) (string, error)

// ConfiguredRuntimeOptions joins the source-aware portfolio compiler and the
// existing provider runtime at one CLI/ACP composition boundary.
type ConfiguredRuntimeOptions struct {
	Sources               *engineconfig.ConfigSources
	ExplicitModelProfile  string
	ExplicitLegacyFields  []string
	LegacyFallbackModel   string
	Resolution            ResolveInput
	Preflight             bool
	PreflightTimeout      time.Duration
	NamedCredentialLookup NamedCredentialLookup

	factory   modelFactory
	preflight preflightCheck
}

// NewConfiguredRuntime compiles named or legacy inputs into one canonical,
// non-secret portfolio before constructing the selected route.
func NewConfiguredRuntime(ctx context.Context, options ConfiguredRuntimeOptions) (*Runtime, error) {
	snapshot, err := engineconfig.CompilePortfolio(engineconfig.PortfolioCompileInput{
		Sources:                  options.Sources,
		ExplicitModelProfile:     options.ExplicitModelProfile,
		ExplicitLegacyFields:     options.ExplicitLegacyFields,
		LegacyFallbackConfigured: strings.TrimSpace(options.LegacyFallbackModel) != "",
		Getenv:                   options.Resolution.Getenv,
		LegacyCompiler: func() (*engineconfig.PortfolioSnapshot, error) {
			return compileLegacyPortfolio(options.Resolution, options.LegacyFallbackModel)
		},
	})
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(string(snapshot.Default), "legacy.") {
		runtime, runtimeErr := NewRuntime(ctx, RuntimeOptions{
			Resolution:       options.Resolution,
			Preflight:        options.Preflight,
			PreflightTimeout: options.PreflightTimeout,
			factory:          options.factory,
			preflight:        options.preflight,
		})
		if runtimeErr != nil {
			return nil, runtimeErr
		}
		runtime.portfolio = snapshot
		return runtime, nil
	}
	return newNamedPortfolioRuntime(ctx, snapshot, options)
}

func newNamedPortfolioRuntime(
	ctx context.Context,
	snapshot *engineconfig.PortfolioSnapshot,
	options ConfiguredRuntimeOptions,
) (*Runtime, error) {
	factory := options.factory
	if factory == nil {
		factory = newBaseChatModel
	}
	check := options.preflight
	if check == nil {
		check = defaultPreflightCheck
	}
	getenv := options.Resolution.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	credentialLookup := options.NamedCredentialLookup
	if credentialLookup == nil {
		credentialLookup = engineauth.ResolveNamedCredential
	}
	routes := &routeRegistry{
		resolution:      sanitizedResolutionInput(options.Resolution),
		preflight:       options.Preflight,
		timeout:         options.PreflightTimeout,
		factory:         factory,
		check:           check,
		models:          make(map[RouteIdentity]model.BaseChatModel),
		portfolio:       snapshot,
		getenv:          getenv,
		namedCredential: credentialLookup,
		accountRoutes:   make(map[engineconfig.AccountID]RouteIdentity),
	}
	main, _, err := routes.routeNamedProfile(ctx, string(snapshot.Default), false)
	if err != nil {
		return nil, err
	}
	routes.main = main
	router := &routingChatModel{routes: routes}
	return &Runtime{
		ChatModel: router,
		Main:      main,
		routes:    routes,
		portfolio: snapshot,
	}, nil
}

func (r *routeRegistry) routeNamedProfile(
	ctx context.Context,
	modelSpec string,
	allowUnselected bool,
) (ResolvedConfig, model.BaseChatModel, error) {
	config, profile, account, err := r.namedRouteDescriptor(modelSpec, allowUnselected)
	if err != nil {
		return ResolvedConfig{}, nil, err
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if identity, ok := r.accountRoutes[account.ID]; ok {
		if existing := r.models[identity]; existing != nil {
			return config, existing, nil
		}
	}

	identity, secret, source, err := r.resolveNamedRoute(account, config)
	if err != nil {
		return ResolvedConfig{}, nil, fmt.Errorf("initialize model profile %q: %w", profile.ID, err)
	}
	config.Sources.APIKey = source
	if existing := r.models[identity]; existing != nil {
		r.accountRoutes[account.ID] = identity
		return config, existing, nil
	}

	configWithSecret := config
	configWithSecret.APIKey = secret
	if r.preflight {
		if err := r.check(ctx, configWithSecret, r.timeout); err != nil {
			return ResolvedConfig{}, nil, redactRouteError(err, secret)
		}
	}
	chatModel, err := r.factory(ctx, configWithSecret.Config)
	if err != nil {
		return ResolvedConfig{}, nil, fmt.Errorf(
			"initialize %s model %q: %w",
			config.Provider,
			config.Model,
			redactRouteError(err, secret),
		)
	}
	r.models[identity] = chatModel
	r.accountRoutes[account.ID] = identity
	return config, chatModel, nil
}

func (r *routeRegistry) resolveNamedRoute(
	account engineconfig.ResolvedAccount,
	config ResolvedConfig,
) (RouteIdentity, string, string, error) {
	identityInput := RouteIdentityInput{
		Provider:      config.Provider,
		Endpoint:      account.Endpoint,
		AuthKind:      account.AuthKind,
		AuthReference: account.AuthReference,
		AdapterDigest: account.AdapterDigest,
	}
	switch account.AuthKind {
	case "env":
		identity, err := NewRouteIdentity(identityInput)
		if err != nil {
			return RouteIdentity{}, "", "", err
		}
		if existing := r.models[identity]; existing != nil {
			return identity, "", "portfolio:env:" + account.AuthReference, nil
		}
		secret := r.getenv(account.AuthReference)
		if strings.TrimSpace(secret) == "" {
			return RouteIdentity{}, "", "", fmt.Errorf("environment credential %q is not configured", account.AuthReference)
		}
		return identity, secret, "portfolio:env:" + account.AuthReference, nil
	case "credential":
		identity, err := NewRouteIdentity(identityInput)
		if err != nil {
			return RouteIdentity{}, "", "", err
		}
		if existing := r.models[identity]; existing != nil {
			return identity, "", "portfolio:credential:" + account.AuthReference, nil
		}
		secret, err := r.namedCredential(account.AuthReference)
		if err != nil {
			return RouteIdentity{}, "", "", err
		}
		if strings.TrimSpace(secret) == "" {
			return RouteIdentity{}, "", "", fmt.Errorf("named credential %q is empty", account.AuthReference)
		}
		return identity, secret, "portfolio:credential:" + account.AuthReference, nil
	case "provider_default":
		resolved, err := ResolveConfig(ResolveInput{
			Explicit: Config{
				Provider: config.Provider,
				Model:    config.Model,
				BaseURL:  account.Endpoint,
			},
			Getenv:           withoutGenericProviderEnv(r.getenv),
			CredentialLookup: r.resolution.CredentialLookup,
		})
		if err != nil {
			return RouteIdentity{}, "", "", err
		}
		authKind, authReference := legacyAuthIdentity(resolved)
		identityInput.AuthKind = authKind
		identityInput.AuthReference = authReference
		identity, err := NewRouteIdentity(identityInput)
		if err != nil {
			return RouteIdentity{}, "", "", err
		}
		return identity, resolved.APIKey, "portfolio:provider_default:" + resolved.Sources.APIKey, nil
	default:
		return RouteIdentity{}, "", "", fmt.Errorf("unsupported portfolio auth kind %q", account.AuthKind)
	}
}

func (r *routeRegistry) namedRouteDescriptor(
	modelSpec string,
	allowUnselected bool,
) (ResolvedConfig, engineconfig.ResolvedProfile, engineconfig.ResolvedAccount, error) {
	profile, err := r.selectedNamedProfile(modelSpec, allowUnselected)
	if err != nil {
		return ResolvedConfig{}, engineconfig.ResolvedProfile{}, engineconfig.ResolvedAccount{}, err
	}
	account, ok := r.portfolio.Accounts[profile.Account]
	if !ok {
		return ResolvedConfig{}, engineconfig.ResolvedProfile{}, engineconfig.ResolvedAccount{},
			fmt.Errorf("model profile %q references unavailable account %q", profile.ID, profile.Account)
	}
	provider, err := NormalizeProvider(Provider(account.Provider))
	if err != nil {
		return ResolvedConfig{}, engineconfig.ResolvedProfile{}, engineconfig.ResolvedAccount{}, err
	}
	return ResolvedConfig{
		Config: Config{
			Provider: provider,
			Model:    profile.APIModel,
			BaseURL:  account.Endpoint,
		},
		Sources: ResolutionSources{
			Provider: "portfolio:account:" + string(account.ID),
			Model:    "portfolio:profile:" + string(profile.ID),
			APIKey:   "portfolio:" + account.AuthKind,
			BaseURL:  "portfolio:account:" + string(account.ID),
		},
		CredentialConfigured: true,
	}, profile, account, nil
}

func (r *routeRegistry) resolveNamedProfile(modelSpec string, allowUnselected bool) (ResolvedConfig, error) {
	config, _, _, err := r.namedRouteDescriptor(modelSpec, allowUnselected)
	return config, err
}

func (r *routeRegistry) selectedNamedProfile(
	modelSpec string,
	allowUnselected bool,
) (engineconfig.ResolvedProfile, error) {
	selected, ok := r.portfolio.Profiles[r.portfolio.Default]
	if !ok {
		return engineconfig.ResolvedProfile{}, fmt.Errorf("selected model profile %q is unavailable", r.portfolio.Default)
	}
	trimmed := strings.TrimSpace(modelSpec)
	if trimmed == "" || trimmed == string(selected.ID) || trimmed == selected.APIModel {
		return selected, nil
	}
	if allowUnselected {
		profileID := engineconfig.ProfileID(strings.ToLower(trimmed))
		if profile, exists := r.portfolio.Profiles[profileID]; exists {
			return profile, nil
		}
	}
	return engineconfig.ResolvedProfile{}, fmt.Errorf(
		"model %q is not the configured startup profile %q; manual profile switching is not enabled",
		trimmed,
		selected.ID,
	)
}

func compileLegacyPortfolio(
	resolution ResolveInput,
	fallbackModel string,
) (*engineconfig.PortfolioSnapshot, error) {
	main, err := ResolveConfig(resolution)
	if err != nil {
		return nil, err
	}
	mainIdentity, err := legacyRouteIdentity(main)
	if err != nil {
		return nil, err
	}
	mainAccountID := engineconfig.AccountID("legacy.main.account")
	mainProfileID := engineconfig.ProfileID("legacy.main")
	mainMetadata, err := enginemodel.ResolvePortfolioMetadata(main.Model, enginemodel.MetadataOverrides{})
	if err != nil {
		return nil, err
	}
	snapshot := &engineconfig.PortfolioSnapshot{
		Default: mainProfileID,
		Accounts: map[engineconfig.AccountID]engineconfig.ResolvedAccount{
			mainAccountID: legacyResolvedAccount(mainAccountID, mainIdentity),
		},
		Profiles: map[engineconfig.ProfileID]engineconfig.ResolvedProfile{
			mainProfileID: {
				ID:       mainProfileID,
				Account:  mainAccountID,
				APIModel: main.Model,
				Metadata: mainMetadata,
			},
		},
		Roles: map[engineconfig.ModelRole]engineconfig.ProfileID{
			engineconfig.RoleMain: mainProfileID, engineconfig.RoleExplore: mainProfileID,
			engineconfig.RolePlan: mainProfileID, engineconfig.RoleGeneral: mainProfileID,
			engineconfig.RoleSummary: mainProfileID,
		},
		Failover:        make(map[engineconfig.ModelRole]engineconfig.ResolvedFailoverPolicy),
		SelectionSource: "legacy",
	}

	fallbackModel = strings.TrimSpace(fallbackModel)
	if fallbackModel == "" {
		return snapshot, nil
	}
	temporary := &routeRegistry{resolution: resolution, main: main}
	fallback, err := temporary.resolveModel(fallbackModel)
	if err != nil {
		return nil, fmt.Errorf("fallback model %q: %w", fallbackModel, err)
	}
	if fallback.Provider == main.Provider && fallback.Model == main.Model {
		return nil, fmt.Errorf("fallback model cannot resolve to the same provider and model as the main model")
	}
	fallbackIdentity, err := legacyRouteIdentity(fallback)
	if err != nil {
		return nil, err
	}
	fallbackAccountID := mainAccountID
	if fallbackIdentity != mainIdentity {
		fallbackAccountID = engineconfig.AccountID("legacy.fallback.account")
		snapshot.Accounts[fallbackAccountID] = legacyResolvedAccount(fallbackAccountID, fallbackIdentity)
	}
	fallbackProfileID := engineconfig.ProfileID("legacy.fallback")
	fallbackMetadata, err := enginemodel.ResolvePortfolioMetadata(fallback.Model, enginemodel.MetadataOverrides{})
	if err != nil {
		return nil, err
	}
	snapshot.Profiles[fallbackProfileID] = engineconfig.ResolvedProfile{
		ID: fallbackProfileID, Account: fallbackAccountID, APIModel: fallback.Model, Metadata: fallbackMetadata,
	}
	snapshot.Failover[engineconfig.RoleMain] = engineconfig.ResolvedFailoverPolicy{
		Alternates:       []engineconfig.ProfileID{fallbackProfileID},
		On:               []string{"overloaded"},
		MaxSwitches:      1,
		MaxProviderCalls: 2,
		MaxElapsedMS:     45000,
	}
	return snapshot, nil
}

func legacyResolvedAccount(
	accountID engineconfig.AccountID,
	identity RouteIdentity,
) engineconfig.ResolvedAccount {
	return engineconfig.ResolvedAccount{
		ID:            accountID,
		Provider:      string(providerID(identity.Provider)),
		Endpoint:      identity.Endpoint,
		AuthKind:      identity.AuthKind,
		AuthReference: identity.AuthReference,
		AdapterDigest: identity.AdapterDigest,
	}
}

func sanitizedResolutionInput(input ResolveInput) ResolveInput {
	input.Explicit.APIKey = ""
	input.Configured.APIKey = ""
	return input
}
