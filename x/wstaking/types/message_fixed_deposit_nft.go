package types

import (
	"fmt"

	errorsmod "cosmossdk.io/errors"
	sdkmath "cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	"github.com/openmetaearth/me-hub/app/params"
	wnfttypes "github.com/openmetaearth/me-hub/x/wnft/types"
)

const (
	TypeMsgDoFixedDepositNft   = "do_fixed_deposit_nft"
	TypeMsgBindFixedDepositNft = "bind_fixed_deposit_nft"

	minFixedDepositNftPrincipal = 100_000_000 // 1 mec in umec
)

var (
	_ sdk.Msg = &MsgDoFixedDepositNft{}
	_ sdk.Msg = &MsgBindFixedDepositNft{}
)

// ValidateFixedDepositNftPrincipal checks the minimum principal after denomination normalization.
func ValidateFixedDepositNftPrincipal(principal sdk.Coin) error {
	if err := principal.Validate(); err != nil {
		return err
	}
	normalized, err := sdk.ParseCoinsNormalized(principal.String())
	if err != nil {
		return err
	}
	if normalized.AmountOf(params.BaseDenom).LT(sdkmath.NewInt(minFixedDepositNftPrincipal)) {
		return fmt.Errorf("NFT fixed deposit principal must be at least 1 %s", params.DisplayDenom)
	}
	return nil
}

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
	if err := ValidateFixedDepositNftPrincipal(msg.Principal); err != nil {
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
