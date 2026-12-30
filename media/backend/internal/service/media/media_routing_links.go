// This file forwards Tieta routing decisions without re-encoding either body.
// Only the validated request identity and the upstream success code affect caching.

package media

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"lina-core/pkg/bizerr"
	"lina-core/pkg/logger"
	"lina-plugin-media/backend/internal/service/media/internal/routingcache"
)

// tietaRoutingEndpoint is relative to the configured Tieta service root.
const tietaRoutingEndpoint = "/open-apis/video/routing/links"

// RoutingLinksOutput preserves the upstream status and JSON bytes.
type RoutingLinksOutput struct {
	Status int
	Body   []byte
}

// RoutingLinks scopes routing decisions to the exact upstream and caller.
func (s *serviceImpl) RoutingLinks(ctx context.Context, authorization string, body []byte) (*RoutingLinksOutput, error) {
	token := normalizeTietaToken(authorization)
	if token == "" || strings.EqualFold(token, "Bearer") {
		return nil, bizerr.NewCode(CodeMediaTietaTokenRequired)
	}
	baseURL, err := tietaBaseURL(ctx, s.configSvc)
	if err != nil {
		return nil, bizerr.WrapCode(err, CodeMediaRoutingFailed)
	}
	url := strings.TrimRight(baseURL, "/") + tietaRoutingEndpoint
	key, err := routingLinksKey(url, token, body)
	if err != nil {
		return nil, err
	}
	if cached := routingcache.Get(ctx, s.cacheSvc, key); cached != nil {
		return &RoutingLinksOutput{Status: http.StatusOK, Body: cached}, nil
	}

	client := newTietaHTTPClient(ctx, s.configSvc, token)
	client.SetContentType("application/json").SetRedirectLimit(0)
	response, err := client.Post(ctx, url, body)
	if err != nil {
		return nil, bizerr.WrapCode(err, CodeMediaRoutingFailed)
	}
	defer func() {
		if err := response.Close(); err != nil {
			logger.Warningf(ctx, "关闭铁塔路由响应失败: %v", err)
		}
	}()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, bizerr.WrapCode(err, CodeMediaRoutingFailed)
	}
	if response.StatusCode == http.StatusOK {
		routingcache.Set(ctx, s.cacheSvc, key, raw)
	}
	return &RoutingLinksOutput{Status: response.StatusCode, Body: raw}, nil
}

// routingLinksKey validates the actual JSON, not values merged from query parameters.
// Normalize only the cache identity, retaining any extra upstream parameters in it.
func routingLinksKey(url, token string, body []byte) (string, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		return "", bizerr.NewCode(CodeMediaRoutingRequestInvalid)
	}
	for _, name := range []string{"entryNodeId", "sourceNodeId"} {
		if _, err := strconv.Atoi(string(fields[name])); err != nil {
			return "", bizerr.NewCode(CodeMediaRoutingRequestInvalid)
		}
	}
	if all, ok := fields["all"]; !ok {
		fields["all"] = json.RawMessage("0")
	} else if string(all) != "0" && string(all) != "1" {
		return "", bizerr.NewCode(CodeMediaRoutingRequestInvalid)
	}
	identity, err := json.Marshal(fields)
	if err != nil {
		return "", bizerr.WrapCode(err, CodeMediaRoutingRequestInvalid)
	}
	sum := sha256.Sum256([]byte(url + "\x00" + token + "\x00" + string(identity)))
	return hex.EncodeToString(sum[:]), nil
}
