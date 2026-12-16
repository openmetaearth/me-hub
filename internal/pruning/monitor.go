package pruning

import (
	"context"
	"sync"
	"time"

	"cosmossdk.io/log"
	pruningtypes "cosmossdk.io/store/pruning/types"
	storetypes "cosmossdk.io/store/types"
	dbm "github.com/cosmos/cosmos-db"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/openmetaearth/me-hub/types/node"
)

const (
	FlagCacheTTL    = "pruning-check-interval"
	DefaultCacheTTL = time.Minute
)

// Monitor shares a lazily refreshed snapshot across RPCs and scrapes. No
// worker outlives the app, and idle nodes pay no periodic inspection cost.
type Monitor struct {
	inspector inspector
	moniker   string
	logger    log.Logger
	ttl       time.Duration

	mu            sync.RWMutex
	restoreChunks uint32
	expires       time.Time
	cached        node.QueryPruningResponse
}

func New(db dbm.DB, store storetypes.CommitMultiStore, keys map[string]*storetypes.KVStoreKey, moniker string, ttl time.Duration, logger log.Logger) *Monitor {
	if ttl <= 0 {
		ttl = DefaultCacheTTL
	}
	return &Monitor{inspector: newInspector(db, store, keys), moniker: moniker, ttl: ttl, logger: logger}
}

func options(opts pruningtypes.PruningOptions) *node.PruningOptions {
	strategy := "unknown"
	switch opts.GetPruningStrategy() {
	case pruningtypes.PruningDefault:
		strategy = pruningtypes.PruningOptionDefault
	case pruningtypes.PruningNothing:
		strategy = pruningtypes.PruningOptionNothing
	case pruningtypes.PruningEverything:
		strategy = pruningtypes.PruningOptionEverything
	case pruningtypes.PruningCustom:
		strategy = pruningtypes.PruningOptionCustom
	}
	return &node.PruningOptions{Strategy: strategy, KeepRecent: opts.KeepRecent, Interval: opts.Interval}
}

// BeginRestore drains active reads before state sync delivers the first chunk.
// The SDK rebuilds the store map asynchronously, after publishing the DB height.
func (m *Monitor) BeginRestore(chunks uint32) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.restoreChunks = chunks
	m.expires = time.Time{}
	m.cached = node.QueryPruningResponse{
		Moniker: m.moniker, Pruning: options(m.inspector.store.GetPruning()), Detection: &node.Detection{},
	}
}

// ChunkApplied counts only accepted chunks. The SDK waits for the full restore
// before accepting the last one. A failed restore requires a node restart.
func (m *Monitor) ChunkApplied() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.restoreChunks > 0 {
		m.restoreChunks--
	}
}

// Snapshots are immutable after publication. On failure keep last good data
// with its original timestamp and an explicit failed check, not a false zero.
func (m *Monitor) snapshot() node.QueryPruningResponse {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.restoreChunks > 0 || time.Now().Before(m.expires) {
		return m.cached
	}
	result, err := m.inspector.scan()
	now := time.Now()
	d := &node.Detection{Method: "binary_search", Estimated: true, LastCheckedAt: now.Unix(), CheckSuccess: err == nil}
	if err != nil {
		m.logger.Error("failed to inspect application state retention", "error", err)
		result = m.cached
		d.LastSuccessAt = result.Detection.GetLastSuccessAt()
		d.GapDetected = result.Detection.GetGapDetected()
	} else {
		d.LastSuccessAt = d.LastCheckedAt
		d.GapDetected = result.EarliestContinuousHeight == 0
	}
	result.Detection = d
	result.Pruning = options(m.inspector.store.GetPruning())
	result.Moniker = m.moniker
	m.cached = result
	m.expires = now.Add(m.ttl)
	return result
}

// Earliest returns zero (SDK unknown) rather than publish a failed scan.
func (m *Monitor) Earliest() int64 {
	result := m.snapshot()
	if !result.Detection.CheckSuccess {
		return 0
	}
	return result.EarliestAvailableHeight
}

func (m *Monitor) Pruning(ctx context.Context, req *node.QueryPruningRequest) (*node.QueryPruningResponse, error) {
	result := m.snapshot()
	result.ChainId = sdk.UnwrapSDKContext(ctx).ChainID()
	if !req.GetDetail() {
		result.Stores = nil
	}
	return &result, nil
}

func (m *Monitor) StateAvailable(_ context.Context, req *node.QueryStateAvailableRequest) (*node.QueryStateAvailableResponse, error) {
	h := req.GetHeight()
	if h <= 0 {
		return nil, status.Error(codes.InvalidArgument, "height must be positive")
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.restoreChunks > 0 {
		return nil, status.Error(codes.Unavailable, "application snapshot restore in progress")
	}
	tip, err := m.inspector.latest()
	if err != nil {
		return nil, status.Error(codes.Unavailable, "committed application height unavailable")
	}
	res := &node.QueryStateAvailableResponse{Height: h, LatestHeight: tip}
	if h > tip {
		res.Reason = "future_height"
		return res, nil
	}
	res.Available, err = m.inspector.available(h)
	if err != nil {
		return nil, status.Error(codes.Internal, "could not check historical application state")
	}
	if !res.Available {
		res.Reason = "version_not_available"
	}
	return res, nil
}
