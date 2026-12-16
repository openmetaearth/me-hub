package app_test

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"cosmossdk.io/log"
	pruningtypes "cosmossdk.io/store/pruning/types"
	"cosmossdk.io/store/snapshots"
	snapshottypes "cosmossdk.io/store/snapshots/types"
	abci "github.com/cometbft/cometbft/abci/types"
	dbm "github.com/cosmos/cosmos-db"
	"github.com/cosmos/cosmos-sdk/baseapp"
	"github.com/cosmos/cosmos-sdk/client"
	"github.com/cosmos/cosmos-sdk/client/flags"
	nodeservice "github.com/cosmos/cosmos-sdk/client/grpc/node"
	"github.com/cosmos/cosmos-sdk/codec"
	"github.com/cosmos/cosmos-sdk/server/api"
	"github.com/cosmos/cosmos-sdk/server/config"
	"github.com/cosmos/cosmos-sdk/testutil/sims"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"

	"github.com/openmetaearth/me-hub/app"
	"github.com/openmetaearth/me-hub/types/node"
)

func TestNodeRetentionQueries(t *testing.T) {
	enc := app.MakeEncodingConfig()
	home, logger := t.TempDir(), log.NewNopLogger()
	reg := prometheus.NewPedanticRegistry()
	prev := prometheus.DefaultRegisterer
	prometheus.DefaultRegisterer = reg
	t.Cleanup(func() { prometheus.DefaultRegisterer = prev })
	a := app.New(logger, dbm.NewMemDB(), nil, true, nil, home, 0, enc,
		sims.AppOptionsMap{flags.FlagHome: home, "skip-wasm-init": true, "instrumentation.prometheus": true, "moniker": "node-test"},
		baseapp.SetChainID("test-chain"), baseapp.SetPruning(pruningtypes.NewPruningOptions(pruningtypes.PruningEverything)))
	t.Cleanup(func() { require.NoError(t, a.Close()) })
	for range 11 {
		a.CommitMultiStore().Commit()
	}
	before := a.LastCommitID()
	ctx := context.Background()
	// RPC-only nodes don't register the SDK node service.
	resp, err := a.Query(ctx, &abci.RequestQuery{Path: "/metaearth.node.v1.Query/Pruning"})
	require.NoError(t, err)
	require.Zero(t, resp.Code, resp.Log)
	var result node.QueryPruningResponse
	require.NoError(t, result.Unmarshal(resp.Value))
	require.True(t, result.Detection.CheckSuccess)
	require.EqualValues(t, 8, result.EarliestAvailableHeight)
	require.Empty(t, result.Stores)
	require.Equal(t, "everything", result.Pruning.Strategy)
	require.EqualValues(t, 2, result.Pruning.KeepRecent)
	require.Equal(t, "node-test", result.Moniker)
	families, err := reg.Gather()
	require.NoError(t, err)
	require.NotEmpty(t, families)

	clientCtx := client.Context{}.WithCodec(enc.Codec).WithInterfaceRegistry(enc.InterfaceRegistry).WithTxConfig(enc.TxConfig)
	cfg := config.DefaultConfig()
	cfg.PruningKeepRecent = "123"
	a.RegisterNodeService(clientCtx, *cfg)
	grpcCodec := codec.NewProtoCodec(enc.InterfaceRegistry).GRPCCodec()
	srv := grpc.NewServer(grpc.ForceServerCodec(grpcCodec))
	a.RegisterGRPCServer(srv)
	lis := bufconn.Listen(1 << 20)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)
	conn, err := grpc.NewClient("passthrough:///local", grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }),
		grpc.WithDefaultCallOptions(grpc.ForceCodec(grpcCodec)))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })
	c := nodeservice.NewServiceClient(conn)
	info, err := c.Status(ctx, &nodeservice.StatusRequest{})
	require.NoError(t, err)
	require.EqualValues(t, 11, info.Height)
	require.EqualValues(t, 8, info.EarliestStoreHeight)
	settings, err := c.Config(ctx, &nodeservice.ConfigRequest{})
	require.NoError(t, err)
	require.Equal(t, "123", settings.PruningKeepRecent)

	apiSrv := api.New(clientCtx.WithGRPCClient(conn), logger, srv)
	a.RegisterAPIRoutes(apiSrv, config.APIConfig{})
	get := func(path string) []byte {
		w := httptest.NewRecorder()
		apiSrv.GRPCGatewayRouter.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		return w.Body.Bytes()
	}
	var body map[string]any
	require.NoError(t, json.Unmarshal(get("/mehub/node/v1/pruning?detail=true"), &body))
	require.Equal(t, "test-chain", body["chain_id"])
	require.Equal(t, "8", body["earliest_available_height"])
	require.Len(t, body["stores"], len(app.KVStoreKeys))
	require.JSONEq(t, `{"height":"7","latest_height":"11","available":false,"reason":"version_not_available"}`,
		string(get("/mehub/node/v1/state_available/7")))
	require.Equal(t, before, a.LastCommitID())
}

