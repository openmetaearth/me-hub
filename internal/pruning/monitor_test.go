package pruning

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"cosmossdk.io/log"
	"cosmossdk.io/store/metrics"
	pruningtypes "cosmossdk.io/store/pruning/types"
	"cosmossdk.io/store/rootmulti"
	storetypes "cosmossdk.io/store/types"
	dbm "github.com/cosmos/cosmos-db"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/openmetaearth/me-hub/types/node"
)

func TestScanRange(t *testing.T) {
	for tip := int64(1); tip < 32; tip++ {
		for first := int64(1); first <= tip; first++ {
			got, gap, err := scanRange(tip, func(h int64) (bool, error) {
				require.Positive(t, h)
				require.LessOrEqual(t, h, tip)
				return h >= first, nil
			})
			require.NoError(t, err)
			require.False(t, gap)
			require.Equal(t, first, got)
		}
	}
	calls := 0
	first, gap, err := scanRange(100_000_000, func(h int64) (bool, error) {
		calls++
		return h == 1 || h >= 99_999_990, nil
	})
	require.NoError(t, err)
	require.True(t, gap)
	require.EqualValues(t, 1, first)
	require.Less(t, calls, 36)

	seen := false
	_, _, err = scanRange(20, func(h int64) (bool, error) {
		if h == 10 {
			if seen {
				return false, nil
			}
			seen = true
		}
		return h >= 10, nil
	})
	require.ErrorContains(t, err, "boundary moved")
}

func newStore(t *testing.T, db dbm.DB, keys map[string]*storetypes.KVStoreKey, added ...string) *rootmulti.Store {
	t.Helper()
	s := rootmulti.NewStore(db, log.NewNopLogger(), metrics.NewNoOpMetrics())
	for _, k := range keys {
		s.MountStoreWithDB(k, storetypes.StoreTypeIAVL, nil)
	}
	require.NoError(t, s.LoadLatestVersionAndUpgrade(&storetypes.StoreUpgrades{Added: added}))
	return s
}

func TestRetentionAfterPruningChangeAndUpgrade(t *testing.T) {
	db := dbm.NewMemDB()
	keys := storetypes.NewKVStoreKeys("bank", "auth")
	s := newStore(t, db, keys)
	s.SetPruning(pruningtypes.NewCustomPruningOptions(2, 10))
	for h := 1; h <= 11; h++ {
		s.GetKVStore(keys["bank"]).Set([]byte("k"), []byte{byte(h)})
		s.Commit()
	}
	// Commit 10 pruned through 7. Changing to nothing and adding a store
	// at 12 must neither recover those heights nor hide heights 8..11.
	keys["new"] = storetypes.NewKVStoreKey("new")
	s = newStore(t, db, keys, "new")
	s.SetPruning(pruningtypes.NewPruningOptions(pruningtypes.PruningNothing))
	s.Commit()
	m := New(db, s, keys, "test", time.Minute, log.NewNopLogger())
	ctx := sdk.Context{}.WithChainID("test-chain")
	r, err := m.Pruning(ctx, &node.QueryPruningRequest{Detail: true})
	require.NoError(t, err)
	require.True(t, r.Detection.CheckSuccess)
	require.True(t, r.Detection.Estimated)
	require.False(t, r.Detection.GapDetected)
	require.Equal(t, "test-chain", r.ChainId)
	require.Equal(t, "test", r.Moniker)
	require.Equal(t, "nothing", r.Pruning.Strategy)
	require.EqualValues(t, 8, r.EarliestAvailableHeight)
	require.EqualValues(t, 8, r.EarliestContinuousHeight)
	require.EqualValues(t, 5, r.RetainedHeightCount)
	require.Len(t, r.Stores, 3)
	require.Equal(t, "auth", r.Stores[0].Name)
	require.Equal(t, "new", r.Stores[2].Name)
	require.EqualValues(t, 12, r.Stores[2].EarliestHeight)
	short, err := m.Pruning(ctx, &node.QueryPruningRequest{})
	require.NoError(t, err)
	require.Empty(t, short.Stores)

	for h, reason := range map[int64]string{1: "version_not_available", 7: "version_not_available", 8: "", 12: "", 13: "future_height"} {
		res, err := m.StateAvailable(ctx, &node.QueryStateAvailableRequest{Height: h})
		require.NoError(t, err)
		require.Equal(t, reason, res.Reason)
		require.Equal(t, reason == "", res.Available)
	}
	for _, h := range []int64{-1, 0} {
		_, err := m.StateAvailable(ctx, &node.QueryStateAvailableRequest{Height: h})
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	}
	s.Commit()
	res, err := m.StateAvailable(ctx, &node.QueryStateAvailableRequest{Height: 13})
	require.NoError(t, err)
	require.True(t, res.Available)
	require.EqualValues(t, 12, m.snapshot().LatestHeight, "range is cached, single heights are live")
}

func TestNonGenesisInitialHeight(t *testing.T) {
	db := dbm.NewMemDB()
	keys := storetypes.NewKVStoreKeys("bank")
	s := newStore(t, db, keys)
	s.SetPruning(pruningtypes.NewPruningOptions(pruningtypes.PruningNothing))
	require.NoError(t, s.SetInitialVersion(1_000_000))
	s.Commit()
	s.Commit()
	m := New(db, s, keys, "", 0, log.NewNopLogger())
	r := m.snapshot()
	require.True(t, r.Detection.CheckSuccess)
	require.EqualValues(t, 1_000_000, r.EarliestAvailableHeight)
	require.EqualValues(t, 2, r.RetainedHeightCount)
	res, err := m.StateAvailable(context.Background(), &node.QueryStateAvailableRequest{Height: 999_999})
	require.NoError(t, err)
	require.False(t, res.Available)
	require.Equal(t, "version_not_available", res.Reason)
}

