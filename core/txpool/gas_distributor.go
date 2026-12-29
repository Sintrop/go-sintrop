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

package txpool

import (
	"bytes"
	"errors"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core"
	"github.com/ethereum/go-ethereum/core/state"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/core/vm"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/params/types/ctypes"
)

// The Sintrop network has no base fee, so a legacy transaction with a gas price
// of zero is valid under the consensus rules; only node policy keeps it out of
// the pool and out of blocks. A new wallet has no SIN to pay for gas, so nodes
// make one exception to that policy: the first transaction of a wallet that has
// nothing, when it is a call to claim() on the SinGasDistributor contract and the
// contract says the claim would succeed. Everything else keeps the usual price
// rules.
const (
	// GasClaimMaxGas is the most gas a free claim may ask for.
	GasClaimMaxGas = 200_000

	// GasClaimCheckGas is the gas given to the read-only calls made on the
	// contract to decide whether a claim would succeed.
	GasClaimCheckGas = 50_000

	// GasClaimMaxPoolTxs is the most free claims the pool holds at once. The
	// contract allows 500 claims per window of about a day, so this leaves
	// room for a busy hour without letting free transactions crowd the pool.
	GasClaimMaxPoolTxs = 64

	// GasClaimMaxTxsPerBlock is the most free claims a miner puts in one block.
	// About 6,646 blocks a day give far more room than the 500 claims a window
	// allows, while keeping free transactions to a small share of each block.
	GasClaimMaxTxsPerBlock = 8
)

var (
	// claimSelector is the selector of claim().
	claimSelector = []byte{0x4e, 0x71, 0xd9, 0x2d}

	// checkClaimSelector is the selector of checkClaim(address).
	checkClaimSelector = []byte{0x04, 0x26, 0x21, 0x2c}

	// claimsLeftSelector is the selector of claimsLeftInWindow().
	claimsLeftSelector = []byte{0xa5, 0xd2, 0x14, 0x06}

	// claimedAtBlockSlot is the storage slot of the claimedAtBlock
	// mapping in SinGasDistributor (slot 0).
	claimedAtBlockSlot = common.Hash{}
)

var (
	// ErrGasClaimRefused is returned when a free claim would not succeed.
	ErrGasClaimRefused = errors.New("gas claim refused")

	// ErrGasClaimsFull is returned when the pool already holds as many free claims
	// as it allows, or as many as the distributor can still serve in its window.
	ErrGasClaimsFull = errors.New("gas claims pool is full")
)

// GasClaimRefusal mirrors the Refusal enum of SinGasDistributor.
type GasClaimRefusal uint8

const (
	RefusalNone GasClaimRefusal = iota
	RefusalNotAWallet
	RefusalAlreadyClaimed
	RefusalHasBalance
	RefusalWindowLimitReached
	RefusalDistributorEmpty
)

func (r GasClaimRefusal) String() string {
	switch r {
	case RefusalNone:
		return "none"
	case RefusalNotAWallet:
		return "not a wallet"
	case RefusalAlreadyClaimed:
		return "already claimed"
	case RefusalHasBalance:
		return "wallet has balance"
	case RefusalWindowLimitReached:
		return "window limit reached"
	case RefusalDistributorEmpty:
		return "distributor empty"
	default:
		return fmt.Sprintf("unknown refusal %d", uint8(r))
	}
}

// GasDistributor holds the address of the SinGasDistributor contract whose claim() is accepted
// with a gas price of zero. A nil *GasDistributor means the exception is off, and every
// method then treats all transactions as ordinary ones.
type GasDistributor struct {
	Address common.Address
}

// NewGasDistributor returns the gas distributor for the given address, or nil if addr is nil.
func NewGasDistributor(addr *common.Address) *GasDistributor {
	if addr == nil {
		return nil
	}
	return &GasDistributor{Address: *addr}
}

// Matches reports whether tx has the shape of a free claim, checking only the
// transaction itself: a replay-protected legacy transaction with gas price,
// value and nonce zero, calling claim() on the distributor with no more than
// GasClaimMaxGas gas.
func (d *GasDistributor) Matches(tx *types.Transaction) bool {
	if d == nil || tx == nil {
		return false
	}
	if tx.Type() != types.LegacyTxType || !tx.Protected() {
		return false
	}
	if tx.GasPrice().Sign() != 0 || tx.Value().Sign() != 0 || tx.Nonce() != 0 {
		return false
	}
	if tx.Gas() > GasClaimMaxGas {
		return false
	}
	if to := tx.To(); to == nil || *to != d.Address {
		return false
	}
	return bytes.Equal(tx.Data(), claimSelector)
}

