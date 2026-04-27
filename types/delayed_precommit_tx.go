package types

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"sort"

	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"
)

// DelayedPrecommitTxPrefix identifies a consensus-reserved transaction carrying
// late precommit proofs. The leading zero byte makes the payload invalid for
// normal protobuf-based SDK transactions, while the ASCII suffix keeps the
// format recognizable in block data.
var DelayedPrecommitTxPrefix = []byte("\x00cometbft/delayed-precommits/v1\x00")

// DelayedPrecommitTx is a deterministic block-data envelope for late precommit
// proofs. TargetHeight is the block height whose liveness is being amended.
// Votes are complete CometBFT precommit votes, but only their canonical
// precommit signature is relevant for liveness.
type DelayedPrecommitTx struct {
	TargetHeight int64
	Votes        []Vote
}

// MakeDelayedPrecommitTx serializes delayed precommit proofs into a
// consensus-reserved transaction. The encoding is intentionally small and
// deterministic:
//
//	prefix || uint64_be(target_height) || uvarint(vote_count)
//	    || repeated(uvarint(vote_proto_len) || vote_proto)
func MakeDelayedPrecommitTx(targetHeight int64, votes []Vote) (Tx, error) {
	if targetHeight <= 0 {
		return nil, fmt.Errorf("delayed precommit target height must be positive: %d", targetHeight)
	}
	if len(votes) == 0 {
		return nil, fmt.Errorf("delayed precommit tx requires at least one vote")
	}

	sortedVotes := make([]Vote, 0, len(votes))
	for _, vote := range votes {
		vote.Extension = nil
		vote.ExtensionSignature = nil
		sortedVotes = append(sortedVotes, vote)
	}
	sort.SliceStable(sortedVotes, func(i, j int) bool {
		if sortedVotes[i].ValidatorIndex != sortedVotes[j].ValidatorIndex {
			return sortedVotes[i].ValidatorIndex < sortedVotes[j].ValidatorIndex
		}
		return bytes.Compare(sortedVotes[i].ValidatorAddress, sortedVotes[j].ValidatorAddress) < 0
	})

	var buf bytes.Buffer
	buf.Write(DelayedPrecommitTxPrefix)
	var heightBz [8]byte
	binary.BigEndian.PutUint64(heightBz[:], uint64(targetHeight))
	buf.Write(heightBz[:])
	writeUvarint(&buf, uint64(len(sortedVotes)))

	for _, vote := range sortedVotes {
		pb := vote.ToProto()
		bz, err := pb.Marshal()
		if err != nil {
			return nil, fmt.Errorf("failed to marshal delayed precommit vote: %w", err)
		}
		writeUvarint(&buf, uint64(len(bz)))
		buf.Write(bz)
	}

	return Tx(buf.Bytes()), nil
}

// ParseDelayedPrecommitTx parses a consensus-reserved delayed-precommit
// transaction. The boolean return is false when tx does not have the reserved
// prefix.
func ParseDelayedPrecommitTx(tx []byte) (DelayedPrecommitTx, bool, error) {
	if !bytes.HasPrefix(tx, DelayedPrecommitTxPrefix) {
		return DelayedPrecommitTx{}, false, nil
	}

	r := bytes.NewReader(tx[len(DelayedPrecommitTxPrefix):])
	if r.Len() < 8 {
		return DelayedPrecommitTx{}, true, io.ErrUnexpectedEOF
	}
	var heightBz [8]byte
	if _, err := io.ReadFull(r, heightBz[:]); err != nil {
		return DelayedPrecommitTx{}, true, err
	}
	heightU64 := binary.BigEndian.Uint64(heightBz[:])
	if heightU64 > math.MaxInt64 {
		return DelayedPrecommitTx{}, true, fmt.Errorf("delayed precommit target height overflows int64: %d", heightU64)
	}
	targetHeight := int64(heightU64)
	if targetHeight <= 0 {
		return DelayedPrecommitTx{}, true, fmt.Errorf("delayed precommit target height must be positive: %d", targetHeight)
	}

	count, err := binary.ReadUvarint(r)
	if err != nil {
		return DelayedPrecommitTx{}, true, fmt.Errorf("failed to read delayed precommit vote count: %w", err)
	}
	if count == 0 {
		return DelayedPrecommitTx{}, true, fmt.Errorf("delayed precommit tx requires at least one vote")
	}
	if count > uint64(r.Len()) {
		return DelayedPrecommitTx{}, true, fmt.Errorf("delayed precommit vote count %d exceeds remaining bytes %d", count, r.Len())
	}

	votes := make([]Vote, 0, count)
	for i := uint64(0); i < count; i++ {
		l, err := binary.ReadUvarint(r)
		if err != nil {
			return DelayedPrecommitTx{}, true, fmt.Errorf("failed to read delayed precommit vote length: %w", err)
		}
		if l == 0 {
			return DelayedPrecommitTx{}, true, fmt.Errorf("delayed precommit vote %d is empty", i)
		}
		if l > uint64(r.Len()) {
			return DelayedPrecommitTx{}, true, io.ErrUnexpectedEOF
		}

		voteBz := make([]byte, l)
		if _, err := io.ReadFull(r, voteBz); err != nil {
			return DelayedPrecommitTx{}, true, err
		}
		var pb cmtproto.Vote
		if err := pb.Unmarshal(voteBz); err != nil {
			return DelayedPrecommitTx{}, true, fmt.Errorf("failed to unmarshal delayed precommit vote %d: %w", i, err)
		}
		vote, err := VoteFromProto(&pb)
		if err != nil {
			return DelayedPrecommitTx{}, true, fmt.Errorf("failed to convert delayed precommit vote %d: %w", i, err)
		}
		votes = append(votes, *vote)
	}
	if r.Len() != 0 {
		return DelayedPrecommitTx{}, true, fmt.Errorf("delayed precommit tx has %d trailing bytes", r.Len())
	}

	return DelayedPrecommitTx{TargetHeight: targetHeight, Votes: votes}, true, nil
}

func writeUvarint(buf *bytes.Buffer, v uint64) {
	var tmp [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(tmp[:], v)
	buf.Write(tmp[:n])
}
