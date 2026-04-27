# Delayed Precommit Liveness Accounting

## Summary

This change is designed to reduce block time by allowing operators to lower
`timeout_commit` without unfairly counting validators as missed when their
precommit arrives shortly after the canonical last commit has already been
formed.

The design intentionally **does not change `Block.LastCommit` semantics**.
`LastCommit` remains the canonical commit for `N-1`. Late precommits are stored
locally, then may be included later as deterministic block data in a
consensus-reserved transaction. The Cosmos SDK slashing module consumes those
proofs before finalizing downtime liveness.

## Semantics

`delayed_precommit_evaluation_delay_blocks` controls the grace range:

- `0`: disabled, preserve historical `N-1` behavior.
- `1`: evaluate a target height at `N-2`.
- `2`: evaluate after observing proof opportunities through `N-3`.
- `3`: evaluate after observing proof opportunities through `N-4`.

For delay `d`, block height `N` may carry delayed precommit proofs for target
heights in:

```text
[N - d - 1, N - 1]
```

The application finalizes liveness for:

```text
N - d - 1
```

This means a validator is counted as missed only if its canonical last-commit
signal remains absent and no delayed precommit proof is included anywhere in the
grace range before evaluation.

## CometBFT implementation

Important files:

- `config/config.go`
  - Adds `ConsensusConfig.DelayedPrecommitEvaluationDelayBlocks`.
  - Default is `0` for backward compatibility.
- `config/toml.go`
  - Adds `delayed_precommit_evaluation_delay_blocks`.
- `consensus/delayed_vote_pool.go`
  - Stores late precommits keyed by target height.
  - Validates vote type, height, round, committed block ID/nil precommit, and
    validator signature through `types.VoteSet`.
- `consensus/state.go`
  - Records late precommits that arrive after `timeout_commit`.
  - Builds delayed-precommit system txs for every target height in the grace
    range that has locally observed delayed votes.
- `types/delayed_precommit_tx.go`
  - Defines the deterministic wire format for the consensus-reserved tx.
- `state/execution.go`
  - Allows consensus to inject reserved txs before app mempool txs.
  - Validates delayed-precommit txs before accepting/applying blocks.
- `node/node.go`
  - Wires the CometBFT config value into `BlockExecutor`.

## System transaction format

The reserved transaction format is:

```text
prefix || uint64_be(target_height) || uvarint(vote_count)
       || repeated(uvarint(vote_proto_len) || tendermint.types.Vote)
```

Current prefix:

```text
"\x00cometbft/delayed-precommits/v1\x00"
```

The leading zero byte makes the payload invalid for normal protobuf SDK
transactions. The transaction is committed in `DataHash`, so all nodes observe
the same delayed proofs.

## Validation rules

For each delayed precommit proof:

1. target height must be inside the configured grace range;
2. precommit height must match target height;
3. precommit round must match the canonical commit round;
4. block ID must be either the canonical committed block or nil;
5. signature must verify against the target height validator set;
6. at most one delayed-precommit tx per target height is allowed in a block.

Vote extensions are stripped for liveness accounting. They are not required for
this proof because the downtime decision only needs the canonical precommit
signature.

## Configuration coordination

The SDK slashing parameter must match the CometBFT consensus setting:

```text
CometBFT: delayed_precommit_evaluation_delay_blocks = d
SDK:      missed_block_evaluation_delay_blocks = d
```

If the values diverge, CometBFT may accept/propose proof transactions that the
application does not evaluate as intended.

## Tests run

```bash
GOCACHE=/tmp/cometbft-gocache GOMODCACHE=/tmp/cometbft-gomodcache go test ./types ./state ./config -count=1
GOCACHE=/tmp/cometbft-gocache GOMODCACHE=/tmp/cometbft-gomodcache go test ./consensus -count=1
```

## Follow-up work

- Add a cross-repo e2e test with `timeout_commit` reduced and
  `delay > 0`.
- Replace the duplicated SDK-side parser with an imported shared type once the
  SDK depends on a CometBFT version containing `types/delayed_precommit_tx.go`.
- Consider a native block field in a future hard-fork if system tx overhead or
  application coupling becomes undesirable.