// CheckState checks the parts of a free claim that only need the state: the
// sender is a wallet that never sent a transaction, holds no SIN and has not
// claimed yet, and the distributor contract exists.
func (d *GasDistributor) CheckState(st *state.StateDB, from common.Address) error {
	if st.GetNonce(from) != 0 {
		return fmt.Errorf("%w: sender has sent transactions before", ErrGasClaimRefused)
	}
	if st.GetBalance(from).Sign() != 0 {
		return fmt.Errorf("%w: sender has a balance", ErrGasClaimRefused)
	}
	if st.GetCodeSize(from) != 0 {
		return fmt.Errorf("%w: %v", ErrGasClaimRefused, RefusalNotAWallet)
	}
	if st.GetCodeSize(d.Address) == 0 {
		return fmt.Errorf("%w: no gas distributor contract at %v", ErrGasClaimRefused, d.Address)
	}
	if st.GetState(d.Address, claimedAtSlot(from)) != (common.Hash{}) {
		return fmt.Errorf("%w: %v", ErrGasClaimRefused, RefusalAlreadyClaimed)
	}
	return nil
}

// CheckClaim asks the contract whether a claim by from would succeed in the
// block after head, and how many claims the current window still allows. It
// returns an error wrapping ErrGasClaimRefused if the claim would not succeed.
// The state is left as it was found.
func (d *GasDistributor) CheckClaim(config ctypes.ChainConfigurator, head *types.Header, st *state.StateDB, from common.Address) (uint64, error) {
	input := make([]byte, 0, 36)
	input = append(input, checkClaimSelector...)
	input = append(input, common.LeftPadBytes(from.Bytes(), 32)...)

	ret, err := d.call(config, head, st, input)
	if err != nil {
		return 0, fmt.Errorf("%w: checkClaim failed: %v", ErrGasClaimRefused, err)
	}
	refusal, ok := decodeWord(ret)
	if !ok || !refusal.IsUint64() || refusal.Uint64() > 255 {
		return 0, fmt.Errorf("%w: unexpected checkClaim result", ErrGasClaimRefused)
	}
	if r := GasClaimRefusal(refusal.Uint64()); r != RefusalNone {
		return 0, fmt.Errorf("%w: %v", ErrGasClaimRefused, r)
	}
	ret, err = d.call(config, head, st, claimsLeftSelector)
	if err != nil {
		return 0, fmt.Errorf("%w: claimsLeftInWindow failed: %v", ErrGasClaimRefused, err)
	}
	left, ok := decodeWord(ret)
	if !ok {
		return 0, fmt.Errorf("%w: unexpected claimsLeftInWindow result", ErrGasClaimRefused)
	}
	if !left.IsUint64() {
		return GasClaimMaxPoolTxs, nil
	}
	return left.Uint64(), nil
}

// call runs a read-only call on the distributor in the context of the block after
// head, and reverts any change the call leaves in the state journal.
func (d *GasDistributor) call(config ctypes.ChainConfigurator, head *types.Header, st *state.StateDB, input []byte) ([]byte, error) {
	blockCtx := vm.BlockContext{
		CanTransfer: core.CanTransfer,
		Transfer:    core.Transfer,
		GetHash:     func(uint64) common.Hash { return common.Hash{} },
		GasLimit:    head.GasLimit,
		BlockNumber: new(big.Int).Add(head.Number, common.Big1),
		Time:        head.Time,
		Difficulty:  new(big.Int),
		BaseFee:     new(big.Int),
		BlobBaseFee: new(big.Int),
	}
	if head.Difficulty != nil {
		blockCtx.Difficulty.Set(head.Difficulty)
	}
	txCtx := vm.TxContext{GasPrice: new(big.Int)}
	evm := vm.NewEVM(blockCtx, txCtx, st, config, vm.Config{NoBaseFee: true})

	snap := st.Snapshot()
	defer st.RevertToSnapshot(snap)

	ret, _, err := evm.StaticCall(vm.AccountRef(common.Address{}), d.Address, input, GasClaimCheckGas)
	return ret, err
}

// claimedAtSlot returns the storage slot of claimedAtBlock[wallet].
func claimedAtSlot(wallet common.Address) common.Hash {
	return crypto.Keccak256Hash(common.LeftPadBytes(wallet.Bytes(), 32), claimedAtBlockSlot.Bytes())
}

// decodeWord decodes a single 32-byte return value.
func decodeWord(ret []byte) (*big.Int, bool) {
	if len(ret) != 32 {
		return nil, false
	}
	return new(big.Int).SetBytes(ret), true
}
