package types

import (
	"errors"
	"strings"

	errorsmod "cosmossdk.io/errors"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
)

const TypeMsgSetTreasuryReceivers = "set_treasury_receivers"

func (msg *MsgSetTreasuryReceivers) Route() string                { return RouterKey }
func (msg *MsgSetTreasuryReceivers) Type() string                 { return TypeMsgSetTreasuryReceivers }
func (msg *MsgSetTreasuryReceivers) GetSigners() []sdk.AccAddress { return signers(msg.Authority) }
func (msg *MsgSetTreasuryReceivers) GetSignBytes() []byte         { return signBytes(msg) }

func (msg *MsgSetTreasuryReceivers) ValidateBasic() error {
	if err := validateAccAddress(msg.Authority); err != nil {
		return err
	}
	_, err := (RegionTreasuryReceivers{RegionId: msg.RegionId, Addresses: msg.Addresses}).Normalized()
	if err != nil {
		return errorsmod.Wrap(sdkerrors.ErrInvalidRequest, err.Error())
	}
	return nil
}

// Normalized validates all addresses before replacing the region's receiver list.
func (r RegionTreasuryReceivers) Normalized() (RegionTreasuryReceivers, error) {
	if err := validateRegionID(r.RegionId); err != nil {
		return RegionTreasuryReceivers{}, err
	}
	if len(r.Addresses) > 2 {
		return RegionTreasuryReceivers{}, errors.New("at most two treasury receiver addresses are allowed")
	}
	out := RegionTreasuryReceivers{RegionId: strings.ToLower(r.RegionId), Addresses: make([]string, len(r.Addresses))}
	for i, address := range r.Addresses {
		acc, err := sdk.AccAddressFromBech32(address)
		if err != nil {
			return RegionTreasuryReceivers{}, err
		}
		out.Addresses[i] = acc.String()
	}
	if len(out.Addresses) == 2 && out.Addresses[0] == out.Addresses[1] {
		return RegionTreasuryReceivers{}, errors.New("treasury receiver addresses must be distinct")
	}
	return out, nil
}
