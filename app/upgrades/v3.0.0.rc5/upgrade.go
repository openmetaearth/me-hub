package v3rc5

import (
	"context"
	"fmt"

	upgradetypes "cosmossdk.io/x/upgrade/types"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/module"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/openmetaearth/me-hub/app/upgrades"
	wnfttypes "github.com/openmetaearth/me-hub/x/wnft/types"
)

const (
	legacyStatusField = 3
	legacyUnredeemed  = 1
	legacyRedeemed    = 2
)

func CreateUpgradeHandler(mm *module.Manager, configurator module.Configurator, keepers *upgrades.UpgradeKeepers) upgradetypes.UpgradeHandler {
	return func(goCtx context.Context, _ upgradetypes.Plan, fromVM module.VersionMap) (module.VersionMap, error) {
		if keepers == nil || keepers.WNFTKeeper == nil || keepers.StakingKeeper == nil {
			return nil, fmt.Errorf("%s requires WNFT and staking keepers", UpgradeName)
		}

		ctx := sdk.UnwrapSDKContext(goCtx)
		migrations, err := mm.RunMigrations(ctx, configurator, fromVM)
		if err != nil {
			return nil, err
		}

		class := wnfttypes.FixedDepositCertificateClass()
		if err := keepers.WNFTKeeper.UpdateClass(ctx, class); err != nil {
			return nil, fmt.Errorf("%s: update fixed deposit certificate class: %w", UpgradeName, err)
		}

		migrated, burned, err := migrateFixedDepositNFTs(ctx, keepers)
		if err != nil {
			return nil, err
		}

		ctx.Logger().Info("updated fixed deposit certificate class", "upgrade", UpgradeName, "class_id", class.Id)
		ctx.Logger().Info("migrated legacy fixed deposit nfts", "upgrade", UpgradeName, "migrated", migrated, "burned", burned)
		return migrations, nil
	}
}

// migrateFixedDepositNFTs removes paid receipts and rewrites active receipts using
// the two-field data format. The handler commits all changes together.
func migrateFixedDepositNFTs(ctx sdk.Context, keepers *upgrades.UpgradeKeepers) (migrated, burned int, err error) {
	classID := wnfttypes.FixedDepositCertificateClassID
	// GetNFTsOfClass returns a snapshot and closes its iterator before writes.
	for _, token := range keepers.WNFTKeeper.GetNFTsOfClass(ctx, classID) {
		var data wnfttypes.FixedDepositNftData
		if token.Data == nil || token.Data.TypeUrl != codectypes.MsgTypeURL(&data) {
			return 0, 0, fmt.Errorf("%s: invalid data type for fixed deposit nft %s", UpgradeName, token.Id)
		}
		status, hasStatus, err := readLegacyStatus(token.Data.Value)
		if err != nil {
			return 0, 0, fmt.Errorf("%s: read legacy status of nft %s: %w", UpgradeName, token.Id, err)
		}
		if err := data.Unmarshal(token.Data.Value); err != nil {
			return 0, 0, fmt.Errorf("%s: decode fixed deposit nft %s: %w", UpgradeName, token.Id, err)
		}
		if token.ClassId != classID || token.Id != wnfttypes.FixedDepositTokenID(data.FixedDepositId) ||
			data.SettlementRegionId == "" || keepers.WNFTKeeper.GetOwner(ctx, classID, token.Id).Empty() {
			return 0, 0, fmt.Errorf("%s: invalid association for fixed deposit nft %s", UpgradeName, token.Id)
		}

		deposit, found := keepers.StakingKeeper.GetFixedDeposit(ctx, data.FixedDepositId)
		if hasStatus && status == legacyRedeemed {
			if found {
				return 0, 0, fmt.Errorf("%s: redeemed fixed deposit nft %s still has a deposit", UpgradeName, token.Id)
			}
			if err := keepers.WNFTKeeper.Burn(ctx, classID, token.Id); err != nil {
				return 0, 0, fmt.Errorf("%s: burn redeemed fixed deposit nft %s: %w", UpgradeName, token.Id, err)
			}
			burned++
			continue
		}
		if hasStatus && status != legacyUnredeemed {
			return 0, 0, fmt.Errorf("%s: invalid legacy status %d for fixed deposit nft %s", UpgradeName, status, token.Id)
		}
		if !found || deposit.Id != data.FixedDepositId || deposit.Account != token.Id {
			return 0, 0, fmt.Errorf("%s: fixed deposit nft %s has no matching deposit", UpgradeName, token.Id)
		}
		// A valid receipt without a status field has already been migrated.
		if !hasStatus {
			continue
		}

		token.Data, err = codectypes.NewAnyWithValue(&data)
		if err != nil {
			return 0, 0, fmt.Errorf("%s: encode fixed deposit nft %s: %w", UpgradeName, token.Id, err)
		}
		if err := keepers.WNFTKeeper.Update(ctx, token); err != nil {
			return 0, 0, fmt.Errorf("%s: update fixed deposit nft %s: %w", UpgradeName, token.Id, err)
		}
		migrated++
	}
	return migrated, burned, nil
}

// readLegacyStatus reads field 3 from the original protobuf Any.Value. The
// historical enum is deliberately private to RC5 so the current schema can
// contain only the two deposit links.
func readLegacyStatus(raw []byte) (status uint64, found bool, err error) {
	for len(raw) > 0 {
		number, wireType, n := protowire.ConsumeTag(raw)
		if n < 0 {
			return 0, false, protowire.ParseError(n)
		}
		raw = raw[n:]
		if number == legacyStatusField {
			if wireType != protowire.VarintType || found {
				return 0, false, fmt.Errorf("invalid legacy status field")
			}
			status, n = protowire.ConsumeVarint(raw)
			found = true
		} else {
			n = protowire.ConsumeFieldValue(number, wireType, raw)
		}
		if n < 0 {
			return 0, false, protowire.ParseError(n)
		}
		raw = raw[n:]
	}
	return status, found, nil
}
