// Package routingcache stores Tieta JSON in the host cache. A normal decision
// fits in one value. Large candidate lists use bounded batches and a last-written index
// so concurrent refreshes and partial writes cannot mix different responses.
package routingcache

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"lina-core/pkg/logger"
	"lina-core/pkg/plugin/capability/cachecap"
)

const (
	namespace = "tieta-routing-links"
	ttl       = 3 * time.Minute
	// The host accepts at most 4096 bytes per string, including encoded chunks.
	valueLimit = 4096
	// Encode complete triples so every chunk can be decoded independently.
	rawChunkSize = valueLimit / 4 * 3
	chunkPrefix  = "parts:"
)

// Get returns an unexpired response, or nil to query Tieta again on any miss.
func Get(ctx context.Context, cache cachecap.Service, key string) []byte {
	item, found, err := cache.Get(ctx, namespace, key)
	if err != nil {
		logger.Warningf(ctx, "读取铁塔路由缓存失败: %v", err)
		return nil
	}
	if !found || item == nil {
		return nil
	}
	index, chunked := strings.CutPrefix(item.Value, chunkPrefix)
	if !chunked {
		raw := []byte(item.Value)
		if successful(raw) {
			return raw
		}
		return nil
	}

	version, size, ok := strings.Cut(index, ":")
	count, err := strconv.Atoi(size)
	if !ok || err != nil || count < 1 || len(version) != sha256.Size*2 {
		return nil
	}
	// Allocate only the next batch, even if a damaged index reports a huge count.
	var raw []byte
	for start := 0; start < count; {
		keys := make([]string, min(count-start, cachecap.MaxBatchKeys))
		for i := range keys {
			keys[i] = version + ":" + strconv.Itoa(start+i)
		}
		parts, err := cache.GetMany(ctx, cachecap.GetManyInput{Namespace: namespace, Keys: keys})
		if err != nil {
			logger.Warningf(ctx, "读取铁塔路由缓存分片失败: %v", err)
			return nil
		}
		if parts == nil {
			return nil
		}
		for _, partKey := range keys {
			part := parts.Items[partKey]
			if part == nil {
				return nil
			}
			raw, err = base64.StdEncoding.AppendDecode(raw, []byte(part.Value))
			if err != nil {
				return nil
			}
		}
		start += len(keys)
	}
	if version != chunkVersion(key, raw) {
		return nil
	}
	return raw
}

// successful reads just the status code. A missing or null code is not a success.
func successful(raw []byte) bool {
	var envelope struct {
		Code *int `json:"code"`
	}
	return json.Unmarshal(raw, &envelope) == nil && envelope.Code != nil && *envelope.Code == 0
}

// Set publishes a success for a fixed TTL. Cache failures never hide the response.
func Set(ctx context.Context, cache cachecap.Service, key string, raw []byte) {
	if !successful(raw) {
		return
	}
	var value string
	if len(raw) <= valueLimit {
		value = string(raw)
	} else {
		version := chunkVersion(key, raw)
		count := (len(raw) + rawChunkSize - 1) / rawChunkSize
		for start := 0; start < count; {
			items := make([]cachecap.SetManyItem, min(count-start, cachecap.MaxBatchKeys))
			for i := range items {
				offset := (start + i) * rawChunkSize
				items[i] = cachecap.SetManyItem{
					Key:   version + ":" + strconv.Itoa(start+i),
					Value: base64.StdEncoding.EncodeToString(raw[offset:min(offset+rawChunkSize, len(raw))]),
					TTL:   ttl,
				}
			}
			if _, err := cache.SetMany(ctx, cachecap.SetManyInput{Namespace: namespace, Items: items}); err != nil {
				logger.Warningf(ctx, "写入铁塔路由缓存分片失败: %v", err)
				return
			}
			start += len(items)
		}
		value = chunkPrefix + version + ":" + strconv.Itoa(count)
	}
	if _, err := cache.Set(ctx, namespace, key, value, ttl); err != nil {
		logger.Warningf(ctx, "写入铁塔路由缓存失败: %v", err)
	}
}

// chunkVersion binds the batch to both the authorized request and the exact bytes.
func chunkVersion(key string, raw []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(append([]byte(key), raw...)))
}
