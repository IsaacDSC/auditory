# 0004 — Lider publica o Parquet

- **Status:** Aceita
- **Data:** 2026-12-30
- **RFC:** [RFC 001](../rfc/001-sistema-distribuido-raft-wal-parquet.md)
- **Spec:** [001](../specs/001-sistema-distribuido-raft-wal-parquet.md)
- **Issue:** https://github.com/IsaacDSC/auditory/issues/3

Todo no guarda o WAL, e so o lider mergeia as entradas comprometidas e publica `audits/<primeiro-indice>-<ultimo-indice>.parquet`. Depois do upload confirmado, o indice publicado entra no log, e cada no trunca o WAL ate esse indice. Publicar em cada no duplicaria o objeto. Truncar pelo snapshot local poderia apagar entrada que o bucket ainda nao tem.

## Opções consideradas

- So o lider publica, e o truncamento espera o indice publicado.
- Cada no publica o proprio Parquet.
- Cada no trunca pelo snapshot local, sem esperar o bucket.

## Consequências

A troca de lider retoma o merge a partir do ultimo indice publicado. Falha de upload responde erro e deixa o WAL intacto.
