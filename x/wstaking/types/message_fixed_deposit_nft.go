package types

import (
	errorsmod "cosmossdk.io/errors"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	wnfttypes "github.com/openmetaearth/me-hub/x/wnft/types"
)

const (
	TypeMsgDoFixedDepositNft   = "do_fixed_deposit_nft"
	TypeMsgBindFixedDepositNft = "bind_fixed_deposit_nft"
)

var (
	_ sdk.Msg = &MsgDoFixedDepositNft{}
	_ sdk.Msg = &MsgBindFixedDepositNft{}
)

// ValidateFixedDepositNftInfo follows the URI metadata checks of MsgMintNFT.
func ValidateFixedDepositNftInfo(info *FixedDepositNftInfo) error {
	if info == nil || info.Uri == "" {
		return wnfttypes.ErrEmptyURI
	}
	return nil
}

func NewMsgDoFixedDepositNft(account string, principal sdk.Coin, term int64, info *FixedDepositNftInfo) *MsgDoFixedDepositNft {
	return &MsgDoFixedDepositNft{
		Account:   account,
		Principal: principal,
		Term:      term,
		NftInfo:   info,
	}
}

func (msg *MsgDoFixedDepositNft) Route() string { return RouterKey }
func (msg *MsgDoFixedDepositNft) Type() string  { return TypeMsgDoFixedDepositNft }
func (msg *MsgDoFixedDepositNft) GetSigners() []sdk.AccAddress {
	account, err := sdk.AccAddressFromBech32(msg.Account)
	if err != nil {
		panic(err)
	}
	return []sdk.AccAddress{account}
}

func (msg *MsgDoFixedDepositNft) GetSignBytes() []byte {
	return sdk.MustSortJSON(ModuleCdc.MustMarshalJSON(msg))
}

func (msg *MsgDoFixedDepositNft) ValidateBasic() error {
	if _, err := sdk.AccAddressFromBech32(msg.Account); err != nil {
		return errorsmod.Wrapf(sdkerrors.ErrInvalidAddress, "invalid account address (%s)", err)
	}
	if err := msg.Principal.Validate(); err != nil {
		return err
	}
	return ValidateFixedDepositNftInfo(msg.NftInfo)
}

func NewMsgBindFixedDepositNft(account string, id uint64, info *FixedDepositNftInfo) *MsgBindFixedDepositNft {
	return &MsgBindFixedDepositNft{
		Account:        account,
		FixedDepositId: id,
		NftInfo:        info,
	}
}
func (msg *MsgBindFixedDepositNft) Route() string { return RouterKey }
func (msg *MsgBindFixedDepositNft) Type() string  { return TypeMsgBindFixedDepositNft }
func (msg *MsgBindFixedDepositNft) GetSigners() []sdk.AccAddress {
	return []sdk.AccAddress{sdk.MustAccAddressFromBech32(msg.Account)}
}

func (msg *MsgBindFixedDepositNft) GetSignBytes() []byte {
	return sdk.MustSortJSON(ModuleCdc.MustMarshalJSON(msg))
}

func (msg *MsgBindFixedDepositNft) ValidateBasic() error {
	if _, err := sdk.AccAddressFromBech32(msg.Account); err != nil {
		return errorsmod.Wrapf(sdkerrors.ErrInvalidAddress, "invalid account address (%s)", err)
	}
	return ValidateFixedDepositNftInfo(msg.NftInfo)
}
