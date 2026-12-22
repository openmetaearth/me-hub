package v3rc6_test

import (
	"testing"
	"time"

	"cosmossdk.io/core/header"
	"cosmossdk.io/math"
	"cosmossdk.io/x/nft"
	upgradetypes "cosmossdk.io/x/upgrade/types"
	abci "github.com/cometbft/cometbft/abci/types"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/openmetaearth/me-hub/app/apptesting"
	"github.com/openmetaearth/me-hub/app/upgrades"
	v3rc6 "github.com/openmetaearth/me-hub/app/upgrades/v3.0.0.rc6"
	wnfttypes "github.com/openmetaearth/me-hub/x/wnft/types"
	stakingtypes "github.com/openmetaearth/me-hub/x/wstaking/types"
)

// legacyFixedDepositClass is the class definition used by RC3.
func legacyFixedDepositClass() nft.Class {
	return nft.Class{
		Id:          wnfttypes.FixedDepositCertificateClassID,
		Name:        "Fixed Deposit Certificate",
		Symbol:      "FDC",
		Description: "Transferable certificate for the principal and interest of a fixed deposit.",
	}
}

func TestV3RC6BurnRedeemedFixedDepositNFTs(t *testing.T) {
	a := apptesting.Setup(t)
	defer a.Close()
	blockTime := time.Unix(1700000000, 0).UTC()
	ctx := a.NewContext(false).WithBlockHeight(2).WithBlockTime(blockTime).WithHeaderInfo(header.Info{Height: 2, Time: blockTime})
	legacyClass := legacyFixedDepositClass()
	classID := legacyClass.Id
	require.NoError(t, a.WNFTKeeper.UpdateClass(ctx, legacyClass))
	owner := sdk.AccAddress(make([]byte, 20))
	const otherClassID = "other-nft-class"
	otherClass := nft.Class{Id: otherClassID, Name: "Other NFT Class", Symbol: "OTHER", Uri: "ipfs://other-class"}
	require.NoError(t, a.WNFTKeeper.SaveClass(ctx, otherClass))
	require.NotEqual(t, legacyClass, wnfttypes.FixedDepositCertificateClass())

	// Model the state left by the pre-RC6 withdrawal flow: paid receipts have
	// REDEEMED data and their deposit records have already been removed.
	mintReceipt := func(class, tokenID string, depositID, state uint64) {
		t.Helper()
		data, err := codectypes.NewAnyWithValue(&wnfttypes.FixedDepositNftData{
			FixedDepositId: depositID, SettlementRegionId: stakingtypes.MeEarthRegionId,
		})
		require.NoError(t, err)
		data.Value = protowire.AppendVarint(protowire.AppendTag(data.Value, 3, protowire.VarintType), state)
		require.NoError(t, a.WNFTKeeper.Mint(ctx, nft.NFT{ClassId: class, Id: tokenID, Data: data, Uri: "ipfs://receipt", UriHash: "hash"}, owner))
	}
	mintReceipt(classID, "fd-0", 0, 2)
	mintReceipt(classID, "fd-1", 1, 1)
	mintReceipt(classID, "fd-2", 2, 1)
	mintReceipt(classID, "fd-3", 3, 2)
	mintReceipt(otherClassID, "fd-0", 0, 2)

	principal := sdk.NewInt64Coin("umec", 1_000_000)
	for _, id := range []uint64{1, 2} {
		a.StakingKeeper.SetFixedDeposit(ctx, stakingtypes.FixedDeposit{
			Id: id, Account: wnfttypes.FixedDepositTokenID(id), Principal: principal,
			Interest: sdk.NewInt64Coin("umec", 10_000), Term: 30, Rate: math.LegacyOneDec(),
			StartTime: ctx.BlockTime().Add(-31 * 24 * time.Hour), EndTime: ctx.BlockTime().Add(-24 * time.Hour),
		})
	}
	a.StakingKeeper.SetFixedDepositCount(ctx, 6)
	a.StakingKeeper.SetFixedDepositTotalAmount(ctx, stakingtypes.FixedDepositTotal{Amount: principal.Add(principal)})
	a.StakingKeeper.InitFixedDepositCountOfCfg(ctx, stakingtypes.MeEarthRegionId, 30)
	for i := 0; i < 2; i++ {
		require.NoError(t, a.StakingKeeper.IncreaseFixedDepositCountOfCfg(ctx, stakingtypes.MeEarthRegionId, 30))
	}
	deposits := a.StakingKeeper.GetAllFixedDeposit(ctx)
	balance := a.BankKeeper.GetAllBalances(ctx, owner)
	total, found := a.StakingKeeper.GetFixedDepositTotalAmount(ctx)
	require.True(t, found)

	vm := a.ModuleManager().GetVersionMap()
	require.NoError(t, a.UpgradeKeeper.SetModuleVersionMap(ctx, vm))
	// Use the literal name submitted in the software upgrade proposal.
	plan := upgradetypes.Plan{Name: v3rc6.UpgradeName, Height: 105}
	require.True(t, a.UpgradeKeeper.HasHandler(plan.Name))
	require.NoError(t, a.UpgradeKeeper.ScheduleUpgrade(ctx, plan))
	before := a.WNFTKeeper.GetNFTsOfClass(ctx, classID)
	// The new binary must reject execution before the scheduled height.
	ctx = ctx.WithBlockHeight(plan.Height - 1).WithHeaderInfo(header.Info{Height: plan.Height - 1, Time: blockTime})
	_, err := a.PreBlocker(ctx, nil)
	require.ErrorContains(t, err, "BINARY UPDATED BEFORE TRIGGER")
	require.Equal(t, before, a.WNFTKeeper.GetNFTsOfClass(ctx, classID))
	class, found := a.WNFTKeeper.GetClass(ctx, classID)
	require.True(t, found)
	require.Equal(t, legacyClass, class)

	ctx = ctx.WithBlockHeight(plan.Height).WithHeaderInfo(header.Info{Height: plan.Height, Time: blockTime})
	_, err = a.PreBlocker(ctx, nil)
	require.NoError(t, err)
	done, err := a.UpgradeKeeper.GetDoneHeight(ctx, plan.Name)
	require.NoError(t, err)
	require.Equal(t, plan.Height, done)
	class, found = a.WNFTKeeper.GetClass(ctx, classID)
	require.True(t, found)
	require.Equal(t, wnfttypes.FixedDepositCertificateClass(), class)
	require.Equal(t, classID, class.Id)
	require.Zero(t, a.WNFTKeeper.GetClassTotalSupplyCap(ctx, classID))
	gotOtherClass, found := a.WNFTKeeper.GetClass(ctx, otherClassID)
	require.True(t, found)
	require.Equal(t, otherClass, gotOtherClass)

	for _, tokenID := range []string{"fd-0", "fd-3"} {
		_, found := a.WNFTKeeper.GetNFT(ctx, classID, tokenID)
		require.False(t, found, tokenID)
		require.Empty(t, a.WNFTKeeper.GetOwner(ctx, classID, tokenID))
	}
	for _, id := range []uint64{1, 2} {
		tokenID := wnfttypes.FixedDepositTokenID(id)
		token, found := a.WNFTKeeper.GetNFT(ctx, classID, tokenID)
		require.True(t, found, tokenID)
		require.Equal(t, owner, a.WNFTKeeper.GetOwner(ctx, classID, tokenID))
		expected, err := codectypes.NewAnyWithValue(&wnfttypes.FixedDepositNftData{
			FixedDepositId: id, SettlementRegionId: stakingtypes.MeEarthRegionId,
		})
		require.NoError(t, err)
		require.Equal(t, expected.TypeUrl, token.Data.TypeUrl)
		require.Equal(t, expected.Value, token.Data.Value)
		require.Equal(t, "ipfs://receipt", token.Uri)
		require.Equal(t, "hash", token.UriHash)
		response, err := a.StakingKeeper.FixedDepositByTokenId(ctx, &stakingtypes.QueryFixedDepositByTokenIdRequest{TokenId: tokenID})
		require.NoError(t, err)
		require.Equal(t, id, response.FixedDeposit.Id)
		require.Equal(t, owner.String(), response.Owner)
	}
	require.Equal(t, uint64(2), a.WNFTKeeper.GetTotalSupply(ctx, classID))
	require.Len(t, a.WNFTKeeper.GetNFTsOfClassByOwner(ctx, classID, owner), 2)
	otherToken, found := a.WNFTKeeper.GetNFT(ctx, otherClassID, "fd-0")
	require.True(t, found)
	require.Equal(t, uint64(1), a.WNFTKeeper.GetTotalSupply(ctx, otherClassID))
	require.Equal(t, []byte{24, 2}, otherToken.Data.Value[len(otherToken.Data.Value)-2:])
	require.Equal(t, deposits, a.StakingKeeper.GetAllFixedDeposit(ctx))
	require.Equal(t, balance, a.BankKeeper.GetAllBalances(ctx, owner))
	require.Equal(t, uint64(6), a.StakingKeeper.GetFixedDepositCount(ctx))
	require.Equal(t, uint64(2), a.StakingKeeper.GetFixedDepositCountOfCfg(ctx, stakingtypes.MeEarthRegionId, 30))
	gotTotal, found := a.StakingKeeper.GetFixedDepositTotalAmount(ctx)
	require.True(t, found)
	require.Equal(t, total, gotTotal)

	// Re-executing the migration must leave the migrated receipts intact.
	migrated := a.WNFTKeeper.GetNFTsOfClass(ctx, classID)
	handler := v3rc6.CreateUpgradeHandler(a.ModuleManager(), a.Configurator(), &upgrades.UpgradeKeepers{
		WNFTKeeper: a.WNFTKeeper, StakingKeeper: a.StakingKeeper,
	})
	_, err = handler(ctx, plan, vm)
	require.NoError(t, err)
	require.Equal(t, migrated, a.WNFTKeeper.GetNFTsOfClass(ctx, classID))
	class, found = a.WNFTKeeper.GetClass(ctx, classID)
	require.True(t, found)
	require.Equal(t, wnfttypes.FixedDepositCertificateClass(), class)
	require.Equal(t, uint64(2), a.WNFTKeeper.GetTotalSupply(ctx, classID))
}

