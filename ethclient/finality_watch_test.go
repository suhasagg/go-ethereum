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
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/rpc"
)

type finalityFixture struct {
	receipt *types.Receipt
	err     error
	headers []*types.Header
	numbers []int64
}

func (f *finalityFixture) TransactionReceipt(context.Context, common.Hash) (*types.Receipt, error) {
	return f.receipt, f.err
}

func (f *finalityFixture) HeaderByNumber(_ context.Context, n *big.Int) (*types.Header, error) {
	f.numbers = append(f.numbers, n.Int64())
	if len(f.headers) == 0 {
		return nil, errors.New("unexpected header request")
	}
	h := f.headers[0]
	f.headers = f.headers[1:]
	return h, nil
}

func TestObserveTransactionFinality(t *testing.T) {
	txHash := common.Hash{1}
	canonical := &types.Header{Number: big.NewInt(10)}
	other := &types.Header{Number: big.NewInt(10), Extra: []byte{1}}
	finalized := &types.Header{Number: big.NewInt(12)}
	advanced := &types.Header{Number: big.NewInt(13)}
	behind := &types.Header{Number: big.NewInt(9)}
	success := &types.Receipt{TxHash: txHash, BlockHash: canonical.Hash(), BlockNumber: big.NewInt(10), Status: types.ReceiptStatusSuccessful}
	failed := *success
	failed.Status = types.ReceiptStatusFailed
	wrong := *success
	wrong.TxHash = common.Hash{2}
	historical := *success
	historical.PostState = []byte{1}
	for _, tc := range []struct {
		name    string
		receipt *types.Receipt
		err     error
		headers []*types.Header
		want    FinalityState
		fail    bool
	}{
		{"not found", nil, ethereum.NotFound, nil, FinalityUnobserved, false},
		{"rpc error", nil, errors.New("rpc"), nil, FinalityUnobserved, true},
		{"wrong tx", &wrong, nil, nil, FinalityUnobserved, true},
		{"historical receipt", &historical, nil, nil, FinalityUnobserved, true},
		{"nil header", success, nil, []*types.Header{nil}, FinalityUnobserved, true},
		{"wrong canonical height", success, nil, []*types.Header{finalized, behind}, FinalityUnobserved, true},
		{"awaiting finality", success, nil, []*types.Header{behind, canonical}, FinalityAwaiting, false},
		{"noncanonical", success, nil, []*types.Header{finalized, other}, FinalityNoncanonical, false},
		{"moving finalized head", success, nil, []*types.Header{finalized, canonical, advanced}, FinalityAwaiting, false},
		{"same height conflict", success, nil, []*types.Header{other, canonical, other}, FinalityNoncanonical, false},
		{"finalized success", success, nil, []*types.Header{finalized, canonical, finalized}, FinalitySucceeded, false},
		{"finalized failure", &failed, nil, []*types.Header{finalized, canonical, finalized}, FinalityReverted, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &finalityFixture{receipt: tc.receipt, err: tc.err, headers: tc.headers}
			got, err := observeTransactionFinality(context.Background(), f, txHash)
			if got != tc.want || (err != nil) != tc.fail {
				t.Fatalf("got %s, %v; want %s, error=%v", got, err, tc.want, tc.fail)
			}
			if len(f.headers) != 0 {
				t.Fatalf("unused header fixtures: %d", len(f.headers))
			}
			for i, n := range f.numbers {
				want := int64(rpc.FinalizedBlockNumber)
				if i == 1 {
					want = 10
				}
				if n != want {
					t.Fatalf("header query %d: got %d want %d", i, n, want)
				}
			}
		})
	}
}
