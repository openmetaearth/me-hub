// Package wupgrade converts governance-approved block times into ordinary SDK upgrade heights.
package wupgrade

import (
	"context"
	"errors"
	"math"
	"strconv"
	"time"

	"cosmossdk.io/core/store"
	upgradekeeper "cosmossdk.io/x/upgrade/keeper"
	upgradetypes "cosmossdk.io/x/upgrade/types"
	"github.com/cosmos/cosmos-sdk/codec"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	"github.com/openmetaearth/me-hub/x/wupgrade/types"
)

// A single pending record in wupgrade's own store. x/upgrade owns all height plans.
var pendingKey = []byte{1}

type Keeper struct {
	store     store.KVStoreService
	cdc       codec.BinaryCodec
	upgrades  *upgradekeeper.Keeper
	authority string
}

func NewKeeper(s store.KVStoreService, cdc codec.BinaryCodec, upgrades *upgradekeeper.Keeper, authority string) Keeper {
	return Keeper{store: s, cdc: cdc, upgrades: upgrades, authority: authority}
}

func (k Keeper) pending(ctx context.Context) (*types.TimeUpgradePlan, error) {
	bz, err := k.store.OpenKVStore(ctx).Get(pendingKey)
	if err != nil || bz == nil {
		return nil, err
	}
	var p types.TimeUpgradePlan
	if err := k.cdc.Unmarshal(bz, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

func (k Keeper) setPending(ctx context.Context, p *types.TimeUpgradePlan) error {
	bz, err := k.cdc.Marshal(p)
	if err != nil {
		return err
	}
	return k.store.OpenKVStore(ctx).Set(pendingKey, bz)
}

func (k Keeper) PendingTimeUpgrade(ctx context.Context, _ *types.QueryPendingTimeUpgradeRequest) (*types.QueryPendingTimeUpgradeResponse, error) {
	p, err := k.pending(ctx)
	if err != nil {
		return nil, err
	}
	return &types.QueryPendingTimeUpgradeResponse{Plan: p}, nil
}

func (k Keeper) ScheduleTimeUpgrade(ctx context.Context, msg *types.MsgScheduleTimeUpgrade) (*types.MsgScheduleTimeUpgradeResponse, error) {
	if msg.Authority != k.authority {
		return nil, upgradetypes.ErrInvalidSigner
	}
	p := &msg.Plan
	if err := p.Validate(); err != nil {
		return nil, err
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	if !p.TargetTime.After(sdkCtx.BlockTime()) {
		return nil, sdkerrors.ErrInvalidRequest.Wrap("target_time must still be in the future when the proposal executes")
	}
	if existing, err := k.pending(ctx); err != nil {
		return nil, err
	} else if existing != nil {
		return nil, sdkerrors.ErrInvalidRequest.Wrapf("time upgrade %q is already pending", existing.Name)
	}
	if heightPlan, err := k.upgrades.GetUpgradePlan(ctx); err == nil {
		return nil, sdkerrors.ErrInvalidRequest.Wrapf("height upgrade %q is already scheduled", heightPlan.Name)
	} else if !errors.Is(err, upgradetypes.ErrNoUpgradePlanFound) {
		return nil, err
	}
	if done, err := k.upgrades.GetDoneHeight(ctx, p.Name); err != nil {
		return nil, err
	} else if done != 0 {
		return nil, sdkerrors.ErrInvalidRequest.Wrapf("upgrade %q already executed at %d", p.Name, done)
	}
	if err := k.setPending(ctx, p); err != nil {
		return nil, err
	}
	sdkCtx.EventManager().EmitEvent(sdk.NewEvent("time_upgrade_scheduled", sdk.NewAttribute("name", p.Name),
		sdk.NewAttribute("target_time", p.TargetTime.UTC().Format(time.RFC3339Nano))))
	return &types.MsgScheduleTimeUpgradeResponse{}, nil
}

func (k Keeper) CancelTimeUpgrade(ctx context.Context, msg *types.MsgCancelTimeUpgrade) (*types.MsgCancelTimeUpgradeResponse, error) {
	if msg.Authority != k.authority {
		return nil, upgradetypes.ErrInvalidSigner
	}
	p, err := k.pending(ctx)
	if err != nil {
		return nil, err
	}
	if p == nil || p.Name != msg.Name {
		return nil, sdkerrors.ErrInvalidRequest.Wrapf("no pending time upgrade named %q", msg.Name)
	}
	if err := k.store.OpenKVStore(ctx).Delete(pendingKey); err != nil {
		return nil, err
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent("time_upgrade_cancelled", sdk.NewAttribute("name", p.Name)))
	return &types.MsgCancelTimeUpgradeResponse{}, nil
}

// EndBlock runs after governance. Standard height plans (including IBC plans) take precedence;
// never let ScheduleUpgrade silently replace one or let an obsolete time plan fire later.
func (k Keeper) EndBlock(ctx context.Context) error {
	p, err := k.pending(ctx)
	if err != nil || p == nil {
		return err
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	native, err := k.upgrades.GetUpgradePlan(ctx)
	switch {
	case err == nil:
		sdkCtx.EventManager().EmitEvent(sdk.NewEvent("time_upgrade_superseded", sdk.NewAttribute("name", p.Name),
			sdk.NewAttribute("height_plan", native.Name), sdk.NewAttribute("height", strconv.FormatInt(native.Height, 10))))
		return k.store.OpenKVStore(ctx).Delete(pendingKey)
	case !errors.Is(err, upgradetypes.ErrNoUpgradePlanFound):
		return err
	}
	if sdkCtx.BlockTime().Before(p.TargetTime) {
		return nil
	}
	h := sdkCtx.BlockHeight()
	if h == math.MaxInt64 {
		return sdkerrors.ErrInvalidHeight.Wrap("cannot schedule an upgrade beyond maximum block height")
	}
	plan := upgradetypes.Plan{Name: p.Name, Height: h + 1, Info: p.Info}
	if err := k.upgrades.ScheduleUpgrade(ctx, plan); err != nil {
		return err
	}
	if err := k.store.OpenKVStore(ctx).Delete(pendingKey); err != nil {
		return err
	}
	sdkCtx.EventManager().EmitEvent(sdk.NewEvent("time_upgrade_resolved", sdk.NewAttribute("name", plan.Name),
		sdk.NewAttribute("height", strconv.FormatInt(plan.Height, 10))))
	return nil
}
