# Copyright 2026 The go-ethereum Authors
# SPDX-License-Identifier: LGPL-3.0-or-later
import tempfile
import unittest
from pathlib import Path

from export import State, graph_rows, run, verify_next


def block(height, parent, hash_, txs=None):
    return {"number": hex(height), "hash": hash_, "parentHash": parent,
            "transactions": txs or []}


class Sink:
    def __init__(self):
        self.writes = []
        self.fail = False

    def write(self, state, b, traces):
        self.writes.append(b["hash"])
        if self.fail:
            raise RuntimeError("sink unavailable")


class ExportTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.path = Path(self.tmp.name) / "state.sqlite"
        self.state = State(self.path)
        self.addCleanup(self.tmp.cleanup)
        self.addCleanup(lambda: self.state.db.close())
        self.blocks = {0: block(0, "", "g"), 1: block(1, "g", "a"),
                       2: block(2, "a", "b")}
        self.finalized = 2
        self.sink = Sink()

    def rpc(self, method, params):
        if method == "eth_chainId":
            return "0x1"
        if method == "eth_getBlockByNumber":
            n = self.finalized if params[0] == "finalized" else int(params[0], 16)
            return self.blocks.get(n)
        raise AssertionError(method)

    def run_export(self, limit=1):
        run(self.rpc, self.sink, self.state, 1, limit, ["sink"])

    def test_finalized_limit_and_resume(self):
        self.run_export()
        self.assertEqual(self.state.get("checkpoint"), [1, "a"])
        self.run_export()
        self.run_export()
        self.assertEqual(self.sink.writes, ["a", "b"])

    def test_sink_failure_does_not_advance_checkpoint(self):
        self.sink.fail = True
        with self.assertRaises(RuntimeError):
            self.run_export()
        self.assertIsNone(self.state.get("checkpoint"))
        self.sink.fail = False
        self.run_export()
        self.assertEqual(self.state.get("checkpoint"), [1, "a"])

    def test_changed_checkpoint_stops(self):
        self.run_export()
        self.blocks[1]["hash"] = "replacement"
        with self.assertRaisesRegex(RuntimeError, "checkpoint"):
            self.run_export()
        self.assertEqual(self.sink.writes, ["a"])

    def test_parent_mismatch_stops(self):
        self.blocks[1]["parentHash"] = "wrong"
        with self.assertRaisesRegex(RuntimeError, "continuity"):
            self.run_export()
        self.assertEqual(self.sink.writes, [])

    def test_finality_regression_stops(self):
        self.run_export()
        self.finalized = 0
        with self.assertRaisesRegex(RuntimeError, "finalized"):
            self.run_export()

    def test_binding_mismatch_stops(self):
        self.run_export()
        with self.assertRaisesRegex(RuntimeError, "different"):
            run(self.rpc, self.sink, self.state, 1, 1, ["another"])

    def test_identity_replay(self):
        ids = self.state.allocate(["a", "b"])
        self.state.db.close()
        self.state = State(self.path)
        again = self.state.allocate(["b", "a", "c"])
        self.assertEqual(ids, {k: again[k] for k in ids})
        self.assertNotIn(again["c"], ids.values())

    def test_nested_calls_and_contract_creation(self):
        tx = {"hash": "t", "from": "0xAA", "to": None}
        b = block(1, "g", "a", [tx])
        trace = [{"txHash": "t", "result": {"type": "CREATE", "from": "0xAA",
                  "to": "0xBB", "calls": [{"type": "CALL", "from": "0xBB",
                                            "to": "0xCC", "error": "reverted"}]}}]
        bk, nodes, edges = graph_rows(b, trace)
        self.assertEqual(bk, "block:a")
        self.assertEqual(sum(v[0] == "CallAttempt" for v in nodes.values()), 2)
        self.assertIn(("block:a:tx:t:call:0", "block:a:tx:t:call:0.0", "CONTAINS"), edges)
        self.assertIn("reverted", nodes["block:a:tx:t:call:0.0"][1])
        self.assertIn("address:0xaa", nodes)

    def test_trace_identity_mismatch(self):
        b = block(1, "g", "a", [{"hash": "t", "from": "x", "to": "y"}])
        with self.assertRaisesRegex(ValueError, "identity"):
            graph_rows(b, [{"txHash": "wrong", "result": {}}])

    def test_verify_height(self):
        with self.assertRaises(RuntimeError):
            verify_next(self.blocks[1], 2, "g")


if __name__ == "__main__":
    unittest.main()
