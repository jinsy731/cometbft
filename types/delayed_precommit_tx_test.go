package types

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"
)

func TestDelayedPrecommitTxRoundTrip(t *testing.T) {
	votes := []Vote{
		{
			Type:               cmtproto.PrecommitType,
			Height:             10,
			Round:              2,
			Timestamp:          time.Unix(10, 0),
			ValidatorAddress:   []byte{0x02},
			ValidatorIndex:     2,
			Signature:          []byte("sig-2"),
			Extension:          []byte("ignored-extension"),
			ExtensionSignature: []byte("ignored-extension-sig"),
		},
		{
			Type:             cmtproto.PrecommitType,
			Height:           10,
			Round:            2,
			Timestamp:        time.Unix(11, 0),
			ValidatorAddress: []byte{0x01},
			ValidatorIndex:   1,
			Signature:        []byte("sig-1"),
		},
	}

	tx, err := MakeDelayedPrecommitTx(10, votes)
	require.NoError(t, err)

	decoded, ok, err := ParseDelayedPrecommitTx(tx)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, int64(10), decoded.TargetHeight)
	require.Len(t, decoded.Votes, 2)
	require.Equal(t, int32(1), decoded.Votes[0].ValidatorIndex)
	require.Equal(t, int32(2), decoded.Votes[1].ValidatorIndex)
	require.Nil(t, decoded.Votes[1].Extension)
	require.Nil(t, decoded.Votes[1].ExtensionSignature)
}

func TestParseDelayedPrecommitTxIgnoresNormalTx(t *testing.T) {
	_, ok, err := ParseDelayedPrecommitTx([]byte("normal tx"))
	require.NoError(t, err)
	require.False(t, ok)
}
