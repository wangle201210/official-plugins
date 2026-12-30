// This file documents the Tieta routing protocol. The controller forwards the
// original JSON so that optional fields and numeric representations survive.

package v1

import "github.com/gogf/gf/v2/frame/g"

// RoutingLinksReq requests the gateway's routing decision for one node pair.
type RoutingLinksReq struct {
	g.Meta       `path:"/video/routing/links" method:"post" tags:"内部接口" summary:"获取取流路由决策" dc:"按入口节点和摄像头接入节点请求铁塔路由决策。Authorization 传入铁塔 Bearer 令牌，原样返回铁塔响应，成功结果缓存三分钟。" access:"public" security:"TietaBearerAuth" required:"true"`
	InnerApiKey  string `json:"X-Inner-Api-Key" in:"header" dc:"内部接口密钥，显式配置 innerapi.apiKey 为空时可不传" eg:"media"`
	EntryNodeId  int    `json:"entryNodeId" v:"required|integer" dc:"入口节点 ID，即请求取流的节点" eg:"4"`
	SourceNodeId int    `json:"sourceNodeId" v:"required|integer" dc:"取流节点 ID，即摄像头接入节点" eg:"12"`
	All          int    `json:"all" v:"in:0,1" dc:"0 仅返回当前采用的链路（默认），1 返回全部候选链路" eg:"0"`
}

// RoutingLinksRes describes the unwrapped upstream response.
type RoutingLinksRes struct {
	Code int               `json:"code" dc:"铁塔业务码，0 为成功，其他值为错误码" eg:"0"`
	Msg  string            `json:"msg" dc:"铁塔返回信息" eg:"成功"`
	Data *RoutingLinksData `json:"data" nullable:"true" dc:"本次路由决策结果" eg:"{}"`
}

// RoutingLinksData contains the upstream node identifiers and ordered links.
type RoutingLinksData struct {
	g.Meta       `nullable:"true" dc:"路由决策结果，错误时可为空"`
	EntryNodeId  string        `json:"entryNodeId" dc:"入口节点 ID" eg:"4"`
	SourceNodeId string        `json:"sourceNodeId" dc:"取流节点 ID" eg:"12"`
	Links        []RoutingLink `json:"links" dc:"按得分降序排列的直连与中继链路" eg:"[]"`
}

// RoutingLink describes one direct or one-hop path from source to entry.
type RoutingLink struct {
	LinkId        string   `json:"linkId" dc:"链路标识，DIRECT 表示直连，RELAY 表示中继" eg:"RELAY:12>17>4"`
	Relay         bool     `json:"relay" dc:"是否经过中继节点" eg:"true"`
	Path          []string `json:"path" dc:"从取流节点到入口节点依次经过的节点 ID" eg:"[\"12\",\"17\",\"4\"]"`
	RelayNodeId   *string  `json:"relayNodeId" nullable:"true" dc:"中继节点 ID，直连时为 null" eg:"17"`
	Score         float64  `json:"score" dc:"链路得分，范围 0 至 100" eg:"62.35"`
	DispatchRatio float64  `json:"dispatchRatio" dc:"网关分发权重，范围 0 至 1" eg:"0.57"`
}
