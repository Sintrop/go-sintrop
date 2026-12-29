## Como rodar um bootnode

### Requisitos
- IP público fixo;
- Última versão do [sintrop/go-sintrop](https://github.com/sintrop/go-sintrop);
- Porta 25225 encaminhada do modem para a máquina local, em TCP e UDP;

### Rodar o bootnode

Após baixar a versão mais recente do go-sintrop, execute o seguinte comando na pasta do projeto para iniciar o nó. Troque `SEU_IP_PUBLICO` pelo IP fixo da máquina.

```
./geth --identity Sintrop --datadir ./sintrop_node --sintrop --syncmode "full" --cache=1024 --port 25225 --nat extip:SEU_IP_PUBLICO console
```

Um bootnode não precisa de RPC HTTP: o console acima já dá acesso a tudo.

### Adicionar o bootnode no sourcecode

Para ver seu enode, digite `admin.nodeInfo.enode` no console geth. Copie seu enode.

Clone o repositório go-sintrop, crie uma nova ramificação para atualizar o bootnode. Adicione seu enode em `params/bootnodes_sintrop.go`

Publique a ramificação e abra um Pull Request para revisão.
