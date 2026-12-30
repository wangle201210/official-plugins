// This file forwards the original routing JSON after the inner API key gate.
// Writing the body directly prevents the host from adding a second envelope.

package mediaopen

import (
	"context"

	"github.com/gogf/gf/v2/net/ghttp"

	"lina-plugin-media/backend/api/mediaopen/v1"
)

// RoutingLinks passes only the upstream credential and the original JSON body.
func (c *ControllerV1) RoutingLinks(ctx context.Context, _ *v1.RoutingLinksReq) (res *v1.RoutingLinksRes, err error) {
	r := ghttp.RequestFromCtx(ctx)
	out, err := c.mediaSvc.RoutingLinks(ctx, r.GetHeader("Authorization"), r.GetBody())
	if err != nil {
		return nil, err
	}
	r.Response.Status = out.Status
	r.Response.WriteJson(out.Body)
	return nil, nil
}
