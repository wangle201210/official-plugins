// This file implements the Tieta HTTP client used by token-based media authorization.

package media

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/gogf/gf/v2/container/gvar"
	"github.com/gogf/gf/v2/encoding/gjson"
	"github.com/gogf/gf/v2/errors/gerror"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/gclient"

	"lina-core/pkg/bizerr"
	"lina-core/pkg/logger"
	"lina-core/pkg/plugin/capability/plugincap"
)

// Tieta configuration keys and response constants.
const (
	tietaConfigBaseURLKey             = "tieta.baseUrl"
	tietaConfigMockKey                = "tieta.mock"
	tietaConfigTimeoutKey             = "tieta.timeout"
	tietaUserInfoEndpoint             = "open-apis/user/info"
	tietaTenantDeviceEndpointTemplate = "open-apis/video/device/queryDevicePerm/%s/%s"
	tietaAuthorizationPrefix          = "Bearer "
	tietaDefaultTimeout               = 3 * time.Second
	tietaMockTenantID                 = "1"
	tietaUserCacheNamespace           = "tieta-user"
	tietaUserCacheKeyPrefix           = "token:"
	tietaUserCacheTTL                 = time.Minute
	tietaHTTPMethodGet                = "GET"
	tietaHTTPMethodPost               = "POST"
	tietaUserInfoSuccessCode          = 200
	tietaTenantDeviceSuccessCode      = 0
)

var (
	// mediaTietaClient is replaceable by unit tests.
	mediaTietaClient tietaClient = &httpTietaClient{}
)

// parseTietaToken mirrors HotGo's Tieta-token fallback parsing inside the
// media plugin boundary instead of extending host authentication contracts.
func parseTietaToken(ctx context.Context, configSvc plugincap.ConfigService, header string) (*TietaUser, error) {
	return mediaTietaClient.UserInfoByToken(ctx, configSvc, header)
}

// authenticateCachedTietaToken validates a Tieta token and caches successful
// user-info responses for one minute through the host-published cache backend.
func authenticateCachedTietaToken(
	ctx context.Context,
	cacheSvc mediaCache,
	configSvc plugincap.ConfigService,
	token string,
) (*TietaUser, error) {
	normalizedToken := normalizeTietaToken(token)
	if normalizedToken == "" {
		return nil, bizerr.NewCode(CodeMediaTietaTokenRequired)
	}
	if user, found := getCachedTietaUser(ctx, cacheSvc, normalizedToken); found {
		return user, nil
	}

	user, err := parseTietaToken(ctx, configSvc, normalizedToken)
	if err != nil {
		return nil, err
	}
	if user == nil || user.Id <= 0 {
		return nil, bizerr.NewCode(CodeMediaTietaTokenInvalid, bizerr.P("message", "用户信息为空"))
	}
	setCachedTietaUser(ctx, cacheSvc, normalizedToken, user)
	return user, nil
}

// getCachedTietaUser reads one cached Tieta user snapshot. Cache failures are
// intentionally non-fatal so an unavailable cache does not block authentication.
func getCachedTietaUser(ctx context.Context, cacheSvc mediaCache, token string) (*TietaUser, bool) {
	if cacheSvc == nil {
		return nil, false
	}
	item, found, err := cacheSvc.Get(ctx, tietaUserCacheNamespace, tietaUserCacheKey(token))
	if err != nil {
		logger.Warningf(ctx, "读取铁塔用户缓存失败: %v", err)
		return nil, false
	}
	if !found || item == nil || strings.TrimSpace(item.Value) == "" {
		return nil, false
	}
	var user TietaUser
	if err := json.Unmarshal([]byte(item.Value), &user); err != nil {
		logger.Warningf(ctx, "解析铁塔用户缓存失败: %v", err)
		return nil, false
	}
	if user.Id <= 0 {
		return nil, false
	}
	// Tenant identity always comes from the upstream customer code, including cache hits.
	user.TenantId = strings.TrimSpace(user.CustomerCode)
	return &user, true
}

// setCachedTietaUser stores one successful Tieta user-info response with a
// short TTL. Cache write failures are logged and do not fail authentication.
func setCachedTietaUser(ctx context.Context, cacheSvc mediaCache, token string, user *TietaUser) {
	if cacheSvc == nil || user == nil || user.Id <= 0 {
		return
	}
	payload, err := json.Marshal(user)
	if err != nil {
		logger.Warningf(ctx, "序列化铁塔用户缓存失败: %v", err)
		return
	}
	if _, err = cacheSvc.Set(ctx, tietaUserCacheNamespace, tietaUserCacheKey(token), string(payload), tietaUserCacheTTL); err != nil {
		logger.Warningf(ctx, "写入铁塔用户缓存失败: %v", err)
	}
}

// tietaUserCacheKey builds a bounded cache key from the normalized token.
func tietaUserCacheKey(token string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(token)))
	return tietaUserCacheKeyPrefix + hex.EncodeToString(sum[:])
}

