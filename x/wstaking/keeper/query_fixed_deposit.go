package keeper

import (
	"context"

	sdkmath "cosmossdk.io/math"
	"cosmossdk.io/store/prefix"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/query"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/openmetaearth/me-hub/app/params"
	wnfttypes "github.com/openmetaearth/me-hub/x/wnft/types"
	"github.com/openmetaearth/me-hub/x/wstaking/types"
)

func (k Keeper) FixedDepositAll(c context.Context, req *types.QueryAllFixedDepositRequest) (*types.QueryAllFixedDepositResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}

	ctx := sdk.UnwrapSDKContext(c)

	fixedDeposits, pageRes, err := k.GetAllFixedDepositWithPage(ctx, req)

	return &types.QueryAllFixedDepositResponse{FixedDeposit: fixedDeposits, Pagination: pageRes}, err
}

func (k Keeper) FixedDeposit(c context.Context, req *types.QueryGetFixedDepositRequest) (*types.QueryGetFixedDepositResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}

	ctx := sdk.UnwrapSDKContext(c)
	fixedDeposit, found := k.GetFixedDeposit(ctx, req.Id)
	if !found {
		return nil, types.ErrNoFixedDepositFound.Wrapf("addr:%s", req.Address)
	}

	return &types.QueryGetFixedDepositResponse{FixedDeposit: fixedDeposit}, nil
}

func (k Keeper) FixedDepositForSctPrompt(c context.Context, req *types.QueryGetFixedDepositRequest) (*types.QueryGetFixedDepositResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	ctx := sdk.UnwrapSDKContext(c)

	found := k.GetFixedDepositSctPromptIndex(ctx, req.Id)
	if !found {
		return nil, types.ErrNoFixedDepositFound.Wrapf("can not found doFixedDeposit for sct prompt,addr=%s, id = %d", req.Address, req.Id)
	}

	fixedDeposit, found := k.GetFixedDeposit(ctx, req.Id)
	if !found {
		return nil, types.ErrNoFixedDepositFound.Wrapf("addr:%s", req.Address)
	}

	return &types.QueryGetFixedDepositResponse{FixedDeposit: fixedDeposit}, nil
}

func (k Keeper) FixedDepositByAcct(goCtx context.Context, req *types.QueryFixedDepositByAcctRequest) (*types.QueryFixedDepositByAcctResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	if req.QueryType != types.FixedDepositState_AllState && req.QueryType != types.FixedDepositState_NotExpired && req.QueryType != types.FixedDepositState_Expired {
		return nil, status.Error(codes.InvalidArgument, "invalid query type")
	}

	ctx := sdk.UnwrapSDKContext(goCtx)
	var fixedDeposits []types.FixedDeposit
	tmpList, err := k.GetFixedDepositByAcct(ctx, req.Account)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	if req.QueryType == types.FixedDepositState_AllState {
		return &types.QueryFixedDepositByAcctResponse{FixedDeposit: tmpList}, nil
	}
	for _, v := range tmpList {
		switch req.QueryType {
		case types.FixedDepositState_NotExpired:
			if ctx.BlockTime().Before(v.EndTime) {
				fixedDeposits = append(fixedDeposits, v)
			}
		case types.FixedDepositState_Expired:
			if !ctx.BlockTime().Before(v.EndTime) {
				fixedDeposits = append(fixedDeposits, v)
			}
		}
	}
	return &types.QueryFixedDepositByAcctResponse{FixedDeposit: fixedDeposits}, nil
}

func (k Keeper) FixedDepositByRegion(goCtx context.Context, req *types.QueryFixedDepositByRegionRequest) (*types.QueryFixedDepositByRegionResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	if req.QueryType != types.FixedDepositState_AllState && req.QueryType != types.FixedDepositState_NotExpired && req.QueryType != types.FixedDepositState_Expired {
		return nil, status.Error(codes.InvalidArgument, "invalid query type")
	}

	ctx := sdk.UnwrapSDKContext(goCtx)
	fixedDeposits, pageRes, err := k.queryFixedDepositByRegionRecursively(ctx, req, nil)
	if err != nil {
		return nil, err
	}

	return &types.QueryFixedDepositByRegionResponse{FixedDeposit: fixedDeposits, Pagination: pageRes}, nil
}

