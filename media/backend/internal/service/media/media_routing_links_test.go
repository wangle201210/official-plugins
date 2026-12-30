// This file checks fixed TTL, shared cache reads, and recovery from missing
// routing fragments and cache failures against a local HTTP upstream.

package media

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"lina-core/pkg/plugin/capability/cachecap"
)

// routingTestCache simulates the host expiring a key without a wall-clock wait.
type routingTestCache struct {
	*memoryRouteMemoryCache
	elapsed     time.Duration
	expires     time.Duration
	unavailable bool
}

// Get returns only live routing entries and can simulate a backend outage.
func (c *routingTestCache) Get(ctx context.Context, namespace, key string) (*cachecap.CacheItem, bool, error) {
	if c.unavailable {
		return nil, false, errors.New("cache offline")
	}
	if c.elapsed >= c.expires {
		return nil, false, nil
	}
	return c.memoryRouteMemoryCache.Get(ctx, namespace, key)
}

// Set records the expiration deadline assigned by the service.
func (c *routingTestCache) Set(ctx context.Context, namespace, key, value string, ttl time.Duration) (*cachecap.CacheItem, error) {
	if c.unavailable {
		return nil, errors.New("cache offline")
	}
	c.expires = c.elapsed + ttl
	return c.memoryRouteMemoryCache.Set(ctx, namespace, key, value, ttl)
}

// GetMany enforces the same batch bound as the host adapter.
func (c *routingTestCache) GetMany(ctx context.Context, in cachecap.GetManyInput) (*cachecap.GetManyOutput, error) {
	if len(in.Keys) > cachecap.MaxBatchKeys {
		return nil, errors.New("too many cache keys")
	}
	return c.memoryRouteMemoryCache.GetMany(ctx, in)
}

// SetMany checks every fragment's TTL and the number of keys in each write.
func (c *routingTestCache) SetMany(ctx context.Context, in cachecap.SetManyInput) (*cachecap.SetManyOutput, error) {
	if len(in.Items) > cachecap.MaxBatchKeys {
		return nil, errors.New("too many cache items")
	}
	for _, item := range in.Items {
		if item.TTL != 3*time.Minute {
			return nil, errors.New("incorrect fragment TTL")
		}
	}
	return c.memoryRouteMemoryCache.SetMany(ctx, in)
}

// TestRoutingLinksCache checks that hits do not renew the three-minute lifetime.
func TestRoutingLinksCache(t *testing.T) {
	for _, size := range []int{0, 3000, 60000} {
		t.Run(fmt.Sprintf("padding-%d", size), func(t *testing.T) {
			var (
				cache  = &routingTestCache{memoryRouteMemoryCache: newMemoryRouteMemoryCache()}
				calls  atomic.Int32
				body   = []byte(`{"entryNodeId":4,"sourceNodeId":12,"all":1}`)
				result = `{"code":0,"msg":"","data":{"links":[]},"extra":"` + strings.Repeat("铁塔", size) + `"}`
			)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if _, err := io.Copy(io.Discard, r.Body); err != nil {
					t.Errorf("read routing request: %v", err)
					return
				}
				calls.Add(1)
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Content-Length", fmt.Sprint(len(result)))
				if _, err := io.WriteString(w, result); err != nil {
					t.Errorf("write routing decision: %v", err)
				}
			}))
			t.Cleanup(upstream.Close)
			config := mediaTestConfig{values: map[string]any{"tieta": map[string]any{"baseUrl": upstream.URL}}}
			check := func(elapsed time.Duration, wantCalls int32) {
				t.Helper()
				cache.elapsed = elapsed
				// Simulate independent instances backed by the same host cache.
				svc, err := New(newTestMediaBizCtx(), cache, config)
				if err != nil {
					t.Fatal(err)
				}
				out, err := svc.RoutingLinks(t.Context(), "Bearer test-token", body)
				if err != nil || out.Status != http.StatusOK || string(out.Body) != result || calls.Load() != wantCalls {
					t.Fatalf("at %s, err=%v calls=%d, want intact response and %d calls", elapsed, err, calls.Load(), wantCalls)
				}
			}
			check(0, 1)
			if cache.lastTTL != 3*time.Minute || strings.Contains(cache.lastKey, "test-token") {
				t.Fatalf("unexpected routing cache key or TTL: %q %s", cache.lastKey, cache.lastTTL)
			}
			check(3*time.Minute-time.Nanosecond, 1)
			check(3*time.Minute, 2)
			missingSuffix := ":0"
			if len(cache.items) > cachecap.MaxBatchKeys+1 {
				missingSuffix = fmt.Sprintf(":%d", cachecap.MaxBatchKeys)
			}
			for key, item := range cache.items {
				if len(item.Value) > 4096 {
					t.Fatal("routing response exceeds host value limit")
				}
				if strings.HasSuffix(key, missingSuffix) {
					delete(cache.items, key)
				}
			}
			// Force a miss by dropping a fragment above or taking the cache offline.
			cache.unavailable = size == 0
			check(181*time.Second, 3)
			cache.unavailable = false
			check(182*time.Second, 3)
		})
	}
}

// TestRoutingLinksRetry checks that malformed responses never become cached successes.
func TestRoutingLinksRetry(t *testing.T) {
	var (
		cache     = newMemoryRouteMemoryCache()
		calls     atomic.Int32
		responses = []string{`{"msg":"failed"}`, `{"code":null}`, `{"code":`, `{"code":0,"data":{"links":[]}}`}
	)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		index := int(calls.Add(1)) - 1
		if _, err := io.WriteString(w, responses[min(index, len(responses)-1)]); err != nil {
			t.Errorf("write routing decision: %v", err)
		}
	}))
	t.Cleanup(upstream.Close)
	config := mediaTestConfig{values: map[string]any{"tieta": map[string]any{"baseUrl": upstream.URL}}}
	svc, err := New(newTestMediaBizCtx(), cache, config)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range responses {
		out, err := svc.RoutingLinks(t.Context(), "Bearer test-token", []byte(`{"entryNodeId":4,"sourceNodeId":12}`))
		if err != nil || string(out.Body) != want || int(calls.Load()) != i+1 {
			t.Fatalf("request %d: err=%v response=%v calls=%d", i, err, out, calls.Load())
		}
	}
}