// tietaClient defines the Tieta operations used by media services.
type tietaClient interface {
	UserInfoByToken(ctx context.Context, configSvc plugincap.ConfigService, token string) (*TietaUser, error)
	CheckTenantHasDevice(ctx context.Context, configSvc plugincap.ConfigService, token string, tenantID string, deviceID string) (bool, error)
}

// httpTietaClient implements tietaClient with GoFrame HTTP client.
type httpTietaClient struct{}

// UserInfoByToken validates one Tieta token and returns the corresponding user identity.
func (c *httpTietaClient) UserInfoByToken(
	ctx context.Context,
	configSvc plugincap.ConfigService,
	token string,
) (*TietaUser, error) {
	normalizedToken := normalizeTietaToken(token)
	if normalizedToken == "" {
		return nil, bizerr.NewCode(CodeMediaTietaTokenRequired)
	}
	if isTietaMock(ctx, configSvc) {
		return mockTietaUser(normalizedToken), nil
	}

	result, err := c.call(ctx, configSvc, normalizedToken, tietaHTTPMethodPost, tietaUserInfoEndpoint, nil)
	if err != nil {
		return nil, bizerr.WrapCode(err, CodeMediaTietaUserInfoFailed)
	}

	var response tietaUserResponse
	responseBody := result.String()
	logger.Info(ctx, "解析铁塔用户信息 responseBody: %v", responseBody)
	if err = gjson.Unmarshal([]byte(responseBody), &response); err != nil {
		return nil, bizerr.WrapCode(err, CodeMediaTietaUserInfoInvalid)
	}
	if response.Code != tietaUserInfoSuccessCode {
		return nil, bizerr.NewCode(CodeMediaTietaTokenInvalid, bizerr.P("message", response.Msg))
	}
	if response.Data == nil || response.Data.ID <= 0 {
		return nil, bizerr.NewCode(CodeMediaTietaTokenInvalid, bizerr.P("message", "用户信息为空"))
	}

	user := buildTietaUser(response.Data)
	return user, nil
}

// CheckTenantHasDevice checks whether one Tieta tenant can access a device.
func (c *httpTietaClient) CheckTenantHasDevice(
	ctx context.Context,
	configSvc plugincap.ConfigService,
	token string,
	tenantID string,
	deviceID string,
) (bool, error) {
	normalizedTenantID, err := normalizeTenantID(tenantID)
	if err != nil {
		return false, err
	}
	normalizedDeviceID, err := normalizeDeviceID(deviceID)
	if err != nil {
		return false, err
	}
	normalizedToken := normalizeTietaToken(token)
	if normalizedToken == "" {
		return false, bizerr.NewCode(CodeMediaTietaTokenRequired)
	}
	if isTietaMock(ctx, configSvc) {
		logger.Infof(ctx, "铁塔 mock 模式: 租户设备权限通过 tenant=%s device=%s", normalizedTenantID, normalizedDeviceID)
		return true, nil
	}

	deviceType, upstreamDeviceID := splitTietaDeviceID(normalizedDeviceID)
	endpoint := fmt.Sprintf(tietaTenantDeviceEndpointTemplate, deviceType, upstreamDeviceID)
	result, err := c.call(ctx, configSvc, normalizedToken, tietaHTTPMethodPost, endpoint, nil)
	if err != nil {
		return false, bizerr.WrapCode(err, CodeMediaTietaDevicePermissionFailed)
	}

	var response tietaTenantDeviceResponse
	responseBody := result.String()
	if err = gjson.Unmarshal([]byte(responseBody), &response); err != nil {
		return false, bizerr.WrapCode(err, CodeMediaTietaDevicePermissionInvalid)
	}
	if response.Code != tietaTenantDeviceSuccessCode {
		return false, bizerr.NewCode(CodeMediaTietaDevicePermissionDenied, bizerr.P("message", response.Msg))
	}
	return response.Data, nil
}

// newTietaHTTPClient applies the same timeout and bearer header to all Tieta operations.
func newTietaHTTPClient(ctx context.Context, configSvc plugincap.ConfigService, token string) *gclient.Client {
	client := g.Client()
	client.SetTimeout(tietaTimeout(ctx, configSvc))
	client.SetHeader("Authorization", tietaAuthorizationPrefix+token)
	return client
}

// call invokes one Tieta HTTP endpoint and parses the JSON response.
func (c *httpTietaClient) call(
	ctx context.Context,
	configSvc plugincap.ConfigService,
	token string,
	method string,
	endpoint string,
	requestBody any,
) (*gjson.Json, error) {
	baseURL, err := tietaBaseURL(ctx, configSvc)
	if err != nil {
		return nil, err
	}
	requestURL := strings.TrimRight(baseURL, "/") + "/" + strings.TrimLeft(endpoint, "/")

	client := newTietaHTTPClient(ctx, configSvc, token)

	var response *gclient.Response
	switch method {
	case tietaHTTPMethodPost:
		response, err = client.Post(ctx, requestURL, requestBody)
	case tietaHTTPMethodGet:
		response, err = client.Get(ctx, requestURL)
	default:
		return nil, gerror.Newf("unsupported Tieta request method: %s", method)
	}
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := response.Close(); closeErr != nil {
			logger.Warningf(ctx, "关闭铁塔响应体失败: %v", closeErr)
		}
	}()

	responseBody := response.ReadAll()
	result, err := gjson.LoadJson(responseBody)
	if err != nil {
		return nil, gerror.Wrapf(err, "parse Tieta response failed: %s", responseBody)
	}
	return result, nil
}

