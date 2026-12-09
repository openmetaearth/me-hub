package types

import (
	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/openmetaearth/me-hub/app/params"
)

var (
	// AMEC represents one unit of the base denomination.
	AMEC = math.NewInt(1)
	// MEC preserves the legacy amount of 10^18 base units used by module defaults.
	// For display-denom conversion, use params.BaseDenomUnit instead.
	MEC = math.NewIntWithDecimal(1, 18)
	// MECCoin is the legacy MEC amount expressed in the base denomination.
	MECCoin = sdk.NewCoin(params.BaseDenom, MEC)
)

// Mec returns n times MECCoin.
func Mec(n math.Int) sdk.Coin {
	ret := MECCoin
	ret.Amount = ret.Amount.Mul(n)
	return ret
}

// MecUint64 returns n times MECCoin.
func MecUint64(n uint64) sdk.Coin {
	return Mec(math.NewIntFromUint64(n))
}

// AMec returns a coin with n base-denom units.
func AMec(n math.Int) sdk.Coin {
	return sdk.NewCoin(params.BaseDenom, n)
}
