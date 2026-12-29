## How to run a Sintrop node

### Download GO-SINTROP

Download the latest version of go-sintrop at the project repo [sintrop/go-sintrop](https://github.com/sintrop/go-sintrop).

Click on the 'Releases' tab to download the latest version. Choose the right file for your operating system and check the `.sha256` file published with it.

### Run Sintrop

Extract the file and open the project folder in a terminal.

Replace `0xYOUR_WALLET` with your wallet address and run the following command:

```
./geth --identity Sintrop --datadir ./sintrop_node --sintrop --syncmode "full" --cache=1024 --port 25225 --http --http.addr 127.0.0.1 --http.port 8545 --http.api eth,net,web3 --miner.threads=1 --miner.etherbase=0xYOUR_WALLET console
```

This keeps the RPC (port 8545) open to this machine only, which is all the mining software needs. Do not use `--http.addr 0.0.0.0` or `--http.vhosts=*` on a mining node: anyone on the internet could use your node.

Open only port 25225, TCP and UDP, on your router or firewall. That is how the node talks to the network.

### Stop the node

To stop the node properly, use:

```
ctrl + d
```

### MINING

### Start and stop mining

To start mining with CPU, run the following command at the console:

```
  miner.start()
  miner.stop()
```
