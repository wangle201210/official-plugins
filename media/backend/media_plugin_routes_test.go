// This file verifies media plugin route authentication boundaries.

package backend

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/gogf/gf/contrib/drivers/sqlite/v2"
	"github.com/gogf/gf/v2/container/gvar"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/os/gcfg"

	"gopkg.in/yaml.v3"
	"lina-core/pkg/plugin/capability"
	"lina-core/pkg/plugin/capability/bizctxcap"
	"lina-core/pkg/plugin/capability/cachecap"
	"lina-core/pkg/plugin/capability/plugincap"
	"lina-core/pkg/plugin/pluginhost"
	mediav1 "lina-plugin-media/backend/api/media/v1"
	mediaopenv1 "lina-plugin-media/backend/api/mediaopen/v1"
	mediasvc "lina-plugin-media/backend/internal/service/media"
)

// mediaRouteHostServices publishes only the host services required by media route registration.
type mediaRouteHostServices struct {
	capability.Services
	bizCtx  bizctxcap.Service
	cache   cachecap.Service
	plugins plugincap.Service
}

// BizCtx returns the test host business-context adapter.
func (s *mediaRouteHostServices) BizCtx() bizctxcap.Service {
	return s.bizCtx
}

// Cache returns the test host cache adapter.
func (s *mediaRouteHostServices) Cache() cachecap.Service {
	return s.cache
}

// Plugins returns the plugin-governance namespace carrying plugin-scoped config.
func (s *mediaRouteHostServices) Plugins() plugincap.Service {
	return s.plugins
}

// mediaRoutePluginServices publishes the plugin config service used by media routes.
type mediaRoutePluginServices struct {
	plugincap.Service
	config plugincap.ConfigService
}

// Config returns the media plugin test configuration adapter.
func (s mediaRoutePluginServices) Config() plugincap.ConfigService {
	return s.config
}

// mediaRouteHTTPRegistrar lets tests observe media route registration side effects.
type mediaRouteHTTPRegistrar struct {
	routes            pluginhost.RouteRegistrar
	globalMiddlewares pluginhost.GlobalMiddlewareRegistrar
	services          capability.Services
}

// Routes returns the test route registrar.
func (r *mediaRouteHTTPRegistrar) Routes() pluginhost.RouteRegistrar {
	return r.routes
}

// GlobalMiddlewares returns the observable global middleware registrar.
func (r *mediaRouteHTTPRegistrar) GlobalMiddlewares() pluginhost.GlobalMiddlewareRegistrar {
	return r.globalMiddlewares
}

// Services returns the test host services.
func (r *mediaRouteHTTPRegistrar) Services() capability.Services {
	return r.services
}

type mediaRouteBizCtx struct{}

func (mediaRouteBizCtx) Current(context.Context) bizctxcap.CurrentContext {
	return bizctxcap.CurrentContext{}
}

type mediaRouteRegistrar struct {
	group       *ghttp.RouterGroup
	middlewares pluginhost.RouteMiddlewares
}

func newMediaRouteRegistrar(group *ghttp.RouterGroup, middlewares pluginhost.RouteMiddlewares) pluginhost.RouteRegistrar {
	return &mediaRouteRegistrar{group: group, middlewares: middlewares}
}

func (r *mediaRouteRegistrar) APIPrefix() string {
	return "/api/v1"
}

func (r *mediaRouteRegistrar) Err() error {
	return nil
}

func (r *mediaRouteRegistrar) Group(prefix string, register func(group pluginhost.RouteGroup)) {
	if r == nil || r.group == nil || register == nil {
		return
	}
	r.group.Group(prefix, func(group *ghttp.RouterGroup) {
		group.Middleware(func(req *ghttp.Request) {
			pluginhost.SetSourcePluginIDForRequest(req, pluginID)
			req.Middleware.Next()
		})
		register(&mediaRouteGroup{group: group})
	})
}

func (r *mediaRouteRegistrar) Middlewares() pluginhost.RouteMiddlewares {
	if r == nil {
		return nil
	}
	return r.middlewares
}

func (r *mediaRouteRegistrar) RouteBindings() []pluginhost.SourceRouteBinding {
	return nil
}

type mediaRouteGroup struct {
	group *ghttp.RouterGroup
}

func (g *mediaRouteGroup) Err() error {
	return nil
}

func (g *mediaRouteGroup) Group(prefix string, register func(group pluginhost.RouteGroup)) {
	if g == nil || g.group == nil || register == nil {
		return
	}
	g.group.Group(prefix, func(group *ghttp.RouterGroup) {
		register(&mediaRouteGroup{group: group})
	})
}

func (g *mediaRouteGroup) Middleware(handlers ...pluginhost.RouteMiddleware) {
	if g == nil || g.group == nil {
		return
	}
	g.group.Middleware(handlers...)
}

func (g *mediaRouteGroup) Bind(handlerOrObject ...interface{}) {
	if g == nil || g.group == nil {
		return
	}
	g.group.Bind(handlerOrObject...)
}

func (g *mediaRouteGroup) ALL(pattern string, object interface{}, params ...interface{}) {
	g.group.ALL(pattern, object, params...)
}

func (g *mediaRouteGroup) GET(pattern string, object interface{}, params ...interface{}) {
	g.group.GET(pattern, object, params...)
}

func (g *mediaRouteGroup) PUT(pattern string, object interface{}, params ...interface{}) {
	g.group.PUT(pattern, object, params...)
}

func (g *mediaRouteGroup) POST(pattern string, object interface{}, params ...interface{}) {
	g.group.POST(pattern, object, params...)
}

func (g *mediaRouteGroup) DELETE(pattern string, object interface{}, params ...interface{}) {
	g.group.DELETE(pattern, object, params...)
}

func (g *mediaRouteGroup) PATCH(pattern string, object interface{}, params ...interface{}) {
	g.group.PATCH(pattern, object, params...)
}

func (g *mediaRouteGroup) HEAD(pattern string, object interface{}, params ...interface{}) {
	g.group.HEAD(pattern, object, params...)
}

func (g *mediaRouteGroup) CONNECT(pattern string, object interface{}, params ...interface{}) {
	g.group.CONNECT(pattern, object, params...)
}

func (g *mediaRouteGroup) OPTIONS(pattern string, object interface{}, params ...interface{}) {
	g.group.OPTIONS(pattern, object, params...)
}

func (g *mediaRouteGroup) TRACE(pattern string, object interface{}, params ...interface{}) {
	g.group.TRACE(pattern, object, params...)
}

// mediaRouteCountingGlobalMiddlewares counts global middleware registration calls.
type mediaRouteCountingGlobalMiddlewares struct {
	bindCalls atomic.Int32
}

// Bind records one global middleware registration attempt.
func (r *mediaRouteCountingGlobalMiddlewares) Bind(
	_ pluginhost.MiddlewareScope,
	_ pluginhost.MiddlewareHandler,
) error {
	r.bindCalls.Add(1)
	return nil
}

// mediaRouteCache stores route-memory values for route boundary tests.
type mediaRouteCache struct {
	values map[string]string
}

// newMediaRouteCache creates a route cache test double.
func newMediaRouteCache() *mediaRouteCache {
	return &mediaRouteCache{values: make(map[string]string)}
}

// Get returns one stored cache item.
func (c *mediaRouteCache) Get(
	_ context.Context,
	namespace string,
	key string,
) (*cachecap.CacheItem, bool, error) {
	value, ok := c.values[namespace+"\x00"+key]
	if !ok {
		return nil, false, nil
	}
	return &cachecap.CacheItem{Key: key, ValueKind: cachecap.CacheValueKindString, Value: value}, true, nil
}

// GetMany returns stored cache items for an explicit key set.
func (c *mediaRouteCache) GetMany(_ context.Context, in cachecap.GetManyInput) (*cachecap.GetManyOutput, error) {
	items := make(map[string]*cachecap.CacheItem, len(in.Keys))
	missingKeys := make([]string, 0)
	for _, key := range in.Keys {
		value, ok := c.values[in.Namespace+"\x00"+key]
		if !ok {
			missingKeys = append(missingKeys, key)
			continue
		}
		items[key] = &cachecap.CacheItem{Key: key, ValueKind: cachecap.CacheValueKindString, Value: value}
	}
	return &cachecap.GetManyOutput{Items: items, MissingKeys: missingKeys}, nil
}

// Set stores one string cache item.
func (c *mediaRouteCache) Set(
	_ context.Context,
	namespace string,
	key string,
	value string,
	_ time.Duration,
) (*cachecap.CacheItem, error) {
	c.values[namespace+"\x00"+key] = value
	return &cachecap.CacheItem{Key: key, ValueKind: cachecap.CacheValueKindString, Value: value}, nil
}

// SetMany stores string cache items for an explicit key set.
func (c *mediaRouteCache) SetMany(_ context.Context, in cachecap.SetManyInput) (*cachecap.SetManyOutput, error) {
	items := make(map[string]*cachecap.CacheItem, len(in.Items))
	for _, item := range in.Items {
		c.values[in.Namespace+"\x00"+item.Key] = item.Value
		items[item.Key] = &cachecap.CacheItem{
			Key:       item.Key,
			ValueKind: cachecap.CacheValueKindString,
			Value:     item.Value,
		}
	}
	return &cachecap.SetManyOutput{Items: items}, nil
}

// Delete removes one cache item.
func (c *mediaRouteCache) Delete(_ context.Context, namespace string, key string) error {
	delete(c.values, namespace+"\x00"+key)
	return nil
}

// DeleteMany removes stored cache items for an explicit key set.
func (c *mediaRouteCache) DeleteMany(_ context.Context, in cachecap.DeleteManyInput) error {
	for _, key := range in.Keys {
		delete(c.values, in.Namespace+"\x00"+key)
	}
	return nil
}

