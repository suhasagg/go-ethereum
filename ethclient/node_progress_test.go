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

type progressReader struct {
	heads []uint64
	calls int
	err   error
}

func (r *progressReader) BlockNumber(context.Context) (uint64, error) {
	if r.err != nil {
		return 0, r.err
	}
	h := r.heads[r.calls]
	r.calls++
	return h, nil
}
func (*progressReader) PeerCount(context.Context) (uint64, error) { return 3, nil }

func TestObserveNodeProgress(t *testing.T) {
	p := NodeProgressPolicy{MaxSamples: 5, UnchangedLimit: 3, MinInterval: time.Second, MaxInterval: 2 * time.Second, RPCTimeout: time.Second}
	for _, tc := range []struct {
		name   string
		heads  []uint64
		state  string
		delays []time.Duration
	}{
		{"adaptive", []uint64{1, 1, 2, 2, 3}, "observed_progress", []time.Duration{time.Second, 2 * time.Second, time.Second, 2 * time.Second}},
		{"unchanged", []uint64{1, 1, 1, 1}, "unchanged_head", []time.Duration{time.Second, 2 * time.Second, 2 * time.Second}},
		{"regression", []uint64{3, 2}, "head_regressed", []time.Duration{time.Second}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &progressReader{heads: tc.heads}
			var delays []time.Duration
			got, err := observeNodeProgress(context.Background(), r, p, func(_ context.Context, d time.Duration) error { delays = append(delays, d); return nil })
			if err != nil || got.State != tc.state || got.Samples != len(tc.heads) || got.Peers != 3 || !reflect.DeepEqual(delays, tc.delays) {
				t.Fatalf("got %+v %v delays %v", got, err, delays)
			}
		})
	}
	t.Run("rpc error", func(t *testing.T) {
		failure := errors.New("rpc")
		got, err := ObserveNodeProgress(context.Background(), &progressReader{err: failure}, p)
		if !errors.Is(err, failure) || got.Samples != 0 {
			t.Fatalf("got %+v %v", got, err)
		}
	})
	t.Run("cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		r := &progressReader{}
		_, err := ObserveNodeProgress(ctx, r, p)
		if !errors.Is(err, context.Canceled) || r.calls != 0 {
			t.Fatal(err, r.calls)
		}
	})
	t.Run("invalid policy", func(t *testing.T) {
		_, err := ObserveNodeProgress(context.Background(), &progressReader{}, NodeProgressPolicy{})
		if err == nil {
			t.Fatal("expected error")
		}
	})
}
