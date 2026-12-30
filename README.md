# auditory

Cluster de auditoria. Cada no em `cmd/node` replica o log com Raft. O log persistido e o WAL. O lider publica Parquet no bucket pelo SDK S3. O data plane confirma o request e a response no cluster antes de concluir a chamada.

## Subir

```sh
docker compose up -d --build
```

- No 1 HTTP: `http://localhost:8080`
- Data plane: `http://localhost:8082`
- MinIO: `http://localhost:9000`

`POST /audit` e `POST /audit/bulk` respondem sucesso so depois do commit na maioria.

## Carga

```sh
make load
```

O relatorio fica em `docs/perf/001-carga-e-custo.md`.
