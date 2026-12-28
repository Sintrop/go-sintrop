// Copyright 2026 The go-sintrop Authors
// This file is part of the go-sintrop library.
//
// The go-sintrop library is free software: you can redistribute it and/or modify
// it under the terms of the GNU Lesser General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// The go-sintrop library is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
// GNU Lesser General Public License for more details.
//
// You should have received a copy of the GNU Lesser General Public License
// along with the go-sintrop library. If not, see <http://www.gnu.org/licenses/>.

// Package gasdistributortest deploys the SinGasDistributor contract into a state for tests of
// the free claim rules in the transaction pool and the miner.
package gasdistributortest

import (
	"crypto/ecdsa"
	_ "embed"
	"fmt"
	"math/big"
	"strings"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core"
	"github.com/ethereum/go-ethereum/core/state"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/core/vm"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/params/types/ctypes"
	"github.com/holiman/uint256"
)

// creationCode is the creation bytecode of SinGasDistributor.sol (solc 0.8.27,
// optimizer 200 runs, EVM version paris), from sintrop-core.
//
//go:embed singasdistributor.bin
var creationCode string

var (
	// ClaimData is the call data of claim().
	ClaimData = []byte{0x4e, 0x71, 0xd9, 0x2d}

	donateData = []byte{0xed, 0x88, 0xc6, 0x8e}

	// deployer is the account that deploys the distributor in tests.
	deployer = common.HexToAddress("0x5157000000000000000000000000000000000001")
)

// Rules are the constructor arguments of SinGasDistributor.
type Rules struct {
	DripAmount         *big.Int
	WindowBlocks       uint64
	MaxClaimsPerWindow uint64
}

// MainnetRules are the rules the distributor is deployed with on the Sintrop
// network: 0.1 SIN per claim, 500 claims per window of 6,646 blocks.
var MainnetRules = Rules{
	DripAmount:         new(big.Int).Div(big.NewInt(1e18), big.NewInt(10)),
	WindowBlocks:       6_646,
	MaxClaimsPerWindow: 500,
}

// BlockContext returns a block context for the given block number.
func BlockContext(number uint64) vm.BlockContext {
	return vm.BlockContext{
		CanTransfer: core.CanTransfer,
		Transfer:    core.Transfer,
		GetHash:     func(uint64) common.Hash { return common.Hash{} },
		GasLimit:    30_000_000,
		BlockNumber: new(big.Int).SetUint64(number),
		Difficulty:  big.NewInt(1),
		BaseFee:     new(big.Int),
		BlobBaseFee: new(big.Int),
	}
}

// Deploy deploys SinGasDistributor with the given rules at the given block and funds it
// with funding wei, returning its address.
func Deploy(st *state.StateDB, config ctypes.ChainConfigurator, number uint64, rules Rules, funding *big.Int) (common.Address, error) {
	code := common.FromHex(strings.TrimSpace(creationCode))
	if len(code) == 0 {
		return common.Address{}, fmt.Errorf("empty SinGasDistributor bytecode")
	}
	args := make([]byte, 0, 96)
	args = append(args, common.BigToHash(rules.DripAmount).Bytes()...)
	args = append(args, common.BigToHash(new(big.Int).SetUint64(rules.WindowBlocks)).Bytes()...)
	args = append(args, common.BigToHash(new(big.Int).SetUint64(rules.MaxClaimsPerWindow)).Bytes()...)

	evm := vm.NewEVM(BlockContext(number), vm.TxContext{Origin: deployer, GasPrice: new(big.Int)}, st, config, vm.Config{NoBaseFee: true})
	_, addr, _, err := evm.Create(vm.AccountRef(deployer), append(code, args...), 5_000_000, new(uint256.Int))
	if err != nil {
		return common.Address{}, fmt.Errorf("deploy SinGasDistributor: %w", err)
	}
	if funding != nil && funding.Sign() > 0 {
		value := uint256.MustFromBig(funding)
		st.AddBalance(deployer, value)
		if _, _, err := evm.Call(vm.AccountRef(deployer), addr, donateData, 200_000, value); err != nil {
			return common.Address{}, fmt.Errorf("fund SinGasDistributor: %w", err)
		}
	}
	st.Finalise(true)
	return addr, nil
}

// ClaimTx returns a signed free claim from key on the given chain.
func ClaimTx(key *ecdsa.PrivateKey, chainID *big.Int, distributor common.Address, gas uint64) *types.Transaction {
	tx := types.NewTransaction(0, distributor, new(big.Int), gas, new(big.Int), ClaimData)
	signed, err := types.SignTx(tx, types.NewEIP155Signer(chainID), key)
	if err != nil {
		panic(err)
	}
	return signed
}

// Claim applies a free claim from key at the given block and returns the gas it
// used and whether it succeeded.
func Claim(st *state.StateDB, config ctypes.ChainConfigurator, number uint64, key *ecdsa.PrivateKey, distributor common.Address) (uint64, bool, error) {
	tx := ClaimTx(key, config.GetChainID(), distributor, 200_000)
	msg, err := core.TransactionToMessage(tx, types.NewEIP155Signer(config.GetChainID()), nil)
	if err != nil {
		return 0, false, err
	}
	evm := vm.NewEVM(BlockContext(number), core.NewEVMTxContext(msg), st, config, vm.Config{})
	result, err := core.ApplyMessage(evm, msg, new(core.GasPool).AddGas(30_000_000))
	if err != nil {
		return 0, false, err
	}
	st.Finalise(true)
	return result.UsedGas, !result.Failed(), nil
}

// NewKey returns a new key and its address.
func NewKey() (*ecdsa.PrivateKey, common.Address) {
	key, err := crypto.GenerateKey()
	if err != nil {
		panic(err)
	}
	return key, crypto.PubkeyToAddress(key.PublicKey)
}
