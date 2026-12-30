# 0005 — Proxy falha fechado

- **Status:** Aceita
- **Data:** 2026-12-30
- **RFC:** [RFC 001](../rfc/001-sistema-distribuido-raft-wal-parquet.md)
- **Spec:** [001](../specs/001-sistema-distribuido-raft-wal-parquet.md)
- **Issue:** https://github.com/IsaacDSC/auditory/issues/3

O data plane hoje registra falha de auditoria e conclui a chamada ao servico. No cluster, o request so segue ao servico depois do commit de `http_request`, e a response so volta ao cliente depois do commit de `http_response`. Se o cluster nao confirma, o proxy responde `503` e `audit commit failed`. A chamada auditada e o evento passam a ter o mesmo resultado.

## Opções consideradas

- Falha fechada, com um commit no request e outro na response.
- Manter a falha aberta e so registrar o erro.
- Confirmar um unico evento no fim da chamada.

## Consequências

Cada chamada do proxy espera dois commits. Sem maioria, o servico atras do proxy deixa de ser alcancado por esse caminho.