func TestNodeRetentionAfterStateSync(t *testing.T) {
	reg := prometheus.NewPedanticRegistry()
	prev := prometheus.DefaultRegisterer
	prometheus.DefaultRegisterer = reg
	t.Cleanup(func() { prometheus.DefaultRegisterer = prev })
	newNode := func(collect bool) *app.App {
		home := t.TempDir()
		ss, err := snapshots.NewStore(dbm.NewMemDB(), t.TempDir())
		require.NoError(t, err)
		a := app.New(log.NewNopLogger(), dbm.NewMemDB(), nil, true, nil, home, 0, app.MakeEncodingConfig(),
			sims.AppOptionsMap{flags.FlagHome: home, "skip-wasm-init": true, "instrumentation.prometheus": collect},
			baseapp.SetChainID("test-chain"), baseapp.SetSnapshot(ss, snapshottypes.NewSnapshotOptions(0, 1)))
		t.Cleanup(func() { require.NoError(t, a.Close()) })
		return a
	}
	source := newNode(false)
	for h := 1; h <= 5; h++ {
		source.CommitMultiStore().GetKVStore(app.KVStoreKeys["bank"]).Set([]byte("key"), []byte{byte(h)})
		source.CommitMultiStore().Commit()
	}
	snap, err := source.SnapshotManager().Create(5)
	require.NoError(t, err)
	meta, err := snap.ToABCI()
	require.NoError(t, err)
	target := newNode(true)
	response, err := target.OfferSnapshot(&abci.RequestOfferSnapshot{Snapshot: &meta})
	require.NoError(t, err)
	require.Equal(t, abci.ResponseOfferSnapshot_ACCEPT, response.Result)
	retry, err := target.ApplySnapshotChunk(&abci.RequestApplySnapshotChunk{Chunk: []byte("bad chunk")})
	require.NoError(t, err)
	require.Equal(t, abci.ResponseApplySnapshotChunk_RETRY, retry.Result)
	families, err := reg.Gather()
	require.NoError(t, err)
	for _, f := range families {
		require.NotEqual(t, "mehub_app_earliest_available_height", f.GetName())
	}
	for index := range meta.Chunks {
		chunk, err := source.SnapshotManager().LoadChunk(meta.Height, meta.Format, index)
		require.NoError(t, err)
		applied, err := target.ApplySnapshotChunk(&abci.RequestApplySnapshotChunk{Index: index, Chunk: chunk})
		require.NoError(t, err)
		require.Equal(t, abci.ResponseApplySnapshotChunk_ACCEPT, applied.Result)
	}
	require.Equal(t, source.LastCommitID(), target.LastCommitID())
	resp, err := target.Query(context.Background(), &abci.RequestQuery{Path: "/metaearth.node.v1.Query/Pruning"})
	require.NoError(t, err)
	require.Zero(t, resp.Code, resp.Log)
	var r node.QueryPruningResponse
	require.NoError(t, r.Unmarshal(resp.Value))
	require.True(t, r.Detection.CheckSuccess)
	require.EqualValues(t, 5, r.EarliestAvailableHeight)
	require.EqualValues(t, 1, r.RetainedHeightCount)
}
