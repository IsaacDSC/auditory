# auditory

Cluster de auditoria. Cada no em `cmd/node` replica o log com Raft. O log persistido e o WAL. O lider publica Parquet no bucket pelo SDK S3. O Control Plane e a entrada autenticada do projeto. O data plane confirma o request e a response no cluster antes de concluir a chamada.

## Subir

```sh
make run
```

- No 1 HTTP: `http://localhost:8080`, sem auth, para teste local
- Control Plane: `http://localhost:8083`, Basic Auth `local` / `local`
- Data plane: `http://localhost:8082`
- MinIO: `http://localhost:9000`

`POST /audit` e `POST /audit/bulk` respondem sucesso so depois do commit na maioria. No Control Plane, `GET /ping` sem auth responde o processo. Com Basic Auth, o ping segue ao no.

So o no 1 sobe com `NODE_BOOTSTRAP=true`. Com o disco vazio, ele grava a configuracao inicial do Raft com os 5 membros de `NODE_PEERS`. Os nos 2 a 5 sobem com a flag em `false` e recebem essa configuracao pela replicacao. No restart, o log ja existe e o bootstrap nao se repete.

## Bruno

Abra a pasta `bruno/auditory` no Bruno e selecione o environment `local`. As pastas de ping, escrita, recusas e publicacao chamam o no em `localhost:8080`, sem auth. A pasta `control-plane` chama `localhost:8083` com Basic Auth e o pedido segue ao no. O data plane continua em `localhost:8082`.

## Carga

```sh
make load
```

O relatorio fica em `docs/perf/001-carga-e-custo.md`.
