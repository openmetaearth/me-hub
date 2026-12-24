package keeper

import (
	"context"
	"fmt"
	"strconv"
	"time"

	errorsmod "cosmossdk.io/errors"
	sdkmath "cosmossdk.io/math"
	"cosmossdk.io/x/nft"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	"github.com/openmetaearth/me-hub/app/params"
	minttypes "github.com/openmetaearth/me-hub/x/wmint/types"
	wnfttypes "github.com/openmetaearth/me-hub/x/wnft/types"
	"github.com/openmetaearth/me-hub/x/wstaking/types"
)

const DayPerYear uint64 = 365

func (k MsgServer) TermToDuration(term int64) (time.Duration, error) {
	// for formal environment
	// minutesPerDay := (24 * 60 * time.Minute)
	// for test environment
	minutesPerDay := time.Minute

	return time.Duration(int64(minutesPerDay) * term), nil
}

func (k MsgServer) GetFixedDepositInterest(cfg *types.FixedDepositCfg, principal sdk.Coin, term int64) (sdk.Coin, error) {
	principalNormed, err := sdk.ParseCoinsNormalized(principal.String())
	if err != nil {
		return sdk.Coin{}, types.ErrPayInterest.Wrap(err.Error())
	}
	principalAmount := principalNormed.AmountOf(params.BaseDenom)
	interest := cfg.Rate.MulInt(principalAmount).MulInt(sdkmath.NewInt(term)).QuoInt(sdkmath.NewIntFromUint64(DayPerYear))

	return sdk.NewCoin(params.BaseDenom, interest.TruncateInt()), nil
}

func (k MsgServer) DoFixedDeposit(goCtx context.Context, msg *types.MsgDoFixedDeposit) (*types.MsgDoFixedDepositResponse, error) {
	ctx := sdk.UnwrapSDKContext(goCtx)
	fixedDeposit, region, err := k.createFixedDeposit(ctx, msg.Account, msg.Principal, msg.Term, false)
	if err != nil {
		return nil, err
	}
	ctx.EventManager().EmitEvent(sdk.NewEvent(
		types.EventTypeDoFixedDeposit,
		k.NewFixedDepositAttributes(msg.Account, region, fixedDeposit)...,
	))

	return &types.MsgDoFixedDepositResponse{Id: fixedDeposit.Id}, nil
}

