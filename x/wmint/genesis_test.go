package wmint

import (
	"math/big"
	"testing"

	sdk "github.com/cosmos/cosmos-sdk/types"
	moduletestutil "github.com/cosmos/cosmos-sdk/types/module/testutil"
	minttypes "github.com/cosmos/cosmos-sdk/x/mint/types"
	"github.com/stretchr/testify/require"

	"github.com/openmetaearth/me-hub/x/wmint/types"
)

func TestGenesisRoundTrip(t *testing.T) {
	const lastHeight = int64(types.OneYearTotalBlocks) // next block must halve
	const supplyCap = int64(types.TotalMintCoinsAmount)
	cfg := moduletestutil.MakeTestEncodingConfig()
	fresh := func(t *testing.T) (*KeeperTestSuite, AppModule) {
		s := new(KeeperTestSuite)
		s.SetT(t)
		s.SetupTest() // independent in-memory database
		return s, NewAppModule(cfg.Codec, s.wmintKeeper, s.accKeeper, nil, nil)
	}
	for _, tc := range []struct {
		name         string
		minted, next int64
	}{
		{"halving", supplyCap / 2, 39637240000},
		{"clamp", supplyCap - 7, 7},
		{"at cap", supplyCap, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src, source := fresh(t)
			ctx := src.ctx.WithBlockHeight(lastHeight)
			// Source is an existing database: no issuance offset key.
			src.wmintKeeper.SetMinter(ctx, minttypes.DefaultInitialMinter())
			require.NoError(t, src.wmintKeeper.SetParams(ctx, minttypes.DefaultParams()))
			src.wmintKeeper.SetMintedCoinAmount(ctx, *big.NewInt(tc.minted))
			src.wmintKeeper.SetPerBlockMintCoinAmount(ctx, *big.NewInt(79274480000))
			data := source.ExportGenesis(ctx, cfg.Codec)
			require.NoError(t, source.ValidateGenesis(cfg.Codec, cfg.TxConfig, data))

			advance := func(s *KeeperTestSuite, ctx sdk.Context) {
				if tc.next == 0 {
					s.bankKeeper.EXPECT().SendCoinsFromModuleToModule(ctx, minttypes.ModuleName, "treasury_pool", sdk.NewCoins()).Return(nil)
				} else {
					s.setMockBankKeeper(ctx, tc.next)
				}
				BeginBlocker(ctx, s.wmintKeeper, nil)
			}
			nextCtx := ctx.WithBlockHeight(lastHeight + 1)
			advance(src, nextCtx)
			want := source.ExportGenesis(nextCtx, cfg.Codec)
			for _, first := range []int64{lastHeight + 1, 1} {
				dst, restored := fresh(t)
				initCtx := dst.ctx.WithBlockHeight(first)
				if first == 1 {
					initCtx = initCtx.WithBlockHeight(0) // BaseApp.InitChain convention
				}
				dst.accKeeper.EXPECT().GetModuleAccount(initCtx, minttypes.ModuleName).Return(nil)
				restored.InitGenesis(initCtx, cfg.Codec, data)
				minted := dst.wmintKeeper.GetMintedCoinAmount(initCtx)
				last := dst.wmintKeeper.GetPerBlockMintCoinAmount(initCtx)
				require.Equal(t, tc.minted, minted.Int64())
				require.Equal(t, int64(79274480000), last.Int64())
				ctx := initCtx.WithBlockHeight(first)
				advance(dst, ctx)
				require.JSONEq(t, string(want), string(restored.ExportGenesis(ctx, cfg.Codec)))
			}
		})
	}
}

func TestGenesisRequiresIssuanceHistory(t *testing.T) {
	cfg := moduletestutil.MakeTestEncodingConfig()
	basic := AppModuleBasic{}
	require.NoError(t, basic.ValidateGenesis(cfg.Codec, cfg.TxConfig, basic.DefaultGenesis(cfg.Codec)))
	legacy := cfg.Codec.MustMarshalJSON(minttypes.DefaultGenesisState())
	require.Error(t, basic.ValidateGenesis(cfg.Codec, cfg.TxConfig, legacy))
	require.Panics(t, func() { AppModule{}.InitGenesis(sdk.Context{}, cfg.Codec, legacy) })
	for _, fields := range [][3]string{{"", "0", "0"}, {"0", "", "0"}, {"0", "0", ""}, {"-1", "0", "1"}, {"1000000000000000001", "0", "1"}, {"1", "2", "1"}, {"1", "0", "0"}, {"1", "0", "-1"}} {
		gs := mintGenesis(minttypes.DefaultGenesisState(), 0, 0, 0)
		gs.MintedAmount, gs.PerBlockMintAmount, gs.IssuanceHeight = fields[0], fields[1], fields[2]
		require.Error(t, basic.ValidateGenesis(cfg.Codec, cfg.TxConfig, cfg.Codec.MustMarshalJSON(gs)), fields)
	}
}
