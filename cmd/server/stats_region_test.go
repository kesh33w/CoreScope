package main

import (
	"encoding/json"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/gorilla/mux"
)

func fetchStats(t *testing.T, router *mux.Router, path string) StatsResponse {
	t.Helper()
	req := httptest.NewRequest("GET", path, nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("%s: expected 200, got %d: %s", path, w.Code, w.Body.String())
	}
	var body StatsResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("%s: json decode: %v", path, err)
	}
	return body
}

// Seed data (seedTestData): observer obs1 is SJC and hears transmissions 1-3;
// obs2 is SFO and hears transmission 1 only, an ADVERT from the repeater
// aabbccdd11223344. Three nodes are active network-wide.
func TestStatsRegionScopesCounts(t *testing.T) {
	_, router := setupTestServer(t)

	global := fetchStats(t, router, "/api/stats")
	if global.Region != "" {
		t.Errorf("global region = %q, want empty", global.Region)
	}
	if global.TotalNodes != 3 || global.TotalObservers != 2 || global.TotalPackets != 3 {
		t.Fatalf("global stats = nodes %d observers %d packets %d, want 3/2/3",
			global.TotalNodes, global.TotalObservers, global.TotalPackets)
	}

	sfo := fetchStats(t, router, "/api/stats?region=sfo")
	if sfo.Region != "SFO" {
		t.Errorf("region = %q, want SFO", sfo.Region)
	}
	if sfo.TotalObservers != 1 {
		t.Errorf("SFO observers = %d, want 1", sfo.TotalObservers)
	}
	if sfo.TotalPackets != 1 || sfo.TotalTransmissions == nil || *sfo.TotalTransmissions != 1 {
		t.Errorf("SFO packets = %d, want 1", sfo.TotalPackets)
	}
	if sfo.TotalObservations != 1 {
		t.Errorf("SFO observations = %d, want 1", sfo.TotalObservations)
	}
	if sfo.PacketsLast24h != 1 || sfo.PacketsLastHour != 0 {
		t.Errorf("SFO last24h/lastHour = %d/%d, want 1/0", sfo.PacketsLast24h, sfo.PacketsLastHour)
	}
	if sfo.TotalNodes != 1 || sfo.TotalNodesAllTime != 1 || sfo.Counts.Repeaters != 1 || sfo.Counts.Companions != 0 {
		t.Errorf("SFO nodes = active %d all %d repeaters %d companions %d, want 1/1/1/0",
			sfo.TotalNodes, sfo.TotalNodesAllTime, sfo.Counts.Repeaters, sfo.Counts.Companions)
	}
	// Process-level fields are filled as on the global response.
	if sfo.Engine != "go" {
		t.Errorf("engine = %q, want go", sfo.Engine)
	}

	sjc := fetchStats(t, router, "/api/stats?region=SJC")
	if sjc.TotalPackets != 3 || sjc.TotalObservations != 3 || sjc.TotalObservers != 1 {
		t.Errorf("SJC = packets %d observations %d observers %d, want 3/3/1",
			sjc.TotalPackets, sjc.TotalObservations, sjc.TotalObservers)
	}

	both := fetchStats(t, router, "/api/stats?region=SJC,SFO")
	if both.TotalPackets != 3 || both.TotalObservations != 4 || both.TotalObservers != 2 {
		t.Errorf("SJC,SFO = packets %d observations %d observers %d, want 3/4/2",
			both.TotalPackets, both.TotalObservations, both.TotalObservers)
	}

	none := fetchStats(t, router, "/api/stats?region=XXX")
	if none.TotalPackets != 0 || none.TotalNodes != 0 || none.TotalObservers != 0 {
		t.Errorf("unknown region = packets %d nodes %d observers %d, want zeros",
			none.TotalPackets, none.TotalNodes, none.TotalObservers)
	}

	// "All" is no filter: the network-wide response.
	all := fetchStats(t, router, "/api/stats?region=All")
	if all.Region != "" || all.TotalNodes != global.TotalNodes || all.TotalPackets != global.TotalPackets {
		t.Errorf("region=All = region %q nodes %d packets %d, want global", all.Region, all.TotalNodes, all.TotalPackets)
	}
}

// The region cache is keyed by a client-supplied string, so it must stay
// bounded however many distinct regions are asked for.
func TestStatsRegionCacheBounded(t *testing.T) {
	srv, router := setupTestServer(t)
	for i := 0; i < statsRegionCacheMax*3; i++ {
		fetchStats(t, router, "/api/stats?region=R"+strconv.Itoa(i))
	}
	srv.statsMu.Lock()
	n := len(srv.statsRegionCache)
	srv.statsMu.Unlock()
	if n > statsRegionCacheMax {
		t.Errorf("region stats cache holds %d entries, max %d", n, statsRegionCacheMax)
	}
	// The global cache is untouched by region requests.
	srv.statsMu.Lock()
	global := srv.statsCache
	srv.statsMu.Unlock()
	if global != nil && global.Region != "" {
		t.Errorf("global stats cache holds a region response (%q)", global.Region)
	}
}

// Region and global responses are cached separately: a region request right
// after a global one must not be served the global body, and vice versa.
func TestStatsRegionCacheSeparateFromGlobal(t *testing.T) {
	_, router := setupTestServer(t)
	g1 := fetchStats(t, router, "/api/stats")
	r1 := fetchStats(t, router, "/api/stats?region=SFO")
	g2 := fetchStats(t, router, "/api/stats")
	r2 := fetchStats(t, router, "/api/stats?region=SFO")
	if g1.TotalObservers != 2 || g2.TotalObservers != 2 {
		t.Errorf("global observers = %d, %d; want 2", g1.TotalObservers, g2.TotalObservers)
	}
	if r1.TotalObservers != 1 || r2.TotalObservers != 1 {
		t.Errorf("SFO observers = %d, %d; want 1", r1.TotalObservers, r2.TotalObservers)
	}
}

// /api/nodes/clock-skew?region= keeps only nodes placed in the region.
func TestFleetClockSkewRegionFilter(t *testing.T) {
	_, router := setupTestServer(t)
	get := func(path string) []NodeClockSkew {
		req := httptest.NewRequest("GET", path, nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("%s: expected 200, got %d", path, w.Code)
		}
		var out []NodeClockSkew
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s: json decode: %v", path, err)
		}
		return out
	}
	all := get("/api/nodes/clock-skew")
	none := get("/api/nodes/clock-skew?region=XXX")
	if len(none) != 0 {
		t.Errorf("unknown region returned %d nodes, want 0", len(none))
	}
	sfo := get("/api/nodes/clock-skew?region=SFO")
	for _, n := range sfo {
		if n.Pubkey != "aabbccdd11223344" {
			t.Errorf("SFO clock-skew includes %s, which is not in SFO", n.Pubkey)
		}
	}
	if len(sfo) > len(all) {
		t.Errorf("SFO returned %d nodes, more than the fleet's %d", len(sfo), len(all))
	}
	// Filtering must not edit the shared fleet snapshot.
	if again := get("/api/nodes/clock-skew"); len(again) != len(all) {
		t.Errorf("fleet size changed after a region request: %d -> %d", len(all), len(again))
	}
}
