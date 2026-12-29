package params

import "github.com/ethereum/go-ethereum/common"

// SintropGasDistributorAddress is the SinGasDistributor contract on the Sintrop network.
// Nodes accept and mine its claim() with a gas price of zero from new, empty wallets
// (see core/txpool/gas_distributor.go).
var SintropGasDistributorAddress = addressPtr(common.HexToAddress("0xEa5dF861568038860cc3c7FEe4f44E28C71Db31D"))

// SequoiaGasDistributorAddress is the SinGasDistributor contract on the Sequoia test network,
// nil while there is none.
var SequoiaGasDistributorAddress *common.Address

func addressPtr(a common.Address) *common.Address { return &a }
