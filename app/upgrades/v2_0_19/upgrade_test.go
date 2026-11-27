package v2_0_19_test //nolint:revive

import (
	"math/big"
	"testing"

	cometbftproto "github.com/cometbft/cometbft/proto/tendermint/types"
	storetypes "github.com/cosmos/cosmos-sdk/store/types"
	upgradetypes "github.com/cosmos/cosmos-sdk/x/upgrade/types"
	"github.com/stretchr/testify/require"

	"github.com/openmetaearth/me-hub/app/apptesting"
	"github.com/openmetaearth/me-hub/app/upgrades/v2_0_19"
	regiongovtypes "github.com/openmetaearth/me-hub/x/regiongov/types"
	wminttypes "github.com/openmetaearth/me-hub/x/wmint/types"
)

func TestUpgradePreservesV2018State(t *testing.T) {
	a := apptesting.Setup(t, false)
	plan := upgradetypes.Plan{Name: "v2.0.19", Height: 100}
	ctx := a.NewContext(false, cometbftproto.Header{Height: plan.Height})
	require.True(t, a.UpgradeKeeper.HasHandler(plan.Name))
	require.Equal(t, storetypes.StoreUpgrades{}, v2_0_19.Upgrade.StoreUpgrades)
	versions := a.UpgradeKeeper.GetModuleVersionMap(ctx)
	require.NotZero(t, versions[regiongovtypes.ModuleName])

	// A live v2.0.18 database has issuance counters, but no genesis-import offset.
	mintStore := ctx.KVStore(a.GetKey(wminttypes.StoreKey))
	mintStore.Delete(wminttypes.IssuanceHeightOffsetKey)
	minted, last := big.NewInt(7927448000000), big.NewInt(79274480000)
	a.MintKeeper.SetMintedCoinAmount(ctx, *minted)
	a.MintKeeper.SetPerBlockMintCoinAmount(ctx, *last)
	params := a.RegionGovKeeper.GetParams(ctx)
	params.PassThresholdPercent = 67
	require.NoError(t, a.RegionGovKeeper.SetParams(ctx, params))

	a.UpgradeKeeper.ApplyUpgrade(ctx, plan)

	require.Equal(t, plan.Height, a.UpgradeKeeper.GetDoneHeight(ctx, plan.Name))
	require.Equal(t, versions, a.UpgradeKeeper.GetModuleVersionMap(ctx))
	require.Equal(t, params, a.RegionGovKeeper.GetParams(ctx))
	require.Equal(t, *minted, a.MintKeeper.GetMintedCoinAmount(ctx))
	require.Equal(t, *last, a.MintKeeper.GetPerBlockMintCoinAmount(ctx))
	require.False(t, mintStore.Has(wminttypes.IssuanceHeightOffsetKey))
	require.Equal(t, plan.Height, a.MintKeeper.IssuanceHeight(ctx, plan.Height))
}
