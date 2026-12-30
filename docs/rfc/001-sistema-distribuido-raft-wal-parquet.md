# RFC 001 — Sistema distribuido de auditoria com Raft, WAL e Parquet

- **Status:** Decidida
- **Autor:** IsaacDSC
- **Data:** 2026-12-30
- **Issue:** https://github.com/IsaacDSC/auditory/issues/3
- **Specs relacionadas:** [001](../specs/001-sistema-distribuido-raft-wal-parquet.md)

## 1. Contexto

O auditory recebe evento de auditoria em um processo, grava JSON local agrupado por chave e data, e envia esse JSON ao bucket em tarefa periodica. A idempotencia vive na memoria desse processo, na chave `key-event_name-request_id-correlation_id`, e o reenvio responde conflito. A rota nao verifica autenticacao. O data plane e um proxy: audita o request, chama o servico, audita a response e, se a auditoria falha, registra o erro e conclui a chamada.

A issue 3 pede outro desenho. O sistema passa a guardar o log de auditoria como um banco distribuido: consenso entre nos, comunicacao interna entre lider e followers, WAL em cada no, merge posterior e envio ao bucket em Parquet. A entrada continua em JSON, com `POST /audit` e `POST /audit/bulk`. O bucket local continua MinIO, e o cliente continua o SDK S3. A consistencia pedida e alta, com particao ou sem particao, no criterio PACELC. A entrega tambem pede volume alto, estimativa de custo e teste de carga com docker-compose limitando CPU e memoria.

## 2. Objetivo

- Aceitar o JSON atual de auditoria em qualquer no e so responder sucesso depois que a maioria gravou a entrada no log do Raft. Esse log e o WAL do no.
- Replicar o log com hashicorp/raft, em um cluster de 5 nos.
- Encaminhar por gRPC a escrita que chega num follower. A replicacao segue no transporte da biblioteca.
- O lider le as entradas comprometidas, mergeia por tempo ou por tamanho e publica Parquet no bucket, via SDK S3.
- Recusar escrita quando o cluster nao tiver maioria.
- No data plane, o request so segue ao servico depois do commit desse evento, e a response so volta ao cliente depois do commit do evento de response. Recusa do cluster vira erro do proxy.
- `POST /audit/bulk` aceita o lote inteiro ou recusa o lote inteiro.
- Rodar o teste com 5 nos a 0,5 CPU e 512 MiB cada, e MinIO a 0,5 CPU e 512 MiB, e medir o ponto em que a latencia de commit ou a recusa por falta de maioria aparece.
- Estimar o custo operacional pelo disco, pela CPU e pela memoria observados nesse compose, sem tabela de preco de nuvem.

## 3. Não-objetivo

- Esta entrega nao expoe leitura dos eventos.
- O data plane nao vira no Raft.
- O cluster nao deduplica reenvio. A idempotencia fica no cliente.
- As rotas de escrita continuam sem autenticacao.
- O JSON local por chave e o JSON do bucket deixam de ser o armazenamento deste caminho.
- A troca de MinIO por outro bucket fica para depois.
- O teste desta entrega nao fixa uma vazao minima de producao. Ele mede o limite da estrutura com o recurso restrito.
- O no nao mantem um segundo WAL de auditoria ao lado do log do Raft.
- A estimativa desta entrega nao projeta fatura de AWS, Google Cloud ou Azure.

## 4. Tradeoffs

### Binarios

| Abordagem | Ganha | Perde | Exige da stack atual |
| --- | --- | --- | --- |
| No Raft no lugar da ingestao do control plane, e data plane como cliente HTTP | Consenso fica num processo so. O proxy continua com o papel atual | O data plane passa a depender do cluster | Novo binario de no. O proxy deixa de gravar arquivo local |
| Um binario unico de no, sem data plane | Menos processo | O modo proxy some | Reescrever a entrada por proxy |
| Control plane e data plane como nos do mesmo cluster | Reusa os dois comandos | O proxy mistura encaminhamento HTTP com consenso | Os dois processos precisam de WAL, eleicao e gRPC |

Escolha: no Raft separado, e data plane como cliente HTTP.

### Confirmacao da escrita

| Abordagem | Ganha | Perde | Exige da stack atual |
| --- | --- | --- | --- |
| Sucesso so depois do log na maioria | Consistencia alta com particao e sem particao | Latencia ate a maioria, em toda escrita | O HTTP espera o commit |
| Sucesso depois do log so no lider | Menos latencia | Queda do lider antes da replica perde escrita ja confirmada | O cliente nao sabe se a maioria viu o evento |
| Sucesso quando o lider aceita em memoria | Latencia minima | Perde evento em queda ou particao | O log deixa de ser a confirmacao |

