// Package media implements strategy, binding, and stream-alias services exposed by the media plugin.
package media

import (
	"context"
	"time"

	"github.com/gogf/gf/v2/errors/gerror"

	"lina-core/pkg/plugin/capability/bizctxcap"
	"lina-core/pkg/plugin/capability/cachecap"
	"lina-core/pkg/plugin/capability/plugincap"
)

// Service defines the media plugin service contract.
type Service interface {
	// ListStrategies returns paged media strategies.
	ListStrategies(ctx context.Context, in ListStrategiesInput) (*ListStrategiesOutput, error)
	// GetStrategy returns one media strategy by ID.
	GetStrategy(ctx context.Context, id int64) (*StrategyOutput, error)
	// CreateStrategy creates one media strategy.
	CreateStrategy(ctx context.Context, in StrategyMutationInput) (int64, error)
	// UpdateStrategy updates one media strategy.
	UpdateStrategy(ctx context.Context, id int64, in StrategyMutationInput) error
	// UpdateStrategyEnable changes one media strategy enable status.
	UpdateStrategyEnable(ctx context.Context, id int64, enable int) error
	// SetGlobalStrategy sets one media strategy as the active global strategy.
	SetGlobalStrategy(ctx context.Context, id int64) error
	// DeleteStrategy deletes one unreferenced media strategy.
	DeleteStrategy(ctx context.Context, id int64) error
	// ListDeviceBindings returns paged device strategy bindings.
	ListDeviceBindings(ctx context.Context, in ListBindingsInput) (*ListBindingsOutput, error)
	// ListStrategyDeviceBindings returns paged device bindings for one strategy ID.
	ListStrategyDeviceBindings(ctx context.Context, in ListStrategyDeviceBindingsInput) (*ListBindingsOutput, error)
	// SaveDeviceBinding creates or updates one device strategy binding.
	SaveDeviceBinding(ctx context.Context, in DeviceBindingMutationInput) (*DeviceBindingMutationOutput, error)
	// DeleteDeviceBinding deletes one device strategy binding.
	DeleteDeviceBinding(ctx context.Context, deviceID string) (*DeviceBindingMutationOutput, error)
	// ListTenantBindings returns paged tenant strategy bindings.
	ListTenantBindings(ctx context.Context, in ListBindingsInput) (*ListBindingsOutput, error)
	// ListStrategyTenantBindings returns paged tenant bindings for one strategy ID.
	ListStrategyTenantBindings(ctx context.Context, in ListStrategyTenantBindingsInput) (*ListBindingsOutput, error)
	// SaveTenantBinding creates or updates one tenant strategy binding.
	SaveTenantBinding(ctx context.Context, in TenantBindingMutationInput) (*TenantBindingMutationOutput, error)
	// DeleteTenantBinding deletes one tenant strategy binding.
	DeleteTenantBinding(ctx context.Context, tenantID string) (*TenantBindingMutationOutput, error)
	// ListTenantDeviceBindings returns paged tenant-device strategy bindings.
	ListTenantDeviceBindings(ctx context.Context, in ListBindingsInput) (*ListBindingsOutput, error)
	// SaveTenantDeviceBinding creates or updates one tenant-device strategy binding.
	SaveTenantDeviceBinding(ctx context.Context, in TenantDeviceBindingMutationInput) (*TenantDeviceBindingMutationOutput, error)
	// DeleteTenantDeviceBinding deletes one tenant-device strategy binding.
	DeleteTenantDeviceBinding(ctx context.Context, tenantID string, deviceID string) (*TenantDeviceBindingMutationOutput, error)
	// ResolveStrategy resolves the effective strategy for one tenant/device pair.
	ResolveStrategy(ctx context.Context, in ResolveStrategyInput) (*ResolveStrategyOutput, error)
	// ResolveStrategyByToken validates a Tieta token and resolves the effective strategy for one device.
	ResolveStrategyByToken(ctx context.Context, in ResolveStrategyByTokenInput) (*ResolveStrategyByTokenOutput, error)
	// AuthenticateTietaToken validates one Tieta token and returns its user identity.
	AuthenticateTietaToken(ctx context.Context, token string) (*TietaUser, error)
	// UserDeviceStrategyByToken returns the HotGo-compatible token and device strategy response.
	UserDeviceStrategyByToken(ctx context.Context, in UserDeviceStrategyByTokenInput) (*UserDeviceStrategyByTokenOutput, error)
	// RoutingLinks forwards a mediaopen-authorized JSON decision request under the caller's
	// Tieta bearer token. Missing credentials, invalid bodies and transport failures return
	// errors. Upstream errors pass through and only successes are cached per token for 3 min.
	RoutingLinks(ctx context.Context, authorization string, body []byte) (*RoutingLinksOutput, error)
	// SetRouteMemory stores HotGo-compatible route memory for one device channel.
	SetRouteMemory(ctx context.Context, in RouteMemoryInput) error
	// GetRouteMemory reads HotGo-compatible route memory for one device channel.
	GetRouteMemory(ctx context.Context, in RouteMemoryKeyInput) (*RouteMemoryOutput, error)
	// DeleteRouteMemory removes HotGo-compatible route memory for one device channel.
	DeleteRouteMemory(ctx context.Context, in RouteMemoryKeyInput) error
	// ListAliases returns paged stream aliases.
	ListAliases(ctx context.Context, in ListAliasesInput) (*ListAliasesOutput, error)
	// GetAlias returns one stream alias by ID.
	GetAlias(ctx context.Context, id int64) (*AliasOutput, error)
	// GetAliasByAlias returns one stream alias by alias value.
	GetAliasByAlias(ctx context.Context, alias string) (*AliasOutput, error)
	// CreateAlias creates one stream alias.
	CreateAlias(ctx context.Context, in AliasMutationInput) (int64, error)
	// UpdateAlias updates one stream alias.
	UpdateAlias(ctx context.Context, id int64, in AliasMutationInput) error
	// DeleteAlias deletes one stream alias.
	DeleteAlias(ctx context.Context, id int64) error
	// ListTenantWhites returns paged tenant whitelist entries.
	ListTenantWhites(ctx context.Context, in ListTenantWhitesInput) (*ListTenantWhitesOutput, error)
	// GetTenantWhite returns one tenant whitelist entry by natural key.
	GetTenantWhite(ctx context.Context, tenantID string, ip string) (*TenantWhiteOutput, error)
	// CreateTenantWhite creates one tenant whitelist entry.
	CreateTenantWhite(ctx context.Context, in TenantWhiteMutationInput) (*TenantWhiteMutationOutput, error)
	// UpdateTenantWhite updates one tenant whitelist entry.
	UpdateTenantWhite(ctx context.Context, tenantID string, ip string, in TenantWhiteMutationInput) (*TenantWhiteMutationOutput, error)
	// DeleteTenantWhite deletes one tenant whitelist entry.
	DeleteTenantWhite(ctx context.Context, tenantID string, ip string) (*TenantWhiteMutationOutput, error)
	// ListTenantWhiteIPsByToken validates a user token, resolves its tenant, and returns enabled whitelist IPs.
	ListTenantWhiteIPsByToken(ctx context.Context, in TenantWhiteIPsByTokenInput) (*TenantWhiteIPsByTokenOutput, error)
	// ListNodes returns paged media nodes.
	ListNodes(ctx context.Context, in ListNodesInput) (*ListNodesOutput, error)
	// ListAllNodes returns all media nodes without pagination.
	ListAllNodes(ctx context.Context) ([]*NodeOutput, error)
	// GetNode returns one media node by node number.
	GetNode(ctx context.Context, nodeNum int) (*NodeOutput, error)
	// CreateNode creates one media node.
	CreateNode(ctx context.Context, in NodeMutationInput) (*NodeMutationOutput, error)
	// UpdateNode updates one media node by old node number.
	UpdateNode(ctx context.Context, oldNodeNum int, in NodeMutationInput) (*NodeMutationOutput, error)
	// DeleteNode deletes one unreferenced media node.
	DeleteNode(ctx context.Context, nodeNum int) (*NodeMutationOutput, error)
	// ListDeviceNodes returns paged device-node mappings.
	ListDeviceNodes(ctx context.Context, in ListDeviceNodesInput) (*ListDeviceNodesOutput, error)
	// GetDeviceNode returns one device-node mapping by device and channel ID.
	GetDeviceNode(ctx context.Context, deviceID string, channelID string) (*DeviceNodeOutput, error)
	// CreateDeviceNode creates one device-node mapping.
	CreateDeviceNode(ctx context.Context, in DeviceNodeMutationInput) (*DeviceNodeMutationOutput, error)
	// UpdateDeviceNode updates one device-node mapping by old device and channel ID.
	UpdateDeviceNode(ctx context.Context, oldDeviceID string, oldChannelID string, in DeviceNodeMutationInput) (*DeviceNodeMutationOutput, error)
	// DeleteDeviceNode deletes one device-node mapping.
	DeleteDeviceNode(ctx context.Context, deviceID string, channelID string) (*DeviceNodeMutationOutput, error)
	// ListTenantStreamConfigs returns paged tenant stream configs.
	ListTenantStreamConfigs(ctx context.Context, in ListTenantStreamConfigsInput) (*ListTenantStreamConfigsOutput, error)
	// GetTenantStreamConfig returns one tenant stream config by tenant ID and node number.
	GetTenantStreamConfig(ctx context.Context, tenantID string, nodeNum int) (*TenantStreamConfigOutput, error)
	// CreateTenantStreamConfig creates one tenant stream config.
	CreateTenantStreamConfig(ctx context.Context, in TenantStreamConfigMutationInput) (*TenantStreamConfigMutationOutput, error)
	// UpdateTenantStreamConfig updates one tenant stream config by old tenant ID and node number.
	UpdateTenantStreamConfig(ctx context.Context, oldTenantID string, oldNodeNum int, in TenantStreamConfigMutationInput) (*TenantStreamConfigMutationOutput, error)
	// DeleteTenantStreamConfig deletes one tenant stream config by tenant ID and node number.
	DeleteTenantStreamConfig(ctx context.Context, tenantID string, nodeNum int) (*TenantStreamConfigMutationOutput, error)
	// GetDashboardSummary counts alive reported nodes, running unclosed streams and their unclosed sessions in one statement.
	// Callers must use the media management authentication boundary; counts are not tenant-scoped or list-limited.
	// Empty tables return zero counts; database failures return CodeMediaDashboardQueryFailed.
	GetDashboardSummary(ctx context.Context) (*DashboardSummaryOutput, error)
	// GetDashboardNodeOverview returns a bounded dashboard node tree built from latest report projections.
	GetDashboardNodeOverview(ctx context.Context, in DashboardNodeOverviewInput) (*DashboardNodeOverviewOutput, error)
	// GetDashboardTenantTopology returns tenant totals and bounded node aggregates.
	// Tieta-authenticated callers must bind WithDashboardTietaTenantContext; missing, mismatched, or invalid tenant IDs return stable business errors.
	GetDashboardTenantTopology(ctx context.Context, in DashboardTenantTopologyInput) (*DashboardTenantTopologyOutput, error)
	// GetDashboardTopology returns a bounded topology projection for one required device ID; empty device IDs return CodeMediaDeviceIDRequired.
	GetDashboardTopology(ctx context.Context, in DashboardTopologyInput) (*DashboardTopologyOutput, error)
	// ListDashboardInstances returns a bounded dashboard instance result set and its node summary.
	ListDashboardInstances(ctx context.Context, in ListDashboardInstancesInput) (*ListDashboardInstancesOutput, error)
	// ListDashboardStreams returns a bounded dashboard stream result set.
	ListDashboardStreams(ctx context.Context, in ListDashboardStreamsInput) (*ListDashboardStreamsOutput, error)
	// ListDashboardSessions returns a bounded dashboard session result set grouped by protocol.
	ListDashboardSessions(ctx context.Context, in ListDashboardSessionsInput) (*ListDashboardSessionsOutput, error)
	// CleanupClosedReports deletes stream and session report rows closed before the retention cutoff.
	CleanupClosedReports(ctx context.Context, now time.Time) (int64, error)
}

