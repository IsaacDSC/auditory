# 0002 — gRPC so no encaminhamento

- **Status:** Aceita
- **Data:** 2026-12-30
- **RFC:** [RFC 001](../rfc/001-sistema-distribuido-raft-wal-parquet.md)
- **Spec:** [001](../specs/001-sistema-distribuido-raft-wal-parquet.md)
- **Issue:** https://github.com/IsaacDSC/auditory/issues/3

A issue pede gRPC entre lider e followers. O consenso usa hashicorp/raft no transporte da propria biblioteca, em `NODE_RAFT_ADDR`. O gRPC, em `NODE_GRPC_ADDR`, encaminha `Append` e `Publish` quando a chamada HTTP chega num follower. Trocar o transporte do consenso por gRPC customizado ficou de fora para nao adaptar a eleicao e a replicacao nesta entrega.

## Opções consideradas

- gRPC tambem como transporte do Raft.
- Raft no transporte da biblioteca e gRPC so no encaminhamento.
- gRPC no encaminhamento, sem contrato proprio alem disso.

## Consequências

Cada no abre dois canais internos. A replicacao do log nao passa pelo proto de encaminhamento.
