# auditory

Cluster de auditoria. Cada no em `cmd/node` replica o log com Raft. O log persistido e o WAL. O lider publica Parquet no bucket pelo SDK S3. O Control Plane e a entrada autenticada do projeto. O data plane confirma o request e a response no cluster antes de concluir a chamada.

## Subir

```sh
make run
```

- Control Plane: `http://localhost:8080`, Basic Auth `local` / `local`
- Data plane: `http://localhost:8082`
- MinIO: `http://localhost:9000`

O HTTP do no fica so na rede do compose. `POST /audit` e `POST /audit/bulk` no Control Plane respondem sucesso so depois do commit na maioria. `GET /ping` sem auth responde o processo. Com Basic Auth, o ping segue ao no.

So o no 1 sobe com `NODE_BOOTSTRAP=true`. Com o disco vazio, ele grava a configuracao inicial do Raft com os 5 membros de `NODE_PEERS`. Os nos 2 a 5 sobem com a flag em `false` e recebem essa configuracao pela replicacao. No restart, o log ja existe e o bootstrap nao se repete.

## Bruno

Abra a pasta `bruno/auditory` no Bruno e selecione o environment `local`. A collection cobre ping, escrita, reenvio, bulk, recusas, publicacao e o data plane.

## Carga

```sh
make load
```

O relatorio fica em `docs/perf/001-carga-e-custo.md`.