func (k MsgServer) createFixedDeposit(ctx sdk.Context, account string, principal sdk.Coin, term int64, nftDeposit bool) (types.FixedDeposit, types.Region, error) {
	regionId, err := k.MustGetKycRegionIdByAccount(ctx, account)
	if err != nil {
		return types.FixedDeposit{}, types.Region{}, errorsmod.Wrap(types.ErrDidNotExists, err.Error())
	}

	if !principal.Amount.IsPositive() {
		return types.FixedDeposit{}, types.Region{}, types.ErrDoFixedDeposit.Wrapf("fixed deposit amount error (%s)", types.ErrAmountNotPositive)
	}
	if nftDeposit {
		if err := types.ValidateFixedDepositNftPrincipal(principal); err != nil {
			return types.FixedDeposit{}, types.Region{}, types.ErrDoFixedDeposit.Wrap(err.Error())
		}
	} else {
		amountNormed, err := sdk.ParseCoinsNormalized(principal.String())
		if err != nil {
			return types.FixedDeposit{}, types.Region{}, types.ErrDoFixedDeposit.Wrapf("fixed deposit amount error (%s)", err)
		}
		if amountNormed.AmountOf(params.BaseDenom).LT(sdkmath.NewInt(1_000_000)) { // 0.01 mec
			return types.FixedDeposit{}, types.Region{}, types.ErrDoFixedDeposit.Wrapf("fixed deposit amount error (%s)", types.ErrAmountLessThanMin)
		}
	}

	duration, err := k.TermToDuration(term)
	if err != nil {
		return types.FixedDeposit{}, types.Region{}, errorsmod.Wrapf(types.ErrDoFixedDeposit, "period value error (%s)", err)
	}
	startTime := ctx.BlockTime()
	endTime := startTime.Add(duration)

	config, ok := k.GetFixedDepositCfg(ctx, regionId, term)
	if !ok {
		return types.FixedDeposit{}, types.Region{}, errorsmod.Wrapf(types.ErrDoFixedDeposit, "get fixed deposit config error (%s)", types.ErrNoFixedDepositCountOfCfgFound)
	}
	if config.Status != types.RegionFixedDepositCfgStatusActive {
		return types.FixedDeposit{}, types.Region{}, errorsmod.Wrapf(types.ErrDoFixedDeposit,
			"fixed deposit config status is inactive, fixed deposit not allowed (%s)", types.ErrFixedDepositConfigInactive)
	}

	interest, err := k.GetFixedDepositInterest(&config, principal, term)
	if err != nil {
		return types.FixedDeposit{}, types.Region{}, errorsmod.Wrapf(types.ErrDoFixedDeposit, "get calculate interests error (%s)", err)
	}

	accAddr, err := sdk.AccAddressFromBech32(account)
	if err != nil {
		return types.FixedDeposit{}, types.Region{}, errorsmod.Wrapf(types.ErrDoFixedDeposit, "account format error (%s)", err)
	}

	// principal from user account to principal vault, interest from base vault to interest vault
	region, found := k.GetRegion(ctx, regionId)
	if !found {
		return types.FixedDeposit{}, types.Region{}, errorsmod.Wrapf(types.ErrDoFixedDeposit, "region id(%s) no exist", regionId)
	}
	regionBaseAddr, err := sdk.AccAddressFromBech32(region.RegionTreasureAddr)
	if err != nil {
		return types.FixedDeposit{}, types.Region{}, errorsmod.Wrapf(types.ErrDoFixedDeposit, "region base account(%s) format error (%s)", region.RegionTreasureAddr, err)
	}
	regionInterestAddr, err := sdk.AccAddressFromBech32(region.DepositInterestAddr)
	if err != nil {
		return types.FixedDeposit{}, types.Region{}, errorsmod.Wrapf(types.ErrDoFixedDeposit, "region interest account(%s) format error (%s)", region.DepositInterestAddr, err)
	}

	principalAddr := k.authKeeper.GetModuleAddress(types.FixedDepositPrincipalPool)
	if principalAddr == nil {
		return types.FixedDeposit{}, types.Region{}, errorsmod.Wrapf(types.ErrDoFixedDeposit, "%s module account has not been set", types.FixedDepositPrincipalPool)
	}

	if coin := k.bankKeeper.GetBalance(ctx, accAddr, principal.Denom); coin.IsLT(principal) {
		return types.FixedDeposit{}, types.Region{}, errorsmod.Wrapf(types.ErrDoFixedDeposit, "account %s balance(%s) less deposit coin(%s)", accAddr.String(), coin.String(), principal.String())
	}

	totalRewardsPerBlockTemp := k.mintKeeper.GetPerBlockMintCoinAmount(ctx)
	totalRewardsPerBlock := sdkmath.NewIntFromBigInt(&totalRewardsPerBlockTemp)
	totalSupply := sdkmath.NewInt(types.CaclTotalSupply).MulRaw(100000000)
	initAllocationFunds := sdkmath.NewInt(minttypes.TotalMintCoinsAmount)

	deAmount := region.DelegateAmount

	interestAmountDec := sdkmath.LegacyNewDecFromInt(deAmount).Mul(sdkmath.LegacyNewDecFromInt(region.RegionShare)).Mul(sdkmath.LegacyNewDecFromInt(totalRewardsPerBlock)).
		Quo(sdkmath.LegacyNewDecFromInt(totalSupply).Mul(sdkmath.LegacyNewDecFromInt(initAllocationFunds)))

	remainingBalance := sdkmath.LegacyNewDecFromInt(k.bankKeeper.GetBalance(ctx, regionBaseAddr, interest.Denom).Amount).Sub(interestAmountDec.Add(region.DelegateInterest))
	if remainingBalance.Sub(sdkmath.LegacyNewDecFromInt(interest.Amount)).LT(sdkmath.LegacyZeroDec()) {
		return types.FixedDeposit{}, types.Region{}, errorsmod.Wrapf(types.ErrDoFixedDeposit,
			"region account base address %s balance(%s) less interest coin(%s)",
			regionBaseAddr.String(),
			k.bankKeeper.GetBalance(ctx, regionBaseAddr, interest.Denom).String(),
			interest.String())
	}

	// 1. send principal from user account principal module account
	err = k.bankKeeper.Extend().SendCoinsFromAccountToModuleWithTag(
		ctx,
		accAddr,
		types.FixedDepositPrincipalPool,
		sdk.NewCoins(principal),
		fmt.Sprintf("SendFixedPrincipal_%d", term),
	)
	if err != nil {
		return types.FixedDeposit{}, types.Region{}, types.ErrDoFixedDeposit.Wrapf("send coin from region base account(%s) to principal module account(%s) error (%s)",
			regionBaseAddr.String(), types.FixedDepositPrincipalPool, err)
	}

	// 2. send interest from region base account to region interest account
	err = k.bankKeeper.Extend().SendCoinsWithTag(
		ctx,
		regionBaseAddr,
		regionInterestAddr,
		sdk.NewCoins(interest),
		fmt.Sprintf("SendFixedInterest_%d", term),
	)
	if err != nil {
		return types.FixedDeposit{}, types.Region{}, types.ErrDoFixedDeposit.Wrapf("send coin from account(%s) to interest account(%s) error (%s)",
			accAddr.String(), regionInterestAddr.String(), err)
	}

	fixedDeposit := types.FixedDeposit{
		Account:   account,
		Principal: principal,
		Interest:  interest,
		StartTime: startTime,
		EndTime:   endTime,
		Term:      term,
		Rate:      config.Rate,
	}

	fixedDeposit.Id = k.GetFixedDepositCount(ctx)
	if nftDeposit {
		// if nftDeposit is true, account is the nft token id
		fixedDeposit.Account = wnfttypes.FixedDepositTokenID(fixedDeposit.Id)
	}
	fixedDeposit.Id = k.AppendFixedDeposit(ctx, fixedDeposit)

	err = k.Keeper.IncreaseFixedDepositCountOfCfg(ctx, region.RegionId, term)
	if err != nil {
		return types.FixedDeposit{}, types.Region{}, errorsmod.Wrapf(types.ErrDoFixedDeposit,
			"increase fixed deposit count under the current config error, region(%s) term (%d) error(%s)",
			region.RegionId, term, err)
	}

	region.FixedDepositAmount = region.FixedDepositAmount.Add(fixedDeposit.Principal.Amount)
	k.SetRegion(ctx, region)

	amount, found := k.GetFixedDepositTotalAmount(ctx)
	if !found {
		k.SetFixedDepositTotalAmount(ctx, types.FixedDepositTotal{Amount: fixedDeposit.Principal})
	} else {
		k.SetFixedDepositTotalAmount(ctx, types.FixedDepositTotal{Amount: amount.Amount.Add(fixedDeposit.Principal)})
	}

	return fixedDeposit, region, nil
}