// Incr implements the unused integer cache operation for interface compliance.
func (c *mediaRouteCache) Incr(
	_ context.Context,
	namespace string,
	key string,
	delta int64,
	_ time.Duration,
) (*cachecap.CacheItem, error) {
	cacheKey := namespace + "\x00" + key
	current := int64(0)
	if value := strings.TrimSpace(c.values[cacheKey]); value != "" {
		if _, err := fmt.Sscan(value, &current); err != nil {
			return nil, err
		}
	}
	current += delta
	c.values[cacheKey] = fmt.Sprintf("%d", current)
	return &cachecap.CacheItem{Key: key, ValueKind: cachecap.CacheValueKindInt, IntValue: current}, nil
}

// Expire reports success for the unused expiration operation.
func (c *mediaRouteCache) Expire(
	context.Context,
	string,
	string,
	time.Duration,
) (bool, *time.Time, error) {
	return true, nil, nil
}

// mediaRouteHTTPResponse stores one HTTP response snapshot.
type mediaRouteHTTPResponse struct {
	status int
	body   string
}

// mediaRouteConfigContent carries the plugin-scoped route-test configuration
// into ephemeral registrar construction while each test still owns cleanup.
var mediaRouteConfigContent atomic.Value

// TestMediaOpenRoutingLinks exercises the real plugin route and a local Tieta
// server, including byte preservation, authentication, and cache boundaries.
func TestMediaOpenRoutingLinks(t *testing.T) {
	const (
		request = `{ "entryNodeId":4, "sourceNodeId":12 }`
		success = `{ "code":0, "msg":"", "data":{"entryNodeId":"4","sourceNodeId":"12","links":[{"linkId":"DIRECT:12>4","relay":false,"path":["12","4"],"relayNodeId":null,"score":40.90,"dispatchRatio":0.0}]},"extra":9007199254740993 }` + "\n"
		denied  = `{"code":401,"msg":"令牌失效","data":null}`
		token   = "Bearer gateway"
	)
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := calls.Add(1)
		if r.Method != http.MethodPost || r.URL.RequestURI() != "/open-apis/video/routing/links" ||
			r.Header.Get(mediaInnerAPIKeyHeader) != "" || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			t.Errorf("unexpected upstream request: %s %s headers=%v", r.Method, r.URL, r.Header)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read request: %v", err)
		}
		if call == 1 && (string(body) != request || r.Header.Get("Authorization") != token) {
			t.Errorf("lost original request or bearer header: %s", body)
		}
		w.Header().Set("Content-Type", "application/json")
		response := success
		switch r.Header.Get("Authorization") {
		case "Bearer expired":
			w.WriteHeader(http.StatusUnauthorized)
			response = denied
		case "Bearer rejected":
			response = denied
		case token, "Bearer another":
		default:
			t.Error("unexpected bearer token")
		}
		if _, err = io.WriteString(w, response); err != nil {
			t.Errorf("write response: %v", err)
		}
	}))
	t.Cleanup(upstream.Close)
	setMediaRouteConfig(t, mediaRouteTestConfig{tietaBaseURL: upstream.URL + "/", innerAPIKey: "secret", includeInnerAPIKey: true})
	middlewares := pluginhost.NewRouteMiddlewares(
		mediaRouteNoOpMiddleware, mediaRouteTestResponse, mediaRouteNoOpMiddleware, mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware, mediaRouteNoOpMiddleware, mediaRouteNoOpMiddleware, mediaRouteNoOpMiddleware,
	)
	baseURL, shutdown := startMediaRouteTestServer(t, middlewares)
	t.Cleanup(shutdown)
	post := func(key, auth, body string) mediaRouteHTTPResponse {
		t.Helper()
		return doMediaRouteRequest(t, http.MethodPost, baseURL+"/api/v1/video/routing/links", body,
			map[string]string{mediaInnerAPIKeyHeader: key, mediaAuthorizationHeader: auth})
	}

	for _, tc := range []struct {
		body, auth, want string
		status           int
		calls            int32
	}{
		{request, token, success, 200, 1},
		{`{"sourceNodeId":12,"all":0,"entryNodeId":4}`, token, success, 200, 1},
		{`{"entryNodeId":4,"sourceNodeId":12,"all":1}`, token, success, 200, 2},
		{`{"entryNodeId":4,"sourceNodeId":13}`, token, success, 200, 3},
		{`{"entryNodeId":0,"sourceNodeId":12}`, token, success, 200, 4},
		{request, "Bearer another", success, 200, 5},
		{request, "Bearer expired", denied, 401, 6},
		{request, "Bearer expired", denied, 401, 7},
		{request, "Bearer rejected", denied, 200, 8},
		{request, "Bearer rejected", denied, 200, 9},
	} {
		got := post("secret", tc.auth, tc.body)
		if got.status != tc.status || got.body != tc.want || calls.Load() != tc.calls {
			t.Fatalf("request %s: status=%d body=%q upstream calls=%d, want %d", tc.body, got.status, got.body, calls.Load(), tc.calls)
		}
	}
	if got := post("wrong", token, request); got.status != http.StatusUnauthorized {
		t.Fatalf("invalid key accessed a cached result: %+v", got)
	}
	for _, bad := range []struct{ auth, body string }{
		{"", request}, {"Bearer", request}, {token, `{"entryNodeId":4}`}, {token, `{"sourceNodeId":12}`},
		{token, `{"entryNodeId":4,"sourceNodeId":12,"all":2}`},
		{token, `{"entryNodeId":"4","sourceNodeId":12}`},
	} {
		got := post("secret", bad.auth, bad.body)
		var failure struct {
			Message string `json:"message"`
		}
		if err := json.Unmarshal([]byte(got.body), &failure); err != nil || failure.Message == "" || calls.Load() != 9 {
			t.Fatalf("invalid request accepted: %+v response=%+v", bad, got)
		}
	}
}

// TestMediaOpenRoutesUseInnerAPIAuth verifies mediaopen routes use the HotGo-compatible inner API key gate.
func TestMediaOpenRoutesUseInnerAPIAuth(t *testing.T) {
	setMediaRouteConfig(t, mediaRouteTestConfig{tietaMock: true, innerAPIKey: "media", includeInnerAPIKey: true})

	var (
		authCalls       atomic.Int32
		tenancyCalls    atomic.Int32
		permissionCalls atomic.Int32
	)
	middlewares := pluginhost.NewRouteMiddlewares(
		mediaRouteNoOpMiddleware,
		mediaRouteTestResponse,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		func(r *ghttp.Request) {
			authCalls.Add(1)
		},
		func(r *ghttp.Request) {
			tenancyCalls.Add(1)
		},
		func(r *ghttp.Request) {
			permissionCalls.Add(1)
		},
	)

	baseURL, shutdown := startMediaRouteTestServer(t, middlewares)
	defer shutdown()

	response := doMediaRouteRequest(
		t,
		http.MethodGet,
		baseURL+"/api/v1/route-memories/34020000001320000001/34020000001320000002",
		"",
		map[string]string{mediaInnerAPIKeyHeader: "media"},
	)
	if response.status != http.StatusOK {
		t.Fatalf("expected inner-api-authenticated mediaopen route to pass, got status=%d body=%s", response.status, response.body)
	}
	if authCalls.Load() != 0 || tenancyCalls.Load() != 0 || permissionCalls.Load() != 0 {
		t.Fatalf(
			"expected mediaopen route to skip host chain, got auth=%d tenancy=%d permission=%d",
			authCalls.Load(),
			tenancyCalls.Load(),
			permissionCalls.Load(),
		)
	}
}

// TestMediaOpenResolveStrategyRequiresInnerAPIAuth verifies the internal strategy resolver is not exposed publicly.
func TestMediaOpenResolveStrategyRequiresInnerAPIAuth(t *testing.T) {
	setMediaRouteConfig(t, mediaRouteTestConfig{tietaMock: true, innerAPIKey: "media", includeInnerAPIKey: true})

	middlewares := pluginhost.NewRouteMiddlewares(
		mediaRouteNoOpMiddleware,
		mediaRouteTestResponse,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
	)

	baseURL, shutdown := startMediaRouteTestServer(t, middlewares)
	defer shutdown()

	response := doMediaRouteRequest(
		t,
		http.MethodGet,
		baseURL+"/api/v1/strategies/resolve?tenantId=tenant-a&deviceId=device-a",
		"",
	)
	if response.status != http.StatusUnauthorized {
		t.Fatalf("expected unauthenticated internal strategy resolver to be rejected, got status=%d body=%s", response.status, response.body)
	}
}