// buildTietaUser maps one raw Tieta user payload into the media identity structure.
func buildTietaUser(info *tietaUserInfo) *TietaUser {
	if info == nil {
		return nil
	}
	return &TietaUser{
		Id:           info.ID,
		DeptId:       info.DeptId,
		Username:     strings.TrimSpace(info.UserName),
		RealName:     strings.TrimSpace(info.NickName),
		Mobile:       strings.TrimSpace(info.Phone),
		UserType:     strings.TrimSpace(info.UserType),
		CustomerCode: strings.TrimSpace(info.CustomerCode),
		CustomerName: strings.TrimSpace(info.CustomerName),
		TenantId:     strings.TrimSpace(info.CustomerCode),
		DeptName:     strings.TrimSpace(info.DeptName),
		RegionCode:   info.RegionCode,
		OrgId:        info.OrgID,
		Enable:       info.Enable,
	}
}

// tietaBaseURL returns the configured upstream Tieta base URL.
func tietaBaseURL(ctx context.Context, configSvc plugincap.ConfigService) (string, error) {
	if configSvc == nil {
		return "", bizerr.NewCode(CodeMediaTietaBaseURLMissing)
	}
	baseURL, err := configSvc.String(ctx, tietaConfigBaseURLKey, "")
	if err != nil {
		return "", gerror.Wrap(err, "read Tieta base URL config failed")
	}
	baseURL = strings.TrimSpace(baseURL)
	if baseURL == "" {
		return "", bizerr.NewCode(CodeMediaTietaBaseURLMissing)
	}
	return baseURL, nil
}

// tietaTimeout returns the configured Tieta HTTP timeout.
func tietaTimeout(ctx context.Context, configSvc plugincap.ConfigService) time.Duration {
	if configSvc == nil {
		return tietaDefaultTimeout
	}
	value, err := configSvc.Get(ctx, tietaConfigTimeoutKey, nil)
	if err != nil {
		logger.Warningf(ctx, "读取铁塔 timeout 配置失败，使用默认值: %v", err)
		return tietaDefaultTimeout
	}
	if configValueMissing(value) {
		return tietaDefaultTimeout
	}
	raw := strings.TrimSpace(value.String())
	if raw == "" {
		return tietaDefaultTimeout
	}
	timeout, err := time.ParseDuration(raw)
	if err != nil || timeout <= 0 {
		logger.Warningf(ctx, "铁塔 timeout 配置无效，使用默认值: value=%s err=%v", raw, err)
		return tietaDefaultTimeout
	}
	return timeout
}

// isTietaMock reports whether Tieta mock mode is enabled.
func isTietaMock(ctx context.Context, configSvc plugincap.ConfigService) bool {
	if configSvc == nil {
		return false
	}
	enabled, err := configSvc.Bool(ctx, tietaConfigMockKey, false)
	if err != nil {
		logger.Warningf(ctx, "读取铁塔 mock 配置失败，按关闭处理: %v", err)
		return false
	}
	return enabled
}

// normalizeTietaToken removes the optional Bearer prefix from a Tieta token.
func normalizeTietaToken(token string) string {
	trimmed := strings.TrimSpace(token)
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(strings.ToLower(trimmed), strings.ToLower(tietaAuthorizationPrefix)) {
		trimmed = strings.TrimSpace(trimmed[len(tietaAuthorizationPrefix):])
	}
	return trimmed
}

// splitTietaDeviceID maps device IDs like "uav_123" to Tieta's device type and device ID pair.
func splitTietaDeviceID(deviceID string) (deviceType string, upstreamDeviceID string) {
	parts := strings.SplitN(strings.TrimSpace(deviceID), "_", 2)
	if len(parts) == 1 {
		return "", parts[0]
	}
	return parts[0], parts[1]
}

// configValueMissing reports whether a GoFrame config lookup returned no concrete value.
func configValueMissing(value *gvar.Var) bool {
	return value == nil || value.IsNil()
}

// mockTietaUser returns a deterministic Tieta user for local development and tests.
func mockTietaUser(token string) *TietaUser {
	tenantID := strings.TrimSpace(token)
	if tenantID == "" || strings.EqualFold(tenantID, "mock") {
		tenantID = tietaMockTenantID
	}
	return &TietaUser{
		Id:           13,
		DeptId:       100,
		Username:     "wj530",
		RealName:     "王杰",
		Mobile:       "18213268117",
		UserType:     "00",
		CustomerCode: tenantID,
		CustomerName: "四川铁塔",
		TenantId:     tenantID,
		DeptName:     "湖南铁塔",
		Enable:       true,
	}
}