// NewFixedDepositAttributes builds shared event fields for ordinary and NFT fixed deposits.
func (k MsgServer) NewFixedDepositAttributes(account string, region types.Region, fixedDeposit types.FixedDeposit) []sdk.Attribute {
	principalAddr := k.authKeeper.GetModuleAddress(types.FixedDepositPrincipalPool)
	return []sdk.Attribute{
		sdk.NewAttribute(types.AttributeKeyId, strconv.FormatUint(fixedDeposit.Id, 10)),
		sdk.NewAttribute(types.AttributeKeyRegionId, region.RegionId),
		sdk.NewAttribute(types.AttributeKeyAccount, account),
		sdk.NewAttribute(types.AttributeKeyPrincipalAddr, principalAddr.String()),
		sdk.NewAttribute(types.AttributeKeyPrincipal, fixedDeposit.Principal.String()),
		sdk.NewAttribute(types.AttributeKeyTreasureAddr, region.RegionTreasureAddr),
		sdk.NewAttribute(types.AttributeKeyInterestAddr, region.DepositInterestAddr),
		sdk.NewAttribute(types.AttributeKeyInterest, fixedDeposit.Interest.String()),
		sdk.NewAttribute(types.AttributeKeyStartTime, fixedDeposit.StartTime.String()),
		sdk.NewAttribute(types.AttributeKeyEndTime, fixedDeposit.EndTime.String()),
		sdk.NewAttribute(types.AttributeKeyRate, fixedDeposit.Rate.String()),
		sdk.NewAttribute(types.AttributeKeyTerm, strconv.FormatInt(fixedDeposit.Term, 10)),
	}
}

