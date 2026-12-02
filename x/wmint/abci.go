package wmint

import (
	"math/big"
	"time"

	sdkmath "cosmossdk.io/math"
	"github.com/cosmos/cosmos-sdk/telemetry"
	sdk "github.com/cosmos/cosmos-sdk/types"
	mintypes "github.com/cosmos/cosmos-sdk/x/mint/types"

	"github.com/openmetaearth/me-hub/app/params"
	"github.com/openmetaearth/me-hub/x/wmint/keeper"
	"github.com/openmetaearth/me-hub/x/wmint/types"
)

// BeginBlocker mints new tokens for the previous block.
func BeginBlocker(ctx sdk.Context, k keeper.Keeper, ic mintypes.InflationCalculationFn) {
	defer telemetry.ModuleMeasureSince(types.ModuleName, time.Now(), telemetry.MetricKeyBeginBlocker)
	logger := k.Logger(ctx)

	mintedAmount := k.GetMintedCoinAmount(ctx)
	blockHeight := k.IssuanceHeight(ctx, ctx.BlockHeight())
	mul := (blockHeight - 1) / types.OneYearTotalBlocks

	mintingUMECAmount := RewardForPeriod(mul)

	// Compare the currently mined coins with the total amount of coins
	// Cmp returns -1 (below cap), 0 (exactly at cap), or 1 (above cap)
	totalCap := big.NewInt(types.TotalMintCoinsAmount)
	switch mintedAmount.Cmp(totalCap) {
	case -1:
		newMinted := new(big.Int).Add(&mintedAmount, mintingUMECAmount.BigInt())
		// Clamp to total cap: if adding this block's amount would exceed the cap,
		// only mint the remaining amount to avoid over-issuance.
		if newMinted.Cmp(totalCap) > 0 {
			remaining := new(big.Int).Sub(totalCap, &mintedAmount)
			mintingUMECAmount = sdkmath.NewIntFromBigInt(remaining)
			mintedAmount.Set(totalCap)
		} else {
			mintedAmount.Set(newMinted)
		}
		k.SetMintedCoinAmount(ctx, mintedAmount)
	default:
		mintingUMECAmount = sdkmath.ZeroInt()
	}

	k.SetPerBlockMintCoinAmount(ctx, *mintingUMECAmount.BigInt())

	mintedCoin := sdk.NewCoin(params.BaseDenom, mintingUMECAmount)
	mintedCoins := sdk.NewCoins(mintedCoin)
	err := k.MintCoins(ctx, mintedCoins)
	if err != nil {
		panic(err)
	}

	// send the minted coins to me treasury module account
	err = k.SendCoinsToTreasury(ctx, mintedCoins)
	if err != nil {
		panic(err)
	}

	if mintedCoin.Amount.IsInt64() {
		defer telemetry.ModuleSetGauge(types.ModuleName, float32(mintedCoin.Amount.Int64()), "minted_tokens")
	}

	ctx.EventManager().EmitEvent(
		sdk.NewEvent(
			types.EventTypeMint,
			sdk.NewAttribute(types.AttributeKeyAmount, mintedCoin.String()),
		),
	)

	logger.Info(
		"minted coin success",
		"block height", blockHeight,
		"minted umec amount", mintedCoin.Amount.String(),
	)
}

// RewardForPeriod returns the scheduled per-block amount in umec (before the cap).
func RewardForPeriod(period int64) sdkmath.Int {
	// LegacyDec's 18-digit precision rounds the reward to zero after 71 halvings.
	// Bound the shift independently of the height of an imported chain.
	if period < 0 || period >= 71 {
		return sdkmath.ZeroInt()
	}
	divisor := sdkmath.LegacyNewDecFromBigInt(new(big.Int).Lsh(big.NewInt(1), uint(period)))
	amount := sdkmath.LegacyNewDec(int64(types.InitOneYearMintAmount)).Quo(sdkmath.LegacyNewDec(int64(types.OneYearTotalBlocks))).Quo(divisor)
	return RoundUpToFourDecimalsDec(amount).MulInt64(100_000_000).TruncateInt()
}

// RoundUpToFourDecimalsDec rounds x up to 4 decimal places using sdkmath.LegacyDec arithmetic.
func RoundUpToFourDecimalsDec(x sdkmath.LegacyDec) sdkmath.LegacyDec {
	return x.MulInt64(10000).Ceil().QuoInt64(10000)
}
