package consensus

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/cometbft/cometbft/crypto/tmhash"
	test "github.com/cometbft/cometbft/internal/test"
	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"
	"github.com/cometbft/cometbft/types"
)

func testBlockID(data string) types.BlockID {
	return types.BlockID{
		Hash: tmhash.Sum([]byte(data)),
		PartSetHeader: types.PartSetHeader{
			Total: 1,
			Hash:  tmhash.Sum([]byte(data + "-parts")),
		},
	}
}

func testSignedPrecommit(
	t *testing.T,
	chainID string,
	vals *types.ValidatorSet,
	privVal types.PrivValidator,
	height int64,
	round int32,
	blockID types.BlockID,
) *types.Vote {
	t.Helper()

	pubKey, err := privVal.GetPubKey()
	require.NoError(t, err)

	idx, _ := vals.GetByAddressMut(pubKey.Address())
	require.True(t, idx >= 0)

	vote := &types.Vote{
		Type:             cmtproto.PrecommitType,
		Height:           height,
		Round:            round,
		BlockID:          blockID,
		Timestamp:        time.Now(),
		ValidatorAddress: pubKey.Address(),
		ValidatorIndex:   idx,
	}
	pv := vote.ToProto()
	require.NoError(t, privVal.SignVote(chainID, pv))
	vote.Signature = pv.Signature
	vote.ExtensionSignature = pv.ExtensionSignature
	return vote
}

func TestDelayedVotePoolAddDelayedPrecommit(t *testing.T) {
	const chainID = "delayed-vote-pool-test"
	const height int64 = 10
	const round int32 = 2

	vals, privVals := types.RandValidatorSet(4, 1)
	blockID := testBlockID("committed")
	commit, err := test.MakeCommit(blockID, height, round, vals, privVals[:3], chainID, time.Now())
	require.NoError(t, err)

	pool := newDelayedVotePool(chainID)
	vote := testSignedPrecommit(t, chainID, vals, privVals[3], height, round, blockID)

	added, err := pool.Add(vote, commit, vals)
	require.NoError(t, err)
	require.True(t, added)
	require.Equal(t, 1, pool.Size(height))

	votes := pool.Votes(height)
	require.Len(t, votes, 1)
	require.Equal(t, vote.ValidatorAddress, votes[0].ValidatorAddress)

	added, err = pool.Add(vote, commit, vals)
	require.NoError(t, err)
	require.False(t, added)
	require.Equal(t, 1, pool.Size(height))
}

func TestDelayedVotePoolAcceptsNilPrecommit(t *testing.T) {
	const chainID = "delayed-vote-pool-test"
	const height int64 = 10
	const round int32 = 2

	vals, privVals := types.RandValidatorSet(4, 1)
	blockID := testBlockID("committed")
	commit, err := test.MakeCommit(blockID, height, round, vals, privVals[:3], chainID, time.Now())
	require.NoError(t, err)

	pool := newDelayedVotePool(chainID)
	vote := testSignedPrecommit(t, chainID, vals, privVals[3], height, round, types.BlockID{})

	added, err := pool.Add(vote, commit, vals)
	require.NoError(t, err)
	require.True(t, added)
	require.Equal(t, 1, pool.Size(height))
}

func TestDelayedVotePoolRejectsWrongRoundOrBlock(t *testing.T) {
	const chainID = "delayed-vote-pool-test"
	const height int64 = 10
	const round int32 = 2

	vals, privVals := types.RandValidatorSet(4, 1)
	blockID := testBlockID("committed")
	commit, err := test.MakeCommit(blockID, height, round, vals, privVals[:3], chainID, time.Now())
	require.NoError(t, err)

	pool := newDelayedVotePool(chainID)

	wrongRound := testSignedPrecommit(t, chainID, vals, privVals[3], height, round+1, blockID)
	added, err := pool.Add(wrongRound, commit, vals)
	require.NoError(t, err)
	require.False(t, added)

	wrongBlock := testSignedPrecommit(t, chainID, vals, privVals[3], height, round, testBlockID("other"))
	added, err = pool.Add(wrongBlock, commit, vals)
	require.NoError(t, err)
	require.False(t, added)

	require.Equal(t, 0, pool.Size(height))
}

func TestDelayedVotePoolRejectsInvalidSignature(t *testing.T) {
	const chainID = "delayed-vote-pool-test"
	const height int64 = 10
	const round int32 = 2

	vals, privVals := types.RandValidatorSet(4, 1)
	blockID := testBlockID("committed")
	commit, err := test.MakeCommit(blockID, height, round, vals, privVals[:3], chainID, time.Now())
	require.NoError(t, err)

	pool := newDelayedVotePool(chainID)
	vote := testSignedPrecommit(t, chainID, vals, privVals[3], height, round, blockID)
	vote.Signature[0] ^= 0x01

	added, err := pool.Add(vote, commit, vals)
	require.Error(t, err)
	require.False(t, added)
}

func TestDelayedVotePoolPruneBelow(t *testing.T) {
	const chainID = "delayed-vote-pool-test"
	const round int32 = 0

	vals, privVals := types.RandValidatorSet(4, 1)
	pool := newDelayedVotePool(chainID)

	for height := int64(10); height <= 12; height++ {
		blockID := testBlockID(string(rune('a' + height)))
		commit, err := test.MakeCommit(blockID, height, round, vals, privVals[:3], chainID, time.Now())
		require.NoError(t, err)
		vote := testSignedPrecommit(t, chainID, vals, privVals[3], height, round, blockID)
		added, err := pool.Add(vote, commit, vals)
		require.NoError(t, err)
		require.True(t, added)
	}

	pool.PruneBelow(12)
	require.Equal(t, 0, pool.Size(10))
	require.Equal(t, 0, pool.Size(11))
	require.Equal(t, 1, pool.Size(12))
}