func (k Keeper) queryFixedDepositByRegionRecursively(ctx sdk.Context, req *types.QueryFixedDepositByRegionRequest, accumulated []types.FixedDeposit) ([]types.FixedDeposit, *query.PageResponse, error) {
	if req.Pagination == nil {
		req.Pagination = &query.PageRequest{Limit: query.DefaultLimit}
	}
	store := prefix.NewStore(ctx.KVStore(k.storeKey), types.KeyPrefix(types.FixedDepositKey))
	fixedDeposits := make([]types.FixedDeposit, 0)

	pageRes, err := query.Paginate(store, req.Pagination, func(key, value []byte) error {
		var fd types.FixedDeposit
		if err := k.cdc.Unmarshal(value, &fd); err != nil {
			return err
		}

		regionId, err := k.getFixedDepositRegion(ctx, fd)
		if err != nil {
			return err
		}

		if regionId == req.RegionId {
			switch req.QueryType {
			case types.FixedDepositState_AllState:
				fixedDeposits = append(fixedDeposits, fd)
			case types.FixedDepositState_NotExpired:
				if ctx.BlockTime().Before(fd.EndTime) {
					fixedDeposits = append(fixedDeposits, fd)
				}
			case types.FixedDepositState_Expired:
				if !ctx.BlockTime().Before(fd.EndTime) {
					fixedDeposits = append(fixedDeposits, fd)
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}

	accumulated = append(accumulated, fixedDeposits...)

	if len(accumulated) < int(req.Pagination.Limit) && pageRes.NextKey != nil {
		req.Pagination.Key = pageRes.NextKey
		return k.queryFixedDepositByRegionRecursively(ctx, req, accumulated)
	}

	return accumulated, pageRes, nil
}

func (k Keeper) FixedDepositTotalAmount(goCtx context.Context, req *types.QueryFixedDepositTotalAmountRequest) (*types.QueryFixedDepositTotalAmountResponse, error) {
	ctx := sdk.UnwrapSDKContext(goCtx)
	amount, found := k.GetFixedDepositTotalAmount(ctx)
	if !found {
		return nil, status.Error(codes.NotFound, "total fixed Deposit amount not found")
	}
	return &types.QueryFixedDepositTotalAmountResponse{Amount: amount.Amount}, nil
}

func (k Keeper) FixedDepositAmountByMeid(goCtx context.Context, req *types.QueryFixedDepositAmountByMeidRequest) (*types.QueryFixedDepositAmountByMeidResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	ctx := sdk.UnwrapSDKContext(goCtx)
	tmpList, err := k.GetFixedDepositByAcct(ctx, req.Account)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}

	totalAmount := sdk.NewCoin(params.BaseDenom, sdkmath.NewInt(0))
	for _, v := range tmpList {
		totalAmount = totalAmount.Add(v.Principal)
	}

	return &types.QueryFixedDepositAmountByMeidResponse{Amount: totalAmount}, nil
}

func (k *Keeper) FixedDepositByTokenId(goCtx context.Context, req *types.QueryFixedDepositByTokenIdRequest) (*types.QueryFixedDepositByTokenIdResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	ctx := sdk.UnwrapSDKContext(goCtx)
	token, data, err := k.getFixedDepositNft(ctx, req.TokenId)
	if err != nil {
		return nil, err
	}
	response := &types.QueryFixedDepositByTokenIdResponse{
		Nft:            &token,
		Owner:          k.nftKeeper.GetOwner(ctx, token.ClassId, token.Id).String(),
		Status:         data.Status,
		FixedDepositId: data.FixedDepositId,
	}
	if data.Status == wnfttypes.FixedDepositNftUnredeemed {
		deposit, found := k.GetFixedDeposit(ctx, data.FixedDepositId)
		if !found || deposit.Account != token.Id || deposit.Account != wnfttypes.FixedDepositTokenID(deposit.Id) {
			return nil, types.ErrInvalidFixedDepositNft.Wrap("unredeemed nft has no matching deposit")
		}
		response.FixedDeposit = &deposit
	}
	return response, nil
}
