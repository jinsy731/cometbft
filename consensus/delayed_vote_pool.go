package consensus

import (
	"fmt"
	"sync"

	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"
	"github.com/cometbft/cometbft/types"
)

// delayedVotePool stores precommits that arrive after timeout_commit has
// elapsed, and therefore cannot be included in the canonical LastCommit for the
// next block. The pool is intentionally consensus-local: data stored here must
// not affect application state unless it is later included in a block through a
// deterministic channel (for example, an application-level system transaction).
type delayedVotePool struct {
	mtx     sync.Mutex
	chainID string
	votes   map[int64]*delayedVoteSet
}

type delayedVoteSet struct {
	commitRound int32
	blockID     types.BlockID
	votes       *types.VoteSet
}

func newDelayedVotePool(chainID string) *delayedVotePool {
	return &delayedVotePool{
		chainID: chainID,
		votes:   make(map[int64]*delayedVoteSet),
	}
}

func delayedPrecommitTargetHeight(currentHeight, delayBlocks int64) int64 {
	return currentHeight - delayBlocks - 1
}

func minDelayedPrecommitHeight(currentHeight, delayBlocks int64) int64 {
	// With delay=1, height H keeps delayed votes down to H-2, which supports
	// N-2 liveness evaluation. If the liveness delay is later extended to N-3
	// or N-4, increasing delayBlocks extends the retained height range without
	// changing the pool layout.
	return delayedPrecommitTargetHeight(currentHeight, delayBlocks)
}

func (p *delayedVotePool) Add(vote *types.Vote, commit *types.Commit, vals *types.ValidatorSet) (bool, error) {
	if vote == nil {
		return false, fmt.Errorf("nil vote")
	}
	if commit == nil {
		return false, fmt.Errorf("nil commit")
	}
	if vals == nil {
		return false, fmt.Errorf("nil validator set")
	}
	if vote.Type != cmtproto.PrecommitType {
		return false, nil
	}
	if vote.Height != commit.Height {
		return false, fmt.Errorf("delayed vote height %d does not match commit height %d", vote.Height, commit.Height)
	}
	if vote.Round != commit.Round {
		return false, nil
	}

	// A delayed vote is only useful for liveness accounting if it refers to the
	// committed block or to nil. Precommits for a different block are conflicting
	// with the canonical commit and should be handled by the normal duplicate-vote
	// evidence path, not by the liveness grace mechanism.
	if !vote.BlockID.IsZero() && !vote.BlockID.Equals(commit.BlockID) {
		return false, nil
	}

	p.mtx.Lock()
	defer p.mtx.Unlock()

	dvs := p.votes[vote.Height]
	if dvs == nil {
		dvs = &delayedVoteSet{
			commitRound: commit.Round,
			blockID:     commit.BlockID,
			votes:       types.NewVoteSet(p.chainID, vote.Height, vote.Round, cmtproto.PrecommitType, vals),
		}
		p.votes[vote.Height] = dvs
	} else if dvs.commitRound != commit.Round || !dvs.blockID.Equals(commit.BlockID) {
		return false, fmt.Errorf(
			"delayed vote set for height %d was initialized with different commit (%d/%v != %d/%v)",
			vote.Height,
			dvs.commitRound,
			dvs.blockID,
			commit.Round,
			commit.BlockID,
		)
	}

	voteForLiveness := vote.Copy()
	// Delayed liveness accounting only needs the canonical precommit
	// signature. Vote extensions are verified by the normal commit path and
	// should not make an otherwise valid delayed precommit unusable here.
	voteForLiveness.Extension = nil
	voteForLiveness.ExtensionSignature = nil

	return dvs.votes.AddVote(voteForLiveness)
}

func (p *delayedVotePool) Votes(height int64) []types.Vote {
	p.mtx.Lock()
	defer p.mtx.Unlock()

	dvs := p.votes[height]
	if dvs == nil || dvs.votes == nil {
		return nil
	}
	return dvs.votes.List()
}

func (p *delayedVotePool) Size(height int64) int {
	p.mtx.Lock()
	defer p.mtx.Unlock()

	dvs := p.votes[height]
	if dvs == nil || dvs.votes == nil {
		return 0
	}
	return len(dvs.votes.List())
}

func (p *delayedVotePool) PruneBelow(height int64) {
	p.mtx.Lock()
	defer p.mtx.Unlock()

	for h := range p.votes {
		if h < height {
			delete(p.votes, h)
		}
	}
}
