# 0003 — Cluster nao deduplica

- **Status:** Aceita
- **Data:** 2026-12-30
- **RFC:** [RFC 001](../rfc/001-sistema-distribuido-raft-wal-parquet.md)
- **Spec:** [001](../specs/001-sistema-distribuido-raft-wal-parquet.md)
- **Issue:** https://github.com/IsaacDSC/auditory/issues/3

`POST /audit` hoje responde `409` quando a chave `key-event_name-request_id-correlation_id` ainda esta na memoria do processo. No cluster essa memoria nao e compartilhada, e a deduplicacao replicada nao entrou nesta entrega. O reenvio do mesmo evento grava outro indice. A idempotencia fica no cliente.

## Opções consideradas

- Chave de idempotencia no log replicado, com `409` no reenvio.
- Sem deduplicacao no cluster.
- TTL em memoria em cada no.

## Consequências

O sucesso de `POST /audit` devolve `index`, nao `idempotency_key`. Resposta perdida depois do commit pode duplicar o evento se o cliente repetir a chamada.
