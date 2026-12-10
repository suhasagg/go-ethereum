# External Ethereum execution graph exporter (experimental)

This standalone Python 3.10+ POSIX example demonstrates how to project Ethereum
execution relationships into an external graph database without changing Geth's
consensus, RPC schemas, storage engine, or tracing hooks. It uses documented
JSON-RPC and HydraDB's documented HTTP/OpenCypher subset. It is not bundled with
the Geth binary or supported as part of the node.

## Design

```mermaid
flowchart LR
    A[Geth finalized block RPC] --> B[External bounded batch exporter]
    T[Optional callTracer RPC] --> B
    B --> S[SQLite identity map and checkpoint]
    B --> H[HydraDB HTTP query API]
    H --> Q[Read-only graph analytics and agents]
```

- Poll finalized height, verify saved block hash and parent continuity, read full
  transactions and optionally trace each block by hash. Recheck the block hash
  before writing. Refuse to proceed if the trusted RPC contradicts the saved
  checkpoint; do not silently roll it forward.
- Graph entities: block inclusion, transaction inclusion, address, call attempt.
  Edges: CONTAINS, SENDER and RECIPIENT. A transaction is scoped to the block
  hash. Call paths are scoped to the transaction inclusion. Call frames,
  including failed frames, are evidence of attempted execution, not proof of a
  successful value transfer; ancestor rollback can invalidate nested effects.
  No receipts, decoded token transfers, balance or storage diffs are exported.
- SQLite assigns stable positive numeric vertex/relationship ids because
  HydraDB uses numeric ids. The identity map commits before remote writes.
  All remote entity and relationship writes use MERGE, and the local checkpoint
  advances only after the remote completion marker succeeds.
- Each block starts with complete=false. Consumers must begin from a completed
  block and traverse only its own transaction/call descendants. Remote writes
  are multiple requests, not a cross-request transaction. A crash can leave
  partial data; replay from the same state database converges under the stated
  assumptions. Address nodes may be shared across blocks.
- One writer and one dedicated empty graph/cell per state database. Preserve
  the database and graph together, back up both and do not reset one alone.
  The POSIX file lock protects a single local state path, not distributed
  writers. No automatic remote deletion or reorg rollback is attempted.
- Limits: at most 1,000 blocks per invocation (default 16), 256 rows per graph
  request, a 64 MiB response cap and 30s HTTP socket timeout. These are not
  global memory, wall-clock or retry guarantees. The operator schedules
  subsequent invocations and controls RPC resource usage.

## Run locally

Run a dedicated HydraDB graph/cell using its documented Docker recipe:
https://github.com/hydra-db/hydradb#run-with-docker .
Use a private authenticated Geth RPC endpoint supporting the finalized tag;
only enable debug on a private endpoint if opting into traces. Tracing is
expensive and requires historical state availability. Never expose debug RPC
publicly. Use HTTPS for remote endpoints and supply the token via environment
or a secret manager.

```sh
# HYDRADB_TOKEN must already be set; use a dedicated empty graph.
python3 export.py --rpc http://127.0.0.1:8545 \
  --hydra-query-url http://127.0.0.1:8443/v1/graphs/execution/query \
  --namespace default --cell cell-0 --state execution.sqlite \
  --start 20000000 --limit 16
# Add --trace for nested call attempts. Keep the same mode on restart.
```

Configure the actual graph id, namespace and cell to match your HydraDB
deployment. The example does not provision them. Pick a start height at or
before the finalized head. Re-run with the same state path, start, target and
trace mode. Do not use this against a pre-existing graph with unrelated ids.
The local SQLite file is required for safe replay; if it is lost, rebuild into
a new empty graph rather than reusing remote ids.

Example read query (bounded; execution entities are typed by kind):

```cypher
MATCH (b:ExecutionEntity)-[:CONTAINS]->(t:ExecutionEntity)
WHERE b.kind = 'Block' AND b.complete = true AND t.kind = 'Transaction'
RETURN b.value AS block_hash, t.value AS transaction_hash LIMIT 100
```

Future work: graph-neutral versioned live tracer event stream, durable
outbox/gap detection, provisional head rollback and finality promotion,
receipt/log decoding, batched historical backfill, authenticated read-only MCP
adapter, graph-based risk analysis and GraphRAG citations, operational metrics,
multiwriter coordination and throughput/latency measurements. No LLM is in the
execution loop, and no automated signing or transaction submission is included.

## Tests and limitations

```sh
cd examples/execution-graph
python3 -m unittest -v test_export
```

The tests use fake RPC and sink objects and real temporary SQLite databases.
They cover finality regression, checkpoint continuity and restart, failure
without checkpoint advance, trace identity, nested calls, contract creation
and id allocation. They do not exercise the real HydraDB parser/server or
Geth RPC implementation. Before adoption, validate the actual HTTP query
contract, failure/replay convergence against a dedicated HydraDB instance,
callTracer response variations, finality edge cases and resource limits with
a real Geth node. The example trusts the RPC provider and does not prove
Ethereum finality independently. The present prototype is finalized-only,
not a complete live-streaming or arbitrary-reorg recovery solution.

References:
- https://geth.ethereum.org/docs/developers/evm-tracing/live-tracing
- https://geth.ethereum.org/docs/developers/evm-tracing/built-in-tracers
- https://github.com/hydra-db/hydradb/blob/main/USING-HYDRADB.md
- https://github.com/hydra-db/hydradb/blob/main/cypher-compat.md
