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

package txpool_test

import (
	"errors"
	"math/big"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/rawdb"
	"github.com/ethereum/go-ethereum/core/state"
	"github.com/ethereum/go-ethereum/core/txpool"
	"github.com/ethereum/go-ethereum/core/txpool/gasdistributortest"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/params"
	"github.com/holiman/uint256"
)

var (
	sintropConfig = params.SintropChainConfig
	sintropChain  = params.SintropChainConfig.ChainID
)

func newState(t *testing.T) *state.StateDB {
	t.Helper()
	st, err := state.New(types.EmptyRootHash, state.NewDatabase(rawdb.NewMemoryDatabase()), nil)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func deployDistributor(t *testing.T, st *state.StateDB, rules gasdistributortest.Rules, funding *big.Int) *txpool.GasDistributor {
	t.Helper()
	addr, err := gasdistributortest.Deploy(st, sintropConfig, 1, rules, funding)
	if err != nil {
		t.Fatal(err)
	}
	return txpool.NewGasDistributor(&addr)
}

func headAt(number uint64) *types.Header {
	return &types.Header{Number: new(big.Int).SetUint64(number), GasLimit: 30_000_000, Difficulty: big.NewInt(1)}
}

func TestGasClaimMatches(t *testing.T) {
	addr := common.HexToAddress("0xfa0ce70000000000000000000000000000000001")
	distributor := txpool.NewGasDistributor(&addr)
	key, _ := gasdistributortest.NewKey()
	signer := types.NewEIP155Signer(sintropChain)

	sign := func(tx *types.Transaction) *types.Transaction {
		signed, err := types.SignTx(tx, signer, key)
		if err != nil {
			t.Fatal(err)
		}
		return signed
	}
	other := common.HexToAddress("0x01")
	unprotected, _ := types.SignTx(types.NewTransaction(0, addr, new(big.Int), 100_000, new(big.Int), gasdistributortest.ClaimData), types.HomesteadSigner{}, key)
	accessList, _ := types.SignNewTx(key, types.NewEIP2930Signer(sintropChain), &types.AccessListTx{ChainID: sintropChain, To: &addr, Gas: 100_000, GasPrice: new(big.Int), Value: new(big.Int), Data: gasdistributortest.ClaimData})

	tests := []struct {
		name string
		tx   *types.Transaction
		want bool
	}{
		{"valid claim", gasdistributortest.ClaimTx(key, sintropChain, addr, 100_000), true},
		{"gas at limit", gasdistributortest.ClaimTx(key, sintropChain, addr, txpool.GasClaimMaxGas), true},
		{"gas over limit", gasdistributortest.ClaimTx(key, sintropChain, addr, txpool.GasClaimMaxGas+1), false},
		{"other contract", gasdistributortest.ClaimTx(key, sintropChain, other, 100_000), false},
		{"gas price 1", sign(types.NewTransaction(0, addr, new(big.Int), 100_000, big.NewInt(1), gasdistributortest.ClaimData)), false},
		{"value 1", sign(types.NewTransaction(0, addr, big.NewInt(1), 100_000, new(big.Int), gasdistributortest.ClaimData)), false},
		{"nonce 1", sign(types.NewTransaction(1, addr, new(big.Int), 100_000, new(big.Int), gasdistributortest.ClaimData)), false},
		{"other selector", sign(types.NewTransaction(0, addr, new(big.Int), 100_000, new(big.Int), []byte{0xed, 0x88, 0xc6, 0x8e})), false},
		{"extra data", sign(types.NewTransaction(0, addr, new(big.Int), 100_000, new(big.Int), append(common.CopyBytes(gasdistributortest.ClaimData), 0))), false},
		{"contract creation", sign(types.NewContractCreation(0, new(big.Int), 100_000, new(big.Int), gasdistributortest.ClaimData)), false},
		{"not replay protected", unprotected, false},
		{"access list type", accessList, false},
	}
	for _, tt := range tests {
		if got := distributor.Matches(tt.tx); got != tt.want {
			t.Errorf("%s: Matches = %v, want %v", tt.name, got, tt.want)
		}
	}
	var off *txpool.GasDistributor
	if off.Matches(gasdistributortest.ClaimTx(key, sintropChain, addr, 100_000)) {
		t.Error("nil distributor matched a claim")
	}
}

func TestGasClaimCheckClaim(t *testing.T) {
	st := newState(t)
	distributor := deployDistributor(t, st, gasdistributortest.MainnetRules, big.NewInt(1e18))
	_, wallet := gasdistributortest.NewKey()
	head := headAt(10)

	if err := distributor.CheckState(st, wallet); err != nil {
		t.Fatalf("CheckState of a new wallet: %v", err)
	}
	left, err := distributor.CheckClaim(sintropConfig, head, st, wallet)
	if err != nil {
		t.Fatalf("CheckClaim of a new wallet: %v", err)
	}
	if left != gasdistributortest.MainnetRules.MaxClaimsPerWindow {
		t.Errorf("claims left = %d, want %d", left, gasdistributortest.MainnetRules.MaxClaimsPerWindow)
	}
	// The read-only calls must leave no trace in the state journal
	root := st.IntermediateRoot(true)
	if _, err := distributor.CheckClaim(sintropConfig, head, st, wallet); err != nil {
		t.Fatal(err)
	}
	if got := st.IntermediateRoot(true); got != root {
		t.Errorf("state root changed by CheckClaim: %x != %x", got, root)
	}

	// A wallet with SIN is refused by the node before the contract is asked
	rich := common.HexToAddress("0x1111")
	st.AddBalance(rich, uint256.NewInt(1))
	if err := distributor.CheckState(st, rich); !errors.Is(err, txpool.ErrGasClaimRefused) {
		t.Errorf("CheckState of a wallet with balance: %v", err)
	}
	// A wallet that sent a transaction before
	used := common.HexToAddress("0x2222")
	st.SetNonce(used, 1)
	if err := distributor.CheckState(st, used); !errors.Is(err, txpool.ErrGasClaimRefused) {
		t.Errorf("CheckState of a used wallet: %v", err)
	}
	// A contract
	contract := common.HexToAddress("0x3333")
	st.SetCode(contract, []byte{0x00})
	if err := distributor.CheckState(st, contract); !errors.Is(err, txpool.ErrGasClaimRefused) {
		t.Errorf("CheckState of a contract: %v", err)
	}
	// No distributor at the address
	missing := common.HexToAddress("0x4444")
	if err := txpool.NewGasDistributor(&missing).CheckState(st, wallet); !errors.Is(err, txpool.ErrGasClaimRefused) {
		t.Errorf("CheckState with no distributor contract: %v", err)
	}
	if _, err := txpool.NewGasDistributor(&missing).CheckClaim(sintropConfig, head, st, wallet); !errors.Is(err, txpool.ErrGasClaimRefused) {
		t.Errorf("CheckClaim with no distributor contract: %v", err)
	}
}

func TestGasClaimCheckClaimAfterClaim(t *testing.T) {
	st := newState(t)
	distributor := deployDistributor(t, st, gasdistributortest.MainnetRules, big.NewInt(1e18))
	key, wallet := gasdistributortest.NewKey()

	gas, ok, err := gasdistributortest.Claim(st, sintropConfig, 10, key, distributor.Address)
	if err != nil || !ok {
		t.Fatalf("claim failed: ok %v, err %v", ok, err)
	}
	t.Logf("first claim of the window used %d gas", gas)

	// The claim set slot 0 for the wallet, and the wallet now has a nonce and SIN
	if err := distributor.CheckState(st, wallet); !errors.Is(err, txpool.ErrGasClaimRefused) {
		t.Errorf("CheckState after the claim: %v", err)
	}
	st.SetNonce(wallet, 0)
	st.SetBalance(wallet, new(uint256.Int))
	err = distributor.CheckState(st, wallet)
	if !errors.Is(err, txpool.ErrGasClaimRefused) || !strings.Contains(err.Error(), "already claimed") {
		t.Errorf("CheckState reading slot 0 after the claim: %v", err)
	}
	if _, err := distributor.CheckClaim(sintropConfig, headAt(10), st, wallet); !errors.Is(err, txpool.ErrGasClaimRefused) {
		t.Errorf("CheckClaim after the claim: %v", err)
	}
}

func TestGasClaimCheckClaimRefusals(t *testing.T) {
	// One claim per window of 100 blocks
	rules := gasdistributortest.Rules{DripAmount: big.NewInt(1e17), WindowBlocks: 100, MaxClaimsPerWindow: 1}

	t.Run("window limit", func(t *testing.T) {
		st := newState(t)
		distributor := deployDistributor(t, st, rules, big.NewInt(1e18))
		first, _ := gasdistributortest.NewKey()
		if _, ok, err := gasdistributortest.Claim(st, sintropConfig, 10, first, distributor.Address); err != nil || !ok {
			t.Fatalf("claim failed: ok %v, err %v", ok, err)
		}
		_, second := gasdistributortest.NewKey()
		_, err := distributor.CheckClaim(sintropConfig, headAt(10), st, second)
		if !errors.Is(err, txpool.ErrGasClaimRefused) || !strings.Contains(err.Error(), "window limit") {
			t.Errorf("CheckClaim in a full window: %v", err)
		}
		// The claim lands in the block after head, so head 99 is the next window
		left, err := distributor.CheckClaim(sintropConfig, headAt(99), st, second)
		if err != nil || left != 1 {
			t.Errorf("CheckClaim in the next window: left %d, err %v", left, err)
		}
	})
	t.Run("distributor empty", func(t *testing.T) {
		st := newState(t)
		distributor := deployDistributor(t, st, rules, nil)
		_, wallet := gasdistributortest.NewKey()
		_, err := distributor.CheckClaim(sintropConfig, headAt(10), st, wallet)
		if !errors.Is(err, txpool.ErrGasClaimRefused) || !strings.Contains(err.Error(), "distributor empty") {
			t.Errorf("CheckClaim on an empty distributor: %v", err)
		}
	})
}

// TestGasClaimGas measures claim() under the Sintrop rules (Istanbul, no
// EIP-2929) and checks it fits in GasClaimMaxGas with room to spare.
func TestGasClaimGas(t *testing.T) {
	st := newState(t)
	distributor := deployDistributor(t, st, gasdistributortest.MainnetRules, big.NewInt(1e18))

	var max uint64
	for i := 0; i < 3; i++ {
		key, _ := gasdistributortest.NewKey()
		gas, ok, err := gasdistributortest.Claim(st, sintropConfig, 10, key, distributor.Address)
		if err != nil || !ok {
			t.Fatalf("claim %d failed: ok %v, err %v", i, ok, err)
		}
		t.Logf("claim %d in the window used %d gas", i, gas)
		if gas > max {
			max = gas
		}
	}
	// Worst case: the first claim of a window that also empties the distributor and
	// ends the round
	empty := newState(t)
	drained := deployDistributor(t, empty, gasdistributortest.MainnetRules, gasdistributortest.MainnetRules.DripAmount)
	key, _ := gasdistributortest.NewKey()
	gas, ok, err := gasdistributortest.Claim(empty, sintropConfig, 10, key, drained.Address)
	if err != nil || !ok {
		t.Fatalf("claim emptying the distributor failed: ok %v, err %v", ok, err)
	}
	t.Logf("claim emptying the distributor used %d gas", gas)
	if gas > max {
		max = gas
	}
	if max*3/2 > txpool.GasClaimMaxGas {
		t.Errorf("claim uses %d gas, too close to the %d limit", max, txpool.GasClaimMaxGas)
	}
}
