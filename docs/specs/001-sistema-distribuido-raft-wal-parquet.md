# 001 — Sistema distribuido de auditoria com Raft, WAL e Parquet

- **Status:** Pronta para implementar
- **Autor:** IsaacDSC
- **Data:** 2026-12-30
- **RFC relacionada:** [RFC 001](../rfc/001-sistema-distribuido-raft-wal-parquet.md)
- **Specs relacionadas:** nenhuma
- **BDD:** [001-sistema-distribuido-raft-wal-parquet.feature](001-sistema-distribuido-raft-wal-parquet.feature)

## 1. Contexto e problema

`cmd/control-plane/main.go` registra `POST /audit`, `GET /ping`, `POST /manual-backup` e `POST /manual-store`. `AuditStore` em `cmd/control-plane/internal/handle/audit_store.go` decodifica `audit.DataAudit`, copia `X-Request-ID` e `X-Correlation-ID` para o metadata e chama `FileAudit.Save`. `Save`, em `internal/backup/file_audit.go`, recusa a chave `key-event_name-request_id-correlation_id` quando ela ainda esta na memoria e grava `tmp/<key>.json` via `DataFileStore.Upsert`. O sucesso atual e `201` com `idempotency_key` e `ttl` fixo `5min`. O conflito atual e `409`.

`Backup.Backup` e `Backup.Store`, em `internal/backup/bucket_backup.go`, leem esses JSON e chamam `S3BucketStore`, que grava `audits/YYYY-MM-DD.json` e `audits/<key>/YYYY-MM-DD.json`. As env do bucket estao em `internal/cfg/app.go`, prefixo `BUCKET_`, com default de MinIO em `http://localhost:9000`.

`cmd/data-plane/main.go` exige `TARGET_URL` e sobe `proxy.AuditProxy`. `HttpOnCallService.EnqueueRequest` guarda o request em memoria. `EnqueueResponse` grava um unico `http_audit` com o par. Falha de auditoria e so log: a chamada ao servico segue. O data plane nao chama `cfg.InitConfig`. O mascaramento le `APP_REPLACED_AUDIT` quando a config existe. O default atual desse campo e o texto `[REDACTED]`.

Nao ha consenso, gRPC, WAL de cluster nem Parquet. A issue 3 e a RFC 001 decidida pedem um cluster de 5 nos em que o log do Raft e o WAL, a escrita so confirma com a maioria, e o lider publica Parquet.

## 2. Objetivos e não-objetivos

Objetivos:

- Subir o no em `cmd/node` e formar cluster de 5 nos com hashicorp/raft.
- Aceitar `POST /audit` e `POST /audit/bulk` em qualquer no e responder sucesso so depois do commit na maioria.
- Encaminhar por gRPC a escrita e o merge manual que chegam num follower.
- Tratar o log persistido do Raft como WAL, em `data/<node-id>/`.
- O lider publica Parquet por tempo, por tamanho ou por rota manual, e o truncamento espera o indice publicado.
- O data plane confirma `http_request` antes de chamar o servico e `http_response` antes de devolver a response.
- Recusar escrita sem maioria com `409`.
- Medir o limite de carga com `make load` e gravar custo local em `docs/perf/001-carga-e-custo.md`.

Não-objetivos:

- Leitura de eventos.
- Autenticacao.
- Deduplicacao no cluster.
- Manter `cmd/control-plane` ou o JSON em `tmp/` e no bucket.
- Preco de nuvem.
- Vazao minima de producao.
- Segundo arquivo de WAL ao lado do log do Raft.

## 3. Solução

`cmd/node` e o processo do cluster. Cada no expoe HTTP, Raft e gRPC. O log do Raft fica em `data/<node-id>/` e e o WAL. `POST /audit` e `POST /audit/bulk` entram em qualquer no. O follower encaminha ao lider por gRPC. O lider so responde depois que a maioria gravou a entrada. O lider le as entradas comprometidas, escreve Parquet em `audits/<primeiro-indice>-<ultimo-indice>.parquet` pelo SDK S3 e replica o indice publicado. Cada no trunca o WAL ate esse indice.

