package wstaking

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	cmtbytes "github.com/cometbft/cometbft/libs/bytes"
	rpcclient "github.com/cometbft/cometbft/rpc/client"
	coretypes "github.com/cometbft/cometbft/rpc/core/types"
	"github.com/cosmos/cosmos-sdk/client"
	"github.com/cosmos/cosmos-sdk/server/api"
	"github.com/cosmos/cosmos-sdk/types/module"
	"github.com/stretchr/testify/require"

	"github.com/openmetaearth/me-hub/x/wstaking/types"
)

// Record what the REST gateway sends to the query backend, without starting a node.
type gatewayQueryRecorder struct {
	client.CometRPC
	method string
	data   []byte
}

func (r *gatewayQueryRecorder) ABCIQueryWithOptions(_ context.Context, method string, data cmtbytes.HexBytes, _ rpcclient.ABCIQueryOptions) (*coretypes.ResultABCIQuery, error) {
	r.method, r.data = method, data
	return &coretypes.ResultABCIQuery{}, nil
}

func TestAppModuleGatewayRoutes(t *testing.T) {
	backend := new(gatewayQueryRecorder)
	ctx := client.Context{Client: backend}
	mux := api.New(ctx, nil, nil).GRPCGatewayRouter
	basics := module.NewBasicManagerFromManager(module.NewManager(AppModule{}), nil)
	basics.RegisterGRPCGatewayRoutes(ctx, mux)

	query := func(path, wantMethod string) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.Equal(t, wantMethod, backend.method)
	}
	query("/metaearth/wstaking/fixed_deposit_cfg?regionIds=experience_region", "/metaearth.wstaking.Query/FixedDepositCfg")
	var req types.QueryFixedDepositCfgRequest
	require.NoError(t, req.Unmarshal(backend.data))
	require.Equal(t, []string{"experience_region"}, req.RegionIds)

	query("/cosmos/staking/v1beta1/validators", "/cosmos.staking.v1beta1.Query/Validators")
}
