package main

import (
	"encoding/json"
	"net/http"
	"sync/atomic"
	"time"
)

// Region-scoped /api/stats.
//
// With ?region= the nav bar and home page totals describe the selected region
// instead of the whole network. The region is resolved the way /api/nodes and
// /api/packets resolve it (presets already expanded by regionPresetMiddleware):
//
//   - totalNodes, totalNodesAllTime, counts.*: nodes placed in the region by
//     RegionNodePubkeys (regionNodeKeys), with the same 7-day activity window
//     as the global counts.
//   - totalObservers: active observers in the region (resolveRegionObservers).
//   - totalPackets, totalTransmissions, totalObservations, packetsLastHour,
//     packetsLast24h: transmissions and observations heard by those observers,
//     counted over the in-memory packet store. The global packetsLastHour and
//     packetsLast24h come from SQL instead, so a region's figures are bounded
//     by the store's retention window.
//
// Process-level fields (memory, version, signature drops, hash migration) are
// the same as the global response.

// statsRegionCacheMax bounds the per-region cache. Its keys come from the
// client's region parameter, so without a bound a client could grow it at
// will; a deployment has a handful of real regions.
const statsRegionCacheMax = 64

type statsRegionEntry struct {
	resp *StatsResponse
	at   time.Time
}

// handleRegionStats serves /api/stats for one normalised region key
// ("SJC,SFO"), from a per-region cache with the global response's TTL.
func (s *Server) handleRegionStats(w http.ResponseWriter, key string, ttl time.Duration) {
	if resp := s.cachedRegionStats(key, ttl); resp != nil {
		writeJSON(w, resp)
		return
	}
	built, err, _ := s.statsSF.Do("stats-region:"+key, func() (interface{}, error) {
		if resp := s.cachedRegionStats(key, ttl); resp != nil {
			return resp, nil
		}
		resp, err := s.buildRegionStats(key)
		if err != nil {
			return nil, err
		}
		s.statsMu.Lock()
		if len(s.statsRegionCache) >= statsRegionCacheMax {
			for k, e := range s.statsRegionCache {
				if time.Since(e.at) >= ttl {
					delete(s.statsRegionCache, k)
				}
			}
			if len(s.statsRegionCache) >= statsRegionCacheMax {
				s.statsRegionCache = nil
			}
		}
		if s.statsRegionCache == nil {
			s.statsRegionCache = make(map[string]statsRegionEntry, statsRegionCacheMax)
		}
		s.statsRegionCache[key] = statsRegionEntry{resp: resp, at: time.Now()}
		s.statsMu.Unlock()
		return resp, nil
	})
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	writeJSON(w, built.(*StatsResponse))
}

func (s *Server) cachedRegionStats(key string, ttl time.Duration) *StatsResponse {
	s.statsMu.Lock()
	defer s.statsMu.Unlock()
	if e, ok := s.statsRegionCache[key]; ok && time.Since(e.at) < ttl {
		return e.resp
	}
	return nil
}

// buildRegionStats computes the region-scoped counts. Requires s.store.
func (s *Server) buildRegionStats(key string) (*StatsResponse, error) {
	sevenDaysAgo := time.Now().Add(-7 * 24 * time.Hour).Format(time.RFC3339)

	keys, _ := s.regionNodeKeys(key)
	active, all, roles, err := s.db.regionNodeCounts(keys, sevenDaysAgo)
	if err != nil {
		return nil, err
	}

	// Resolved before taking s.mu (see resolveRegionObservers).
	obsIDs := s.store.resolveRegionObservers(key)
	observers, err := s.db.countActiveObserversIn(obsIDs)
	if err != nil {
		return nil, err
	}

	txs, obs := s.store.regionPacketCounts(obsIDs)
	// Last hour/24h come from SQL like the global response: the store's
	// per-observer lists undercount recent observations (2026-12-04: SMF 159
	// vs 3810 in SQL), and observer_idx+timestamp is indexed.
	now := time.Now()
	lastHour, last24h, err := s.db.regionRecentObservations(obsIDs, now.Add(-time.Hour).Unix(), now.Add(-24*time.Hour).Unix())
	if err != nil {
		return nil, err
	}

	resp := &StatsResponse{
		TotalPackets:       txs,
		TotalTransmissions: &txs,
		TotalObservations:  obs,
		TotalNodes:         active,
		TotalNodesAllTime:  all,
		TotalObservers:     observers,
		PacketsLastHour:    lastHour,
		PacketsLast24h:     last24h,
		Counts: RoleCounts{
			Repeaters:  roles["repeater"],
			Rooms:      roles["room"],
			Companions: roles["companion"],
			Sensors:    roles["sensor"],
		},
		Region: key,
	}
	s.fillStatsProcessFields(resp)
	return resp, nil
}