`cmd/control-plane` sai do repositorio. `cmd/data-plane` deixa de gravar arquivo local: envia `http_request` e `http_response` para `AUDIT_URL` e falha fechado. O compose sobe 5 nos, MinIO, um eco e o data plane, com limite de CPU e memoria. `make load` mede o limite e o relatorio registra CPU, memoria e disco.

## 4. Fluxo

```mermaid
sequenceDiagram
    participant Cliente
    participant No as No HTTP
    participant Lider as Lider
    participant Maioria as Maioria
    participant Bucket as MinIO

    Cliente->>No: POST /audit
    No->>Lider: gRPC Append se nao for o lider
    Lider->>Maioria: entrada no log do Raft
    Maioria-->>Lider: commit
    Lider-->>No: index
    No-->>Cliente: 201 e index
    Lider->>Bucket: audits/primeiro-ultimo.parquet
    Lider->>Maioria: indice publicado
    Maioria-->>Lider: WAL truncado ate esse indice
```

```mermaid
sequenceDiagram
    participant Cliente
    participant Proxy as Data plane
    participant Eco as Servico
    participant No as Cluster

    Cliente->>Proxy: request
    Proxy->>No: POST /audit http_request
    No-->>Proxy: 201
    Proxy->>Eco: request
    Eco-->>Proxy: response
    Proxy->>No: POST /audit http_response
    No-->>Proxy: 201
    Proxy-->>Cliente: response do servico
```

`POST /audit/bulk` segue o primeiro diagrama e responde `first_index` e `last_index`. Sem maioria, ou se o commit passar de 5s, o no responde `409`. Se o follower nao alcanca o lider, responde `503`. No proxy, falha de commit responde `503`: no request, o eco nao e chamado; na response, a response do eco nao volta ao cliente.

## 5. Contratos

Nenhuma rota exige autenticacao.

### `POST /audit`

Quem chama: cliente HTTP ou o data plane.

Corpo: o JSON atual de `audit.DataAudit`. `X-Request-ID` e `X-Correlation-ID` completam `metadata.request_id` e `metadata.correlation_id` antes da validacao. Campos obrigatorios: `key`, `event_name`, `request_id`, `correlation_id`. `event_at` ausente e preenchido pelo lider com o horario UTC do commit, antes do append, e esse valor fica no log.

Sucesso: `201` e corpo `{"index":<indice>}\n`.

Erros:

| Caso | Status | Corpo |
| --- | --- | --- |
| JSON invalido | `400` | texto do erro de decode |
| metadata invalido | `400` | texto de `MetadataAudit.Validate` |
| commit sem maioria, ou commit acima de 5s | `409` | `commit unavailable` |
| follower nao encaminha ao lider | `503` | `leader unavailable` |

Exemplo:

```json
{
  "metadata": {
    "key": "user:123",
    "event_name": "user.created",
    "request_id": "req-123",
    "correlation_id": "corr-456",
    "event_at": "2026-12-30T12:00:00Z"
  },
  "data": { "name": "Ada" }
}
```

Reenviar o mesmo evento grava outra entrada e outro `index`. O cluster nao responde `409` por duplicata.

### `POST /audit/bulk`

Corpo: `{"events":[ ... ]}`. Cada item tem a mesma forma de `POST /audit`. Headers `X-Request-ID` e `X-Correlation-ID` completam cada item que estiver sem esses campos. Minimo 1 evento. Maximo 100.

Sucesso: `201` e corpo `{"first_index":<n>,"last_index":<m>}\n`. O lote e uma proposta. Os indices sao contiguos.

Erros:

