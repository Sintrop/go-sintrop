## How to run a Sintrop bootnode

### Requirements
- Fixed public IP;
- Latest version of [sintrop/go-sintrop](https://github.com/sintrop/go-sintrop);
- Port 25225 forwarded from the modem to the local machine, TCP and UDP;

### Run a node

After downloading the latest version of go-sintrop, run the following command at the project folder to start the node. Replace `YOUR_PUBLIC_IP` with the machine's fixed IP.

```
./geth --identity Sintrop --datadir ./sintrop_node --sintrop --syncmode "full" --cache=1024 --port 25225 --nat extip:YOUR_PUBLIC_IP console
```

A bootnode needs no HTTP RPC: the console above gives access to everything.

### Add bootnode to sourcecode

To see your enode, type `admin.nodeInfo.enode` at the geth console. Copy your enode.

Clone the go-sintrop repository, create a new branch to update bootnode. Add your enode at `params/bootnodes_sintrop.go`

Publish the branch and open a Pull Request for review.
