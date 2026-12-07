// Package wupgrade converts governance-approved block times into ordinary SDK upgrade heights.
package wupgrade

import (
	"context"
	"math"
	"strconv"
	"time"

	"github.com/cosmos/cosmos-sdk/codec"
	storetypes "github.com/cosmos/cosmos-sdk/store/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	govtypes "github.com/cosmos/cosmos-sdk/x/gov/types"
	upgradekeeper "github.com/cosmos/cosmos-sdk/x/upgrade/keeper"
	upgradetypes "github.com/cosmos/cosmos-sdk/x/upgrade/types"

	"github.com/openmetaearth/me-hub/x/wupgrade/types"
)

// A single pending record in wupgrade's own store. x/upgrade owns all height plans.
var pendingKey = []byte{1}

type Keeper struct {
	storeKey  storetypes.StoreKey
	cdc       codec.BinaryCodec
	upgrades  *upgradekeeper.Keeper
	authority string
}

func NewKeeper(key storetypes.StoreKey, cdc codec.BinaryCodec, upgrades *upgradekeeper.Keeper, authority string) Keeper {
	return Keeper{storeKey: key, cdc: cdc, upgrades: upgrades, authority: authority}
}

func (k Keeper) pending(ctx sdk.Context) (*types.TimeUpgradePlan, error) {
	bz := ctx.KVStore(k.storeKey).Get(pendingKey)
	if bz == nil {
		return nil, nil
	}
	var p types.TimeUpgradePlan
	if err := k.cdc.Unmarshal(bz, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

func (k Keeper) setPending(ctx sdk.Context, p *types.TimeUpgradePlan) error {
	bz, err := k.cdc.Marshal(p)
	if err != nil {
		return err
	}
	ctx.KVStore(k.storeKey).Set(pendingKey, bz)
	return nil
}

func (k Keeper) PendingTimeUpgrade(ctx context.Context, _ *types.QueryPendingTimeUpgradeRequest) (*types.QueryPendingTimeUpgradeResponse, error) {
	p, err := k.pending(sdk.UnwrapSDKContext(ctx))
	if err != nil {
		return nil, err
	}
	return &types.QueryPendingTimeUpgradeResponse{Plan: p}, nil
}

func (k Keeper) ScheduleTimeUpgrade(ctx context.Context, msg *types.MsgScheduleTimeUpgrade) (*types.MsgScheduleTimeUpgradeResponse, error) {
	if msg.Authority != k.authority {
		return nil, govtypes.ErrInvalidSigner
	}
	p := &msg.Plan
	if err := p.Validate(); err != nil {
		return nil, err
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	if !p.TargetTime.After(sdkCtx.BlockTime()) {
		return nil, sdkerrors.ErrInvalidRequest.Wrap("target_time must still be in the future when the proposal executes")
	}
	if existing, err := k.pending(sdkCtx); err != nil {
		return nil, err
	} else if existing != nil {
		return nil, sdkerrors.ErrInvalidRequest.Wrapf("time upgrade %q is already pending", existing.Name)
	}
	if heightPlan, found := k.upgrades.GetUpgradePlan(sdkCtx); found {
		return nil, sdkerrors.ErrInvalidRequest.Wrapf("height upgrade %q is already scheduled", heightPlan.Name)
	}
	if done := k.upgrades.GetDoneHeight(sdkCtx, p.Name); done != 0 {
		return nil, sdkerrors.ErrInvalidRequest.Wrapf("upgrade %q already executed at %d", p.Name, done)
	}
	if err := k.setPending(sdkCtx, p); err != nil {
		return nil, err
	}
	sdkCtx.EventManager().EmitEvent(sdk.NewEvent("time_upgrade_scheduled", sdk.NewAttribute("name", p.Name),
		sdk.NewAttribute("target_time", p.TargetTime.UTC().Format(time.RFC3339Nano))))
	return &types.MsgScheduleTimeUpgradeResponse{}, nil
}

func (k Keeper) CancelTimeUpgrade(ctx context.Context, msg *types.MsgCancelTimeUpgrade) (*types.MsgCancelTimeUpgradeResponse, error) {
	if msg.Authority != k.authority {
		return nil, govtypes.ErrInvalidSigner
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	p, err := k.pending(sdkCtx)
	if err != nil {
		return nil, err
	}
	if p == nil || p.Name != msg.Name {
		return nil, sdkerrors.ErrInvalidRequest.Wrapf("no pending time upgrade named %q", msg.Name)
	}
	sdkCtx.KVStore(k.storeKey).Delete(pendingKey)
	sdkCtx.EventManager().EmitEvent(sdk.NewEvent("time_upgrade_cancelled", sdk.NewAttribute("name", p.Name)))
	return &types.MsgCancelTimeUpgradeResponse{}, nil
}

// EndBlock runs after governance. Standard height plans (including IBC plans) take precedence;
// never let ScheduleUpgrade silently replace one or let an obsolete time plan fire later.
func (k Keeper) EndBlock(ctx sdk.Context) error {
	p, err := k.pending(ctx)
	if err != nil || p == nil {
		return err
	}
	if native, found := k.upgrades.GetUpgradePlan(ctx); found {
		ctx.KVStore(k.storeKey).Delete(pendingKey)
		ctx.EventManager().EmitEvent(sdk.NewEvent("time_upgrade_superseded", sdk.NewAttribute("name", p.Name),
			sdk.NewAttribute("height_plan", native.Name), sdk.NewAttribute("height", strconv.FormatInt(native.Height, 10))))
		return nil
	}
	if ctx.BlockTime().Before(p.TargetTime) {
		return nil
	}
	h := ctx.BlockHeight()
	if h == math.MaxInt64 {
		return sdkerrors.ErrInvalidHeight.Wrap("cannot schedule an upgrade beyond maximum block height")
	}
	plan := upgradetypes.Plan{Name: p.Name, Height: h + 1, Info: p.Info}
	if err := k.upgrades.ScheduleUpgrade(ctx, plan); err != nil {
		return err
	}
	ctx.KVStore(k.storeKey).Delete(pendingKey)
	ctx.EventManager().EmitEvent(sdk.NewEvent("time_upgrade_resolved", sdk.NewAttribute("name", plan.Name),
		sdk.NewAttribute("height", strconv.FormatInt(plan.Height, 10))))
	return nil
}
