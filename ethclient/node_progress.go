// Copyright 2026 The go-ethereum Authors
// This file is part of the go-ethereum library.
//
// The go-ethereum library is free software: you can redistribute it and/or modify
// it under the terms of the GNU Lesser General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// The go-ethereum library is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
// GNU Lesser General Public License for more details.
//
// You should have received a copy of the GNU Lesser General Public License
// along with the go-ethereum library. If not, see <http://www.gnu.org/licenses/>.

package ethclient

import (
	"context"
	"errors"
	"time"
)

// NodeProgressReader is the read-only subset of Client required for observation.
type NodeProgressReader interface {
	BlockNumber(context.Context) (uint64, error)
	PeerCount(context.Context) (uint64, error)
}

// NodeProgressPolicy bounds observations and RPC calls. Unchanged heads double
// the sampling interval, up to MaxInterval. Progress resets it to MinInterval.
type NodeProgressPolicy struct {
	MaxSamples, UnchangedLimit           int
	MinInterval, MaxInterval, RPCTimeout time.Duration
}

// NodeProgress reports observations, not a consensus or synchronization verdict.
// A head regression can be a reorg; zero peers or unchanged height alone does
// not establish node failure. Head and peer count are non-atomic observations.
type NodeProgress struct {
	Head, Peers uint64
	Samples     int
	State       string
}

// ObserveNodeProgress runs a finite, adaptive observation loop using existing
// read-only RPC methods. It never changes node configuration or submits a tx.
// The reader must honor cancellation. Errors invalidate the current sample;
// the returned report may contain the last completed observation.
func ObserveNodeProgress(ctx context.Context, reader NodeProgressReader, p NodeProgressPolicy) (NodeProgress, error) {
	return observeNodeProgress(ctx, reader, p, waitNodeProgress)
}

func observeNodeProgress(ctx context.Context, reader NodeProgressReader, p NodeProgressPolicy, wait func(context.Context, time.Duration) error) (NodeProgress, error) {
	var report NodeProgress
	if reader == nil || p.MaxSamples < 2 || p.MaxSamples > 64 || p.UnchangedLimit < 1 || p.UnchangedLimit >= p.MaxSamples || p.MinInterval <= 0 || p.MaxInterval < p.MinInterval || p.MaxInterval > time.Minute || p.RPCTimeout <= 0 || p.RPCTimeout > time.Minute {
		return report, errors.New("invalid node progress policy")
	}
	delay := p.MinInterval
	unchanged := 0
	progressed := false
	for i := 0; i < p.MaxSamples; i++ {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		sampleCtx, cancel := context.WithTimeout(ctx, p.RPCTimeout)
		head, err := reader.BlockNumber(sampleCtx)
		var peers uint64
		if err == nil {
			peers, err = reader.PeerCount(sampleCtx)
		}
		if err == nil {
			err = sampleCtx.Err()
		}
		cancel()
		if err != nil {
			return report, err
		}
		previous := report.Head
		report = NodeProgress{Head: head, Peers: peers, Samples: i + 1, State: "observing"}
		if i > 0 {
			switch {
			case head < previous:
				report.State = "head_regressed"
				return report, nil
			case head > previous:
				unchanged = 0
				progressed = true
				delay = p.MinInterval
			default:
				unchanged++
				if unchanged >= p.UnchangedLimit {
					report.State = "unchanged_head"
					return report, nil
				}
				delay = min(delay*2, p.MaxInterval)
			}
		}
		if i+1 < p.MaxSamples {
			if err := wait(ctx, delay); err != nil {
				return report, err
			}
		}
	}
	report.State = "sample_budget_exhausted"
	if progressed {
		report.State = "observed_progress"
	}
	return report, nil
}

func waitNodeProgress(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return ctx.Err()
	}
}
