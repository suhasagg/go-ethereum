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

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/rpc"
)

// CallContractAtCanonicalHash executes a read-only contract call at blockHash,
// requiring the RPC node to consider the block canonical. Unlike
// CallContractAtHash, this rejects a known noncanonical block when the server
// supports EIP-1898. It does not guarantee that the block remains canonical
// after the call returns. The server's errors are returned unchanged.
func (ec *Client) CallContractAtCanonicalHash(ctx context.Context, msg ethereum.CallMsg, blockHash common.Hash) ([]byte, error) {
	var result hexutil.Bytes
	err := ec.c.CallContext(ctx, &result, "eth_call", toCallArg(msg), rpc.BlockNumberOrHashWithHash(blockHash, true))
	if err != nil {
		return nil, err
	}
	return result, nil
}
