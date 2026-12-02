package keeper

import (
	errorsmod "cosmossdk.io/errors"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	"github.com/openmetaearth/me-hub/x/regiongov/types"
)

func (k Keeper) SetTreasuryReceivers(ctx sdk.Context, receivers types.RegionTreasuryReceivers) error {
	record, err := receivers.Normalized()
	if err != nil {
		return errorsmod.Wrap(sdkerrors.ErrInvalidRequest, err.Error())
	}
	key := types.TreasuryReceiversKey(record.RegionId)
	if len(record.Addresses) == 0 {
		ctx.KVStore(k.storeKey).Delete(key)
		return nil
	}
	k.mustSet(ctx, key, &record)
	return nil
}

func (k Keeper) GetTreasuryReceivers(ctx sdk.Context, regionID string) (types.RegionTreasuryReceivers, bool) {
	var record types.RegionTreasuryReceivers
	found := k.get(ctx, types.TreasuryReceiversKey(regionID), &record)
	return record, found
}

func (k Keeper) GetAllTreasuryReceivers(ctx sdk.Context) []types.RegionTreasuryReceivers {
	var records []types.RegionTreasuryReceivers
	k.iterate(ctx, types.TreasuryReceiversPrefix, func(_, value []byte) bool {
		var record types.RegionTreasuryReceivers
		k.cdc.MustUnmarshal(value, &record)
		records = append(records, record)
		return false
	})
	return records
}

func (k Keeper) checkTreasuryReceiver(ctx sdk.Context, withdrawal types.Withdrawal) error {
	region, found := k.lookupRegion(ctx, withdrawal.RegionId)
	if !found {
		return errorsmod.Wrapf(types.ErrUnknownRegion, "%s", withdrawal.RegionId)
	}
	receiver, err := canonicalAccAddress(withdrawal.Receiver)
	if err != nil {
		return err
	}
	if operator, ok := operatorAccount(region.OperatorAddress); ok && operator.String() == receiver {
		return nil
	}
	if record, found := k.GetTreasuryReceivers(ctx, region.RegionId); found && containsAddress(record.Addresses, receiver) {
		return nil
	}
	return errorsmod.Wrapf(types.ErrTreasuryReceiver, "receiver %s, region %s", receiver, region.RegionId)
}
