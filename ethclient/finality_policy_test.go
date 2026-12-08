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
	"reflect"
	"testing"
	"time"
)

func TestWatchFinalityPolicy(t *testing.T) {
	p := FinalityWatchPolicy{MaxChecks: 5, MinInterval: time.Second, MaxInterval: 2 * time.Second, CheckTimeout: time.Second}
	for _, tc := range []struct {
		name   string
		states []FinalityState
		want   FinalityState
		delays []time.Duration
		fail   bool
	}{
		{"success", []FinalityState{FinalitySucceeded}, FinalitySucceeded, nil, false},
		{"revert", []FinalityState{FinalityReverted}, FinalityReverted, nil, false},
		{"adaptive", []FinalityState{FinalityUnobserved, FinalityUnobserved, FinalityAwaiting, FinalityAwaiting, FinalitySucceeded}, FinalitySucceeded, []time.Duration{time.Second, 2 * time.Second, time.Second, 2 * time.Second}, false},
		{"reorg", []FinalityState{FinalityAwaiting, FinalityNoncanonical, FinalityUnobserved, FinalityAwaiting, FinalitySucceeded}, FinalitySucceeded, []time.Duration{time.Second, time.Second, time.Second, time.Second}, false},
		{"exhausted", []FinalityState{FinalityUnobserved, FinalityUnobserved, FinalityUnobserved, FinalityUnobserved, FinalityUnobserved}, FinalityUnobserved, []time.Duration{time.Second, 2 * time.Second, 2 * time.Second, 2 * time.Second}, false},
		{"invalid observation", []FinalityState{"unknown"}, FinalityUnobserved, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			calls := 0
			var delays []time.Duration
			got, err := watchFinality(ctx, p, func(context.Context) (FinalityState, error) { s := tc.states[calls]; calls++; return s, nil }, func(_ context.Context, d time.Duration) error { delays = append(delays, d); return nil })
			if (err != nil) != tc.fail || got.State != tc.want || got.Checks != len(tc.states) || !reflect.DeepEqual(delays, tc.delays) {
				t.Fatalf("got %+v %v %v", got, err, delays)
			}
		})
	}
	t.Run("rpc error", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		failure := errors.New("rpc")
		got, err := watchFinality(ctx, p, func(context.Context) (FinalityState, error) { return FinalityUnobserved, failure }, waitFinality)
		if !errors.Is(err, failure) || got.Checks != 1 || got.State != FinalityUnobserved {
			t.Fatal(got, err)
		}
	})
	t.Run("cancelled observation", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		got, err := watchFinality(ctx, p, func(context.Context) (FinalityState, error) { cancel(); return FinalitySucceeded, nil }, waitFinality)
		if !errors.Is(err, context.Canceled) || got.State != FinalityUnobserved {
			t.Fatal(got, err)
		}
	})
	t.Run("cancelled wait", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		got, err := watchFinality(ctx, p, func(context.Context) (FinalityState, error) { return FinalityAwaiting, nil }, func(ctx context.Context, _ time.Duration) error { cancel(); return ctx.Err() })
		if !errors.Is(err, context.Canceled) || got.Checks != 1 || got.State != FinalityAwaiting {
			t.Fatal(got, err)
		}
	})
	t.Run("deadline required", func(t *testing.T) {
		_, err := watchFinality(context.Background(), p, func(context.Context) (FinalityState, error) { t.Fatal("unexpected call"); return "", nil }, waitFinality)
		if err == nil {
			t.Fatal("expected error")
		}
	})
	t.Run("invalid policy", func(t *testing.T) {
		_, err := watchFinality(context.Background(), FinalityWatchPolicy{}, nil, nil)
		if err == nil {
			t.Fatal("expected error")
		}
	})
}