| Caso | Status | Corpo |
| --- | --- | --- |
| JSON invalido, `events` ausente, lista vazia, mais de 100 itens, ou qualquer item com metadata invalido | `400` | texto do erro |
| commit sem maioria, ou commit acima de 5s | `409` | `commit unavailable` |
| follower nao encaminha ao lider | `503` | `leader unavailable` |

Um item invalido recusa o lote inteiro. Nada do lote entra no log.

### `GET /ping`

Sucesso: `200` e corpo `pong`. Igual ao handler atual.

### `POST /manual-backup` e `POST /manual-store`

Os dois caminhos disparam o mesmo merge e o mesmo upload no lider. O follower encaminha ao lider por gRPC e devolve o status e o corpo do lider.

Sucesso com publicacao: `200` e corpo `{"published":true,"first_index":<n>,"last_index":<m>,"object":"audits/<n>-<m>.parquet"}\n`.

Sucesso sem entrada nova: `200` e corpo `{"published":false}\n`.

Falha de upload ou de merge: `500` e texto do erro. O WAL nao e truncado.

Follower sem lider: `503` e `leader unavailable`.

### Data plane

`TARGET_URL` e `AUDIT_URL` sao obrigatorios. `PORT` default `8080`, escutado com prefixo `:`.

O proxy observa method, path, query, headers e body do request, e status, headers e body da response. `X-Client-ID` ausente vira `unknown`. `X-Request-ID` ausente e gerado com o horario no formato ja usado pelo proxy, `20060102150405.000000000`. `X-Correlation-ID` ausente vira `unknown`.

Antes do POST ao cluster, header e query cujo nome esta em `APP_REPLACED_AUDIT` sao mascarados. O default desse campo permanece `[REDACTED]`. A comparacao continua sem diferenciar maiuscula.

Evento de request:

- `metadata.key`: client id
- `metadata.event_name`: `http_request`
- `metadata.request_id` e `metadata.correlation_id`: os ids acima
- `data`: `method`, `path`, `query`, `headers`, `body`

Evento de response:

- mesmo `key`, `request_id` e `correlation_id`
- `metadata.event_name`: `http_response`
- `data`: `status_code`, `headers`, `body`

O request so segue para `TARGET_URL` depois do `201` de `http_request`. A response do servico so volta ao cliente depois do `201` de `http_response`. Qualquer outro resultado do cluster, ou falha de rede ate `AUDIT_URL`, faz o proxy responder `503` e o texto `audit commit failed`.

### Env do no

Prefixo `NODE_`.

| Env | Default | Se faltar |
| --- | --- | --- |
| `NODE_ID` | nenhum | o processo encerra na subida |
| `NODE_HTTP_ADDR` | `:8080` | usa o default |
| `NODE_RAFT_ADDR` | `:7000` | usa o default |
| `NODE_GRPC_ADDR` | `:7100` | usa o default |
| `NODE_PEERS` | nenhum | o processo encerra na subida |
| `NODE_DATA_DIR` | `data` | usa o default |
| `NODE_BOOTSTRAP` | `false` | usa o default |

`NODE_PEERS` e a lista `id=raftAddr=grpcAddr` separada por virgula, incluindo o proprio no. `NODE_BOOTSTRAP=true` so no no 1, e so quando `data/<node-id>/` ainda nao tem log. Reinicio com log existente nao refaz o bootstrap.

Prefixo `TASKS_`:

| Env | Default | Uso |
| --- | --- | --- |
| `TASKS_MERGE_PERIOD` | `30s` | janela do merge no lider |
| `TASKS_MERGE_BYTES` | `8388608` | bytes de entradas comprometidas ainda nao publicadas |

O merge dispara no que ocorrer primeiro.

