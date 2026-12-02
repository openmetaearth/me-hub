package keeper

import (
	"context"

	"github.com/cosmos/cosmos-sdk/telemetry"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
	ibctransferkeeper "github.com/cosmos/ibc-go/v8/modules/apps/transfer/keeper"
	"github.com/hashicorp/go-metrics"

	"github.com/openmetaearth/me-hub/x/wstaking/types"
)

// MsgServer is wrapper staking customParamsKeeper message server.
type MsgServer struct {
	stakingtypes.MsgServer

	*Keeper
	IbcTransferKeeper ibctransferkeeper.Keeper
}

var _ types.MsgServer = MsgServer{}

// NewMsgServerImpl returns an implementation of the staking wrapped MsgServer.
func NewMsgServerImpl(
	keeper *Keeper,
	ibcTransferKeeper ibctransferkeeper.Keeper,
	stakingMsgSrv stakingtypes.MsgServer,
) MsgServer {
	return MsgServer{
		Keeper:            keeper,
		IbcTransferKeeper: ibcTransferKeeper,
		MsgServer:         stakingMsgSrv,
	}
}

// CancelUnbondingDelegation is disabled: the SDK cancellation restores native shares,
// not the principal tracked by wstaking. Pending unbondings must mature normally.
func (MsgServer) CancelUnbondingDelegation(context.Context, *stakingtypes.MsgCancelUnbondingDelegation) (*stakingtypes.MsgCancelUnbondingDelegationResponse, error) {
	return nil, sdkerrors.ErrNotSupported.Wrap("wstaking does not support cancelling an unbonding delegation")
}

func (k MsgServer) WithdrawDelegatorReward(goCtx context.Context, msg *types.MsgWithdrawDelegatorReward) (*types.MsgWithdrawDelegatorRewardResponse, error) {
	ctx := sdk.UnwrapSDKContext(goCtx)

	delegatorAddress, err := sdk.AccAddressFromBech32(msg.DelegatorAddress)
	if err != nil {
		return nil, sdkerrors.ErrInvalidAddress.Wrapf("%v,address=%s", err, msg.DelegatorAddress)
	}

	amount, err := k.WithdrawDelegationRewards(ctx, delegatorAddress, sdk.ValAddress{})
	if err != nil {
		return nil, err
	}

	defer func() {
		for _, a := range amount {
			if a.Amount.IsInt64() {
				telemetry.SetGaugeWithLabels(
					[]string{"tx", "msg", "withdraw_reward"},
					float32(a.Amount.Int64()),
					[]metrics.Label{telemetry.NewLabel("denom", a.Denom)},
				)
			}
		}
	}()

	return &types.MsgWithdrawDelegatorRewardResponse{Amount: amount}, nil
}