Escolha: commit na maioria. PC na particao, EC sem particao.

### Quem aceita o POST

| Abordagem | Ganha | Perde | Exige da stack atual |
| --- | --- | --- | --- |
| Qualquer no aceita e o follower encaminha ao lider | O cliente nao descobre o lider | Um salto gRPC antes do commit | API HTTP em cada no |
| So o lider aceita | Caminho mais curto | O cliente trata troca de lider | Descoberta de lider |
| Gateway separado | Os nos nao expoem HTTP de escrita | Mais um processo no caminho quente | Gateway com estado do lider |

Escolha: qualquer no aceita, e o follower encaminha ao lider.

### gRPC e o transporte do Raft

| Abordagem | Ganha | Perde | Exige da stack atual |
| --- | --- | --- | --- |
| gRPC tambem no consenso | Um protocolo interno so | Transporte customizado no hashicorp/raft | Substituir o transporte da biblioteca |
| Raft no transporte da biblioteca, gRPC so no encaminhamento da escrita | Menos adaptacao no consenso | Dois canais internos | Porta do Raft e porta gRPC |
| gRPC so no encaminhamento, sem contrato proprio de replicacao | Menos superficie | A replicacao fica invisivel fora da biblioteca | O pedido de gRPC fica parcial |

Escolha: Raft no transporte da biblioteca. gRPC encaminha a escrita do follower ao lider.

### WAL

| Abordagem | Ganha | Perde | Exige da stack atual |
| --- | --- | --- | --- |
| O log persistido do Raft e o WAL | Um registro duravel. O commit e o arquivo nao divergem | O merge le o formato de log da biblioteca | O lider percorre entradas comprometidas desse log |
| Log do Raft e mais um WAL de auditoria | O Parquet le um arquivo proprio | Dois registros podem divergir se o segundo append falhar depois do commit | Cada no escreve duas vezes |
| WAL de auditoria no lugar do log da biblioteca | Um arquivo no formato do projeto | O repositorio passa a implementar o armazenamento do Raft | Adaptador de log e snapshot |

Escolha: o log do Raft e o WAL.

### Publicacao e truncamento

| Abordagem | Ganha | Perde | Exige da stack atual |
| --- | --- | --- | --- |
| So o lider publica. Depois do upload, replica o indice publicado e cada no trunca ate esse indice | Follower so apaga o que o bucket ja tem. A troca de lider retoma do mesmo indice | O truncamento espera o upload e mais uma entrada no log | Indice publicado faz parte do log |
| Cada no trunca pelo snapshot local | Truncamento nao espera o bucket | O no pode apagar entrada que o Parquet ainda nao tem | Snapshot da biblioteca |
| So o lider trunca | Follower guarda tudo | Disco do follower cresce sem limite desta entrega | Retencao diferente por papel |

Escolha: so o lider publica, por tempo ou por tamanho. O indice publicado volta ao log, e cada no trunca ate esse indice.

### Tamanho do cluster e recurso do teste

5 nos, maioria 3, tolera a queda de 2. Cada no do teste fica com 0,5 CPU e 512 MiB. MinIO fica com o mesmo limite. 3 nos custariam menos e mostrariam menos falha simultanea. Limite maior esconderia o gargalo numa maquina de desenvolvimento.

### Raft

hashicorp/raft. go.etcd.io/raft exigiria log, snapshot e transporte neste repositorio. Raft proprio aumentaria o risco de erro de consenso.

### Falha de auditoria no proxy

O request so segue ao servico depois do commit. A response so volta ao cliente depois do commit. Chamar o servico antes do commit do request deixaria chamada sem evento. Confirmar um unico evento no fim deixaria o servico executar sem o request auditado. Falha aberta repetiria o comportamento atual e aceitaria response sem evento confirmado.

### Custo

| Abordagem | Ganha | Perde | Exige da stack atual |
| --- | --- | --- | --- |
| Disco, CPU e memoria observados no compose | A conta usa o mesmo limite do teste | Nao ha valor em dinheiro de nuvem | Medir recurso durante a carga |
| Compose mais preco publico de VM e de objeto | Aproxima uma fatura | O preco nao sai do teste local | Escolher provedor e regiao |
| As duas contas | Cobre local e nuvem | Duas bases na mesma entrega | Manter as duas tabelas |