Prefixo `BUCKET_`, defaults atuais mantidos: `BUCKET_NAME=auditory-bucket`, `BUCKET_ENDPOINT=http://localhost:9000`, `BUCKET_ACCESS_KEY_ID=minioadmin`, `BUCKET_SECRET_ACCESS_KEY=minioadmin`, `BUCKET_REGION=us-east-1`, `BUCKET_USE_PATH_STYLE=true`, `BUCKET_EXPIRES_STORE_DAYS=365`. O objeto Parquet usa `BUCKET_EXPIRES_STORE_DAYS`. `BUCKET_EXPIRES_BACKUP_DAYS` deixa de ser lido, porque o backup JSON sai.

O commit espera no maximo 5s. Esse limite nao tem env.

### Arquivo e bucket

WAL: diretorio `data/<node-id>/`, relativo ao diretorio de execucao. O compose monta um volume por no nesse diretorio.

Objeto: `audits/<primeiro-indice>-<ultimo-indice>.parquet`. Colunas: `index` int64, `key`, `event_name`, `request_id`, `correlation_id`, `event_at` timestamp UTC, `data` texto com o JSON do campo `data`.

O indice publicado entra no log depois do `PutObject` confirmado. Cada no trunca o WAL ate esse indice. Entrada ainda nao publicada permanece no WAL.

### Compose, carga e custo

Servicos: `node1` a `node5`, `minio`, `minio-init`, `echo`, `data-plane`.

- Cada no: `0.5` CPU e `512M`.
- MinIO: `0.5` CPU e `512M`.
- `node1` publica HTTP em `localhost:8080`. Raft `7000` e gRPC `7100` ficam na rede do compose.
- `node1` tem `NODE_BOOTSTRAP=true`.
- `echo` responde o request recebido.
- `data-plane` usa `TARGET_URL=http://echo:8080` e `AUDIT_URL=http://node1:8080`, e publica `8082`.

`make load` chama `POST /audit` e `POST /audit/bulk` em `http://localhost:8080` com Vegeta. A medicao so vale enquanto `node1` for o lider. Se a lideranca sair de `node1`, a medicao para e o relatorio registra a troca. O limite medido e a maior taxa em que todas as escritas daquela etapa ainda foram commitadas.

`docs/perf/001-carga-e-custo.md` registra, para cada no e para o MinIO, CPU media, memoria maxima e disco ao fim da carga. O total e a soma dos 5 nos mais o MinIO. O mesmo arquivo registra o limite medido. Nao ha conversao para preco de nuvem.

## 6. Detalhes de implementação

Ordem de escrita no lider, para `POST /audit` e `POST /audit/bulk`:

1. Validar JSON e metadata.
2. Se `event_at` estiver vazio, preencher com `clock.Now()`.
3. Append no log do Raft.
4. Esperar o commit da maioria, no maximo 5s.
5. So entao responder `201`.

O follower nao faz append local da escrita HTTP. Ele chama o lider por gRPC e devolve o status do lider.

Arquivos:

