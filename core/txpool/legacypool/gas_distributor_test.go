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

package legacypool

import (
	"errors"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/rawdb"
	"github.com/ethereum/go-ethereum/core/state"
	"github.com/ethereum/go-ethereum/core/txpool"
	"github.com/ethereum/go-ethereum/core/txpool/gasdistributortest"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/event"
	"github.com/ethereum/go-ethereum/params"
	"github.com/ethereum/go-ethereum/params/vars"
	"github.com/holiman/uint256"
)

// setupGasClaimPool returns a pool on the Sintrop rules with a funded SinGasDistributor
// deployed, and the free claim exception on (or off, with off set).
func setupGasClaimPool(t *testing.T, rules gasdistributortest.Rules, off bool, mutate func(*Config)) (*LegacyPool, *state.StateDB, common.Address) {
	t.Helper()
	statedb, _ := state.New(types.EmptyRootHash, state.NewDatabase(rawdb.NewMemoryDatabase()), nil)
	distributor, err := gasdistributortest.Deploy(statedb, params.SintropChainConfig, 0, rules, big.NewInt(1e18))
	if err != nil {
		t.Fatal(err)
	}
	blockchain := newTestBlockChain(params.SintropChainConfig, 10_000_000, statedb, new(event.Feed))

	config := testTxPoolConfig
	if !off {
		config.SintropGasDistributor = &distributor
	}
	if mutate != nil {
		mutate(&config)
	}
	pool := New(config, blockchain)
	if err := pool.Init(config.PriceLimit, blockchain.CurrentBlock(), makeAddressReserver()); err != nil {
		t.Fatal(err)
	}
	<-pool.initDoneCh
	t.Cleanup(func() { pool.Close() })
	return pool, statedb, distributor
}

func sintropChainID() *big.Int { return params.SintropChainConfig.ChainID }

func TestGasClaimAccepted(t *testing.T) {
	pool, _, distributor := setupGasClaimPool(t, gasdistributortest.MainnetRules, false, nil)

	remoteKey, _ := gasdistributortest.NewKey()
	if err := pool.addRemoteSync(gasdistributortest.ClaimTx(remoteKey, sintropChainID(), distributor, 150_000)); err != nil {
		t.Fatalf("remote free claim refused: %v", err)
	}
	// Sent through RPC (local), the claim is accepted but its wallet never
	// becomes local, so it gets no price exemption afterwards
	localKey, local := gasdistributortest.NewKey()
	if err := pool.addLocal(gasdistributortest.ClaimTx(localKey, sintropChainID(), distributor, 150_000)); err != nil {
		t.Fatalf("local free claim refused: %v", err)
	}
	<-pool.requestPromoteExecutables(newAccountSet(pool.signer))
	for _, addr := range pool.Locals() {
		if addr == local {
			t.Error("free claim made its wallet local")
		}
	}
	if pending, queued := pool.Stats(); pending != 2 || queued != 0 {
		t.Errorf("pool has %d pending and %d queued, want 2 and 0", pending, queued)
	}
	// The miner asks for at least 1 gwei and still gets the claims
	got := pool.Pending(txpool.PendingFilter{MinTip: uint256.NewInt(vars.GWei)})
	if len(got) != 2 {
		t.Errorf("Pending with a minimum tip returned %d accounts, want 2", len(got))
	}
	// Raising the minimum tip keeps them
	pool.SetGasTip(big.NewInt(vars.GWei))
	if pending, _ := pool.Stats(); pending != 2 {
		t.Errorf("SetGasTip dropped free claims: %d pending, want 2", pending)
	}
	if err := validatePoolInternals(pool); err != nil {
		t.Error(err)
	}
}

func TestGasClaimOtherFreeTransactionsRefused(t *testing.T) {
	pool, statedb, distributor := setupGasClaimPool(t, gasdistributortest.MainnetRules, false, nil)

	key, from := gasdistributortest.NewKey()
	signer := types.NewEIP155Signer(sintropChainID())

	// A free transaction that is not a claim
	transfer, _ := types.SignTx(types.NewTransaction(0, common.HexToAddress("0x01"), new(big.Int), 21000, new(big.Int), nil), signer, key)
	if err := pool.addRemoteSync(transfer); !errors.Is(err, txpool.ErrUnderpriced) {
		t.Errorf("free transfer: got %v, want %v", err, txpool.ErrUnderpriced)
	}
	// A claim above the gas limit
	if err := pool.addRemoteSync(gasdistributortest.ClaimTx(key, sintropChainID(), distributor, txpool.GasClaimMaxGas+1)); !errors.Is(err, txpool.ErrUnderpriced) {
		t.Errorf("claim over the gas limit: got %v, want %v", err, txpool.ErrUnderpriced)
	}
	// A claim from a wallet with SIN
	statedb.AddBalance(from, uint256.NewInt(1))
	if err := pool.addRemoteSync(gasdistributortest.ClaimTx(key, sintropChainID(), distributor, 150_000)); !errors.Is(err, txpool.ErrGasClaimRefused) {
		t.Errorf("claim from a wallet with balance: got %v, want %v", err, txpool.ErrGasClaimRefused)
	}
}

