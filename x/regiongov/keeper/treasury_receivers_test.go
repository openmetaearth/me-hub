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
		{a, "usa", nil, types.ErrUnauthorized},
		{dao, "missing", nil, types.ErrUnknownRegion},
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
	// No receiver record is an empty result, even if the region is not registered.
	for _, regionID := range []string{"MISSING", "USA"} {
		res, err := keeper.TreasuryReceivers(s.Ctx, &types.QueryTreasuryReceiversRequest{RegionId: regionID})
		s.Require().NoError(err)
		s.Require().Equal(strings.ToLower(regionID), res.TreasuryReceivers.RegionId)
		s.Require().Empty(res.TreasuryReceivers.Addresses)
	}

	req := &types.QueryTreasuryReceiversRequest{RegionId: "USA"}

	pair := []string{sample.AccAddress(), sample.AccAddress()}
	// Replace two with one, then clear directly from two and clear again.
	for _, addresses := range [][]string{pair, pair[1:], pair, {}, nil} {
		_, err := s.msgServer.SetTreasuryReceivers(s.Ctx, &types.MsgSetTreasuryReceivers{
			Authority: s.Dao.GlobalDao, RegionId: "USA", Addresses: addresses,
		})
		s.Require().NoError(err)
		res, err := keeper.TreasuryReceivers(s.Ctx, req)
		s.Require().NoError(err)
		s.Require().Equal("usa", res.TreasuryReceivers.RegionId)
		if len(addresses) == 0 {
			s.Require().Empty(res.TreasuryReceivers.Addresses)
			s.Require().Empty(keeper.GetAllTreasuryReceivers(s.Ctx))
		} else {
			s.Require().Equal(addresses, res.TreasuryReceivers.Addresses)
		}
	}
}

func (s *KeeperTestSuite) TestTreasuryReceiverAtSubmission() {
	dao := s.Dao.GlobalDao
	usa := s.withdrawal("usa")
	chnOperator := s.addCountryRegion("chn")
	chn := s.withdrawal("chn")
	a, b := sample.AccAddress(), sample.AccAddress()
	set := func(region string, addresses ...string) {
		s.T().Helper()
		_, err := s.msgServer.SetTreasuryReceivers(s.Ctx, &types.MsgSetTreasuryReceivers{
			Authority: dao, RegionId: region, Addresses: addresses,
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

	set("usa", a)
	reject(dao, usa) // b was removed by the single-address replacement.
	usa.Receiver = a
	s.submit(dao, usa)
	set("usa", a, b)
	set("usa")
	reject(dao, usa)
	usa.Receiver = b
	reject(dao, usa)
	usa.Receiver = operator
	s.submit(dao, usa, chn) // Clearing USA affects neither its operator nor CHN's list.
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