- Criar `cmd/node/main.go`. Le as env `NODE_`, `TASKS_` e `BUCKET_`. Sobe Raft, gRPC e HTTP. Encerra se `NODE_ID` ou `NODE_PEERS` faltar.
- Criar `cmd/node/internal/handle/audit.go` com `POST /audit`, `POST /audit/bulk`, `GET /ping`, `POST /manual-backup` e `POST /manual-store`. O registro continua devolvendo `(pattern, handler)`.
- Criar `internal/cluster` com o no Raft, o diretorio `data/<node-id>/`, o apply do log e o encaminhamento. Interface publica minima: `Append(ctx, entries) (first, last uint64, err error)` e `Publish(ctx) (PublishResult, error)`.
- Criar `proto/audit/v1/forward.proto` com `rpc Append` e `rpc Publish`. Gerar o codigo em `internal/cluster/forwardpb`.
- O transporte do Raft permanece o da hashicorp/raft, em `NODE_RAFT_ADDR`. O gRPC em `NODE_GRPC_ADDR` so encaminha `Append` e `Publish`.
- Criar `internal/store/parquet.go` e estender `internal/store/s3_bucket_store.go` com `PutParquet(ctx, key string, body []byte) error`. A chave e `audits/<primeiro>-<ultimo>.parquet`. Content type `application/vnd.apache.parquet`. Biblioteca `github.com/parquet-go/parquet-go`.
- O lider, na task de merge em `cmd/node/internal/tasks/merge.go`, le entradas comprometidas com indice maior que o ultimo publicado, monta o Parquet quando `TASKS_MERGE_PERIOD` vence ou quando os bytes pendentes atingem `TASKS_MERGE_BYTES`, faz `PutParquet`, e so depois faz append do indice publicado. Apply desse indice trunca o log ate ele.
- `Publish` manual usa o mesmo caminho, mesmo que a janela e o tamanho ainda nao tenham sido atingidos.
- Remover `cmd/control-plane` e os testes desse binario. Remover o uso de `tmp/<key>.json` neste caminho. `internal/store/data_file_store.go` e `internal/backup/file_audit.go` deixam de ser chamados pelos binarios desta entrega.
- `cmd/data-plane/main.go` passa a exigir `AUDIT_URL` e a chamar `cfg.InitConfig` para ler `APP_REPLACED_AUDIT`. `HttpOnCallService` em `internal/backup/http_on_call.go` deixa de gravar `DataFileStore`. `EnqueueRequest` faz `POST /audit` de `http_request` e so retorna nil depois do `201`. `EnqueueResponse` faz `POST /audit` de `http_response` e so retorna nil depois do `201`. O proxy em `cmd/data-plane/internal/proxy/server.go` deixa de engolir erro de auditoria: erro no request impede a chamada ao alvo; erro na response impede a copia da response ao cliente e responde `503` `audit commit failed`.
- `internal/audit/data_audit.go` permanece com `MetadataAudit.Validate`. `internal/audit/http_audit.go` ganha os payloads de request e de response usados em `data`.
- `internal/cfg/app.go` ganha a leitura das env `NODE_` no processo do no. O data plane le `APP_REPLACED_AUDIT` e as env `TARGET_URL`, `AUDIT_URL` e `PORT`.
- `docker-compose.yml` passa a descrever os servicos e os limites da secao 5.
- `Makefile` ganha `load`, que espera `node1` lider, roda Vegeta em `/audit` e `/audit/bulk` e escreve `docs/perf/001-carga-e-custo.md`.
- `go.mod` ganha `github.com/hashicorp/raft`, o transporte necessario, `google.golang.org/grpc`, `google.golang.org/protobuf`, `github.com/parquet-go/parquet-go` e `github.com/tsenart/vegeta/v12`.
- `README.md` e `AGENTS.md` passam a descrever `cmd/node`, o data plane com `AUDIT_URL`, o compose do cluster e `make load`.
- Interface nova de handler gera mock com `make mocks`.

Assinaturas novas:

```go
func Append(ctx context.Context, entries []audit.DataAudit) (first uint64, last uint64, err error)
func Publish(ctx context.Context) (PublishResult, error)

type PublishResult struct {
    Published  bool
    FirstIndex uint64
    LastIndex  uint64
    Object     string
}
```

Erro de maioria ou de timeout: `cluster.ErrCommitUnavailable`. Erro de lider inalcancavel: `cluster.ErrLeaderUnavailable`. O handler traduz o primeiro em `409` e o segundo em `503`.

## 7. Impactos

