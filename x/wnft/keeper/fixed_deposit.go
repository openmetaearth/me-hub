package keeper

import (
	"fmt"

	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/gogoproto/proto"

	"github.com/openmetaearth/me-hub/x/wnft/types"
)

func (k Keeper) SetFixedDepositCertificateClass(ctx sdk.Context) error {
	expected := types.FixedDepositCertificateClass()
	if class, found := k.GetClass(ctx, expected.Id); found {
		if !proto.Equal(&class, &expected) || k.GetClassTotalSupplyCap(ctx, expected.Id) != 0 {
			return fmt.Errorf("fixed deposit certificate class %s conflicts with the system definition", expected.Id)
		}
		return nil
	}
	return k.SaveClass(ctx, expected)
}
