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

package miner

import (
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/consensus/ethash"
	"github.com/ethereum/go-ethereum/core/rawdb"
	"github.com/ethereum/go-ethereum/core/state"
	"github.com/ethereum/go-ethereum/core/txpool"
	"github.com/ethereum/go-ethereum/core/txpool/gasdistributortest"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/params"
	"github.com/holiman/uint256"
)

// gasClaimEnv returns a worker on the Sintrop rules with the free claim exception
// on, and a sealing environment whose state has a funded SinGasDistributor.
func gasClaimEnv(t *testing.T, rules gasdistributortest.Rules) (*worker, *environment, common.Address) {
	t.Helper()
	config := params.SintropChainConfig
	backend := newTestWorkerBackend(t, config, ethash.NewFaker(), rawdb.NewMemoryDatabase(), 0)

	statedb, _ := state.New(types.EmptyRootHash, state.NewDatabase(rawdb.NewMemoryDatabase()), nil)
	distributor, err := gasdistributortest.Deploy(statedb, config, 0, rules, big.NewInt(1e18))
	if err != nil {
		t.Fatal(err)
	}
	w := &worker{
		config:         &Config{SintropGasDistributor: &distributor},
		chainConfig:    config,
		chain:          backend.chain,
		gasDistributor: txpool.NewGasDistributor(&distributor),
	}
	header := &types.Header{
		Number:     big.NewInt(1),
		GasLimit:   30_000_000,
		Difficulty: big.NewInt(1),
		Coinbase:   testBankAddress,
	}
	env := &environment{
		signer:   types.NewEIP155Signer(config.ChainID),
		state:    statedb,
		coinbase: testBankAddress,
		header:   header,
	}
	return w, env, distributor
}

func lazyTxs(txs ...*types.Transaction) map[common.Address][]*txpool.LazyTransaction {
	signer := types.NewEIP155Signer(params.SintropChainConfig.ChainID)
	out := make(map[common.Address][]*txpool.LazyTransaction)
	for _, tx := range txs {
		from, _ := types.Sender(signer, tx)
		out[from] = append(out[from], &txpool.LazyTransaction{
			Hash:      tx.Hash(),
			Tx:        tx,
			Time:      tx.Time(),
			GasFeeCap: uint256.MustFromBig(tx.GasFeeCap()),
			GasTipCap: uint256.MustFromBig(tx.GasTipCap()),
			Gas:       tx.Gas(),
		})
	}
	return out
}

func TestGasClaimsPerBlockLimit(t *testing.T) {
	w, env, distributor := gasClaimEnv(t, gasdistributortest.MainnetRules)

	var claims []*types.Transaction
	for i := 0; i < txpool.GasClaimMaxTxsPerBlock+3; i++ {
		key, _ := gasdistributortest.NewKey()
		claims = append(claims, gasdistributortest.ClaimTx(key, params.SintropChainConfig.ChainID, distributor, 150_000))
	}
	plain := newTransactionsByPriceAndNonce(env.signer, lazyTxs(claims...), nil)
	blobs := newTransactionsByPriceAndNonce(env.signer, nil, nil)
	if err := w.commitTransactions(env, plain, blobs, nil); err != nil {
		t.Fatal(err)
	}
	if len(env.txs) != txpool.GasClaimMaxTxsPerBlock {
		t.Errorf("block has %d free claims, want %d", len(env.txs), txpool.GasClaimMaxTxsPerBlock)
	}
	for i, receipt := range env.receipts {
		if receipt.Status != types.ReceiptStatusSuccessful {
			t.Errorf("claim %d in the block failed", i)
		}
	}
}

func TestGasClaimRevertedLeftOut(t *testing.T) {
	// One claim per window: the second claim in the block reverts
	rules := gasdistributortest.Rules{DripAmount: big.NewInt(1e17), WindowBlocks: 100, MaxClaimsPerWindow: 1}
	w, env, distributor := gasClaimEnv(t, rules)

	firstKey, _ := gasdistributortest.NewKey()
	secondKey, second := gasdistributortest.NewKey()
	first := gasdistributortest.ClaimTx(firstKey, params.SintropChainConfig.ChainID, distributor, 150_000)
	plain := newTransactionsByPriceAndNonce(env.signer, lazyTxs(first), nil)
	blobs := newTransactionsByPriceAndNonce(env.signer, nil, nil)
	if err := w.commitTransactions(env, plain, blobs, nil); err != nil {
		t.Fatal(err)
	}
	if len(env.txs) != 1 {
		t.Fatalf("block has %d transactions after the first claim, want 1", len(env.txs))
	}
	var (
		gasUsed = env.header.GasUsed
		gasLeft = env.gasPool.Gas()
		root    = env.state.IntermediateRoot(true)
	)
	reverting := gasdistributortest.ClaimTx(secondKey, params.SintropChainConfig.ChainID, distributor, 150_000)
	plain = newTransactionsByPriceAndNonce(env.signer, lazyTxs(reverting), nil)
	if err := w.commitTransactions(env, plain, blobs, nil); err != nil {
		t.Fatal(err)
	}
	if len(env.txs) != 1 || len(env.receipts) != 1 {
		t.Errorf("reverted claim was included: %d transactions, %d receipts", len(env.txs), len(env.receipts))
	}
	if env.header.GasUsed != gasUsed || env.gasPool.Gas() != gasLeft {
		t.Errorf("reverted claim used gas: gas used %d -> %d, gas left %d -> %d", gasUsed, env.header.GasUsed, gasLeft, env.gasPool.Gas())
	}
	if got := env.state.IntermediateRoot(true); got != root {
		t.Errorf("reverted claim changed the state root")
	}
	if nonce := env.state.GetNonce(second); nonce != 0 {
		t.Errorf("reverted claim used the wallet's nonce: %d", nonce)
	}
}

func TestGasClaimOffWorker(t *testing.T) {
	w, env, distributor := gasClaimEnv(t, gasdistributortest.MainnetRules)
	w.gasDistributor = nil

	// With the exception off, a free claim is mined like any other transaction
	// would be if the pool handed it over: no per-block cap and no special
	// handling of reverts. The pool never hands it over, so this only checks the
	// worker does not depend on the distributor being set.
	key, _ := gasdistributortest.NewKey()
	claim := gasdistributortest.ClaimTx(key, params.SintropChainConfig.ChainID, distributor, 150_000)
	plain := newTransactionsByPriceAndNonce(env.signer, lazyTxs(claim), nil)
	blobs := newTransactionsByPriceAndNonce(env.signer, nil, nil)
	if err := w.commitTransactions(env, plain, blobs, nil); err != nil {
		t.Fatal(err)
	}
	if env.gasClaims != 0 {
		t.Errorf("gas claim counter moved with the exception off: %d", env.gasClaims)
	}
}
