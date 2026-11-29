package handlers

import (
	"context"
	"testing"

	bifrost "github.com/maximhq/bifrost/core"
	"github.com/maximhq/bifrost/core/agent"
	"github.com/maximhq/bifrost/core/relay"
	"github.com/maximhq/bifrost/core/schemas"
	"github.com/maximhq/bifrost/framework/configstore"
	"github.com/maximhq/bifrost/framework/mcp_headers"
	"github.com/maximhq/bifrost/framework/mcpdiscovery"
	"github.com/maximhq/bifrost/framework/oauth2"
	"github.com/maximhq/bifrost/plugins/logging"
	"github.com/maximhq/bifrost/transports/v2/bifrost-http/lib"
	bfws "github.com/maximhq/bifrost/transports/v2/bifrost-http/websocket"
	"github.com/stretchr/testify/require"
)

// constructorErr keeps only the error of a handler constructor's results.
func constructorErr[H any](_ H, err error) error {
	return err
}

// TestHandlerConstructorsRefuseMissingDependencies checks that every handler constructor refuses
// each required dependency passed as nil, with an error wrapping ErrMissingDependency that names
// that dependency, so a server wired
// without it logs the fault at boot instead of serving routes that cannot work. The other
// dependencies are set; the constructor returns before it uses them.
func TestHandlerConstructorsRefuseMissingDependencies(t *testing.T) {
	client := &bifrost.Bifrost{}
	// config has none of its own dependencies; withClientConfig has its client config, and
	// withProviders its OAuth and per-user headers providers too.
	config := &lib.Config{}
	withClientConfig := &lib.Config{ClientConfig: &configstore.ClientConfig{}}
	withProviders := &lib.Config{OAuthProvider: &oauth2.OAuth2Provider{}, MCPHeadersProvider: &mcp_headers.Provider{}}
	withDiscovery := &lib.Config{MCPPerUserDiscoveryStore: &mcpdiscovery.PerUserStore{}}
	pool := &bfws.Pool{}
	ctx := context.Background()
	var noContext context.Context
	configManager := struct{ ConfigManager }{}
	pluginManager := struct{ PluginManager }{}
	mcpManager := struct{ MCPManager }{}
	providerManager := struct{ ProviderManager }{}
	governanceManager := struct{ GovernanceManager }{}
	resolver := struct{ RedactedKeysResolver }{}
	logManager := struct{ logging.LogManager }{}
	toolExecutor := struct{ MCPToolExecutor }{}

	for _, tc := range []struct {
		handler, param string
		err            error
	}{
		{"agent gateway", "runtime", constructorErr(NewAgentGatewayHandler(nil, nil, config, nil))},
		{"agent gateway", "config", constructorErr(NewAgentGatewayHandler(&agent.Manager{}, nil, nil, nil))},
		{"agent gateway", "governanceManager", constructorErr(NewAgentGatewayHandler(&agent.Manager{}, nil, config, nil))},
		{"agent gateway", "manager", constructorErr(NewAgentGatewayHandler(&agent.Manager{}, nil, config, governanceManager))},
		{"async", "client", constructorErr(NewAsyncHandler(nil, config))},
		{"async", "config", constructorErr(NewAsyncHandler(client, nil))},
		{"bifrost mcp", "m", constructorErr(NewBifrostMCPHandler(nil))},
		{"cache", "resolve", constructorErr(NewCacheHandler(nil))},
		{"client gateway", "store", constructorErr(NewClientGatewayHandler(nil, nil, nil))},
		{"client gateway", "live store", constructorErr(NewClientGatewayHandler(config, nil, nil))},
		{"client gateway", "store.ClientConfig", constructorErr(NewClientGatewayHandler(&lib.Config{LiveStore: liveStoreForTest(t)}, nil, nil))},
		{"config", "manager", constructorErr(NewConfigHandler(nil, pluginManager, config))},
		{"config", "pluginManager", constructorErr(NewConfigHandler(configManager, nil, config))},
		{"config", "store", constructorErr(NewConfigHandler(configManager, pluginManager, nil))},
		{"feature flags", "store", constructorErr(NewFeatureFlagsHandler(nil, nil))},
		{"governance", "manager", constructorErr(NewGovernanceHandler(nil, nil, nil, nil, nil, nil))},
		{"health", "config", constructorErr(NewHealthHandler(nil))},
		{"integration", "client", constructorErr(NewIntegrationHandler(nil, config, nil, nil, nil, nil, nil))},
		{"integration", "handlerStore", constructorErr(NewIntegrationHandler(client, nil, nil, nil, nil, nil, nil))},
		{"inference", "client", constructorErr(NewInferenceHandler(nil, nil, config))},
		{"inference", "config", constructorErr(NewInferenceHandler(nil, client, nil))},
		{"live control", "client", constructorErr(NewLiveControlHandler(nil, config))},
		{"live control", "config", constructorErr(NewLiveControlHandler(client, nil))},
		{"logging", "logManager", constructorErr(NewLoggingHandler(nil, resolver, config))},
		{"logging", "redactedKeysResolver", constructorErr(NewLoggingHandler(logManager, nil, config))},
		{"logging", "config", constructorErr(NewLoggingHandler(logManager, resolver, nil))},
		{"logging", "config.ClientConfig", constructorErr(NewLoggingHandler(logManager, resolver, config))},
		{"logging", "live store", constructorErr(NewLoggingHandler(logManager, resolver, withClientConfig))},
		{"mcp per-user headers", "manager", constructorErr(NewMCPPerUserHeadersHandler(nil, config, nil))},
		{"mcp per-user headers", "store", constructorErr(NewMCPPerUserHeadersHandler(mcpManager, nil, nil))},
		{"mcp per-user headers", "store.MCPHeadersProvider", constructorErr(NewMCPPerUserHeadersHandler(mcpManager, config, nil))},
		{"mcp per-user headers", "store.MCPPerUserDiscoveryStore", constructorErr(NewMCPPerUserHeadersHandler(mcpManager, withProviders, nil))},
		{"oauth", "oauthProvider", constructorErr(NewOAuthHandler(nil, config, mcpManager))},
		{"oauth", "store", constructorErr(NewOAuthHandler(&oauth2.OAuth2Provider{}, nil, mcpManager))},
		{"oauth", "store.MCPPerUserDiscoveryStore", constructorErr(NewOAuthHandler(&oauth2.OAuth2Provider{}, config, mcpManager))},
		{"oauth", "manager", constructorErr(NewOAuthHandler(&oauth2.OAuth2Provider{}, withDiscovery, nil))},
		{"mcp", "manager", constructorErr(NewMCPHandler(nil, governanceManager, client, config, &OAuthHandler{}))},
		{"mcp", "governanceManager", constructorErr(NewMCPHandler(mcpManager, nil, client, config, &OAuthHandler{}))},
		{"mcp", "client", constructorErr(NewMCPHandler(mcpManager, governanceManager, nil, config, &OAuthHandler{}))},
		{"mcp", "store", constructorErr(NewMCPHandler(mcpManager, governanceManager, client, nil, &OAuthHandler{}))},
		{"mcp", "store.OAuthProvider", constructorErr(NewMCPHandler(mcpManager, governanceManager, client, config, &OAuthHandler{}))},
		{"mcp", "store.MCPHeadersProvider", constructorErr(NewMCPHandler(mcpManager, governanceManager, client, &lib.Config{OAuthProvider: &oauth2.OAuth2Provider{}}, &OAuthHandler{}))},
		{"mcp", "oauthHandler", constructorErr(NewMCPHandler(mcpManager, governanceManager, client, withProviders, nil))},
		{"oauth2 consent", "store", constructorErr(NewOAuth2ConsentHandler(nil, nil, nil))},
		{"mcp inference", "client", constructorErr(NewMCPInferenceHandler(nil, config))},
		{"mcp inference", "config", constructorErr(NewMCPInferenceHandler(client, nil))},
		{"oauth2 discovery", "store", constructorErr(NewOAuth2DiscoveryHandler(nil))},
		{"oauth2 issuance", "store", constructorErr(NewOAuth2IssuanceHandler(nil, nil, nil))},
		{"oauth2 sessions", "store", constructorErr(NewOAuth2SessionsHandler(nil))},
		{"mcp sessions", "store", constructorErr(NewMCPSessionsHandler(nil, mcpManager))},
		{"mcp sessions", "manager", constructorErr(NewMCPSessionsHandler(config, nil))},
		{"mcp sessions", "store.OAuthProvider", constructorErr(NewMCPSessionsHandler(config, mcpManager))},
		{"mcp sessions", "store.MCPHeadersProvider", constructorErr(NewMCPSessionsHandler(&lib.Config{OAuthProvider: &oauth2.OAuth2Provider{}}, mcpManager))},
		{"mcp sessions", "store.MCPPerUserDiscoveryStore", constructorErr(NewMCPSessionsHandler(withProviders, mcpManager))},
		{"mcp server", "config", constructorErr(NewMCPServerHandler(ctx, nil, nil, nil, nil))},
		{"mcp server", "toolExecutor", constructorErr(NewMCPServerHandler(ctx, config, nil, nil, nil))},
		{"mcp server", "config.ClientConfig", constructorErr(NewMCPServerHandler(ctx, config, toolExecutor, nil, nil))},
		{"mcp server", "live store", constructorErr(NewMCPServerHandler(ctx, withClientConfig, toolExecutor, nil, nil))},
		{"plugins", "manager", constructorErr(NewPluginsHandler(nil, nil))},
		{"prompts", "manager", constructorErr(NewPromptsHandler(nil, nil))},
		{"provider", "manager", constructorErr(NewProviderHandler(nil, config, client))},
		{"provider", "config", constructorErr(NewProviderHandler(providerManager, nil, client))},
		{"provider", "client", constructorErr(NewProviderHandler(providerManager, config, nil))},
		{"realtime client secrets", "client", constructorErr(NewRealtimeClientSecretsHandler(nil, config))},
		{"realtime client secrets", "config", constructorErr(NewRealtimeClientSecretsHandler(client, nil))},
		{"relay gateway", "runtime", constructorErr(NewRelayGatewayHandler(nil, config, nil))},
		{"relay gateway", "handlerStore", constructorErr(NewRelayGatewayHandler(&relay.Manager{}, nil, nil))},
		{"routing", "manager", constructorErr(NewRoutingHandler(nil, nil))},
		{"rss feeds", "runtime", constructorErr(NewRSSFeedsHandler(nil, nil))},
		{"relays", "runtime", constructorErr(NewRelaysHandler(nil, nil, config, nil))},
		{"relays", "config", constructorErr(NewRelaysHandler(&relay.Manager{}, nil, nil, nil))},
		{"relays", "config.ClientConfig", constructorErr(NewRelaysHandler(&relay.Manager{}, nil, config, nil))},
		{"relays", "governanceManager", constructorErr(NewRelaysHandler(&relay.Manager{}, nil, withClientConfig, nil))},
		{"relays", "manager", constructorErr(NewRelaysHandler(&relay.Manager{}, nil, withClientConfig, governanceManager))},
		{"user limits", "reader", constructorErr(NewUserLimitsHandler(nil))},
		{"virtual mcp", "store", constructorErr(NewVirtualMCPHandler(nil, client, governanceManager, &mockLogger{}))},
		{"virtual mcp", "client", constructorErr(NewVirtualMCPHandler(config, nil, governanceManager, &mockLogger{}))},
		{"virtual mcp", "governanceManager", constructorErr(NewVirtualMCPHandler(config, client, nil, &mockLogger{}))},
		{"virtual mcp", "logger", constructorErr(NewVirtualMCPHandler(config, client, governanceManager, nil))},
		{"skills serving", "config", constructorErr(NewSkillsServingHandler(nil, nil, nil))},
		{"webrtc live", "client", constructorErr(NewWebRTCLiveHandler(nil, config))},
		{"webrtc live", "config", constructorErr(NewWebRTCLiveHandler(client, nil))},
		{"ui", "uiContent", constructorErr(NewUIHandler(nil, nil, ""))},
		{"warp", "live store", constructorErr(NewWarpHandler(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, WarpResolvers{}))},
		{"ws realtime", "client", constructorErr(NewWSRealtimeHandler(nil, config, pool))},
		{"ws realtime", "config", constructorErr(NewWSRealtimeHandler(client, nil, pool))},
		{"ws realtime", "pool", constructorErr(NewWSRealtimeHandler(client, config, nil))},
		{"ws realtime", "config.WebSocketConfig", constructorErr(NewWSRealtimeHandler(client, config, pool))},
		{"webhook", "manager", constructorErr(NewWebhookHandler(nil, config, nil))},
		{"webhook", "store", constructorErr(NewWebhookHandler(struct{ WebhookEndpointManager }{}, nil, nil))},
		{"webrtc realtime", "client", constructorErr(NewWebRTCRealtimeHandler(nil, config))},
		{"webrtc realtime", "config", constructorErr(NewWebRTCRealtimeHandler(client, nil))},
		{"websocket", "ctx", constructorErr(NewWebSocketHandler(noContext, nil))},
		{"ws speech session", "client", constructorErr(NewWSSpeechSessionHandler(nil, config, pool))},
		{"ws speech session", "config", constructorErr(NewWSSpeechSessionHandler(client, nil, pool))},
		{"ws speech session", "pool", constructorErr(NewWSSpeechSessionHandler(client, config, nil))},
		{"ws speech session", "config.WebSocketConfig", constructorErr(NewWSSpeechSessionHandler(client, config, pool))},
		{"ws live", "client", constructorErr(NewWSLiveHandler(nil, config, pool))},
		{"ws live", "config", constructorErr(NewWSLiveHandler(client, nil, pool))},
		{"ws live", "pool", constructorErr(NewWSLiveHandler(client, config, nil))},
		{"ws live", "config.WebSocketConfig", constructorErr(NewWSLiveHandler(client, config, pool))},
		{"ws responses", "client", constructorErr(NewWSResponsesHandler(nil, config, pool))},
		{"ws responses", "config", constructorErr(NewWSResponsesHandler(client, nil, pool))},
		{"ws responses", "pool", constructorErr(NewWSResponsesHandler(client, config, nil))},
		{"ws responses", "config.WebSocketConfig", constructorErr(NewWSResponsesHandler(client, config, pool))},
		{"ws responses", "config.ClientConfig", constructorErr(NewWSResponsesHandler(client, &lib.Config{WebSocketConfig: &schemas.WebSocketConfig{}}, pool))},
	} {
		t.Run(tc.handler+"/"+tc.param, func(t *testing.T) {
			require.ErrorIs(t, tc.err, ErrMissingDependency)
			require.Contains(t, tc.err.Error(), tc.handler)
			require.Contains(t, tc.err.Error(), tc.param)
		})
	}
}
