// Package pruning inspects committed node-local state. It never loads a version
// into the live application or assumes today's pruning options held in the past.
package pruning

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"cosmossdk.io/store/rootmulti"
	storetypes "cosmossdk.io/store/types"
	dbm "github.com/cosmos/cosmos-db"
	"github.com/cosmos/iavl"

	"github.com/openmetaearth/me-hub/types/node"
)

type inspector struct {
	db    dbm.DB
	store storetypes.CommitMultiStore
	keys  []*storetypes.KVStoreKey
}

func newInspector(db dbm.DB, store storetypes.CommitMultiStore, keys map[string]*storetypes.KVStoreKey) inspector {
	i := inspector{db: db, store: store}
	for _, key := range keys {
		i.keys = append(i.keys, key)
	}
	sort.Slice(i.keys, func(a, b int) bool { return i.keys[a].Name() < i.keys[b].Name() })
	return i
}

// Store reads (notably GetLatestVersion) may panic on DB or decoding errors.
// A Prometheus collector runs outside the SDK's query recovery middleware.
func recoverStoreError(err *error) {
	if r := recover(); r != nil {
		*err = fmt.Errorf("reading committed application state: %v", r)
	}
}

// Read the persisted commit marker, not the root store's mutable lastCommitInfo
// (a Prometheus scrape can run concurrently with Commit).
func (i inspector) latest() (height int64, err error) {
	defer recoverStoreError(&err)
	height = rootmulti.GetLatestVersion(i.db)
	if height <= 0 {
		return 0, errors.New("no committed application state")
	}
	return height, nil
}

// Use the SDK's historical query path, including its CommitInfo checks for
// stores that were added by upgrades. A single store isn't representative.
func (i inspector) available(height int64) (ok bool, err error) {
	defer recoverStoreError(&err)
	_, err = i.store.CacheMultiStoreWithVersion(height)
	if err == nil {
		return true, nil
	}
	// store v1.1.1 returns plain errors for these two cases (including heights
	// before a state-sync restore). Propagate unexpected I/O and decoding errors.
	if errors.Is(err, iavl.ErrVersionDoesNotExist) || err.Error() == "no commit info found" ||
		strings.HasPrefix(err.Error(), "version mismatch on immutable IAVL tree; version does not exist.") {
		return false, nil
	}
	return false, err
}

type probe func(int64) (bool, error)

// firstAvailable assumes prefix pruning. Recheck both sides of the result in
// case the boundary moved while searching. Height zero means 'latest' to ABCI.
func firstAvailable(tip int64, has probe) (int64, error) {
	lo, hi := int64(1), tip
	for lo < hi {
		mid := lo + (hi-lo)/2
		ok, err := has(mid)
		if err != nil {
			return 0, err
		}
		if ok {
			hi = mid
		} else {
			lo = mid + 1
		}
	}
	if hi > 1 {
		ok, err := has(hi - 1)
		if err != nil {
			return 0, err
		}
		if ok {
			return 0, errors.New("inconsistent lower boundary")
		}
	}
	ok, err := has(hi)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, errors.New("retention boundary moved during scan")
	}
	return hi, nil
}

// Older databases may contain isolated retained versions. Spot checks can
// disprove continuity, never prove it without walking every height.
func scanRange(tip int64, has probe) (first int64, gap bool, err error) {
	ok, err := has(tip)
	if err != nil {
		return 0, false, err
	}
	if !ok {
		return 0, false, errors.New("committed tip unavailable")
	}
	first, err = firstAvailable(tip, has)
	if err != nil {
		return 0, false, err
	}
	for _, h := range []int64{1, first / 2, first + (tip-first)/2, tip - 1} {
		if h <= 0 || h == first || h == first-1 || h == tip {
			continue
		}
		ok, err = has(h)
		if err != nil {
			return 0, false, err
		}
		if ok && h < first {
			first, gap = h, true
		} else if !ok && h > first {
			gap = true
		}
	}
	return first, gap, nil
}

func (i inspector) scan() (result node.QueryPruningResponse, err error) {
	defer recoverStoreError(&err)
	tip, err := i.latest()
	if err != nil {
		return result, err
	}
	for _, key := range i.keys {
		store, ok := i.store.GetCommitKVStore(key).(interface{ VersionExists(int64) bool })
		if !ok {
			return result, fmt.Errorf("store %s does not support version checks", key.Name())
		}
		if !store.VersionExists(tip) {
			// A newly mounted store can have no committed versions yet. The
			// full multi-store check below verifies the tip is still loadable.
			continue
		}
		first, err := firstAvailable(tip, func(h int64) (bool, error) { return store.VersionExists(h), nil })
		if err != nil {
			return result, fmt.Errorf("store %s: %w", key.Name(), err)
		}
		result.Stores = append(result.Stores, &node.StoreRetention{Name: key.Name(), EarliestHeight: first, LatestHeight: tip})
	}
	first, gap, err := scanRange(tip, i.available)
	if err != nil {
		return result, err
	}
	result.LatestHeight = tip
	result.EarliestAvailableHeight = first
	if !gap {
		result.EarliestContinuousHeight = first
		result.RetainedHeightCount = tip - first + 1
	}
	return result, nil
}
