# 0007 — Não reenviar escrita depois da conexão

- **Status:** Aceita
- **Data:** 2026-12-30
- **RFC:** [RFC 002](../rfc/002-control-plane-auth.md)
- **Spec:** [002](../specs/002-control-plane-auth.md)
- **Issue:** https://github.com/IsaacDSC/auditory/issues/5

O cluster não deduplica. O Control Plane tenta o próximo nó só quando a conexão falha antes da resposta HTTP. Se o nó aceitou a conexão e a resposta não chega em 6s, a porta responde `503` e `cluster unavailable` e não reenvia a escrita. O primeiro nó ainda pode ter commitado o evento.

## Opções consideradas

- Reenviar só quando a conexão falha antes da resposta.
- Reenviar também depois do timeout e aceitar evento duplicado.
- Não tentar outro nó em nenhuma falha de rede.

## Consequências

A queda de um nó antes da conexão não derruba a escrita. Timeout depois do envio pode devolver `503` mesmo com o evento já commitado. O cliente que reenviar pode gravar outro índice.