func TestGasClaimOff(t *testing.T) {
	pool, _, distributor := setupGasClaimPool(t, gasdistributortest.MainnetRules, true, nil)
	key, _ := gasdistributortest.NewKey()
	if err := pool.addRemoteSync(gasdistributortest.ClaimTx(key, sintropChainID(), distributor, 150_000)); !errors.Is(err, txpool.ErrUnderpriced) {
		t.Errorf("claim with the distributor off: got %v, want %v", err, txpool.ErrUnderpriced)
	}
}

// TestNoLocalsFreeTransaction checks that with NoLocals a transaction sent
// through RPC gets no price exemption.
func TestNoLocalsFreeTransaction(t *testing.T) {
	pool, _, _ := setupGasClaimPool(t, gasdistributortest.MainnetRules, false, func(c *Config) { c.NoLocals = true })
	key, _ := gasdistributortest.NewKey()
	tx, _ := types.SignTx(types.NewTransaction(0, common.HexToAddress("0x01"), new(big.Int), 21000, new(big.Int), nil), types.NewEIP155Signer(sintropChainID()), key)
	if err := pool.addLocal(tx); !errors.Is(err, txpool.ErrUnderpriced) {
		t.Errorf("free local transaction with NoLocals: got %v, want %v", err, txpool.ErrUnderpriced)
	}
}

func TestGasClaimPoolLimit(t *testing.T) {
	pool, _, distributor := setupGasClaimPool(t, gasdistributortest.MainnetRules, false, nil)
	for i := 0; i < txpool.GasClaimMaxPoolTxs; i++ {
		key, _ := gasdistributortest.NewKey()
		if err := pool.addRemoteSync(gasdistributortest.ClaimTx(key, sintropChainID(), distributor, 150_000)); err != nil {
			t.Fatalf("claim %d refused: %v", i, err)
		}
	}
	key, _ := gasdistributortest.NewKey()
	if err := pool.addRemoteSync(gasdistributortest.ClaimTx(key, sintropChainID(), distributor, 150_000)); !errors.Is(err, txpool.ErrGasClaimsFull) {
		t.Errorf("claim over the pool limit: got %v, want %v", err, txpool.ErrGasClaimsFull)
	}
}

func TestGasClaimWindowLimit(t *testing.T) {
	rules := gasdistributortest.Rules{DripAmount: big.NewInt(1e17), WindowBlocks: 100, MaxClaimsPerWindow: 2}
	pool, _, distributor := setupGasClaimPool(t, rules, false, nil)
	for i := 0; i < 2; i++ {
		key, _ := gasdistributortest.NewKey()
		if err := pool.addRemoteSync(gasdistributortest.ClaimTx(key, sintropChainID(), distributor, 150_000)); err != nil {
			t.Fatalf("claim %d refused: %v", i, err)
		}
	}
	key, _ := gasdistributortest.NewKey()
	if err := pool.addRemoteSync(gasdistributortest.ClaimTx(key, sintropChainID(), distributor, 150_000)); !errors.Is(err, txpool.ErrGasClaimsFull) {
		t.Errorf("claim over the window limit: got %v, want %v", err, txpool.ErrGasClaimsFull)
	}
}

// TestGasClaimRecheckOnNewHead checks that a pooled claim that would no longer
// succeed is dropped when a new block arrives.
func TestGasClaimRecheckOnNewHead(t *testing.T) {
	rules := gasdistributortest.Rules{DripAmount: big.NewInt(1e17), WindowBlocks: 100, MaxClaimsPerWindow: 1}
	pool, statedb, distributor := setupGasClaimPool(t, rules, false, nil)

	key, _ := gasdistributortest.NewKey()
	if err := pool.addRemoteSync(gasdistributortest.ClaimTx(key, sintropChainID(), distributor, 150_000)); err != nil {
		t.Fatalf("claim refused: %v", err)
	}
	// Another wallet takes the only claim of the window in a block
	other, _ := gasdistributortest.NewKey()
	if _, ok, err := gasdistributortest.Claim(statedb, params.SintropChainConfig, 1, other, distributor); err != nil || !ok {
		t.Fatalf("claim in block failed: ok %v, err %v", ok, err)
	}
	<-pool.requestReset(nil, nil)

	if pending, queued := pool.Stats(); pending != 0 || queued != 0 {
		t.Errorf("pool has %d pending and %d queued after the window filled, want none", pending, queued)
	}
	pool.mu.Lock()
	n := pool.gasClaimCount()
	pool.mu.Unlock()
	if n != 0 {
		t.Errorf("pool tracks %d free claims, want 0", n)
	}
	if err := validatePoolInternals(pool); err != nil {
		t.Error(err)
	}
}
