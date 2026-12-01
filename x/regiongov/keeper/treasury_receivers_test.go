package keeper_test

import (
	"strings"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/openmetaearth/me-hub/testutil/sample"
	"github.com/openmetaearth/me-hub/x/regiongov/types"
)

func (s *KeeperTestSuite) TestSetTreasuryReceivers() {
	a, b := sample.AccAddress(), sample.AccAddress()
	dao := s.Dao.GlobalDao
	msg := &types.MsgSetTreasuryReceivers{Authority: dao, RegionId: "USA", Addresses: []string{strings.ToUpper(a), b}}
	signers, _, err := s.App.AppCodec().GetMsgV1Signers(msg)
	s.Require().NoError(err)
	s.Require().Equal([][]byte{sdk.MustAccAddressFromBech32(dao).Bytes()}, signers)
	s.Require().NotNil(s.App.MsgServiceRouter().Handler(msg))
	_, err = s.msgServer.SetTreasuryReceivers(s.Ctx, msg)
	s.Require().NoError(err)
	for _, tc := range []struct {
		authority, region string
		addresses         []string
		want              error
	}{
		{operatorAccount(s.usaValidator.OperatorAddress), "usa", []string{b, a}, types.ErrUnauthorized},
		{a, "usa", []string{b, a}, types.ErrUnauthorized},
		{dao, "missing", []string{b, a}, types.ErrUnknownRegion},
		{dao, "usa", nil, sdkerrors.ErrInvalidRequest},
		{dao, "usa", []string{a}, sdkerrors.ErrInvalidRequest},
		{dao, "usa", []string{a, b, dao}, sdkerrors.ErrInvalidRequest},
		{dao, "usa", []string{a, strings.ToUpper(a)}, sdkerrors.ErrInvalidRequest},
		{dao, "usa", []string{a, s.usaValidator.OperatorAddress}, sdkerrors.ErrInvalidRequest},
	} {
		_, err := s.msgServer.SetTreasuryReceivers(s.Ctx, &types.MsgSetTreasuryReceivers{
			Authority: tc.authority, RegionId: tc.region, Addresses: tc.addresses,
		})
		s.Require().ErrorIs(err, tc.want)
	}
	s.Require().Equal([]types.RegionTreasuryReceivers{{RegionId: "usa", Addresses: []string{a, b}}}, s.App.RegionGovKeeper.GetAllTreasuryReceivers(s.Ctx))
}

func (s *KeeperTestSuite) TestQueryTreasuryReceivers() {
	keeper := s.App.RegionGovKeeper
	for _, req := range []*types.QueryTreasuryReceiversRequest{nil, {}} {
		_, err := keeper.TreasuryReceivers(s.Ctx, req)
		s.Require().Equal(codes.InvalidArgument, status.Code(err))
	}
	_, err := keeper.TreasuryReceivers(s.Ctx, &types.QueryTreasuryReceiversRequest{RegionId: "missing"})
	s.Require().Equal(codes.NotFound, status.Code(err))

	req := &types.QueryTreasuryReceiversRequest{RegionId: "USA"}
	res, err := keeper.TreasuryReceivers(s.Ctx, req)
	s.Require().NoError(err)
	s.Require().Equal("usa", res.TreasuryReceivers.RegionId)
	s.Require().Empty(res.TreasuryReceivers.Addresses)

	addresses := []string{sample.AccAddress(), sample.AccAddress()}
	_, err = s.msgServer.SetTreasuryReceivers(s.Ctx, &types.MsgSetTreasuryReceivers{
		Authority: s.Dao.GlobalDao, RegionId: "usa", Addresses: addresses,
	})
	s.Require().NoError(err)
	res, err = keeper.TreasuryReceivers(s.Ctx, req)
	s.Require().NoError(err)
	s.Require().Equal(types.RegionTreasuryReceivers{RegionId: "usa", Addresses: addresses}, res.TreasuryReceivers)
}

func (s *KeeperTestSuite) TestTreasuryReceiverAtSubmission() {
	dao := s.Dao.GlobalDao
	usa := s.withdrawal("usa")
	chnOperator := s.addCountryRegion("chn")
	chn := s.withdrawal("chn")
	a, b := sample.AccAddress(), sample.AccAddress()
	set := func(region, first, second string) {
		s.T().Helper()
		_, err := s.msgServer.SetTreasuryReceivers(s.Ctx, &types.MsgSetTreasuryReceivers{
			Authority: dao, RegionId: region, Addresses: []string{first, second},
		})
		s.Require().NoError(err)
	}
	reject := func(proposer string, withdrawals ...types.Withdrawal) {
		s.T().Helper()
		before := s.persistentState()
		events := len(s.Ctx.EventManager().Events())
		_, err := s.msgServer.SubmitProposal(s.Ctx, &types.MsgSubmitProposal{
			Proposer: proposer, Kind: types.ProposalKindTreasuryWithdraw, Title: "receiver check", VotingPeriod: 60,
			Treasury: &types.TreasuryWithdrawPayload{Withdrawals: withdrawals},
		})
		s.Require().ErrorIs(err, types.ErrTreasuryReceiver)
		s.Require().Equal(before, s.persistentState())
		s.Require().Len(s.Ctx.EventManager().Events(), events)
	}

	s.submit(dao, usa, chn) // No configuration is required for current operators.
	operator := usa.Receiver
	usa.Receiver = dao
	reject(dao, usa)
	usa.Receiver = a
	reject(operator, usa)
	s.App.RegionGovKeeper.SetEquity(s.Ctx, types.RegionEquity{RegionId: "usa", Addresses: []string{a}})
	reject(a, usa) // Equity membership alone does not authorize receiving funds.

	set("USA", strings.ToUpper(a), b)
	set("chn", dao, sample.AccAddress())
	usa.Receiver = strings.ToUpper(a)
	open := s.submit(dao, usa)
	usa.Receiver = b
	chn.Receiver = a
	reject(dao, usa, chn) // A valid first withdrawal cannot mask a foreign receiver.
	chn.Receiver = dao
	s.submit(dao, usa, chn)

	set("usa", sample.AccAddress(), sample.AccAddress())
	reject(dao, usa)
	usa.Receiver = a
	reject(dao, usa)
	s.submit(dao, chn) // Updating USA did not alter CHN.
	s.Require().Equal(strings.ToUpper(a), s.mustProposal(open).Treasury.Withdrawals[0].Receiver)
	s.Require().NoError(s.vote(operator, open, types.VoteOptionYes))
	s.Require().NoError(s.vote(chnOperator, open, types.VoteOptionYes))
	s.Require().NoError(s.vote(dao, open, types.VoteOptionYes))
	s.endBlockAt(s.mustProposal(open).VotingEndTime)
	s.Require().Equal(types.ProposalStatusPassed, s.mustProposal(open).Status)

	newOperator := sdk.MustAccAddressFromBech32(sample.AccAddress())
	s.Require().NoError(s.App.StakingKeeper.SetRegionOperator(s.Ctx, "usa", sdk.ValAddress(newOperator).String()))
	usa.Receiver = operator
	reject(dao, usa)
	usa.Receiver = newOperator.String()
	s.submit(dao, usa)
}
