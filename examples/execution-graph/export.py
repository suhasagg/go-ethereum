# Copyright 2026 The go-ethereum Authors
# SPDX-License-Identifier: LGPL-3.0-or-later
"""Experimental external finalized execution graph exporter (Python 3.10+, POSIX)."""
import argparse
import fcntl
import json
import os
import sqlite3
import urllib.request
from pathlib import Path

MAX_RESPONSE = 64 * 1024 * 1024
BATCH = 256


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


def post(url, payload, headers=None):
    if not url.startswith(("http://", "https://")):
        raise ValueError("HTTP(S) URL required")
    req = urllib.request.Request(
        url, json.dumps(payload).encode(),
        {"Content-Type": "application/json", **(headers or {})}, method="POST")
    with urllib.request.build_opener(NoRedirect()).open(req, timeout=30) as response:
        raw = response.read(MAX_RESPONSE + 1)
    if len(raw) > MAX_RESPONSE:
        raise ValueError("response too large")
    result = json.loads(raw)
    if not isinstance(result, dict) or result.get("error"):
        raise RuntimeError("remote request failed")
    return result


def rpc(url, method, params):
    result = post(url, {"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
    if result.get("id") != 1 or "result" not in result:
        raise RuntimeError("invalid RPC response")
    return result["result"]


def block_at(call, number, full=False):
    block = call("eth_getBlockByNumber", [number, full])
    if not block or (number != "finalized" and int(block["number"], 16) != int(number, 16)):
        raise RuntimeError("block missing or wrong height")
    return block


def verify_next(block, height, parent):
    if int(block["number"], 16) != height or block["parentHash"] != parent:
        raise RuntimeError("canonical continuity lost; stop and investigate")


def graph_rows(block, traces=None):
    """Return key-indexed nodes and typed edges; call frames are attempts, not transfers."""
    bh = block["hash"]
    bk = "block:" + bh
    nodes = {bk: ("Block", bh)}
    edges = set()

    def add(key, kind, value):
        nodes[key] = (kind, value)
        return key

    def addr(value):
        return add("address:" + value.lower(), "Address", value.lower())

    transactions = block["transactions"]
    if traces is not None and len(traces) != len(transactions):
        raise ValueError("trace count mismatch")
    for i, tx in enumerate(transactions):
        th = tx["hash"]
        tk = add(bk + ":tx:" + th, "Transaction", th)
        edges.add((bk, tk, "CONTAINS"))
        edges.add((tk, addr(tx["from"]), "SENDER"))
        if tx["to"] is not None:
            edges.add((tk, addr(tx["to"]), "RECIPIENT"))
        if traces is None:
            continue
        trace = traces[i]
        if trace.get("txHash") != th or not isinstance(trace.get("result"), dict):
            raise ValueError("trace identity mismatch")
        stack = [(trace["result"], tk, "0")]
        while stack:
            frame, parent, path = stack.pop()
            fk = add(tk + ":call:" + path, "CallAttempt",
                     json.dumps({"type": frame.get("type", ""), "error": frame.get("error", ""),
                                 "value": frame.get("value", "0x0")}, sort_keys=True))
            edges.add((parent, fk, "CONTAINS"))
            for field, rel in (("from", "SENDER"), ("to", "RECIPIENT")):
                if frame.get(field):
                    edges.add((fk, addr(frame[field]), rel))
            for j, child in reversed(list(enumerate(frame.get("calls", [])))):
                stack.append((child, fk, path + "." + str(j)))
    return bk, nodes, sorted(edges)


class State:
    """Durable identity allocation and checkpoint; one writer per dedicated graph."""
    def __init__(self, path):
        self.db = sqlite3.connect(path)
        self.db.execute("PRAGMA synchronous=FULL")
        self.db.executescript("""
            CREATE TABLE IF NOT EXISTS ids (id INTEGER PRIMARY KEY, key TEXT UNIQUE NOT NULL);
            CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
        """)

    def get(self, key):
        row = self.db.execute("SELECT value FROM meta WHERE key=?", (key,)).fetchone()
        return json.loads(row[0]) if row else None

    def put(self, key, value):
        with self.db:
            self.db.execute("INSERT OR REPLACE INTO meta VALUES (?, ?)", (key, json.dumps(value)))

    def allocate(self, keys):
        with self.db:
            self.db.executemany("INSERT OR IGNORE INTO ids(key) VALUES (?)", [(k,) for k in keys])
            return {k: self.db.execute("SELECT id FROM ids WHERE key=?", (k,)).fetchone()[0]
                    for k in keys}


class Hydra:
    def __init__(self, url, namespace, cell, token):
        if not token:
            raise ValueError("HYDRADB_TOKEN required")
        self.url, self.cell = url, cell
        self.headers = {"Authorization": "Bearer " + token, "X-Graph-Namespace": namespace}

    def query(self, query, parameters):
        result = post(self.url, {"cell_id": self.cell, "query": query,
                                 "parameters": parameters}, self.headers)
        if not result.get("query_id") or result.get("next_cursor") is not None:
            raise RuntimeError("unexpected HydraDB response")
        return result

    def batch(self, query, rows):
        for i in range(0, len(rows), BATCH):
            self.query(query, {"rows": rows[i:i+BATCH]})

    def write(self, state, block, traces):
        bk, nodes, edges = graph_rows(block, traces)
        edgekeys = ["edge:" + json.dumps(e, separators=(",", ":")) for e in edges]
        ids = state.allocate(sorted(nodes) + edgekeys)
        # Hide an incomplete block from readers that follow the documented marker.
        self.batch("UNWIND $rows AS row MERGE (n {id: row.vertex}) "
                   "SET n:ExecutionEntity, n.complete = row.complete",
                   [{"vertex": ids[bk], "complete": False}])
        self.batch("UNWIND $rows AS row MERGE (n {id: row.vertex}) "
                   "SET n:ExecutionEntity, n.kind = row.kind, n.value = row.value",
                   [{"vertex": ids[k], "kind": v[0], "value": v[1]} for k, v in sorted(nodes.items())])
        for rel in ("CONTAINS", "SENDER", "RECIPIENT"):
            rows = [{"src": ids[s], "dst": ids[d], "edge": ids[k]}
                    for (s, d, typ), k in zip(edges, edgekeys) if typ == rel]
            self.batch("UNWIND $rows AS row MATCH (s:ExecutionEntity {id: row.src}), "
                       "(d:ExecutionEntity {id: row.dst}) "
                       "MERGE (s)-[r:" + rel + " {id: row.edge}]->(d) "
                       "SET r.relationship_id = row.edge", rows)
        self.query("MATCH (b {id: $id}) SET b.complete = true, b.height = $height, "
                   "b.parent_hash = $parent",
                   {"id": ids[bk], "height": int(block["number"], 16), "parent": block["parentHash"]})


def run(call, sink, state, start, limit, identity, trace=False):
    if start < 1 or not 1 <= limit <= 1000:
        raise ValueError("start must be >= 1 and limit in 1..1000")
    genesis = block_at(call, "0x0")["hash"]
    binding = [call("eth_chainId", []), genesis, start, identity, trace]
    previous = state.get("binding")
    if previous is not None and previous != binding:
        raise RuntimeError("state belongs to a different chain, sink, start or trace mode")
    if previous is None:
        state.put("binding", binding)
    cp = state.get("checkpoint")
    if cp is None:
        cp = [start - 1, block_at(call, hex(start - 1))["hash"]]
    height, parent = cp
    tip = block_at(call, "finalized")
    end = int(tip["number"], 16)
    if end < height or block_at(call, hex(height))["hash"] != parent:
        raise RuntimeError("checkpoint no longer canonical or finalized")
    for n in range(height + 1, min(end, height + limit) + 1):
        block = block_at(call, hex(n), True)
        verify_next(block, n, parent)
        traces = call("debug_traceBlockByHash", [block["hash"], {
            "tracer": "callTracer", "timeout": "15s"}]) if trace else None
        # Recheck by number immediately before external writes; trusted RPC required.
        if block_at(call, hex(n))["hash"] != block["hash"]:
            raise RuntimeError("block changed during observation")
        sink.write(state, block, traces)
        parent = block["hash"]
        state.put("checkpoint", [n, parent])


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--rpc", required=True)
    p.add_argument("--hydra-query-url", required=True)
    p.add_argument("--namespace", required=True)
    p.add_argument("--cell", required=True)
    p.add_argument("--state", required=True)
    p.add_argument("--start", type=int, required=True)
    p.add_argument("--limit", type=int, default=16)
    p.add_argument("--trace", action="store_true")
    args = p.parse_args()
    path = Path(args.state)
    # Same state path must be used by all invocations. No concurrent remote writers.
    with open(str(path.resolve()) + ".lock", "a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        state = State(path)
        try:
            sink = Hydra(args.hydra_query_url, args.namespace, args.cell,
                         os.environ.get("HYDRADB_TOKEN", ""))
            run(lambda m, ps: rpc(args.rpc, m, ps), sink, state, args.start, args.limit,
                [args.hydra_query_url, args.namespace, args.cell], args.trace)
        finally:
            state.db.close()


if __name__ == "__main__":
    main()
