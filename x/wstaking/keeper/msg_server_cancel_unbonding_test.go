package keeper_test

import (
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/x/authz"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"

	"github.com/openmetaearth/me-hub/app/params"
)

func (s *KeeperTestSuite) TestCancelUnbondingDisabled() {
	ctx := s.Ctx.WithBlockHeight(1)
	k := s.Keeper()
	delegator := sdk.MustAccAddressFromBech32(s.Dao.AirdropAddress)
	operator, err := sdk.ValAddressFromBech32(s.experienceValidator.GetOperator())
	s.Require().NoError(err)
	amount := sdk.NewInt64Coin(params.BaseDenom, 1000000)
	_, err = s.msgServer.Delegate(ctx, &stakingtypes.MsgDelegate{
		DelegatorAddress: delegator.String(), ValidatorAddress: operator.String(), Amount: amount.Add(amount),
	})
	s.Require().NoError(err)
	_, err = s.msgServer.Undelegate(ctx, &stakingtypes.MsgUndelegate{
		DelegatorAddress: delegator.String(), ValidatorAddress: operator.String(), Amount: amount,
	})
	s.Require().NoError(err)
	before, err := k.GetUnbondingDelegation(ctx, delegator, operator)
	s.Require().NoError(err)
	s.Require().Len(before.Entries, 1)

	cancel := stakingtypes.NewMsgCancelUnbondingDelegation(delegator.String(), operator.String(), ctx.BlockHeight(), amount)
	exec := authz.NewMsgExec(delegator, []sdk.Msg{cancel})
	for _, msg := range []sdk.Msg{cancel, &exec} {
		handler := s.App.MsgServiceRouter().Handler(msg)
		s.Require().NotNil(handler)
		_, err := handler(ctx, msg)
		s.Require().ErrorIs(err, sdkerrors.ErrNotSupported)
		after, err := k.GetUnbondingDelegation(ctx, delegator, operator)
		s.Require().NoError(err)
		s.Require().Equal(before, after)
	}

	ctx = ctx.WithBlockTime(before.Entries[0].CompletionTime)
	balance := s.App.BankKeeper.GetBalance(ctx, delegator, amount.Denom)
	k.BlockValidatorUpdates(ctx)
	_, err = k.GetUnbondingDelegation(ctx, delegator, operator)
	s.Require().ErrorIs(err, stakingtypes.ErrNoUnbondingDelegation)
	s.Require().Equal(balance.Add(amount), s.App.BankKeeper.GetBalance(ctx, delegator, amount.Denom))
}