func TestScrapeDuringCommit(t *testing.T) {
	db := dbm.NewMemDB()
	keys := storetypes.NewKVStoreKeys("bank", "auth")
	s := newStore(t, db, keys)
	s.SetPruning(pruningtypes.NewPruningOptions(pruningtypes.PruningEverything))
	s.Commit()
	m := New(db, s, keys, "", time.Nanosecond, log.NewNopLogger())
	reg := prometheus.NewPedanticRegistry()
	require.NoError(t, reg.Register(m))
	done := make(chan struct{})
	go func() {
		defer close(done)
		for h := 2; h <= 100; h++ {
			s.GetKVStore(keys["bank"]).Set([]byte("key"), []byte{byte(h)})
			s.Commit()
		}
	}()
	defer func() { <-done }()
	for range 30 {
		_, err := reg.Gather()
		require.NoError(t, err)
		_, err = m.StateAvailable(context.Background(), &node.QueryStateAvailableRequest{Height: 1})
		require.NoError(t, err)
	}
	<-done
	// A moving pruning boundary may invalidate a scan, but not the next one.
	r := m.snapshot()
	require.True(t, r.Detection.CheckSuccess)
	require.EqualValues(t, 100, r.LatestHeight)
	require.EqualValues(t, 98, r.EarliestAvailableHeight)
}

// Inject a non-pruning failure and count scans without replacing IAVL.
type testStore struct {
	storetypes.CommitMultiStore
	probe func(int64) error
	calls int
}

func (s *testStore) CacheMultiStoreWithVersion(h int64) (storetypes.CacheMultiStore, error) {
	s.calls++
	if s.probe != nil {
		if err := s.probe(h); err != nil {
			return nil, err
		}
	}
	return s.CommitMultiStore.CacheMultiStoreWithVersion(h)
}

func TestCacheAndMetrics(t *testing.T) {
	db := dbm.NewMemDB()
	keys := storetypes.NewKVStoreKeys("bank")
	s := &testStore{CommitMultiStore: newStore(t, db, keys)}
	s.SetPruning(pruningtypes.NewPruningOptions(pruningtypes.PruningDefault))
	m := New(db, s, keys, "", 0, log.NewNopLogger())
	reg := prometheus.NewPedanticRegistry()
	require.NoError(t, reg.Register(m))
	gather := func() map[string]float64 {
		families, err := reg.Gather()
		require.NoError(t, err)
		result := make(map[string]float64)
		for _, f := range families {
			result[f.GetName()] = f.Metric[0].GetGauge().GetValue()
		}
		return result
	}
	before := gather()
	require.Zero(t, before["mehub_app_pruning_check_success"])
	require.NotContains(t, before, "mehub_app_earliest_available_height")
	s.Commit()
	m.expires = time.Time{}
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() { defer wg.Done(); m.snapshot() }()
	}
	wg.Wait()
	calls := s.calls
	good := gather()
	require.EqualValues(t, 362880, good["mehub_app_pruning_keep_recent"])
	require.EqualValues(t, 1, good["mehub_app_pruning_check_success"])
	require.EqualValues(t, 1, good["mehub_app_earliest_available_height"])
	require.EqualValues(t, 1, m.Earliest())
	require.Equal(t, calls, s.calls)

	s.probe = func(int64) error { return errors.New("disk read failed") }
	m.expires = time.Time{}
	failed := gather()
	require.Zero(t, failed["mehub_app_pruning_check_success"])
	require.Equal(t, good["mehub_app_pruning_last_success_timestamp_seconds"], failed["mehub_app_pruning_last_success_timestamp_seconds"])
	require.EqualValues(t, 1, failed["mehub_app_earliest_available_height"])
	require.Zero(t, m.Earliest())
	_, err := m.StateAvailable(context.Background(), &node.QueryStateAvailableRequest{Height: 1})
	require.Equal(t, codes.Internal, status.Code(err))

	s.probe = func(int64) error { panic("corrupt root") }
	m.expires = time.Time{}
	require.Zero(t, gather()["mehub_app_pruning_check_success"])
	_, err = m.StateAvailable(context.Background(), &node.QueryStateAvailableRequest{Height: 1})
	require.Equal(t, codes.Internal, status.Code(err))

	// Keep the oldest height but simulate a hole before a recent suffix.
	for range 9 {
		s.Commit()
	}
	s.probe = func(h int64) error {
		if h > 1 && h < 8 {
			return errors.New("no commit info found")
		}
		return nil
	}
	m.expires = time.Time{}
	gapped := gather()
	require.EqualValues(t, 1, gapped["mehub_app_pruning_check_success"])
	require.EqualValues(t, 1, gapped["mehub_app_pruning_gap_detected"])
	require.EqualValues(t, 1, gapped["mehub_app_earliest_available_height"])
	require.NotContains(t, gapped, "mehub_app_earliest_continuous_height")
	require.NotContains(t, gapped, "mehub_app_retained_height_count")
}