Escolha: so o ambiente local. A estimativa registra disco, CPU e memoria observados. Nao converte isso em preco de nuvem.

### Idempotencia, lote, leitura e formato

O cluster nao deduplica. O cliente evita o reenvio. O risco aceito e evento duplicado se o cliente repetir uma escrita ja commitada cuja resposta se perdeu.

O lote e tudo ou nada. Leitura fica fora. O log do Raft e o Parquet substituem o JSON deste caminho. As rotas seguem sem autenticacao.

## 5. Solução escolhida

Em 2026-12-30, IsaacDSC escolheu este desenho para a issue 3.

- Um binario de no Raft substitui a ingestao do control plane. O data plane continua proxy e envia o evento ao cluster por HTTP.
- O JSON atual de `POST /audit` permanece. `POST /audit/bulk` recebe uma lista desses eventos e e tudo ou nada.
- Qualquer no aceita o POST. O follower encaminha ao lider por gRPC e so responde depois do commit na maioria. Sem maioria, a API recusa a escrita.
- O consenso usa hashicorp/raft no transporte da biblioteca. O log persistido do Raft e o WAL do no.
- O cluster tem 5 nos.
- So o lider le as entradas comprometidas, mergeia por tempo ou por tamanho e publica Parquet. Depois do upload confirmado, o indice publicado entra no log, e cada no trunca o WAL ate esse indice.
- `GET /ping` permanece. As rotas manuais disparam, no lider, o merge e o upload.
- No data plane, request e response esperam cada um o proprio commit. Recusa do cluster vira erro do proxy.
- O cluster nao deduplica. A idempotencia fica no cliente.
- Esta entrega nao expoe leitura e nao autentica as rotas.
- O teste usa 5 nos a 0,5 CPU e 512 MiB, e MinIO a 0,5 CPU e 512 MiB, e registra o limite medido.
- O custo operacional e o disco, a CPU e a memoria observados nesse ambiente. A entrega nao usa tabela de preco de nuvem.

Riscos aceitos: latencia da maioria em toda escrita; salto gRPC quando o POST cai no follower; dois canais internos; so o lider publica; o proxy falha quando o cluster falha, e cada chamada proxy espera dois commits; reenvio do cliente pode duplicar evento; sem leitura e sem autenticacao nesta entrega; o custo fica em recurso observado, sem valor de fatura.

## 6. Como

```mermaid
sequenceDiagram
    participant Cliente
    participant Proxy as Data plane
    participant No as No HTTP
    participant Lider as Lider Raft
    participant Maioria as Maioria
    participant Bucket as MinIO

    Cliente->>No: POST /audit ou POST /audit/bulk
    No->>Lider: gRPC se o no nao for o lider
    Lider->>Maioria: replica no transporte do Raft
    Maioria-->>Lider: log gravado
    Lider-->>No: commit
    No-->>Cliente: sucesso
    Lider->>Bucket: merge do log comprometido e Parquet
    Lider->>Maioria: indice ja publicado
    Maioria-->>Lider: nos truncam o WAL ate esse indice

    Cliente->>Proxy: request
    Proxy->>No: POST do evento de request
    No-->>Proxy: commit
    Proxy->>Proxy: chama o servico
    Proxy->>No: POST do evento de response
    No-->>Proxy: commit
    Proxy-->>Cliente: response do servico
```

O bucket local e MinIO. O SDK S3 permanece, com endpoint configuravel. O Parquet e o destino duravel depois do merge. `GET /ping` responde no no. A rota manual de merge so conclui no lider.

O compose do teste sobe 5 nos, cada um com 0,5 CPU e 512 MiB, e MinIO com 0,5 CPU e 512 MiB. A carga sobe em `POST /audit` e em `POST /audit/bulk` ate a latencia de commit ou a recusa por falta de maioria aparecer. A estimativa de custo usa o disco, a CPU e a memoria observados nessa execucao.

## 7. Débitos aceitos

- Sem leitura de eventos. O dado confirmado no bucket e lido no Parquet, depois do merge.
- Sem autenticacao nas rotas.
- Sem deduplicacao no cluster. Reenvio depois de commit cuja resposta se perdeu pode gravar o evento de novo.
- O teste registra o limite medido. Ele nao promete uma vazao de producao.
- Cada chamada do data plane espera dois commits, um do request e um da response.
- O custo nao vira preco de nuvem nesta entrega. Fica o recurso observado no compose.

## 8. Questões em aberto

Nenhuma.