- `cmd/control-plane` deixa de existir. Quem subia esse binario passa a subir `cmd/node`.
- `POST /audit` deixa de devolver `idempotency_key` e `ttl`. Passa a devolver `index`.
- Reenvio do mesmo evento deixa de responder `409`. Grava outra entrada.
- `POST /manual-backup` e `POST /manual-store` deixam o corpo em texto e passam a devolver JSON do merge.
- O bucket deixa de receber JSON em `audits/YYYY-MM-DD.json` e `audits/<key>/YYYY-MM-DD.json`. Passa a receber Parquet em `audits/<primeiro>-<ultimo>.parquet`.
- `tmp/<key>.json` deixa de ser escrito por este caminho.
- O data plane passa a exigir `AUDIT_URL`. Falha de auditoria passa a responder `503` e a impedir a chamada ou a response.
- O evento unico `http_audit` vira `http_request` e `http_response`.
- Sem migracao do JSON antigo para o log novo.
- Auth continua ausente.
- Log: falha de commit, falha de encaminhamento, falha de upload e troca de lider.

## 8. BDD

O comportamento esta em [001-sistema-distribuido-raft-wal-parquet.feature](001-sistema-distribuido-raft-wal-parquet.feature).

| ID | Cenario |
| --- | --- |
| 001-01 | Escrita no lider retorna 201 e o indice |
| 001-02 | Escrita no follower retorna 201 e o indice |
| 001-03 | JSON invalido retorna 400 |
| 001-04 | Metadata incompleto retorna 400 |
| 001-05 | Sem maioria a escrita retorna 409 |
| 001-06 | Commit acima de 5s retorna 409 |
| 001-07 | Follower sem lider retorna 503 |
| 001-08 | event_at ausente e preenchido no commit |
| 001-09 | Reenvio do mesmo evento grava outro indice |
| 001-10 | Bulk commitado retorna o intervalo de indices |
| 001-11 | Bulk com item invalido retorna 400 e nao grava |
| 001-12 | Bulk vazio retorna 400 |
| 001-13 | Bulk com 101 eventos retorna 400 |
| 001-14 | GET /ping retorna pong |
| 001-15 | Merge por tempo publica o Parquet |
| 001-16 | Merge por tamanho publica o Parquet |
| 001-17 | WAL permanece ate o indice publicado |
| 001-18 | Manual backup no lider publica o Parquet |
| 001-19 | Manual store no follower encaminha ao lider |
| 001-20 | Manual sem entrada nova retorna published false |
| 001-21 | Falha de upload retorna 500 e nao trunca o WAL |
| 001-22 | Proxy confirma o request antes de chamar o servico |
| 001-23 | Proxy confirma a response antes de devolver ao cliente |
| 001-24 | Falha no commit do request retorna 503 e nao chama o servico |
| 001-25 | Falha no commit da response retorna 503 e nao devolve a response |
| 001-26 | Proxy mascara header listado antes do cluster |
| 001-27 | Proxy preenche ids ausentes |
| 001-28 | Reinicio preserva o log do no |
| 001-29 | Carga registra o limite com o no 1 como lider |
| 001-30 | Relatorio soma CPU, memoria e disco observados |

## 9. Rollout

Subir primeiro MinIO e os 5 nos. `node1` faz bootstrap. Subir o data plane depois que `GET /ping` responder nos nos. Nao ha migracao do JSON antigo.

Rollback: parar `cmd/node` e o data plane novo. O binario antigo nao volta sozinho, porque `cmd/control-plane` sai nesta entrega. Voltar exige o commit anterior.

Se so o data plane novo subir e o cluster nao estiver no `AUDIT_URL`, o proxy responde `503` e nao conclui a chamada auditada. Se so os nos subirem, `POST /audit` e `POST /audit/bulk` ja valem no cluster, e o proxy antigo continua gravando arquivo local.

## 10. Questões em aberto

Nenhuma.

## 11. Débitos aceitos

- Sem leitura, sem autenticacao e sem deduplicacao no cluster. Reenvio depois de resposta perdida grava outro indice.
- O custo fica em CPU, memoria e disco observados. Nao ha preco de nuvem.
- O teste de carga mede o limite com o no 1 como lider. Nao promete vazao de producao.
- Cada chamada do data plane espera dois commits.
- JSON ja gravado em `tmp/` e no bucket nao e importado para o log.
