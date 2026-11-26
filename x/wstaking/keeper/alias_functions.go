package keeper

import (
	"context"
	"math"

	sdkmath "cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"

	"github.com/openmetaearth/me-hub/app/params"
	"github.com/openmetaearth/me-hub/x/wmint"
	wminttypes "github.com/openmetaearth/me-hub/x/wmint/types"
	"github.com/openmetaearth/me-hub/x/wstaking/types"
)

func (k *Keeper) CalculateInterest(ctx sdk.Context, totalStaking sdkmath.Int, height int64) (rewards sdkmath.LegacyDec, err error) {
	if height >= ctx.BlockHeight() {
		return sdkmath.LegacyZeroDec(), nil
	}
	blockRewards := k.getRewardsByHeight(k.mintKeeper.IssuanceHeight(ctx, height), k.mintKeeper.IssuanceHeight(ctx, ctx.BlockHeight()))
	return k.Calculate(ctx, blockRewards, totalStaking)
}

// getRewardsByHeight Get coins through the block height range
func (k *Keeper) getRewardsByHeight(fromHeight, toHeight int64) (coin sdkmath.LegacyDec) {
	// Preserve the existing [fromHeight, toHeight) interval convention, including
	// height zero in the first period for genesis delegations.
	fromHeight = max(fromHeight, 0)
	if fromHeight >= toHeight {
		return sdkmath.LegacyZeroDec()
	}
	totalCoins := sdkmath.ZeroInt()
	lowMul := (fromHeight - 1) / wminttypes.OneYearTotalBlocks
	highMul := (toHeight - 1) / wminttypes.OneYearTotalBlocks
	for i := lowMul; i <= highMul; i++ {
		mintUMECAmount := wmint.RewardForPeriod(i)
		if mintUMECAmount.IsZero() {
			break // all subsequent periods also pay zero
		}
		periodStart := int64(wminttypes.OneYearTotalBlocks)*i + 1
		if i == 0 {
			periodStart = 0
		}
		start := max(fromHeight, periodStart)
		end := min(toHeight, int64(wminttypes.OneYearTotalBlocks)*(i+1)+1)
		totalCoins = totalCoins.Add(mintUMECAmount.MulRaw(end - start))
	}
	return sdkmath.LegacyNewDecFromInt(totalCoins)
}

func (k *Keeper) Calculate(ctx sdk.Context, blockRewards sdkmath.LegacyDec, totalStaking sdkmath.Int) (rewards sdkmath.LegacyDec, err error) {
	totalSupply := sdkmath.LegacyNewDec(types.CaclTotalSupply)
	rate := sdkmath.LegacyOneDec().Quo(totalSupply)
	rewards = blockRewards.Mul(sdkmath.LegacyNewDecFromInt(totalStaking).Mul(rate)).Mul(sdkmath.LegacyNewDecWithPrec(1, params.BaseDenomUnit))
	if rewards.LT(sdkmath.LegacyZeroDec()) {
		k.Logger(ctx).Error("Calculate_Interest", "Failed to calculate user revenue！")
		return rewards, types.ErrCalculateInterest.Wrap("withdraw coins amount too small")
	}
	return
}

func RoundUpToFourDecimals(x float64) float64 {
	return math.Ceil(x*10000) / 10000
}

func (k *Keeper) Delegation(ctx context.Context, addrDel sdk.AccAddress, addrVal sdk.ValAddress) (stakingtypes.DelegationI, error) {
	bond, err := k.GetDelegation(ctx, addrDel, addrVal)
	if err != nil {
		return nil, err
	}
	return bond, nil
}