// Interface compliance assertion for the default media service implementation.
var _ Service = (*serviceImpl)(nil)

// serviceImpl implements Service.
type serviceImpl struct {
	bizCtxSvc bizctxcap.Service       // bizCtxSvc reads current user and tenant metadata.
	cacheSvc  mediaCache              // cacheSvc stores plugin-scoped transient cache values.
	configSvc plugincap.ConfigService // configSvc reads media plugin runtime configuration.
}

// New creates and returns a new media service instance with host context.
func New(bizCtxSvc bizctxcap.Service, cacheSvc cachecap.Service, configSvc plugincap.ConfigService) (Service, error) {
	if bizCtxSvc == nil {
		return nil, gerror.New("media service requires host bizctx service")
	}
	if cacheSvc == nil {
		return nil, gerror.New("media service requires host cache service")
	}
	if configSvc == nil {
		return nil, gerror.New("media service requires host plugin config service")
	}
	return newWithRouteMemoryCache(bizCtxSvc, cacheSvc, configSvc)
}

// newWithRouteMemoryCache creates a media service with an explicit host cache for tests.
func newWithRouteMemoryCache(
	bizCtxSvc bizctxcap.Service,
	cacheSvc mediaCache,
	configSvc plugincap.ConfigService,
) (Service, error) {
	if bizCtxSvc == nil {
		return nil, gerror.New("media service requires host bizctx service")
	}
	if cacheSvc == nil {
		return nil, gerror.New("media service requires host cache service")
	}
	if configSvc == nil {
		return nil, gerror.New("media service requires host plugin config service")
	}
	return &serviceImpl{bizCtxSvc: bizCtxSvc, cacheSvc: cacheSvc, configSvc: configSvc}, nil
}
