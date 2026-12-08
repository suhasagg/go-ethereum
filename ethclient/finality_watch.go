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

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/rpc"
)

type finalityReader interface {
	TransactionReceipt(context.Context, common.Hash) (*types.Receipt, error)
	HeaderByNumber(context.Context, *big.Int) (*types.Header, error)
}

// WatchTransactionFinality observes an original transaction using a trusted,
// chain-specific RPC endpoint supporting the finalized block tag. The caller
// must provide a deadline. Nonterminal results, even with a nil error, do not
// authorize retries. This method performs no signing or broadcasting and does
// not independently verify receipt inclusion or consensus finality.
func (ec *Client) WatchTransactionFinality(ctx context.Context, hash common.Hash, p FinalityWatchPolicy) (FinalityWatchResult, error) {
	if hash == (common.Hash{}) {
		return FinalityWatchResult{State: FinalityUnobserved}, errors.New("empty transaction hash")
	}
	return watchFinality(ctx, p, func(ctx context.Context) (FinalityState, error) {
		return observeTransactionFinality(ctx, ec, hash)
	}, waitFinality)
}

func observeTransactionFinality(ctx context.Context, c finalityReader, hash common.Hash) (FinalityState, error) {
	receipt, err := c.TransactionReceipt(ctx, hash)
	if errors.Is(err, ethereum.NotFound) {
		return FinalityUnobserved, nil
	}
	if err != nil {
		return FinalityUnobserved, err
	}
	if receipt == nil || receipt.TxHash != hash || receipt.BlockHash == (common.Hash{}) || receipt.BlockNumber == nil || receipt.BlockNumber.Sign() <= 0 || !receipt.BlockNumber.IsUint64() {
		return FinalityUnobserved, errors.New("invalid transaction receipt identity")
	}
	if len(receipt.PostState) != 0 || (receipt.Status != types.ReceiptStatusSuccessful && receipt.Status != types.ReceiptStatusFailed) {
		return FinalityUnobserved, errors.New("receipt has no supported execution status")
	}
	finalized := big.NewInt(int64(rpc.FinalizedBlockNumber))
	before, err := c.HeaderByNumber(ctx, finalized)
	if err != nil {
		return FinalityUnobserved, err
	}
	if !validFinalityHeader(before) {
		return FinalityUnobserved, errors.New("invalid finalized header")
	}
	canonical, err := c.HeaderByNumber(ctx, new(big.Int).Set(receipt.BlockNumber))
	if err != nil {
		return FinalityUnobserved, err
	}
	if !validFinalityHeader(canonical) || canonical.Number.Cmp(receipt.BlockNumber) != 0 {
		return FinalityUnobserved, errors.New("invalid canonical header")
	}
	if canonical.Hash() != receipt.BlockHash {
		return FinalityNoncanonical, nil
	}
	if before.Number.Cmp(receipt.BlockNumber) < 0 {
		return FinalityAwaiting, nil
	}
	after, err := c.HeaderByNumber(ctx, big.NewInt(int64(rpc.FinalizedBlockNumber)))
	if err != nil {
		return FinalityUnobserved, err
	}
	if !validFinalityHeader(after) {
		return FinalityUnobserved, errors.New("invalid finalized header")
	}
	if before.Hash() != after.Hash() {
		return FinalityAwaiting, nil
	}
	if after.Number.Cmp(receipt.BlockNumber) == 0 && after.Hash() != receipt.BlockHash {
		return FinalityNoncanonical, nil
	}
	if receipt.Status == types.ReceiptStatusFailed {
		return FinalityReverted, nil
	}
	return FinalitySucceeded, nil
}

func validFinalityHeader(h *types.Header) bool {
	return h != nil && h.Number != nil && h.Number.Sign() >= 0 && h.Number.IsUint64()
}
