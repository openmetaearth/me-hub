package keeper

import (
	"context"
	"strconv"
	"strings"

	"cosmossdk.io/x/nft"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	wnfttypes "github.com/openmetaearth/me-hub/x/wnft/types"
	"github.com/openmetaearth/me-hub/x/wstaking/types"
)

func (k MsgServer) DoFixedDepositNft(goCtx context.Context, msg *types.MsgDoFixedDepositNft) (*types.MsgDoFixedDepositNftResponse, error) {
	ctx := sdk.UnwrapSDKContext(goCtx)

	if _, found := k.nftKeeper.GetClass(ctx, wnfttypes.FixedDepositCertificateClassID); !found {
		return nil, nft.ErrClassNotExists
	}
	deposit, region, err := k.createFixedDeposit(ctx, msg.Account, msg.Principal, msg.Term, true)
	if err != nil {
		return nil, err
	}
	if err = k.mintFixedDepositNft(ctx, deposit.Id, region.RegionId, msg.Account, msg.NftInfo); err != nil {
		return nil, err
	}

	attributes := k.NewFixedDepositAttributes(msg.Account, region, deposit)
	attributes = append(attributes, sdk.NewAttribute(types.AttributeKeyTokenID, deposit.Account))
	ctx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeDoFixedDepositNft, attributes...))

	return &types.MsgDoFixedDepositNftResponse{Id: deposit.Id, TokenId: deposit.Account}, nil
}

func (k MsgServer) BindFixedDepositNft(goCtx context.Context, msg *types.MsgBindFixedDepositNft) (*types.MsgBindFixedDepositNftResponse, error) {
	ctx := sdk.UnwrapSDKContext(goCtx)

	if _, found := k.nftKeeper.GetClass(ctx, wnfttypes.FixedDepositCertificateClassID); !found {
		return nil, nft.ErrClassNotExists
	}
	deposit, found := k.GetFixedDeposit(ctx, msg.FixedDepositId)
	if !found {
		return nil, types.ErrNoFixedDepositFound
	}
	if deposit.Account != msg.Account {
		return nil, sdkerrors.ErrUnauthorized.Wrapf("%s is not the owner of deposit", msg.Account)
	}
	if !ctx.BlockTime().Before(deposit.EndTime) {
		return nil, types.ErrBindFixedDepositNft.Wrap("deposit has already matured")
	}
	regionId, err := k.MustGetKycRegionIdByAccount(ctx, msg.Account)
	if err != nil {
		return nil, err
	}

	tokenID := wnfttypes.FixedDepositTokenID(deposit.Id)
	k.ChangeFixedDepositAccount(ctx, deposit, tokenID)
	err = k.mintFixedDepositNft(ctx, deposit.Id, regionId, msg.Account, msg.NftInfo)
	if err != nil {
		return nil, err
	}

	ctx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeBindFixedDepositNft,
		sdk.NewAttribute(types.AttributeKeyId, strconv.FormatUint(deposit.Id, 10)),
		sdk.NewAttribute(types.AttributeKeyTokenID, tokenID),
		sdk.NewAttribute(types.AttributeKeyAccount, msg.Account),
		sdk.NewAttribute(types.AttributeKeyRegionId, regionId)))

	return &types.MsgBindFixedDepositNftResponse{TokenId: tokenID}, nil
}

func (k *Keeper) mintFixedDepositNft(ctx sdk.Context, depositId uint64, regionId, account string, info *types.FixedDepositNftInfo) error {
	owner, err := sdk.AccAddressFromBech32(account)
	if err != nil {
		return sdkerrors.ErrInvalidAddress.Wrapf("invalid account address: %s", err)
	}
	data, err := codectypes.NewAnyWithValue(&wnfttypes.FixedDepositNftData{
		SettlementRegionId: regionId,
		Status:             wnfttypes.FixedDepositNftUnredeemed,
		FixedDepositId:     depositId,
	})
	if err != nil {
		return sdkerrors.ErrInvalidType.Wrapf("failed to marshal nft data: %s", err)
	}
	return k.nftKeeper.Mint(ctx, nft.NFT{
		ClassId: wnfttypes.FixedDepositCertificateClassID,
		Id:      wnfttypes.FixedDepositTokenID(depositId),
		Uri:     info.Uri,
		UriHash: info.UriHash,
		Data:    data,
	}, owner)
}

// getFixedDepositNft validates protocol data without depending on a current holder's KYC.
func (k *Keeper) getFixedDepositNft(ctx sdk.Context, tokenID string) (nft.NFT, wnfttypes.FixedDepositNftData, error) {
	var data wnfttypes.FixedDepositNftData
	depositId, err := wnfttypes.ParseFixedDepositTokenID(tokenID)
	if err != nil {
		return nft.NFT{}, data, types.ErrInvalidFixedDepositNft.Wrap(err.Error())
	}
	token, found := k.nftKeeper.GetNFT(ctx, wnfttypes.FixedDepositCertificateClassID, tokenID)
	if !found {
		return token, data, types.ErrInvalidFixedDepositNft.Wrap("NFT not found")
	}
	err = k.cdc.Unmarshal(token.Data.Value, &data)
	if err != nil {
		return token, data, types.ErrInvalidFixedDepositNft.Wrap(err.Error())
	}
	if data.FixedDepositId != depositId || data.SettlementRegionId == "" ||
		(data.Status != wnfttypes.FixedDepositNftUnredeemed && data.Status != wnfttypes.FixedDepositNftRedeemed) ||
		k.nftKeeper.GetOwner(ctx, token.ClassId, token.Id).Empty() {
		return token, data, types.ErrInvalidFixedDepositNft.Wrap("invalid NFT association or status")
	}
	return token, data, nil
}

func (k *Keeper) updateFixedDepositNft(ctx sdk.Context, token nft.NFT, data *wnfttypes.FixedDepositNftData) error {
	packed, err := codectypes.NewAnyWithValue(data)
	if err != nil {
		return err
	}
	token.Data = packed
	return k.nftKeeper.Update(ctx, token)
}

func (k *Keeper) getFixedDepositRegion(ctx sdk.Context, deposit types.FixedDeposit) (string, error) {
	if strings.HasPrefix(deposit.Account, wnfttypes.FixedDepositTokenPrefix) {
		if deposit.Account != wnfttypes.FixedDepositTokenID(deposit.Id) {
			return "", types.ErrInvalidFixedDepositNft.Wrap("deposit account does not match its ID")
		}
		_, data, err := k.getFixedDepositNft(ctx, deposit.Account)
		if err != nil {
			return "", err
		}
		if data.Status != wnfttypes.FixedDepositNftUnredeemed {
			return "", types.ErrInvalidFixedDepositNft.Wrap("redeemed nft still has a deposit")
		}
		return data.SettlementRegionId, nil
	}
	return k.MustGetKycRegionIdByAccount(ctx, deposit.Account)
}