// TestMediaOpenResolveStrategyReturnsEffectiveStrategyWithInnerAPIAuth verifies the internal strategy route reaches the controller.
func TestMediaOpenResolveStrategyReturnsEffectiveStrategyWithInnerAPIAuth(t *testing.T) {
	setMediaRouteConfig(t, mediaRouteTestConfig{tietaMock: true, innerAPIKey: "media", includeInnerAPIKey: true})
	setupMediaRouteSQLite(t)

	var authCalls atomic.Int32
	middlewares := pluginhost.NewRouteMiddlewares(
		mediaRouteNoOpMiddleware,
		mediaRouteTestResponse,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		func(r *ghttp.Request) {
			authCalls.Add(1)
		},
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
	)

	baseURL, shutdown := startMediaRouteTestServer(t, middlewares)
	defer shutdown()

	const strategyContent = "watermark:\n  enabled: true"
	if _, err := g.DB().Exec(
		context.Background(),
		`INSERT INTO media_strategy (id, name, strategy, "global", enable, creator_id, updater_id) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		101,
		"租户设备策略",
		strategyContent,
		int(mediasvc.SwitchOff),
		int(mediasvc.SwitchOn),
		1,
		1,
	); err != nil {
		t.Fatalf("insert strategy fixture: %v", err)
	}
	if _, err := g.DB().Exec(
		context.Background(),
		`INSERT INTO media_strategy_device_tenant (tenant_id, device_id, strategy_id) VALUES (?, ?, ?)`,
		"tenant-a",
		"device-a",
		101,
	); err != nil {
		t.Fatalf("insert tenant-device strategy binding fixture: %v", err)
	}

	response := doMediaRouteRequest(
		t,
		http.MethodGet,
		baseURL+"/api/v1/strategies/resolve?tenantId=tenant-a&deviceId=device-a",
		"",
		map[string]string{mediaInnerAPIKeyHeader: "media"},
	)
	if response.status != http.StatusOK {
		t.Fatalf("expected authenticated internal strategy resolver to pass, got status=%d body=%s", response.status, response.body)
	}
	var out mediaopenv1.ResolveStrategyRes
	if err := json.Unmarshal([]byte(response.body), &out); err != nil {
		t.Fatalf("expected strategy JSON response, got body=%s err=%v", response.body, err)
	}
	if !out.Matched || out.Source != string(mediasvc.StrategySourceTenantDevice) {
		t.Fatalf("expected tenant-device strategy match, got %+v", out)
	}
	if out.StrategyId != 101 || out.StrategyName != "租户设备策略" || out.Strategy != strategyContent {
		t.Fatalf("expected controller strategy projection, got %+v", out)
	}
	if authCalls.Load() != 0 {
		t.Fatalf("expected mediaopen strategy resolver to avoid host Auth, got %d calls", authCalls.Load())
	}
}

// TestMediaOpenRoutesExposeOnlyHotGoTokenStrategyEndpoint verifies obsolete token strategy routes stay unpublished.
func TestMediaOpenRoutesExposeOnlyHotGoTokenStrategyEndpoint(t *testing.T) {
	setMediaRouteConfig(t, mediaRouteTestConfig{tietaMock: true, innerAPIKey: "media", includeInnerAPIKey: true})

	var authCalls atomic.Int32
	middlewares := pluginhost.NewRouteMiddlewares(
		mediaRouteNoOpMiddleware,
		mediaRouteTestResponse,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		func(r *ghttp.Request) {
			authCalls.Add(1)
		},
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
	)

	baseURL, shutdown := startMediaRouteTestServer(t, middlewares)
	defer shutdown()

	removedResponse := doMediaRouteRequest(
		t,
		http.MethodPost,
		baseURL+"/api/v1/media/strategy-authorizations",
		`{"token":"token-value","deviceId":"34020000001320000001"}`,
		map[string]string{mediaInnerAPIKeyHeader: "media"},
	)
	if removedResponse.status != http.StatusNotFound {
		t.Fatalf("expected obsolete media strategy authorization route to be unpublished, got status=%d body=%s", removedResponse.status, removedResponse.body)
	}

	compatResponse := doMediaRouteRequest(
		t,
		http.MethodGet,
		baseURL+"/api/v1/strategies/user-device?token=token-value&deviceId=34020000001320000001",
		"",
		map[string]string{mediaInnerAPIKeyHeader: "media"},
	)
	if compatResponse.status == http.StatusNotFound {
		t.Fatalf("expected HotGo-compatible token strategy route to remain published, got body=%s", compatResponse.body)
	}
	if compatResponse.status == http.StatusUnauthorized || compatResponse.status == http.StatusForbidden {
		t.Fatalf("expected HotGo-compatible token strategy route to pass inner API auth, got status=%d body=%s", compatResponse.status, compatResponse.body)
	}
	if authCalls.Load() != 0 {
		t.Fatalf("expected mediaopen strategy routes to avoid host Auth, got %d calls", authCalls.Load())
	}
}

// TestMediaOpenUserDeviceStrategyReturnsNarrowedUserInfo verifies the public user projection.
func TestMediaOpenUserDeviceStrategyReturnsNarrowedUserInfo(t *testing.T) {
	setMediaRouteConfig(t, mediaRouteTestConfig{tietaMock: true, innerAPIKey: "media", includeInnerAPIKey: true})
	setupMediaRouteSQLite(t)

	middlewares := pluginhost.NewRouteMiddlewares(
		mediaRouteNoOpMiddleware,
		mediaRouteTestResponse,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
	)
	baseURL, shutdown := startMediaRouteTestServer(t, middlewares)
	defer shutdown()

	response := doMediaRouteRequest(
		t,
		http.MethodGet,
		baseURL+"/api/v1/strategies/user-device?token=tenant-a&deviceId=device-a&nodeId=1",
		"",
		map[string]string{mediaInnerAPIKeyHeader: "media"},
	)
	if response.status != http.StatusOK {
		t.Fatalf("expected user-device strategy route to pass, got status=%d body=%s", response.status, response.body)
	}
	var out mediaopenv1.UserDeviceStrategyByTokenRes
	if err := json.Unmarshal([]byte(response.body), &out); err != nil {
		t.Fatalf("decode user-device strategy response: %v", err)
	}
	if out.UserInfo == nil || out.UserInfo.Id != 13 || out.UserInfo.CustomerName != "四川铁塔" || out.UserInfo.Phone != "18213268117" {
		t.Fatalf("expected narrowed id, customerName and phone projection, got %+v", out.UserInfo)
	}
}

// TestMediaOpenRoutesRejectMissingInnerAPIKey verifies configured inner API auth rejects missing keys.
func TestMediaOpenRoutesRejectMissingInnerAPIKey(t *testing.T) {
	setMediaRouteConfig(t, mediaRouteTestConfig{tietaMock: true, innerAPIKey: "media", includeInnerAPIKey: true})

	var authCalls atomic.Int32
	middlewares := pluginhost.NewRouteMiddlewares(
		mediaRouteNoOpMiddleware,
		mediaRouteTestResponse,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		func(r *ghttp.Request) {
			authCalls.Add(1)
		},
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
	)

	baseURL, shutdown := startMediaRouteTestServer(t, middlewares)
	defer shutdown()

	response := doMediaRouteRequest(
		t,
		http.MethodGet,
		baseURL+"/api/v1/route-memories/34020000001320000001/34020000001320000002",
		"",
	)
	if response.status != http.StatusUnauthorized {
		t.Fatalf("expected missing inner API key to fail, got status=%d body=%s", response.status, response.body)
	}
	if authCalls.Load() != 0 {
		t.Fatalf("expected mediaopen route to avoid host Auth on inner API failure, got %d calls", authCalls.Load())
	}
}

// TestMediaOpenRoutesRejectInvalidInnerAPIKey verifies configured inner API auth rejects wrong keys.
func TestMediaOpenRoutesRejectInvalidInnerAPIKey(t *testing.T) {
	setMediaRouteConfig(t, mediaRouteTestConfig{tietaMock: true, innerAPIKey: "media", includeInnerAPIKey: true})

	var authCalls atomic.Int32
	middlewares := pluginhost.NewRouteMiddlewares(
		mediaRouteNoOpMiddleware,
		mediaRouteTestResponse,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		func(r *ghttp.Request) {
			authCalls.Add(1)
		},
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
	)

	baseURL, shutdown := startMediaRouteTestServer(t, middlewares)
	defer shutdown()

	response := doMediaRouteRequest(
		t,
		http.MethodGet,
		baseURL+"/api/v1/route-memories/34020000001320000001/34020000001320000002",
		"",
		map[string]string{mediaInnerAPIKeyHeader: "wrong"},
	)
	if response.status != http.StatusUnauthorized {
		t.Fatalf("expected invalid inner API key to fail, got status=%d body=%s", response.status, response.body)
	}
	if authCalls.Load() != 0 {
		t.Fatalf("expected mediaopen route to avoid host Auth on inner API failure, got %d calls", authCalls.Load())
	}
}

// TestMediaOpenRoutesUseDefaultInnerAPIKey mirrors HotGo's default inner API key behavior.
func TestMediaOpenRoutesUseDefaultInnerAPIKey(t *testing.T) {
	setMediaRouteConfig(t, mediaRouteTestConfig{tietaMock: true})

	var authCalls atomic.Int32
	middlewares := pluginhost.NewRouteMiddlewares(
		mediaRouteNoOpMiddleware,
		mediaRouteTestResponse,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		func(r *ghttp.Request) {
			authCalls.Add(1)
		},
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
	)

	baseURL, shutdown := startMediaRouteTestServer(t, middlewares)
	defer shutdown()

	response := doMediaRouteRequest(
		t,
		http.MethodGet,
		baseURL+"/api/v1/route-memories/34020000001320000001/34020000001320000002",
		"",
		map[string]string{mediaInnerAPIKeyHeader: mediaInnerAPIKeyDefault},
	)
	if response.status != http.StatusOK {
		t.Fatalf("expected default inner API key to pass, got status=%d body=%s", response.status, response.body)
	}
	if authCalls.Load() != 0 {
		t.Fatalf("expected mediaopen route to avoid host Auth when default inner API key is used, got %d calls", authCalls.Load())
	}
}

// TestMediaOpenRoutesAllowWhenInnerAPIKeyExplicitlyBlank preserves HotGo compatibility for disabled key checks.
func TestMediaOpenRoutesAllowWhenInnerAPIKeyExplicitlyBlank(t *testing.T) {
	setMediaRouteConfig(t, mediaRouteTestConfig{tietaMock: true, includeInnerAPIKey: true})

	var authCalls atomic.Int32
	middlewares := pluginhost.NewRouteMiddlewares(
		mediaRouteNoOpMiddleware,
		mediaRouteTestResponse,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		func(r *ghttp.Request) {
			authCalls.Add(1)
		},
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
	)

	baseURL, shutdown := startMediaRouteTestServer(t, middlewares)
	defer shutdown()

	response := doMediaRouteRequest(
		t,
		http.MethodGet,
		baseURL+"/api/v1/route-memories/34020000001320000001/34020000001320000002",
		"",
	)
	if response.status != http.StatusOK {
		t.Fatalf("expected explicitly blank inner API key to preserve compatibility, got status=%d body=%s", response.status, response.body)
	}
	if authCalls.Load() != 0 {
		t.Fatalf("expected mediaopen route to avoid host Auth when inner API key check is disabled, got %d calls", authCalls.Load())
	}
}

// TestMediaOpenRoutesTenantWhiteIPsByTokenReturnsTenantScopedIPs verifies the public whitelist route returns tenant-scoped IPs.
func TestMediaOpenRoutesTenantWhiteIPsByTokenReturnsTenantScopedIPs(t *testing.T) {
	setMediaRouteConfig(t, mediaRouteTestConfig{tietaMock: true, innerAPIKey: "media", includeInnerAPIKey: true})
	setupMediaRouteSQLite(t)

	var authCalls atomic.Int32
	middlewares := pluginhost.NewRouteMiddlewares(
		mediaRouteNoOpMiddleware,
		ghttp.MiddlewareHandlerResponse,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		func(r *ghttp.Request) {
			authCalls.Add(1)
		},
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
	)

	baseURL, shutdown := startMediaRouteTestServer(t, middlewares)
	defer shutdown()

	if _, err := g.DB().Exec(
		context.Background(),
		`INSERT INTO media_tenant_white (tenant_id, ip, enable) VALUES (?, ?, ?)`,
		"1",
		"192.0.2.10",
		1,
	); err != nil {
		t.Fatalf("insert tenant whitelist fixture: %v", err)
	}

	response := doMediaRouteRequest(
		t,
		http.MethodGet,
		baseURL+"/api/v1/tenant-whites/ips?token=1",
		"",
		map[string]string{mediaInnerAPIKeyHeader: "media"},
	)
	if response.status != http.StatusOK {
		t.Fatalf("expected whitelist IP route to pass, got status=%d body=%s", response.status, response.body)
	}
	var envelope struct {
		Code    *int                                  `json:"code"`
		Message string                                `json:"message"`
		Data    *mediaopenv1.TenantWhiteIPsByTokenRes `json:"data"`
	}
	if err := json.Unmarshal([]byte(response.body), &envelope); err != nil {
		t.Fatalf("expected tenant-scoped JSON response, got body=%s err=%v", response.body, err)
	}
	if envelope.Code == nil || *envelope.Code != 0 || envelope.Message == "" || envelope.Data == nil {
		t.Fatalf("expected unified success envelope, got body=%s", response.body)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(response.body), &fields); err != nil {
		t.Fatalf("decode response fields: %v", err)
	}
	if len(fields) != 3 || fields["tenantId"] != nil || fields["ips"] != nil {
		t.Fatalf("business fields must be nested under data: %s", response.body)
	}
	out := envelope.Data
	if out.TenantId != "1" {
		t.Fatalf("expected mock token tenant ID 1, got %q", out.TenantId)
	}
	if len(out.Ips) != 1 || out.Ips[0] != "192.0.2.10" {
		t.Fatalf("expected enabled tenant whitelist IPs, got %#v", out.Ips)
	}
	emptyResponse := doMediaRouteRequest(t, http.MethodGet,
		baseURL+"/api/v1/tenant-whites/ips?token=tenant-without-whitelist", "",
		map[string]string{mediaInnerAPIKeyHeader: mediaInnerAPIKeyDefault})
	if err := json.Unmarshal([]byte(emptyResponse.body), &envelope); err != nil {
		t.Fatalf("decode empty whitelist response: %v", err)
	}
	if emptyResponse.status != http.StatusOK || envelope.Code == nil || *envelope.Code != 0 || envelope.Data == nil ||
		envelope.Data.TenantId != "tenant-without-whitelist" || envelope.Data.Ips == nil || len(envelope.Data.Ips) != 0 {
		t.Fatalf("expected wrapped tenant with empty IP array, got %s", emptyResponse.body)
	}
	if authCalls.Load() != 0 {
		t.Fatalf("expected mediaopen whitelist route to avoid host Auth, got %d calls", authCalls.Load())
	}
}

// TestMediaOpenRoutesGetStreamAliasByAliasReturnsConfig verifies the public alias lookup returns one config by alias.
func TestMediaOpenRoutesGetStreamAliasByAliasReturnsConfig(t *testing.T) {
	setMediaRouteConfig(t, mediaRouteTestConfig{tietaMock: true, innerAPIKey: "media", includeInnerAPIKey: true})
	setupMediaRouteSQLite(t)

	baseURL, shutdown := startMediaRouteTestServer(t, pluginhost.NewRouteMiddlewares(
		mediaRouteNoOpMiddleware,
		mediaRouteTestResponse,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
	))
	defer shutdown()

	if _, err := g.DB().Exec(
		context.Background(),
		`INSERT INTO media_stream_alias (alias, auto_remove, stream_path, device_id, channel_id) VALUES (?, ?, ?, ?, ?)`,
		"retail-east",
		1,
		"live/retail-east",
		"34020000001320000001",
		"34020000001320000002",
	); err != nil {
		t.Fatalf("insert stream alias fixture: %v", err)
	}

	response := doMediaRouteRequest(
		t,
		http.MethodGet,
		baseURL+"/api/v1/stream-aliases/by-alias?alias=retail-east",
		"",
		map[string]string{mediaInnerAPIKeyHeader: "media"},
	)
	if response.status != http.StatusOK {
		t.Fatalf("expected stream alias route to pass, got status=%d body=%s", response.status, response.body)
	}
	var out mediaopenv1.GetStreamAliasByAliasRes
	if err := json.Unmarshal([]byte(response.body), &out); err != nil {
		t.Fatalf("expected alias JSON response, got body=%s err=%v", response.body, err)
	}
	if out.Alias != "retail-east" || out.StreamPath != "live/retail-east" || out.AutoRemove != 1 {
		t.Fatalf("unexpected alias config: %+v", out)
	}
	if out.DeviceId != "34020000001320000001" || out.ChannelId != "34020000001320000002" {
		t.Fatalf("expected device channel config, got %+v", out)
	}
}

// TestMediaOpenRoutesListAllNodesReturnsUnpagedData verifies the public node route returns every node.
func TestMediaOpenRoutesListAllNodesReturnsUnpagedData(t *testing.T) {
	setMediaRouteConfig(t, mediaRouteTestConfig{tietaMock: true, innerAPIKey: "media", includeInnerAPIKey: true})
	setupMediaRouteSQLite(t)

	baseURL, shutdown := startMediaRouteTestServer(t, pluginhost.NewRouteMiddlewares(
		mediaRouteNoOpMiddleware,
		mediaRouteTestResponse,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
	))
	defer shutdown()

	if _, err := g.DB().Exec(
		context.Background(),
		`INSERT INTO media_node (node_num, name, qn_url, basic_url, dn_url, creator_id, updater_id) VALUES
			(2, '节点二', 'https://qn2.example.com', 'https://basic2.example.com', 'https://dn2.example.com', 1, 2),
			(1, '节点一', 'https://qn1.example.com', 'https://basic1.example.com', 'https://dn1.example.com', 1, 2)`,
	); err != nil {
		t.Fatalf("insert node fixtures: %v", err)
	}

	response := doMediaRouteRequest(
		t,
		http.MethodGet,
		baseURL+"/api/v1/nodes/all",
		"",
		map[string]string{mediaInnerAPIKeyHeader: "media"},
	)
	if response.status != http.StatusOK {
		t.Fatalf("expected all-node route to pass, got status=%d body=%s", response.status, response.body)
	}
	var out mediaopenv1.ListAllNodesRes
	if err := json.Unmarshal([]byte(response.body), &out); err != nil {
		t.Fatalf("expected node JSON response, got body=%s err=%v", response.body, err)
	}
	if len(out.List) != 2 {
		t.Fatalf("expected unpaged full node list, got %+v", out.List)
	}
	if out.List[0].NodeNum != 1 || out.List[1].NodeNum != 2 {
		t.Fatalf("expected nodes ordered by node number, got %+v", out.List)
	}
}

// TestMediaOpenRoutesUserDeviceStrategyResponseOmitsAccessFlags verifies the public strategy response is narrowed.
func TestMediaOpenRoutesUserDeviceStrategyResponseOmitsAccessFlags(t *testing.T) {
	responseType := reflect.TypeOf(mediaopenv1.UserDeviceStrategyByTokenRes{})
	if _, ok := responseType.FieldByName("HasAccess"); ok {
		t.Fatal("expected UserDeviceStrategyByTokenRes to omit HasAccess")
	}
	if _, ok := responseType.FieldByName("StrategyId"); ok {
		t.Fatal("expected UserDeviceStrategyByTokenRes to omit top-level StrategyId")
	}
	if _, ok := responseType.FieldByName("Strategy"); !ok {
		t.Fatal("expected UserDeviceStrategyByTokenRes to keep Strategy")
	}
}

// TestMediaOpenRoutesTenantWhiteIPsByTokenRequiresToken verifies the public whitelist route requires token input.
func TestMediaOpenRoutesTenantWhiteIPsByTokenRequiresToken(t *testing.T) {
	setMediaRouteConfig(t, mediaRouteTestConfig{tietaMock: true, innerAPIKey: "media", includeInnerAPIKey: true})

	baseURL, shutdown := startMediaRouteTestServer(t, pluginhost.NewRouteMiddlewares(
		mediaRouteNoOpMiddleware,
		ghttp.MiddlewareHandlerResponse,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
	))
	defer shutdown()

	response := doMediaRouteRequest(
		t,
		http.MethodGet,
		baseURL+"/api/v1/tenant-whites/ips",
		"",
		map[string]string{mediaInnerAPIKeyHeader: "media"},
	)
	var envelope struct {
		Code    *int            `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal([]byte(response.body), &envelope); err != nil {
		t.Fatalf("decode missing token response: %v", err)
	}
	if envelope.Code == nil || *envelope.Code == 0 || string(envelope.Data) != "null" {
		t.Fatalf("expected unified error envelope without tenant data: %s", response.body)
	}
	if !strings.Contains(envelope.Message, "token") {
		t.Fatalf("expected missing token response to mention token, got body=%s", response.body)
	}
}

// TestTenantWhiteIPsByTokenReqOnlyExposesRequiredToken verifies the public request DTO has one required user-token input.
func TestTenantWhiteIPsByTokenReqOnlyExposesRequiredToken(t *testing.T) {
	reqType := reflect.TypeOf(mediaopenv1.TenantWhiteIPsByTokenReq{})
	metaField := reqType.Field(0)
	if !strings.Contains(string(metaField.Tag), `method:"get"`) {
		t.Fatalf("expected TenantWhiteIPsByTokenReq to use GET, got tag=%s", metaField.Tag)
	}
	if !strings.Contains(string(metaField.Tag), `access:"public"`) {
		t.Fatalf("expected TenantWhiteIPsByTokenReq to declare public access, got tag=%s", metaField.Tag)
	}
	tokenField, ok := reqType.FieldByName("Token")
	if !ok {
		t.Fatalf("expected TenantWhiteIPsByTokenReq to expose Token")
	}
	if !strings.Contains(string(tokenField.Tag), `v:"required`) {
		t.Fatalf("expected TenantWhiteIPsByTokenReq.Token to be required, got tag=%s", tokenField.Tag)
	}
	if strings.Contains(string(tokenField.Tag), "Bearer") {
		t.Fatalf("expected TenantWhiteIPsByTokenReq.Token docs to avoid Bearer prefix, got tag=%s", tokenField.Tag)
	}
	if _, ok := reqType.FieldByName("Authorization"); ok {
		t.Fatalf("expected TenantWhiteIPsByTokenReq to avoid Authorization")
	}
}

// TestMediaOpenRequestDTOsDeclarePublicAccess verifies all mediaopen DTOs opt
// out of the host-level JWT Bearer requirement in generated apidocs.
func TestMediaOpenRequestDTOsDeclarePublicAccess(t *testing.T) {
	requests := []interface{}{
		mediaopenv1.SetRouteDataReq{},
		mediaopenv1.GetRouteDataReq{},
		mediaopenv1.DelRouteDataReq{},
		mediaopenv1.UserDeviceStrategyByTokenReq{},
		mediaopenv1.ResolveStrategyReq{},
		mediaopenv1.TenantWhiteIPsByTokenReq{},
		mediaopenv1.GetStreamAliasByAliasReq{},
		mediaopenv1.ListAllNodesReq{},
		mediaopenv1.RoutingLinksReq{},
	}
	for _, request := range requests {
		reqType := reflect.TypeOf(request)
		metaField := reqType.Field(0)
		if !strings.Contains(string(metaField.Tag), `access:"public"`) {
			t.Fatalf("expected %s to declare public access, got tag=%s", reqType.Name(), metaField.Tag)
		}
	}

	strategyType := reflect.TypeOf(mediaopenv1.UserDeviceStrategyByTokenReq{})
	tokenField, ok := strategyType.FieldByName("Token")
	if !ok {
		t.Fatalf("expected UserDeviceStrategyByTokenReq to expose Token")
	}
	if strings.Contains(string(tokenField.Tag), "Bearer") {
		t.Fatalf("expected UserDeviceStrategyByTokenReq.Token docs to avoid Bearer prefix, got tag=%s", tokenField.Tag)
	}
}

// TestMediaManagementListDTOsAllowTenThousandPageSize verifies API validation matches service paging bounds.
func TestMediaManagementListDTOsAllowTenThousandPageSize(t *testing.T) {
	requests := []interface{}{
		mediav1.ListAliasesReq{},
		mediav1.ListDeviceBindingsReq{},
		mediav1.ListDeviceNodesReq{},
		mediav1.ListNodesReq{},
		mediav1.ListStrategiesReq{},
		mediav1.ListStrategyDeviceBindingsReq{},
		mediav1.ListStrategyTenantBindingsReq{},
		mediav1.ListTenantBindingsReq{},
		mediav1.ListTenantDeviceBindingsReq{},
		mediav1.ListTenantStreamConfigsReq{},
		mediav1.ListTenantWhitesReq{},
	}
	for _, request := range requests {
		reqType := reflect.TypeOf(request)
		pageSizeField, ok := reqType.FieldByName("PageSize")
		if !ok {
			t.Fatalf("expected %s to expose PageSize", reqType.Name())
		}
		validationTag := string(pageSizeField.Tag)
		if !strings.Contains(validationTag, "max:10000") {
			t.Fatalf("expected %s.PageSize to allow max 10000, got tag=%s", reqType.Name(), validationTag)
		}
	}
}

// TestMediaPluginOpenAPIDocumentOnlyContainsMediaRoutes verifies the plugin-owned
// documentation endpoint does not depend on lina-core's global API document.
func TestMediaPluginOpenAPIDocumentOnlyContainsMediaRoutes(t *testing.T) {
	setMediaRouteConfig(t, mediaRouteTestConfig{tietaMock: true, innerAPIKey: "media", includeInnerAPIKey: true})

	baseURL, shutdown := startMediaRouteTestServer(t, pluginhost.NewRouteMiddlewares(
		mediaRouteNoOpMiddleware,
		mediaRouteTestResponse,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
	))
	defer shutdown()

	response := doMediaRouteRequest(
		t,
		http.MethodGet,
		baseURL+"/api/v1/media/openapi.json",
		"",
	)
	if response.status != http.StatusOK {
		t.Fatalf("expected media OpenAPI route to return 200, got status=%d body=%s", response.status, response.body)
	}

	var document struct {
		OpenAPI    string `json:"openapi"`
		Components struct {
			SecuritySchemes map[string]struct {
				Type string `json:"type"`
				Name string `json:"name"`
				In   string `json:"in"`
			} `json:"securitySchemes"`
		} `json:"components"`
		Security []map[string][]string `json:"security"`
		Paths    map[string]map[string]struct {
			Summary  string                `json:"summary"`
			Tags     []string              `json:"tags"`
			Security []map[string][]string `json:"security"`
		} `json:"paths"`
	}
	if err := json.Unmarshal([]byte(response.body), &document); err != nil {
		t.Fatalf("decode media OpenAPI document: %v\nbody=%s", err, response.body)
	}
	if document.OpenAPI == "" {
		t.Fatal("expected OpenAPI version to be present")
	}
	if _, ok := document.Components.SecuritySchemes["BearerAuth"]; !ok {
		t.Fatalf("expected media OpenAPI document to publish BearerAuth security scheme")
	}
	innerScheme, ok := document.Components.SecuritySchemes["InnerApiKeyAuth"]
	if !ok {
		t.Fatalf("expected media OpenAPI document to publish InnerApiKeyAuth security scheme")
	}
	if innerScheme.Type != "apiKey" || innerScheme.Name != mediaInnerAPIKeyHeader || innerScheme.In != "header" {
		t.Fatalf("expected InnerApiKeyAuth header scheme, got %+v", innerScheme)
	}
	if _, ok := document.Paths["/api/v1/media/strategies"]; !ok {
		t.Fatalf("expected media management routes in media OpenAPI document")
	}
	if _, ok := document.Paths["/api/v1/strategies/user-device"]; !ok {
		t.Fatalf("expected mediaopen routes in media OpenAPI document")
	}
	if _, ok := document.Paths["/api/v1/water/preview"]; ok {
		t.Fatalf("expected media OpenAPI document to exclude water routes")
	}
	if _, ok := document.Paths["/api/v1/user"]; ok {
		t.Fatalf("expected media OpenAPI document to exclude core routes")
	}
	forbiddenTCPPaths := []string{
		"/api/v1/media/collection",
		"/api/v1/media/collection/tcp",
		"/api/v1/media/tcp",
	}
	for _, path := range forbiddenTCPPaths {
		if _, ok := document.Paths[path]; ok {
			t.Fatalf("expected media OpenAPI document to avoid fake TCP collection path %s", path)
		}
	}

	expectedManagementTags := map[string]map[string]string{
		"/api/v1/media/strategies": {
			"get":  "媒体策略",
			"post": "媒体策略",
		},
		"/api/v1/media/strategies/resolve": {
			"get": "媒体策略",
		},
		"/api/v1/media/nodes": {
			"get":  "节点管理",
			"post": "节点管理",
		},
		"/api/v1/media/device-nodes": {
			"get":  "设备节点",
			"post": "设备节点",
		},
		"/api/v1/media/stream-aliases": {
			"get":  "流别名",
			"post": "流别名",
		},
		"/api/v1/media/device-bindings": {
			"get": "策略绑定",
		},
		"/api/v1/media/strategies/{strategyId}/device-bindings": {
			"get": "策略绑定",
		},
		"/api/v1/media/strategies/{strategyId}/tenant-bindings": {
			"get": "策略绑定",
		},
		"/api/v1/media/tenant-stream-configs": {
			"get":  "租户流配置",
			"post": "租户流配置",
		},
		"/api/v1/media/tenant-whites": {
			"get":  "租户白名单",
			"post": "租户白名单",
		},
	}
	for path, methods := range expectedManagementTags {
		operations, ok := document.Paths[path]
		if !ok {
			t.Fatalf("expected media management path %s in media OpenAPI document", path)
		}
		for method, expectedTag := range methods {
			operation, ok := operations[method]
			if !ok {
				t.Fatalf("expected media management operation %s %s in media OpenAPI document", method, path)
			}
			if len(operation.Tags) != 1 || operation.Tags[0] != expectedTag {
				t.Fatalf("expected %s %s to use tag %q, got %+v", method, path, expectedTag, operation.Tags)
			}
			if operation.Tags[0] == "媒体管理" {
				t.Fatalf("expected %s %s to avoid the coarse media management tag", method, path)
			}
		}
	}

	strategyOperation := document.Paths["/api/v1/media/strategies"]["get"]
	if len(strategyOperation.Security) != 0 {
		t.Fatalf("expected media management route to inherit document BearerAuth, got %+v", strategyOperation.Security)
	}
	mediaOpenOperation := document.Paths["/api/v1/strategies/user-device"]["get"]
	if len(mediaOpenOperation.Tags) != 1 || mediaOpenOperation.Tags[0] != "内部接口" {
		t.Fatalf("expected mediaopen strategy route to use internal interface tag, got %+v", mediaOpenOperation.Tags)
	}
	if len(mediaOpenOperation.Security) != 1 {
		t.Fatalf("expected mediaopen route to declare one security requirement, got %+v", mediaOpenOperation.Security)
	}
	if _, ok := mediaOpenOperation.Security[0]["InnerApiKeyAuth"]; !ok {
		t.Fatalf("expected mediaopen route to require InnerApiKeyAuth, got %+v", mediaOpenOperation.Security)
	}
	tenantWhiteIPsOperation := document.Paths["/api/v1/tenant-whites/ips"]["get"]
	if len(tenantWhiteIPsOperation.Tags) != 1 || tenantWhiteIPsOperation.Tags[0] != "内部接口" {
		t.Fatalf("expected mediaopen tenant whitelist route to use internal interface tag, got %+v", tenantWhiteIPsOperation.Tags)
	}
	for path, operations := range document.Paths {
		for method, operation := range operations {
			for _, tag := range operation.Tags {
				if tag == "媒体鉴权" {
					t.Fatalf("expected media OpenAPI document to avoid legacy auth tag, got %s %s", method, path)
				}
			}
		}
	}
}

// TestMediaPluginAPIDocsPageLoadsMediaDocument verifies the plugin-owned
// Stoplight page points to the plugin-owned OpenAPI JSON document.
func TestMediaPluginAPIDocsPageLoadsMediaDocument(t *testing.T) {
	setMediaRouteConfig(t, mediaRouteTestConfig{tietaMock: true, innerAPIKey: "media", includeInnerAPIKey: true})

	baseURL, shutdown := startMediaRouteTestServer(t, pluginhost.NewRouteMiddlewares(
		mediaRouteNoOpMiddleware,
		mediaRouteTestResponse,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
	))
	defer shutdown()

	response := doMediaRouteRequest(
		t,
		http.MethodGet,
		baseURL+"/api/v1/media/apidocs.html?token=jwt-token&innerApiKey=media",
		"",
	)
	if response.status != http.StatusOK {
		t.Fatalf("expected media apidocs page to return 200, got status=%d body=%s", response.status, response.body)
	}

	requiredFragments := []string{
		`document.createElement('elements-api')`,
		`/api/v1/media/openapi.json`,
		`/admin/stoplight/web-components.min.js`,
		`/admin/stoplight/styles.min.css`,
		`TryIt_securitySchemeValues`,
		`BearerAuth`,
		`InnerApiKeyAuth`,
		`TCP 采集协议`,
		`collectionServer.enabled`,
		`collectionServer.addr`,
		`collectionServer.discovery.node`,
		`collectionServer.discovery.notLoadCacheAtStart`,
		`MachineMetric`,
		`NetworkMetric`,
		`StreamMetric`,
		`SessionMetric`,
		`STREAM_ADD`,
		`SESSION_DELETE`,
		`Instance`,
		`Deregister`,
		`Lookup`,
		`apps/lina-plugins/media`,
		`GOWORK=off`,
		`go run ./hack/tools/collection-client -action smoke -addr 127.0.0.1:1911`,
	}
	for _, fragment := range requiredFragments {
		if !strings.Contains(response.body, fragment) {
			t.Fatalf("expected media apidocs page to contain %q", fragment)
		}
	}
	if strings.Contains(response.body, `'/api.json?`) || strings.Contains(response.body, `"/api.json?`) {
		t.Fatalf("expected media apidocs page to avoid host-wide /api.json")
	}
	if strings.Contains(response.body, `src="/stoplight/web-components.min.js"`) ||
		strings.Contains(response.body, `href="/stoplight/styles.min.css"`) {
		t.Fatalf("expected media apidocs page to use mounted admin stoplight static assets")
	}
}

// TestMediaPluginDoesNotRegisterGlobalAPIDocsBlock verifies media no longer
// installs host-wide API-document interception middleware.
func TestMediaPluginDoesNotRegisterGlobalAPIDocsBlock(t *testing.T) {
	setMediaRouteConfig(t, mediaRouteTestConfig{tietaMock: true, innerAPIKey: "media", includeInnerAPIKey: true})

	server := g.Server(fmt.Sprintf("media-route-registration-test-%d", time.Now().UnixNano()))
	server.SetDumpRouterMap(false)

	hostServices := &mediaRouteHostServices{
		bizCtx: mediaRouteBizCtx{},
		cache:  newMediaRouteCache(),
		plugins: mediaRoutePluginServices{
			config: newMediaRoutePluginConfigService(t),
		},
	}
	globalMiddlewares := &mediaRouteCountingGlobalMiddlewares{}

	server.Group("/", func(group *ghttp.RouterGroup) {
		registrar := &mediaRouteHTTPRegistrar{
			routes: newMediaRouteRegistrar(
				group,
				pluginhost.NewRouteMiddlewares(
					mediaRouteNoOpMiddleware,
					mediaRouteTestResponse,
					mediaRouteNoOpMiddleware,
					mediaRouteNoOpMiddleware,
					mediaRouteNoOpMiddleware,
					mediaRouteNoOpMiddleware,
					mediaRouteNoOpMiddleware,
					mediaRouteNoOpMiddleware,
				),
			),
			globalMiddlewares: globalMiddlewares,
			services:          hostServices,
		}
		if err := registerRoutes(context.Background(), registrar); err != nil {
			t.Fatalf("register media routes: %v", err)
		}
	})

	if globalMiddlewares.bindCalls.Load() != 0 {
		t.Fatalf("expected media plugin to avoid global middleware registration, got %d calls", globalMiddlewares.bindCalls.Load())
	}
}

// TestMediaManagementRoutesPreferHostAuth verifies management routes try the LinaPro host chain first.
func TestMediaManagementRoutesPreferHostAuth(t *testing.T) {
	setMediaRouteTietaMock(t, true)

	var (
		authCalls       atomic.Int32
		tenancyCalls    atomic.Int32
		permissionCalls atomic.Int32
	)
	middlewares := pluginhost.NewRouteMiddlewares(
		mediaRouteNoOpMiddleware,
		mediaRouteTestResponse,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		func(r *ghttp.Request) {
			authCalls.Add(1)
			r.Middleware.Next()
		},
		func(r *ghttp.Request) {
			tenancyCalls.Add(1)
			r.Middleware.Next()
		},
		func(r *ghttp.Request) {
			permissionCalls.Add(1)
			r.Middleware.Next()
		},
	)

	baseURL, shutdown := startMediaRouteTestServer(t, middlewares)
	defer shutdown()

	response := doMediaRouteRequest(
		t,
		http.MethodGet,
		baseURL+"/api/v1/media/strategies?pageNum=1&pageSize=1",
		"",
	)
	if response.status == http.StatusUnauthorized || response.status == http.StatusForbidden {
		t.Fatalf("expected host-authenticated media management route to reach handler, got status=%d body=%s", response.status, response.body)
	}
	if authCalls.Load() != 1 || tenancyCalls.Load() != 1 || permissionCalls.Load() != 1 {
		t.Fatalf(
			"expected host chain once, got auth=%d tenancy=%d permission=%d",
			authCalls.Load(),
			tenancyCalls.Load(),
			permissionCalls.Load(),
		)
	}
}

// TestMediaManagementRoutesListStrategyTenantBindingsOnlyReadsTenantBindings verifies strategy lookup excludes tenant-device bindings.
func TestMediaManagementRoutesListStrategyTenantBindingsOnlyReadsTenantBindings(t *testing.T) {
	setMediaRouteTietaMock(t, true)
	setupMediaRouteSQLite(t)

	baseURL, shutdown := startMediaRouteTestServer(t, pluginhost.NewRouteMiddlewares(
		mediaRouteNoOpMiddleware,
		mediaRouteTestResponse,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
	))
	defer shutdown()

	if _, err := g.DB().Exec(
		context.Background(),
		`INSERT INTO media_strategy_tenant (tenant_id, strategy_id) VALUES
			('tenant-a', 1),
			('tenant-b', 1),
			('tenant-c', 2)`,
	); err != nil {
		t.Fatalf("insert tenant binding fixtures: %v", err)
	}
	if _, err := g.DB().Exec(
		context.Background(),
		`INSERT INTO media_strategy_device_tenant (tenant_id, device_id, strategy_id) VALUES
			('tenant-device-only', '34020000001320000001', 1)`,
	); err != nil {
		t.Fatalf("insert tenant-device binding fixture: %v", err)
	}

	response := doMediaRouteRequest(
		t,
		http.MethodGet,
		baseURL+"/api/v1/media/strategies/1/tenant-bindings?pageNum=1&pageSize=10",
		"",
	)
	if response.status != http.StatusOK {
		t.Fatalf("expected strategy tenant binding route to pass, got status=%d body=%s", response.status, response.body)
	}
	var out mediav1.ListStrategyTenantBindingsRes
	if err := json.Unmarshal([]byte(response.body), &out); err != nil {
		t.Fatalf("expected strategy tenant binding JSON response, got body=%s err=%v", response.body, err)
	}
	if out.Total != 2 || len(out.List) != 2 {
		t.Fatalf("expected only two tenant binding rows, got total=%d list=%+v", out.Total, out.List)
	}
	if out.List[0].TenantId != "tenant-a" || out.List[1].TenantId != "tenant-b" {
		t.Fatalf("expected tenant bindings ordered by tenant ID, got %+v", out.List)
	}
	for _, item := range out.List {
		if item.StrategyId != 1 {
			t.Fatalf("expected strategy ID 1 rows only, got %+v", item)
		}
		if item.TenantId == "tenant-device-only" {
			t.Fatalf("expected tenant-device strategy binding rows to be excluded, got %+v", out.List)
		}
	}
}

// TestMediaManagementRoutesListStrategyDeviceBindingsOnlyReadsDeviceBindings verifies strategy lookup excludes tenant-device bindings.
func TestMediaManagementRoutesListStrategyDeviceBindingsOnlyReadsDeviceBindings(t *testing.T) {
	setMediaRouteTietaMock(t, true)
	setupMediaRouteSQLite(t)

	baseURL, shutdown := startMediaRouteTestServer(t, pluginhost.NewRouteMiddlewares(
		mediaRouteNoOpMiddleware,
		mediaRouteTestResponse,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
	))
	defer shutdown()

	if _, err := g.DB().Exec(
		context.Background(),
		`INSERT INTO media_strategy_device (device_id, strategy_id) VALUES
			('34020000001320000001', 1),
			('34020000001320000002', 1),
			('34020000001320000003', 2)`,
	); err != nil {
		t.Fatalf("insert device binding fixtures: %v", err)
	}
	if _, err := g.DB().Exec(
		context.Background(),
		`INSERT INTO media_strategy_device_tenant (tenant_id, device_id, strategy_id) VALUES
			('tenant-a', '34020000001320000999', 1)`,
	); err != nil {
		t.Fatalf("insert tenant-device binding fixture: %v", err)
	}

	response := doMediaRouteRequest(
		t,
		http.MethodGet,
		baseURL+"/api/v1/media/strategies/1/device-bindings?pageNum=1&pageSize=10",
		"",
	)
	if response.status != http.StatusOK {
		t.Fatalf("expected strategy device binding route to pass, got status=%d body=%s", response.status, response.body)
	}
	var out mediav1.ListStrategyDeviceBindingsRes
	if err := json.Unmarshal([]byte(response.body), &out); err != nil {
		t.Fatalf("expected strategy device binding JSON response, got body=%s err=%v", response.body, err)
	}
	if out.Total != 2 || len(out.List) != 2 {
		t.Fatalf("expected only two device binding rows, got total=%d list=%+v", out.Total, out.List)
	}
	if out.List[0].DeviceId != "34020000001320000001" || out.List[1].DeviceId != "34020000001320000002" {
		t.Fatalf("expected device bindings ordered by device ID, got %+v", out.List)
	}
	for _, item := range out.List {
		if item.StrategyId != 1 {
			t.Fatalf("expected strategy ID 1 rows only, got %+v", item)
		}
		if item.DeviceId == "34020000001320000999" {
			t.Fatalf("expected tenant-device strategy binding rows to be excluded, got %+v", out.List)
		}
	}
}

// TestMediaPluginRoutesFallbackToTietaWhenHostAuthFails verifies Tieta fallback stays inside media routes.
func TestMediaPluginRoutesFallbackToTietaWhenHostAuthFails(t *testing.T) {
	setMediaRouteTietaMock(t, true)

	var authCalls atomic.Int32
	middlewares := pluginhost.NewRouteMiddlewares(
		mediaRouteNoOpMiddleware,
		mediaRouteTestResponse,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		func(r *ghttp.Request) {
			authCalls.Add(1)
			r.Response.Status = http.StatusUnauthorized
			r.Response.Write("unauthorized")
		},
		func(r *ghttp.Request) {
			t.Fatalf("tenancy middleware should be skipped after Tieta fallback")
		},
		func(r *ghttp.Request) {
			t.Fatalf("permission middleware should be skipped after Tieta fallback")
		},
	)

	baseURL, shutdown := startMediaRouteTestServer(t, middlewares)
	defer shutdown()

	response := doMediaRouteRequest(
		t,
		http.MethodGet,
		baseURL+"/api/v1/media/strategies?pageNum=1&pageSize=1",
		"",
		map[string]string{"Authorization": "Bearer anything"},
	)
	if response.status == http.StatusUnauthorized {
		t.Fatalf("expected Tieta fallback to pass media management auth, got status=%d body=%s", response.status, response.body)
	}
	if authCalls.Load() != 1 {
		t.Fatalf("expected host Auth to be tried once before Tieta fallback, got %d calls", authCalls.Load())
	}
}

// TestMediaPluginRoutesFallbackToTietaAfterHostPermissionFailure verifies fallback after LinaPro permission denial.
func TestMediaPluginRoutesFallbackToTietaAfterHostPermissionFailure(t *testing.T) {
	setMediaRouteTietaMock(t, true)

	var (
		authCalls       atomic.Int32
		tenancyCalls    atomic.Int32
		permissionCalls atomic.Int32
	)
	middlewares := pluginhost.NewRouteMiddlewares(
		mediaRouteNoOpMiddleware,
		mediaRouteTestResponse,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		func(r *ghttp.Request) {
			authCalls.Add(1)
			r.Middleware.Next()
		},
		func(r *ghttp.Request) {
			tenancyCalls.Add(1)
			r.Middleware.Next()
		},
		func(r *ghttp.Request) {
			permissionCalls.Add(1)
			r.Response.Status = http.StatusForbidden
			r.Response.Write("forbidden")
		},
	)

	baseURL, shutdown := startMediaRouteTestServer(t, middlewares)
	defer shutdown()

	response := doMediaRouteRequest(
		t,
		http.MethodGet,
		baseURL+"/api/v1/media/strategies?pageNum=1&pageSize=1",
		"",
		map[string]string{"Authorization": "Bearer fallback-token"},
	)
	if response.status == http.StatusUnauthorized || response.status == http.StatusForbidden {
		t.Fatalf("expected Tieta fallback after permission failure, got status=%d body=%s", response.status, response.body)
	}
	if authCalls.Load() != 1 || tenancyCalls.Load() != 1 || permissionCalls.Load() != 1 {
		t.Fatalf(
			"expected host chain to fail once before fallback, got auth=%d tenancy=%d permission=%d",
			authCalls.Load(),
			tenancyCalls.Load(),
			permissionCalls.Load(),
		)
	}
}

// TestMediaPluginRoutesRejectWhenBothAuthPathsFail verifies media routes fail only after both auth paths fail.
func TestMediaPluginRoutesRejectWhenBothAuthPathsFail(t *testing.T) {
	setMediaRouteTietaMock(t, true)

	var authCalls atomic.Int32
	middlewares := pluginhost.NewRouteMiddlewares(
		mediaRouteNoOpMiddleware,
		mediaRouteTestResponse,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
		func(r *ghttp.Request) {
			authCalls.Add(1)
			r.Response.Status = http.StatusUnauthorized
			r.Response.Write("unauthorized")
		},
		mediaRouteNoOpMiddleware,
		mediaRouteNoOpMiddleware,
	)

	baseURL, shutdown := startMediaRouteTestServer(t, middlewares)
	defer shutdown()

	response := doMediaRouteRequest(
		t,
		http.MethodGet,
		baseURL+"/api/v1/media/strategies?pageNum=1&pageSize=1",
		"",
	)
	if response.status != http.StatusUnauthorized {
		t.Fatalf("expected media route auth failure, got status=%d body=%s", response.status, response.body)
	}
	if authCalls.Load() != 1 {
		t.Fatalf("expected host Auth to be tried once, got %d calls", authCalls.Load())
	}
}

// mediaRouteTestConfig controls the request-time configuration used by route tests.
type mediaRouteTestConfig struct {
	tietaBaseURL       string
	tietaMock          bool
	innerAPIKey        string
	includeInnerAPIKey bool
}

// setMediaRouteTietaMock installs a test config adapter with deterministic Tieta mock mode.
func setMediaRouteTietaMock(t *testing.T, enabled bool) {
	t.Helper()
	setMediaRouteConfig(t, mediaRouteTestConfig{tietaMock: enabled})
}

// setMediaRouteConfig installs a test config adapter with media route options.
func setMediaRouteConfig(t *testing.T, config mediaRouteTestConfig) {
	t.Helper()

	if config.tietaBaseURL == "" {
		config.tietaBaseURL = "http://tieta.invalid"
	}
	content := fmt.Sprintf(`
tieta:
  mock: %t
  baseUrl: %q
  timeout: "3s"
`, config.tietaMock, config.tietaBaseURL)
	if config.includeInnerAPIKey {
		content += fmt.Sprintf(`
innerapi:
  apiKey: %q
`, config.innerAPIKey)
	}
	adapter, err := gcfg.NewAdapterContent(content)
	if err != nil {
		t.Fatalf("create config adapter: %v", err)
	}
	cfg := g.Cfg()
	previous := cfg.GetAdapter()
	previousContent, _ := mediaRouteConfigContent.Load().(string)
	mediaRouteConfigContent.Store(content)
	cfg.SetAdapter(adapter)
	t.Cleanup(func() {
		cfg.SetAdapter(previous)
		mediaRouteConfigContent.Store(previousContent)
	})
}

func newMediaRoutePluginConfigService(t *testing.T) plugincap.ConfigService {
	t.Helper()

	content, _ := mediaRouteConfigContent.Load().(string)
	var values map[string]any
	if err := yaml.Unmarshal([]byte(content), &values); err != nil {
		t.Fatalf("parse media route config test data: %v", err)
	}
	return mediaRoutePluginConfigService{values: values}
}

type mediaRoutePluginConfigService struct {
	values map[string]any
}

func (s mediaRoutePluginConfigService) Get(_ context.Context, key string, defaultValue any) (*gvar.Var, error) {
	value, ok := lookupMediaRouteConfigValue(s.values, key)
	if !ok {
		if defaultValue == nil {
			return nil, nil
		}
		return gvar.New(defaultValue), nil
	}
	return gvar.New(value), nil
}

func (s mediaRoutePluginConfigService) Exists(_ context.Context, key string) (bool, error) {
	_, ok := lookupMediaRouteConfigValue(s.values, key)
	return ok, nil
}

func (s mediaRoutePluginConfigService) Scan(_ context.Context, key string, target any) error {
	value, ok := lookupMediaRouteConfigValue(s.values, key)
	if !ok {
		return nil
	}
	payload, err := yaml.Marshal(value)
	if err != nil {
		return err
	}
	return yaml.Unmarshal(payload, target)
}

func (s mediaRoutePluginConfigService) String(ctx context.Context, key string, defaultValue string) (string, error) {
	value, err := s.Get(ctx, key, defaultValue)
	if err != nil {
		return "", err
	}
	if value == nil || value.IsNil() {
		return defaultValue, nil
	}
	raw := value.String()
	if strings.TrimSpace(raw) == "" {
		return defaultValue, nil
	}
	return raw, nil
}

func (s mediaRoutePluginConfigService) Bool(ctx context.Context, key string, defaultValue bool) (bool, error) {
	value, err := s.Get(ctx, key, defaultValue)
	if err != nil {
		return false, err
	}
	if value == nil || value.IsNil() {
		return defaultValue, nil
	}
	return value.Bool(), nil
}

func (s mediaRoutePluginConfigService) Int(ctx context.Context, key string, defaultValue int) (int, error) {
	value, err := s.Get(ctx, key, defaultValue)
	if err != nil {
		return 0, err
	}
	if value == nil || value.IsNil() {
		return defaultValue, nil
	}
	return value.Int(), nil
}

func (s mediaRoutePluginConfigService) Duration(ctx context.Context, key string, defaultValue time.Duration) (time.Duration, error) {
	value, err := s.Get(ctx, key, defaultValue)
	if err != nil {
		return 0, err
	}
	if value == nil || value.IsNil() {
		return defaultValue, nil
	}
	raw := strings.TrimSpace(value.String())
	if raw == "" {
		return defaultValue, nil
	}
	duration, err := time.ParseDuration(raw)
	if err != nil {
		return 0, err
	}
	return duration, nil
}

func lookupMediaRouteConfigValue(values map[string]any, key string) (any, bool) {
	if values == nil {
		return nil, false
	}
	current := any(values)
	for _, part := range strings.Split(key, ".") {
		mapped, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		current, ok = mapped[part]
		if !ok {
			return nil, false
		}
	}
	return current, true
}

// mediaRouteNoOpMiddleware continues the route middleware chain in tests.
func mediaRouteNoOpMiddleware(r *ghttp.Request) {
	r.Middleware.Next()
}

// startMediaRouteTestServer starts an ephemeral GoFrame server with media plugin routes.
func startMediaRouteTestServer(t *testing.T, middlewares pluginhost.RouteMiddlewares) (string, func()) {
	t.Helper()

	server := g.Server(fmt.Sprintf("media-route-test-%d", time.Now().UnixNano()))
	server.SetDumpRouterMap(false)
	server.SetPort(0)
	hostServices := &mediaRouteHostServices{
		bizCtx: mediaRouteBizCtx{},
		cache:  newMediaRouteCache(),
		plugins: mediaRoutePluginServices{
			config: newMediaRoutePluginConfigService(t),
		},
	}
	server.Group("/", func(group *ghttp.RouterGroup) {
		registrar := &mediaRouteHTTPRegistrar{
			routes:            newMediaRouteRegistrar(group, middlewares),
			globalMiddlewares: &mediaRouteCountingGlobalMiddlewares{},
			services:          hostServices,
		}
		if err := registerRoutes(context.Background(), registrar); err != nil {
			t.Fatalf("register media routes: %v", err)
		}
	})
	if err := server.Start(); err != nil {
		t.Fatalf("start server: %v", err)
	}
	time.Sleep(100 * time.Millisecond)

	return fmt.Sprintf("http://127.0.0.1:%d", server.GetListenedPort()), func() {
		if err := server.Shutdown(); err != nil {
			t.Fatalf("shutdown server: %v", err)
		}
	}
}

// setupMediaRouteSQLite installs a minimal media schema for route-level controller tests.
func setupMediaRouteSQLite(t *testing.T) {
	t.Helper()

	originalConfig := gdb.GetAllConfig()
	dbPath := t.TempDir() + "/media-route.db"
	if err := gdb.SetConfig(gdb.Config{
		"default": {
			{Link: "sqlite::@file(" + dbPath + ")"},
		},
	}); err != nil {
		t.Fatalf("set sqlite config: %v", err)
	}
	t.Cleanup(func() {
		if err := gdb.SetConfig(originalConfig); err != nil {
			t.Fatalf("restore db config: %v", err)
		}
	})

	statements := []string{
		`CREATE TABLE media_strategy (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			strategy TEXT NOT NULL,
			"global" INTEGER NOT NULL DEFAULT 0,
			enable INTEGER NOT NULL DEFAULT 1,
			creator_id INTEGER,
			create_time TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updater_id INTEGER,
			update_time TEXT
		)`,
		`CREATE TABLE media_strategy_device (device_id TEXT PRIMARY KEY, strategy_id INTEGER NOT NULL)`,
		`CREATE TABLE media_strategy_tenant (tenant_id TEXT PRIMARY KEY, strategy_id INTEGER NOT NULL)`,
		`CREATE TABLE media_strategy_device_tenant (tenant_id TEXT NOT NULL, device_id TEXT NOT NULL, strategy_id INTEGER NOT NULL, PRIMARY KEY (tenant_id, device_id))`,
		`CREATE TABLE media_device_node (device_id TEXT NOT NULL, channel_id TEXT NOT NULL, node_num INTEGER NOT NULL)`,
		`CREATE TABLE media_node (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			node_num INTEGER NOT NULL,
			name TEXT NOT NULL,
			qn_url TEXT NOT NULL,
			basic_url TEXT NOT NULL,
			dn_url TEXT NOT NULL,
			creator_id INTEGER,
			create_time TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updater_id INTEGER,
			update_time TEXT
		)`,
		`CREATE TABLE media_tenant_stream_config (tenant_id TEXT PRIMARY KEY)`,
		`CREATE TABLE media_tenant_white (tenant_id TEXT NOT NULL, ip TEXT NOT NULL, enable INTEGER NOT NULL, PRIMARY KEY (tenant_id, ip))`,
		`CREATE TABLE media_stream_alias (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			alias TEXT NOT NULL,
			auto_remove INTEGER NOT NULL DEFAULT 0,
			stream_path TEXT NOT NULL DEFAULT '',
			device_id TEXT NOT NULL,
			channel_id TEXT NOT NULL,
			create_time TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
	}
	for _, statement := range statements {
		if _, err := g.DB().Exec(context.Background(), statement); err != nil {
			t.Fatalf("exec sqlite schema: %v", err)
		}
	}
}

// mediaRouteTestResponse writes controller results for route boundary tests.
func mediaRouteTestResponse(r *ghttp.Request) {
	r.Middleware.Next()
	if r.Response.BufferLength() > 0 || r.Response.BytesWritten() > 0 {
		return
	}
	if err := r.GetError(); err != nil {
		status := r.Response.Status
		if status == 0 {
			status = http.StatusInternalServerError
		}
		r.Response.Status = status
		r.Response.WriteJson(g.Map{"message": err.Error()})
		return
	}
	response := r.GetHandlerResponse()
	if response != nil {
		r.Response.WriteJson(response)
	}
}

// doMediaRouteRequest sends one JSON request to the media route test server.
func doMediaRouteRequest(
	t *testing.T,
	method string,
	targetURL string,
	body string,
	headers ...map[string]string,
) mediaRouteHTTPResponse {
	t.Helper()

	requestBody := strings.NewReader(body)
	request, err := http.NewRequest(method, targetURL, requestBody)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	for _, headerSet := range headers {
		for key, value := range headerSet {
			request.Header.Set(key, value)
		}
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("perform request: %v", err)
	}
	defer func() {
		if closeErr := response.Body.Close(); closeErr != nil {
			t.Fatalf("close response body: %v", closeErr)
		}
	}()
	responseBody, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	return mediaRouteHTTPResponse{status: response.StatusCode, body: string(responseBody)}
}
