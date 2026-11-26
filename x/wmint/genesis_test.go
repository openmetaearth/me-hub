package wmint

import (
	"math"
	"math/big"
	"strconv"
	"testing"

	sdkmath "cosmossdk.io/math"
	"github.com/cosmos/cosmos-sdk/types/module"

	sdk "github.com/cosmos/cosmos-sdk/types"
	moduletestutil "github.com/cosmos/cosmos-sdk/types/module/testutil"
	minttypes "github.com/cosmos/cosmos-sdk/x/mint/types"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/openmetaearth/me-hub/x/wmint/types"
)

func TestGenesisRoundTrip(t *testing.T) {
	const lastHeight = int64(types.OneYearTotalBlocks) // next block must halve
	const cap = int64(types.TotalMintCoinsAmount)
	cfg := moduletestutil.MakeTestEncodingConfig()
	fresh := func(t *testing.T) (*KeeperTestSuite, AppModule) {
		s := new(KeeperTestSuite)
		s.SetT(t)
		s.SetupTest() // independent in-memory database
		return s, NewAppModule(cfg.Codec, s.wmintKeeper, accountKeeperAdapter{s.accKeeper}, nil, nil)
	}
	for _, tc := range []struct {
		name         string
		minted, next int64
	}{
		{"halving", cap / 2, 39637240000},
		{"clamp", cap - 7, 7},
		{"at cap", cap, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src, source := fresh(t)
			ctx := src.ctx.WithBlockHeight(lastHeight)
			// Source is an existing database: no issuance offset key.
			require.NoError(t, src.wmintKeeper.Minter.Set(ctx, minttypes.DefaultInitialMinter()))
			require.NoError(t, src.wmintKeeper.Params.Set(ctx, minttypes.DefaultParams()))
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
			for _, first := range []int64{lastHeight + 1, 1, 2*lastHeight + 1} {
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

func TestDefaultGenesisFirstDay(t *testing.T) {
	cfg := moduletestutil.MakeTestEncodingConfig()
	for _, first := range []int64{1, 1000} {
		t.Run(strconv.FormatInt(first, 10), func(t *testing.T) {
			s := new(KeeperTestSuite)
			s.SetT(t)
			s.SetupTest()
			am := NewAppModule(cfg.Codec, s.wmintKeeper, accountKeeperAdapter{s.accKeeper}, nil, nil)
			// Exercise the same basic-manager dispatch the app uses.
			manager := module.NewBasicManagerFromManager(module.NewManager(am), nil)
			genesis := manager.DefaultGenesis(cfg.Codec)
			require.NoError(t, manager.ValidateGenesis(cfg.Codec, cfg.TxConfig, genesis))
			initCtx := s.ctx.WithBlockHeight(first)
			if first == 1 {
				initCtx = initCtx.WithBlockHeight(0)
			}
			s.accKeeper.EXPECT().GetModuleAccount(initCtx, minttypes.ModuleName).Return(nil)
			var genesisModule module.HasGenesis = am
			genesisModule.InitGenesis(initCtx, cfg.Codec, genesis[minttypes.ModuleName])
			coins := sdk.NewCoins(sdk.NewCoin("umec", sdkmath.NewInt(79274480000)))
			s.bankKeeper.EXPECT().MintCoins(mock.Anything, minttypes.ModuleName, coins).Return(nil).Times(types.OneDayTotalBlocks)
			s.bankKeeper.EXPECT().SendCoinsFromModuleToModule(mock.Anything, minttypes.ModuleName, "treasury_pool", coins).Return(nil).Times(types.OneDayTotalBlocks)
			for height := first; height < first+types.OneDayTotalBlocks; height++ {
				ctx := s.ctx.WithBlockHeight(height)
				require.NoError(t, am.BeginBlock(ctx))
			}
			ctx := s.ctx.WithBlockHeight(first + types.OneDayTotalBlocks - 1)
			minted := s.wmintKeeper.GetMintedCoinAmount(ctx)
			require.Equal(t, int64(1369863014400000), minted.Int64())
			var exported types.GenesisState
			cfg.Codec.MustUnmarshalJSON(genesisModule.ExportGenesis(ctx, cfg.Codec), &exported)
			require.Equal(t, "17280", exported.IssuanceHeight)
			require.Equal(t, "79274480000", exported.PerBlockMintAmount)
		})
	}
}

func TestIssuanceHeightCompatibility(t *testing.T) {
	s := new(KeeperTestSuite)
	s.SetT(t)
	s.SetupTest()
	k, ctx := s.wmintKeeper, s.ctx
	// An existing DB has no offset key and must retain its original schedule.
	require.Equal(t, int64(123), k.IssuanceHeight(ctx, 123))
	k.SetIssuanceHeightOffset(ctx, -100)
	require.Equal(t, int64(0), k.IssuanceHeight(ctx, 99))
	require.Equal(t, int64(1), k.IssuanceHeight(ctx, 101))
	k.SetIssuanceHeightOffset(ctx, 100)
	require.Equal(t, int64(math.MaxInt64), k.IssuanceHeight(ctx, math.MaxInt64))
}

func TestRewardPeriodBoundaries(t *testing.T) {
	for _, tc := range []struct{ period, want int64 }{
		{-1, 0}, {0, 79274480000}, {1, 39637240000}, {2, 19818620000},
		{70, 10000}, {71, 0}, {math.MaxInt64, 0},
	} {
		require.Equal(t, sdkmath.NewInt(tc.want), RewardForPeriod(tc.period), tc.period)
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
