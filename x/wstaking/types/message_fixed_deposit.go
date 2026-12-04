package types

import (
	errorsmod "cosmossdk.io/errors"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
)

const TypeMsgDoFixedDeposit = "do_fixed_deposit"

var _ sdk.Msg = &MsgDoFixedDeposit{}

func NewMsgDoFixedDeposit(account string, principal sdk.Coin, term int64) *MsgDoFixedDeposit {
	return &MsgDoFixedDeposit{
		Account:   account,
		Principal: principal,
		Term:      term,
	}
}

func (msg *MsgDoFixedDeposit) Route() string {
	return RouterKey
}

func (msg *MsgDoFixedDeposit) Type() string {
	return TypeMsgDoFixedDeposit
}

func (msg *MsgDoFixedDeposit) GetSigners() []sdk.AccAddress {
	account, err := sdk.AccAddressFromBech32(msg.Account)
	if err != nil {
		panic(err)
	}
	return []sdk.AccAddress{account}
}

func (msg *MsgDoFixedDeposit) GetSignBytes() []byte {
	bz := ModuleCdc.MustMarshalJSON(msg)
	return sdk.MustSortJSON(bz)
}

func (msg *MsgDoFixedDeposit) ValidateBasic() error {
	_, err := sdk.AccAddressFromBech32(msg.Account)
	if err != nil {
		return errorsmod.Wrapf(sdkerrors.ErrInvalidAddress, "invalid account address (%s)", err)
	}
	return nil
}

const TypeMsgWithdrawFixedDeposit = "do_fixed_withdraw"

var _ sdk.Msg = &MsgWithdrawFixedDeposit{}

func NewMsgWithdrawFixedDeposit(account string, id uint64) *MsgWithdrawFixedDeposit {
	return &MsgWithdrawFixedDeposit{
		Account: account,
		Id:      id,
	}
}

func (msg *MsgWithdrawFixedDeposit) Route() string {
	return RouterKey
}

func (msg *MsgWithdrawFixedDeposit) Type() string {
	return TypeMsgWithdrawFixedDeposit
}

func (msg *MsgWithdrawFixedDeposit) GetSigners() []sdk.AccAddress {
	account, err := sdk.AccAddressFromBech32(msg.Account)
	if err != nil {
		panic(err)
	}
	return []sdk.AccAddress{account}
}

func (msg *MsgWithdrawFixedDeposit) GetSignBytes() []byte {
	bz := ModuleCdc.MustMarshalJSON(msg)
	return sdk.MustSortJSON(bz)
}

func (msg *MsgWithdrawFixedDeposit) ValidateBasic() error {
	_, err := sdk.AccAddressFromBech32(msg.Account)
	if err != nil {
		return errorsmod.Wrapf(sdkerrors.ErrInvalidAddress, "invalid account address (%s)", err)
	}
	return nil
}

const TypeMsgDoFixedDepositForSctPrompt = "do_fixed_deposit_for_sct_prompt"

var _ sdk.Msg = &MsgDoFixedDepositForSctPrompt{}

func NewMsgDoFixedDepositForSctPrompt(account string, principal sdk.Coin, term int64) *MsgDoFixedDepositForSctPrompt {
	return &MsgDoFixedDepositForSctPrompt{
		Account:   account,
		Principal: principal,
		Term:      term,
	}
}

func (msg *MsgDoFixedDepositForSctPrompt) Route() string {
	return RouterKey
}

func (msg *MsgDoFixedDepositForSctPrompt) Type() string {
	return TypeMsgDoFixedDepositForSctPrompt
}

func (msg *MsgDoFixedDepositForSctPrompt) GetSigners() []sdk.AccAddress {
	account, err := sdk.AccAddressFromBech32(msg.Account)
	if err != nil {
		panic(err)
	}
	return []sdk.AccAddress{account}
}

func (msg *MsgDoFixedDepositForSctPrompt) GetSignBytes() []byte {
	bz := ModuleCdc.MustMarshalJSON(msg)
	return sdk.MustSortJSON(bz)
}

func (msg *MsgDoFixedDepositForSctPrompt) ValidateBasic() error {
	_, err := sdk.AccAddressFromBech32(msg.Account)
	if err != nil {
		return errorsmod.Wrapf(sdkerrors.ErrInvalidAddress, "invalid account address (%s)", err)
	}
	return nil
}
