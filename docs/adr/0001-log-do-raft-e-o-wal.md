# 0001 — Log do Raft e o WAL

- **Status:** Aceita
- **Data:** 2026-12-30
- **RFC:** [RFC 001](../rfc/001-sistema-distribuido-raft-wal-parquet.md)
- **Spec:** [001](../specs/001-sistema-distribuido-raft-wal-parquet.md)
- **Issue:** https://github.com/IsaacDSC/auditory/issues/3

O cluster precisa de um registro duravel em cada no para depois mergear e publicar Parquet. O log persistido do hashicorp/raft e esse WAL, em `data/<node-id>/`. Um segundo arquivo de auditoria poderia divergir do commit, e reimplementar o armazenamento do Raft aumentaria o risco de consenso.

## Opções consideradas

- Log do Raft como WAL.
- Log do Raft mais um WAL de auditoria appendado depois do commit.
- WAL proprio no lugar do armazenamento da biblioteca.

## Consequências

O merge le entradas comprometidas do log da biblioteca. O no nao grava `tmp/<key>.json` neste caminho.
