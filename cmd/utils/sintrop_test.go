// Copyright 2026 The go-sintrop Authors
// This file is part of go-sintrop.
//
// go-sintrop is free software: you can redistribute it and/or modify
// it under the terms of the GNU General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// go-sintrop is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
// GNU General Public License for more details.
//
// You should have received a copy of the GNU General Public License
// along with go-sintrop. If not, see <http://www.gnu.org/licenses/>.

package utils

import (
	"flag"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/eth/ethconfig"
	"github.com/ethereum/go-ethereum/params"
	"github.com/urfave/cli/v2"
)

func sintropTestContext(t *testing.T, args ...string) *cli.Context {
	t.Helper()
	set := flag.NewFlagSet("test", flag.ContinueOnError)
	for _, f := range []cli.Flag{SintropFlag, SequoiaFlag, MainnetFlag, NetworkIdFlag, SintropGasDistributorFlag, TxPoolNoLocalsFlag, TxPoolLocalsFlag} {
		if err := f.Apply(set); err != nil {
			t.Fatal(err)
		}
	}
	if err := set.Parse(args); err != nil {
		t.Fatal(err)
	}
	return cli.NewContext(cli.NewApp(), set, nil)
}

func TestSintropGasDistributorFlag(t *testing.T) {
	deployed := common.HexToAddress("0x5157000000000000000000000000000000fa0ce7")
	explicit := common.HexToAddress("0x00000000000000000000000000000000000000aa")

	saved := params.SintropGasDistributorAddress
	defer func() { params.SintropGasDistributorAddress = saved }()

	tests := []struct {
		name     string
		deployed *common.Address
		args     []string
		want     *common.Address
		wantErr  bool
	}{
		{"default before deployment", nil, []string{"--sintrop"}, nil, false},
		{"default after deployment", &deployed, []string{"--sintrop"}, &deployed, false},
		{"default by network id", &deployed, []string{"--networkid", "250225"}, &deployed, false},
		{"default on another network", &deployed, []string{"--mainnet"}, nil, false},
		{"off", &deployed, []string{"--sintrop", "--sintrop.gasdistributor", "off"}, nil, false},
		{"explicit address", &deployed, []string{"--sintrop", "--sintrop.gasdistributor", explicit.Hex()}, &explicit, false},
		{"invalid address", nil, []string{"--sintrop", "--sintrop.gasdistributor", "0x1234"}, nil, true},
		{"zero address", nil, []string{"--sintrop", "--sintrop.gasdistributor", common.Address{}.Hex()}, nil, true},
	}
	for _, tt := range tests {
		params.SintropGasDistributorAddress = tt.deployed
		got, err := sintropGasDistributor(sintropTestContext(t, tt.args...))
		if (err != nil) != tt.wantErr {
			t.Errorf("%s: error %v, want error %v", tt.name, err, tt.wantErr)
			continue
		}
		switch {
		case got == nil && tt.want == nil:
		case got == nil || tt.want == nil || *got != *tt.want:
			t.Errorf("%s: got %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestSintropNoLocalsDefault(t *testing.T) {
	tests := []struct {
		args []string
		want bool
	}{
		{[]string{"--sintrop"}, true},
		{[]string{"--sequoia"}, true},
		{[]string{"--networkid", "250225"}, true},
		{[]string{"--sintrop", "--txpool.nolocals=false"}, false},
		{[]string{"--sintrop", "--txpool.locals", "0x00000000000000000000000000000000000000aa"}, false},
		{[]string{"--mainnet"}, false},
	}
	for _, tt := range tests {
		cfg := ethconfig.Defaults
		setSintropPolicy(sintropTestContext(t, tt.args...), &cfg)
		if cfg.TxPool.NoLocals != tt.want {
			t.Errorf("%v: NoLocals = %v, want %v", tt.args, cfg.TxPool.NoLocals, tt.want)
		}
	}
}

func TestIsLoopbackHost(t *testing.T) {
	for host, want := range map[string]bool{
		"":            true,
		"localhost":   true,
		"127.0.0.1":   true,
		"::1":         true,
		"0.0.0.0":     false,
		"::":          false,
		"10.0.0.5":    false,
		"example.org": false,
	} {
		if got := isLoopbackHost(host); got != want {
			t.Errorf("isLoopbackHost(%q) = %v, want %v", host, got, want)
		}
	}
}