func TestV3RC6InvalidReceiptRollsBackMigration(t *testing.T) {
	a := apptesting.Setup(t)
	defer a.Close()
	blockTime := time.Unix(1700000000, 0).UTC()
	ctx := a.NewContext(false).WithBlockTime(blockTime)
	legacyClass := legacyFixedDepositClass()
	classID := legacyClass.Id
	require.NoError(t, a.WNFTKeeper.UpdateClass(ctx, legacyClass))
	owner := sdk.AccAddress(make([]byte, 20))
	for id, status := range []uint64{2, 1, 2} {
		depositID := uint64(id)
		data, err := codectypes.NewAnyWithValue(&wnfttypes.FixedDepositNftData{
			FixedDepositId: depositID, SettlementRegionId: stakingtypes.MeEarthRegionId,
		})
		require.NoError(t, err)
		data.Value = protowire.AppendVarint(protowire.AppendTag(data.Value, 3, protowire.VarintType), status)
		tokenID := wnfttypes.FixedDepositTokenID(depositID)
		require.NoError(t, a.WNFTKeeper.Mint(ctx, nft.NFT{ClassId: classID, Id: tokenID, Data: data}, owner))
		if id != 0 {
			a.StakingKeeper.SetFixedDeposit(ctx, stakingtypes.FixedDeposit{
				Id: depositID, Account: tokenID, Principal: sdk.NewInt64Coin("umec", 100),
				Interest: sdk.NewInt64Coin("umec", 1), Rate: math.LegacyOneDec(), Term: 30,
				StartTime: ctx.BlockTime(), EndTime: ctx.BlockTime().Add(30 * 24 * time.Hour),
			})
		}
	}
	// Commit the legacy state before exercising the upgrade through BaseApp.
	_, err := a.FinalizeBlock(&abci.RequestFinalizeBlock{Height: 1, Time: blockTime})
	require.NoError(t, err)
	_, err = a.Commit()
	require.NoError(t, err)
	lastCommit := a.LastCommitID()
	ctx, err = a.CreateQueryContext(0, false)
	require.NoError(t, err)
	before := a.WNFTKeeper.GetNFTsOfClass(ctx, classID)
	require.Len(t, before, 3)

	// Seed the upgrade plan as if governance had scheduled it in the previous block.
	plan := upgradetypes.Plan{Name: v3rc6.UpgradeName, Height: 2}
	require.NoError(t, a.UpgradeKeeper.ScheduleUpgrade(a.NewUncachedContext(false, ctx.BlockHeader()), plan))
	res, err := a.FinalizeBlock(&abci.RequestFinalizeBlock{Height: plan.Height, Time: blockTime.Add(time.Second)})
	require.ErrorContains(t, err, "redeemed fixed deposit nft fd-2 still has a deposit")
	require.Nil(t, res)
	require.Equal(t, lastCommit, a.LastCommitID())

	// The failed block's writes are not visible in the latest committed state.
	ctx, err = a.CreateQueryContext(0, false)
	require.NoError(t, err)
	done, err := a.UpgradeKeeper.GetDoneHeight(ctx, plan.Name)
	require.NoError(t, err)
	require.Zero(t, done)
	class, found := a.WNFTKeeper.GetClass(ctx, classID)
	require.True(t, found)
	require.Equal(t, legacyClass, class)
	require.Equal(t, before, a.WNFTKeeper.GetNFTsOfClass(ctx, classID))
	require.Equal(t, uint64(3), a.WNFTKeeper.GetTotalSupply(ctx, classID))
	require.Len(t, a.WNFTKeeper.GetNFTsOfClassByOwner(ctx, classID, owner), 3)
}