// fillStatsProcessFields sets the /api/stats fields that describe the server
// process rather than the mesh, shared by the global and region responses.
func (s *Server) fillStatsProcessFields(resp *StatsResponse) {
	// Memory accounting (#832). storeDataMB is the in-store packet byte
	// estimate (the old "trackedMB"); processRSSMB / goHeapInuseMB / goSysMB
	// give ops the breakdown needed to reason about real RSS. All values
	// share a single 1s-cached snapshot to amortize ReadMemStats cost.
	var storeDataMB float64
	if s.store != nil {
		s.store.mu.RLock()
		storeDataMB = s.store.trackedMemoryMB()
		s.store.mu.RUnlock()
	}
	mem := s.getMemorySnapshot(storeDataMB)

	resp.Engine = "go"
	resp.Version = s.version
	resp.Commit = s.commit
	resp.BuildTime = s.buildTime
	resp.SignatureDrops = s.db.GetSignatureDropCount()
	resp.HashMigrationComplete = s.db.hashMigrationComplete()
	resp.TrackedMB = mem.StoreDataMB // deprecated alias
	resp.StoreDataMB = mem.StoreDataMB
	resp.ProcessRSSMB = mem.ProcessRSSMB
	resp.GoHeapInuseMB = mem.GoHeapInuseMB
	resp.GoSysMB = mem.GoSysMB
	resp.NeighborGraphCacheRebuildFailures = atomic.LoadUint64(&s.neighborGraphCacheRebuildFailures)
}

// regionNodeCounts counts the nodes among keys: active (last_seen after
// since), all, and active per role. The keys go in as one JSON parameter, so
// a large region does not hit SQLite's bound-variable limit.
func (db *DB) regionNodeCounts(keys []string, since string) (active, all int, roles map[string]int, err error) {
	roles = map[string]int{}
	if len(keys) == 0 {
		return 0, 0, roles, nil
	}
	keysJSON, err := json.Marshal(keys)
	if err != nil {
		return 0, 0, nil, err
	}
	rows, err := db.conn.Query(
		`SELECT COALESCE(role, ''), COALESCE(last_seen, '') FROM nodes
		WHERE public_key IN (SELECT value FROM json_each(?))`, string(keysJSON))
	if err != nil {
		return 0, 0, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var role, lastSeen string
		if err := rows.Scan(&role, &lastSeen); err != nil {
			return 0, 0, nil, err
		}
		all++
		if lastSeen > since {
			active++
			roles[role]++
		}
	}
	return active, all, roles, rows.Err()
}

// countActiveObserversIn counts the active observers whose ID is in ids.
func (db *DB) countActiveObserversIn(ids map[string]bool) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	list := make([]string, 0, len(ids))
	for id := range ids {
		list = append(list, id)
	}
	idsJSON, err := json.Marshal(list)
	if err != nil {
		return 0, err
	}
	var n int
	err = db.conn.QueryRow(
		`SELECT COUNT(*) FROM observers
		WHERE (inactive IS NULL OR inactive = 0) AND id IN (SELECT value FROM json_each(?))`,
		string(idsJSON)).Scan(&n)
	return n, err
}

// regionPacketCounts counts, over the in-memory store, the transmissions and
// observations heard by the observers in obsIDs. Must NOT be called with s.mu
// held.
func (s *PacketStore) regionPacketCounts(obsIDs map[string]bool) (txs, obs int) {
	if len(obsIDs) == 0 {
		return 0, 0
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	seen := make(map[int]struct{}, 1024)
	for id := range obsIDs {
		list := s.byObserver[id]
		obs += len(list)
		for _, o := range list {
			seen[o.TransmissionID] = struct{}{}
		}
	}
	return len(seen), obs
}

// regionRecentObservations counts the observations by the observers in ids
// (observer public-key IDs) newer than hourAgo and dayAgo (unix seconds).
func (db *DB) regionRecentObservations(ids map[string]bool, hourAgo, dayAgo int64) (lastHour, last24h int, err error) {
	if len(ids) == 0 {
		return 0, 0, nil
	}
	list := make([]string, 0, len(ids))
	for id := range ids {
		list = append(list, id)
	}
	idsJSON, err := json.Marshal(list)
	if err != nil {
		return 0, 0, err
	}
	const q = `SELECT COUNT(*), COALESCE(SUM(timestamp > ?), 0) FROM observations
		WHERE timestamp > ? AND observer_idx IN (
			SELECT idx FROM observers WHERE id IN (SELECT value FROM json_each(?)))`
	err = db.conn.QueryRow(q, hourAgo, dayAgo, string(idsJSON)).Scan(&last24h, &lastHour)
	return lastHour, last24h, err
}
