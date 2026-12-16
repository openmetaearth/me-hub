package app

import (
	"context"

	abci "github.com/cometbft/cometbft/abci/types"
	nodeservice "github.com/cosmos/cosmos-sdk/client/grpc/node"

	"github.com/openmetaearth/me-hub/internal/pruning"
)

// Embed the SDK service to preserve Config and all other status fields.
type nodeService struct {
	nodeservice.ServiceServer
	retention *pruning.Monitor
}

func (s nodeService) Status(ctx context.Context, req *nodeservice.StatusRequest) (*nodeservice.StatusResponse, error) {
	res, err := s.ServiceServer.Status(ctx, req)
	if err != nil {
		return nil, err
	}
	if height := s.retention.Earliest(); height > 0 && uint64(height) <= res.Height {
		res.EarliestStoreHeight = uint64(height)
	}
	return res, nil
}

// Do not let scrapes race the multistore reload at the end of state sync.
func (app *App) OfferSnapshot(req *abci.RequestOfferSnapshot) (*abci.ResponseOfferSnapshot, error) {
	res, err := app.BaseApp.OfferSnapshot(req)
	if err == nil && res.Result == abci.ResponseOfferSnapshot_ACCEPT {
		app.retention.BeginRestore(req.Snapshot.Chunks)
	}
	return res, err
}

func (app *App) ApplySnapshotChunk(req *abci.RequestApplySnapshotChunk) (*abci.ResponseApplySnapshotChunk, error) {
	res, err := app.BaseApp.ApplySnapshotChunk(req)
	if err == nil && res.Result == abci.ResponseApplySnapshotChunk_ACCEPT {
		app.retention.ChunkApplied()
	}
	return res, err
}

func (app *App) Close() error {
	if app.metricsRegistry != nil {
		app.metricsRegistry.Unregister(app.retention)
	}
	return app.BaseApp.Close()
}
