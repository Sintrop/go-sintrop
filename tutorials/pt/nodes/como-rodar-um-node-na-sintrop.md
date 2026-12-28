## Como rodar um node na Sintrop

### Baixe o software GO-SINTROP

Baixe a versão mais recente do go-sintrop no repositório do projeto [sintrop/go-sintrop](https://github.com/sintrop/go-sintrop).

Clique na aba 'Releases' para baixar a versão mais recente. Escolha o arquivo certo de acordo com seu sistema operacional e confira o arquivo `.sha256` publicado junto.

### Rodar Sintrop

Extraia o arquivo e acesse a pasta do projeto em um terminal.

Troque `0xSUA_CARTEIRA` pelo endereço da sua carteira e execute o seguinte comando:

```
./geth --identity Sintrop --datadir ./sintrop_node --sintrop --syncmode "full" --cache=1024 --port 25225 --http --http.addr 127.0.0.1 --http.port 8545 --http.api eth,net,web3 --miner.threads=1 --miner.etherbase=0xSUA_CARTEIRA console
```

O comando deixa o RPC (porta 8545) aberto só para a própria máquina, que é o que o software de mineração precisa. Não use `--http.addr 0.0.0.0` nem `--http.vhosts=*` num nó que minera: qualquer pessoa na internet poderia usar o seu nó.

Libere no roteador ou firewall só a porta 25225, em TCP e UDP. É por ela que o node conversa com a rede.

### Pausar o node

Para pausar e interromper corretamente o node utilize o comando:

```
ctrl + d
```

### MINERAÇÃO

### Iniciar e interromper a mineração

Para iniciar a mineração com CPU, execute o seguinte comando no console:

```
  miner.start()
  miner.stop()
```
