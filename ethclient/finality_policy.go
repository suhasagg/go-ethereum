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

// FinalityState describes an observation from a trusted RPC endpoint.
type FinalityState string

const (
	FinalityUnobserved   FinalityState = "unobserved"
	FinalityAwaiting     FinalityState = "awaiting_finality"
	FinalityNoncanonical FinalityState = "noncanonical_receipt"
	FinalitySucceeded    FinalityState = "finalized_success"
	FinalityReverted     FinalityState = "finalized_failure"
)

// FinalityWatchPolicy bounds the observation loop, not transaction execution.
type FinalityWatchPolicy struct {
	MaxChecks                              int
	MinInterval, MaxInterval, CheckTimeout time.Duration
}

// FinalityWatchResult records the last completed observation and check count.
// A nonterminal state is unresolved, never permission to submit a replacement.
type FinalityWatchResult struct {
	State  FinalityState
	Checks int
}

func watchFinality(ctx context.Context, p FinalityWatchPolicy, observe func(context.Context) (FinalityState, error), wait func(context.Context, time.Duration) error) (FinalityWatchResult, error) {
	result := FinalityWatchResult{State: FinalityUnobserved}
	if p.MaxChecks < 1 || p.MaxChecks > 64 || p.MinInterval <= 0 || p.MaxInterval < p.MinInterval || p.MaxInterval > time.Minute || p.CheckTimeout <= 0 || p.CheckTimeout > time.Minute || observe == nil || wait == nil {
		return result, errors.New("invalid finality watch policy")
	}
	if _, ok := ctx.Deadline(); !ok {
		return result, errors.New("finality watch requires a deadline")
	}
	delay := p.MinInterval
	for i := 0; i < p.MaxChecks; i++ {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		checkCtx, cancel := context.WithTimeout(ctx, p.CheckTimeout)
		result.Checks++
		state, err := observe(checkCtx)
		if err == nil {
			err = checkCtx.Err()
		}
		cancel()
		if err != nil {
			return result, err
		}
		switch state {
		case FinalitySucceeded, FinalityReverted:
			result.State = state
			return result, nil
		case FinalityUnobserved, FinalityAwaiting, FinalityNoncanonical:
		default:
			return result, errors.New("invalid finality observation")
		}
		if i > 0 {
			if state == result.State {
				delay = min(delay*2, p.MaxInterval)
			} else {
				delay = p.MinInterval
			}
		}
		result.State = state
		if i+1 < p.MaxChecks {
			if err := wait(ctx, delay); err != nil {
				return result, err
			}
		}
	}
	return result, nil
}

func waitFinality(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ctx.Err()
	}
}
