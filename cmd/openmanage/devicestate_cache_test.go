package main

import (
	"reflect"
	"strconv"
	"sync"
	"testing"
)

func TestStateCache(t *testing.T) {
	t.Parallel()
	cfg := uciConfig{"network.lan.proto": "static", "network.lan.ipaddr": "192.168.1.1"}

	t.Run("get on an empty cache is a miss", func(t *testing.T) {
		var c stateCache
		if got, ok := c.get("11111111-1111-1111-1111-111111111111", 1, "digest"); ok || got != nil {
			t.Fatalf("get on an empty cache = (%v, %v), want a miss", got, ok)
		}
	})
	t.Run("put then get with the same id, snapshot and digest hits", func(t *testing.T) {
		var c stateCache
		c.put("11111111-1111-1111-1111-111111111111", 7, "digest", cfg)
		got, ok := c.get("11111111-1111-1111-1111-111111111111", 7, "digest")
		if !ok {
			t.Fatal("get after put is a miss")
		}
		if !reflect.DeepEqual(got, cfg) {
			t.Fatalf("get returned a different config than put stored")
		}
	})
	t.Run("a different snapshot id is a miss", func(t *testing.T) {
		var c stateCache
		c.put("11111111-1111-1111-1111-111111111111", 7, "digest", cfg)
		if _, ok := c.get("11111111-1111-1111-1111-111111111111", 8, "digest"); ok {
			t.Fatal("get with a different snapshot id is a hit")
		}
	})
	t.Run("a different digest is a miss", func(t *testing.T) {
		var c stateCache
		c.put("11111111-1111-1111-1111-111111111111", 7, "digest", cfg)
		if _, ok := c.get("11111111-1111-1111-1111-111111111111", 7, "other-digest"); ok {
			t.Fatal("get with a different digest is a hit")
		}
	})
	t.Run("a different device is a miss", func(t *testing.T) {
		var c stateCache
		c.put("11111111-1111-1111-1111-111111111111", 7, "digest", cfg)
		if _, ok := c.get("22222222-2222-2222-2222-222222222222", 7, "digest"); ok {
			t.Fatal("get for another device is a hit")
		}
	})
	t.Run("a second put for one device replaces the first", func(t *testing.T) {
		var c stateCache
		other := uciConfig{"network.lan.proto": "dhcp"}
		c.put("11111111-1111-1111-1111-111111111111", 7, "digest", cfg)
		c.put("11111111-1111-1111-1111-111111111111", 9, "digest2", other)
		got, ok := c.get("11111111-1111-1111-1111-111111111111", 9, "digest2")
		if !ok || !reflect.DeepEqual(got, other) {
			t.Fatalf("get after the second put = (%v, %v), want the second config", got, ok)
		}
		if _, ok := c.get("11111111-1111-1111-1111-111111111111", 7, "digest"); ok {
			t.Fatal("the entry replaced by the second put is still readable")
		}
	})
	t.Run("a put after the cache is full resets it", func(t *testing.T) {
		var c stateCache
		for i := 0; i < stateCacheMax; i++ {
			c.put("device-"+strconv.Itoa(i), int64(i), "digest", cfg)
		}
		c.put("last-device", 99, "digest", cfg)
		if got, ok := c.get("last-device", 99, "digest"); !ok || got == nil {
			t.Fatal("the device stored after the reset is a miss")
		}
		if _, ok := c.get("device-0", 0, "digest"); ok {
			t.Fatal("a device from before the reset still hits after the cache was reset")
		}
	})
}

func TestCopyUCIConfig(t *testing.T) {
	t.Parallel()
	src := uciConfig{"network.lan.proto": "static", "network.lan.ipaddr": "192.168.1.1"}

	t.Run("the copy equals the source", func(t *testing.T) {
		cp := copyUCIConfig(src)
		if !reflect.DeepEqual(cp, src) {
			t.Fatalf("copy = %v, want %v", cp, src)
		}
	})
	t.Run("adding a key to the copy does not change the source", func(t *testing.T) {
		cp := copyUCIConfig(src)
		cp["wifi.radio0.channel"] = "36"
		if len(src) != 2 {
			t.Fatalf("the source changed to %v after the copy was edited", src)
		}
	})
	t.Run("changing a value in the copy does not change the source", func(t *testing.T) {
		cp := copyUCIConfig(src)
		cp["network.lan.proto"] = "dhcp"
		if src["network.lan.proto"] != "static" {
			t.Fatalf("the source changed to %q after the copy was edited", src["network.lan.proto"])
		}
	})
	t.Run("nil input gives an empty non-nil map", func(t *testing.T) {
		cp := copyUCIConfig(nil)
		if cp == nil || len(cp) != 0 {
			t.Fatalf("copy of nil = %v, want an empty non-nil map", cp)
		}
	})
}

// TestStateCacheConcurrentAccess runs the cache's own operations from several goroutines at
// once; run with -race (the task asks for it).
func TestStateCacheConcurrentAccess(t *testing.T) {
	t.Parallel()
	var c stateCache
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			id := string(rune('a'+i)) + "-device"
			cfg := uciConfig{"k": "v"}
			for j := 0; j < 50; j++ {
				c.put(id, int64(j), "digest", cfg)
				c.get(id, int64(j), "digest")
				c.get(id, int64(j)+1, "other")
			}
		}(i)
	}
	wg.Wait()
}
