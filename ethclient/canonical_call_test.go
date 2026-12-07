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
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/rpc"
)

type canonicalCallTestAPI struct {
	hash common.Hash
}

func (api *canonicalCallTestAPI) Call(_ context.Context, _ map[string]interface{}, block rpc.BlockNumberOrHash) (hexutil.Bytes, error) {
	if block.BlockHash == nil || *block.BlockHash != api.hash {
		return nil, errors.New("unknown block")
	}
	if block.RequireCanonical {
		return nil, errors.New("block is not canonical")
	}
	return hexutil.Bytes{0x12, 0x34}, nil
}

func TestCallContractAtCanonicalHash(t *testing.T) {
	hash := common.HexToHash("0x1234")
	server := rpc.NewServer()
	defer server.Stop()
	if err := server.RegisterName("eth", &canonicalCallTestAPI{hash: hash}); err != nil {
		t.Fatal(err)
	}
	client := NewClient(rpc.DialInProc(server))
	defer client.Close()

	msg := ethereum.CallMsg{}
	result, err := client.CallContractAtHash(context.Background(), msg, hash)
	if err != nil || !bytes.Equal(result, []byte{0x12, 0x34}) {
		t.Fatalf("ordinary hash call returned %x, %v", result, err)
	}
	result, err = client.CallContractAtCanonicalHash(context.Background(), msg, hash)
	if err == nil || err.Error() != "block is not canonical" || result != nil {
		t.Fatalf("canonical hash call returned %x, %v", result, err)
	}
}
