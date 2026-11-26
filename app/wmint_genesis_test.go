package app_test

import (
	"testing"

	abci "github.com/cometbft/cometbft/abci/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	moduletestutil "github.com/cosmos/cosmos-sdk/types/module/testutil"
	minttypes "github.com/cosmos/cosmos-sdk/x/mint/types"
	"github.com/stretchr/testify/require"

	"github.com/openmetaearth/me-hub/app"
	"github.com/openmetaearth/me-hub/x/wmint"
	wminttypes "github.com/openmetaearth/me-hub/x/wmint/types"
)

func TestWmintDefaultGenesisWiring(t *testing.T) {
	cfg := moduletestutil.MakeTestEncodingConfig()
	genesis := app.NewDefaultGenesisState(cfg.Codec)
	data := genesis[minttypes.ModuleName]
	require.NotEmpty(t, data)
	var gs wminttypes.GenesisState
	cfg.Codec.MustUnmarshalJSON(data, &gs)
	require.Equal(t, "0", gs.MintedAmount)
	require.Equal(t, "0", gs.PerBlockMintAmount)
	require.Equal(t, "0", gs.IssuanceHeight)
	require.NoError(t, (wmint.AppModuleBasic{}).ValidateGenesis(cfg.Codec, cfg.TxConfig, data))
}

func TestInitChainerRequiresMintGenesis(t *testing.T) {
	for _, state := range []string{`{}`, `{"mint":null}`} {
		// Reject before invoking any module keeper or resetting issuance counters.
		_, err := new(app.App).InitChainer(sdk.Context{}, &abci.RequestInitChain{AppStateBytes: []byte(state)})
		require.ErrorContains(t, err, "missing mint genesis")
	}
}