func (k MsgServer) WithdrawFixedDeposit(goCtx context.Context, msg *types.MsgWithdrawFixedDeposit) (*types.MsgWithdrawFixedDepositResponse, error) {
	var interest sdk.Coin
	ctx := sdk.UnwrapSDKContext(goCtx)
	log := ctx.Logger()

	fixedDeposit, isFound := k.GetFixedDeposit(ctx, msg.Id)
	if !isFound {
		return nil, types.ErrDoFixedWithDraw.Wrapf("fixed deposit not found (%s)", types.ErrNoFixedDepositFound)
	}

	var depositNft nft.NFT
	var nftData wnfttypes.FixedDepositNftData
	var regionId string
	var nftFound bool
	var err error
	if fixedDeposit.Account == msg.Account {
		regionId, err = k.MustGetKycRegionIdByAccount(ctx, msg.Account)
		if err != nil {
			return nil, types.ErrDoFixedWithDraw.Wrap(err.Error())
		}
	} else {
		if fixedDeposit.Account != wnfttypes.FixedDepositTokenID(msg.Id) {
			return nil, types.ErrFixedDepositInvalidPayee
		}
		depositNft, nftData, err = k.getFixedDepositNft(ctx, fixedDeposit.Account)
		if err != nil {
			return nil, err
		}
		if k.nftKeeper.GetOwner(ctx, depositNft.ClassId, depositNft.Id).String() != msg.Account {
			return nil, sdkerrors.ErrUnauthorized.Wrapf("%s is not the %s nft holder", msg.Account, depositNft.Id)
		}
		regionId = nftData.SettlementRegionId
		nftFound = true
	}

	accAddr, err := sdk.AccAddressFromBech32(msg.Account)
	if err != nil {
		return nil, errorsmod.Wrapf(types.ErrDoFixedWithDraw, "account format error (%s)", err)
	}

	// expired: principal from principal vault to user account addr; interest from interest vault to user account
	// no expired: principal from principal vault to user account addr; interest from interest vault to base vault
	region, found := k.GetRegion(ctx, regionId)
	if !found {
		return nil, errorsmod.Wrapf(types.ErrDoFixedWithDraw, "region id(%s) no exist", regionId)
	}
	regionInterestAddr, err := sdk.AccAddressFromBech32(region.DepositInterestAddr)
	if err != nil {
		return nil, errorsmod.Wrapf(types.ErrDoFixedWithDraw, "region interest account(%s) format error (%s)", region.DepositInterestAddr, err)
	}
	principalAddr := k.authKeeper.GetModuleAddress(types.FixedDepositPrincipalPool)
	if principalAddr == nil {
		return nil, errorsmod.Wrapf(types.ErrDoFixedWithDraw, "%s module account has not been set", types.FixedDepositPrincipalPool)
	}

	if coin := k.bankKeeper.GetBalance(ctx, principalAddr, fixedDeposit.Principal.Denom); coin.IsLT(fixedDeposit.Principal) {
		return nil, errorsmod.Wrapf(types.ErrDoFixedWithDraw,
			"principal account %s balance(%s) less principal coin(%s)",
			principalAddr.String(),
			coin.String(),
			fixedDeposit.Principal.String())
	}
	if coin := k.bankKeeper.GetBalance(ctx, regionInterestAddr, fixedDeposit.Interest.Denom); coin.IsLT(fixedDeposit.Interest) {
		return nil, errorsmod.Wrapf(types.ErrDoFixedDeposit,
			"region interest account %s balance(%s) less interest coin(%s)",
			regionInterestAddr.String(),
			coin.String(),
			fixedDeposit.Interest.String())
	}

	expired := fixedDeposit.EndTime.Unix() <= ctx.BlockTime().Unix()
	if !expired {
		return nil, types.ErrDoFixedWithDraw.Wrapf("withdraw fixed deposit error (%s)", types.ErrFixedDepositNotExpired)
	}

	// 1. deposit period has expired, send the principal from principal module account to user account
	err = k.bankKeeper.Extend().SendCoinsFromModuleToAccountWithTag(ctx,
		types.FixedDepositPrincipalPool,
		accAddr,
		sdk.NewCoins(fixedDeposit.Principal),
		fmt.Sprintf("WithdrawFixedPrincipal_%d", fixedDeposit.Term),
	)
	if err != nil {
		return nil, types.ErrDoFixedWithDraw.Wrapf("send coin from principal vault to account error (%s)", err)
	}

	// 2. deposit period has expired, send the interest from interest account to user account
	err = k.bankKeeper.Extend().SendCoinsWithTag(ctx,
		regionInterestAddr,
		accAddr,
		sdk.NewCoins(fixedDeposit.Interest),
		fmt.Sprintf("WithdrawFixedInterest_%d", fixedDeposit.Term),
	)
	if err != nil {
		return nil, types.ErrDoFixedWithDraw.Wrapf("send coin from interest vault to account error (%s)", err)
	}

	interest = fixedDeposit.Interest

	ctx.EventManager().EmitEvent(
		sdk.NewEvent(types.EventTypeDoFixedWithDraw,
			sdk.NewAttribute(types.AttributeKeyId, fmt.Sprintf("%d", fixedDeposit.Id)),
			sdk.NewAttribute(types.AttributeKeyExpired, "expired"),
			sdk.NewAttribute(types.AttributeKeyRegionId, regionId),
			sdk.NewAttribute(types.AttributeKeyAccount, msg.Account),
			sdk.NewAttribute(types.AttributeKeyPrincipalAddr, principalAddr.String()),
			sdk.NewAttribute(types.AttributeKeyPrincipal, fixedDeposit.Principal.String()),
			sdk.NewAttribute(types.AttributeKeyInterestAddr, regionInterestAddr.String()),
			sdk.NewAttribute(types.AttributeKeyInterest, fixedDeposit.Interest.String()),
			sdk.NewAttribute(types.AttributeKeyStartTime, fixedDeposit.StartTime.String()),
			sdk.NewAttribute(types.AttributeKeyEndTime, fixedDeposit.EndTime.String()),
			sdk.NewAttribute(types.AttributeKeyRate, fixedDeposit.Rate.String()),
			sdk.NewAttribute(types.AttributeKeyTerm, strconv.FormatInt(fixedDeposit.Term, 10)),
		),
	)

	err = k.Keeper.DecreaseFixedDepositCountOfCfg(ctx, region.RegionId, fixedDeposit.Term)
	if err != nil {
		return nil, errorsmod.Wrapf(types.ErrDoFixedWithDraw,
			"decrease fixed deposit count under the current config error, region(%s) term (%d) error(%s)",
			region.RegionId, fixedDeposit.Term, err)
	}

	if nftFound {
		if err = k.nftKeeper.Burn(ctx, depositNft.ClassId, depositNft.Id); err != nil {
			return nil, types.ErrDoFixedWithDraw.Wrapf("burn fixed deposit nft (%s) error (%s)", depositNft.Id, err)
		}
		ctx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeRedeemFixedDepositNft,
			sdk.NewAttribute(types.AttributeKeyId, strconv.FormatUint(msg.Id, 10)),
			sdk.NewAttribute(types.AttributeKeyTokenID, depositNft.Id),
			sdk.NewAttribute(types.AttributeKeyAccount, msg.Account),
			sdk.NewAttribute(types.AttributeKeyRegionId, regionId)))
	}
	k.RemoveFixedDeposit(ctx, msg.Id)

	amount, found := k.GetFixedDepositTotalAmount(ctx)
	if found {
		k.SetFixedDepositTotalAmount(ctx, types.FixedDepositTotal{Amount: amount.Amount.Sub(fixedDeposit.Principal)})
	}

	region.FixedDepositAmount = region.FixedDepositAmount.Sub(fixedDeposit.Principal.Amount)
	if region.FixedDepositAmount.IsNegative() {
		return nil, errorsmod.Wrapf(types.ErrDoFixedWithDraw, "region fixed deposit amount(%s) less than zero", region.FixedDepositAmount.String())
	}
	k.SetRegion(ctx, region)

	log.Info("withdraw fixed deposit",
		"period expired:", expired,
		", account:", fixedDeposit.Account,
		", principal:", fixedDeposit.Principal,
		", interest:", interest,
		", start time:", fixedDeposit.StartTime,
		", end time:", fixedDeposit.EndTime,
		", term", strconv.FormatInt(fixedDeposit.Term, 10),
		", rate", fixedDeposit.Rate.String(),
	)

	return &types.MsgWithdrawFixedDepositResponse{
		Principal: fixedDeposit.Principal,
		Interest:  fixedDeposit.Interest,
		Term:      fixedDeposit.Term,
		Rate:      fixedDeposit.Rate,
	}, nil
}

func (k MsgServer) DoFixedDepositForSctPrompt(goCtx context.Context, msg *types.MsgDoFixedDepositForSctPrompt) (*types.MsgDoFixedDepositResponse, error) {
	resp, err := k.DoFixedDeposit(goCtx, &types.MsgDoFixedDeposit{
		Account:   msg.Account,
		Principal: msg.Principal,
		Term:      msg.Term,
	})
	if err != nil {
		return nil, errorsmod.Wrapf(types.ErrDoFixedDeposit, "do fixed deposit for sct prompt error (%s)", err.Error())
	}
	// storage
	ctx := sdk.UnwrapSDKContext(goCtx)
	k.SetFixedDepositSctPromptIndex(ctx, resp.Id)

	ctx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeDoFixedDepositForSctPrompt,
		sdk.NewAttribute(types.AttributeKeyId, fmt.Sprintf("%d", resp.Id)),
		sdk.NewAttribute(types.AttributeKeyBlockHeight, fmt.Sprintf("%d", ctx.BlockHeight())),
		sdk.NewAttribute(types.AttributeKeyAccount, msg.Account),
	))
	return resp, nil
}
