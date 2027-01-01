package cli_test

import (
	"testing"

	"github.com/theorigamicorporation/rso-cli/internal/fakerso"
)

func TestCaches(t *testing.T) {
	h := signedIn(t)
	h.golden("cache-list", h.ok("cache", "list").stdout)
	h.golden("cache-get", h.ok("cache", "get", "sessions").stdout)
	options := h.ok("cache", "options")
	h.golden("cache-options", options.stdout+options.stderr)

	h.ok("cache", "create", "sessions", "--memory", "256")
	if got := wire(t, h.input("createCache")); got != `{"memoryMb":256,"name":"sessions"}` {
		t.Errorf("what was not asked for was sent: %s", got)
	}
	h.ok("cache", "create", "sessions", "--memory", "512", "--version", "8", "--eviction", "noeviction", "--keep-data", "--disk", "5", "--wait")
	if got := wire(t, h.input("createCache")); got != `{"diskGb":5,"evictionPolicy":"NOEVICTION","majorVersion":8,"memoryMb":512,"name":"sessions","persistent":true}` {
		t.Errorf("createCache: %s", got)
	}
	h.wantCode(h.run("cache", "create", "sessions"), 2)
	h.wantCode(h.run("cache", "create", "sessions", "--memory", "256", "--disk", "5"), 2)
	h.wantCode(h.run("cache", "create", "sessions", "--memory", "256", "--eviction", "lru"), 2)

	// What empties a cache asks first; one that keeps its data just restarts.
	h.refused("restartCache", "cache", "restart", "sessions")
	h.refused("updateCache", "cache", "update", "sessions", "--memory", "512")
	h.refused("rotateCachePassword", "cache", "rotate-password", "sessions")
	h.refused("rotateCachePassword", "cache", "rotate-password", "carts")
	h.refused("deleteCache", "cache", "delete", "sessions")
	h.ok("cache", "restart", "carts")
	h.ok("cache", "restart", "sessions", "--yes")
	h.ok("cache", "update", "carts", "--eviction", "allkeys-lfu")
	if got := wire(t, h.input("updateCache")); got != `{"evictionPolicy":"ALLKEYS_LFU","name":"carts"}` {
		t.Errorf("the memory was not left alone: %s", got)
	}
	h.wantCode(h.run("cache", "update", "sessions", "--yes"), 2)
	h.wantCode(h.run("cache", "update", "sessions", "--yes", "--memory", "0"), 2)
	contains(t, h.ok("cache", "rotate-password", "sessions", "--yes").stderr, "sessions-cache")
	h.ok("cache", "delete", "sessions", "--yes")
	h.wantCode(h.run("cache", "get", "missing"), 4)

	h.api.Handle("createCache", func(map[string]any) (any, *fakerso.Error) {
		return nil, &fakerso.Error{Code: "CONFLICT", Message: "A cache of this name is being deleted", Extensions: map[string]any{"retryable": true}}
	})
	r := h.run("cache", "create", "sessions", "--memory", "256")
	h.wantCode(r, 6)
	contains(t, r.stderr, "in a minute")
	h.api.Fixed("cacheOptions", map[string]any{"available": false})
	h.wantCode(h.run("cache", "options"), 8)
}
