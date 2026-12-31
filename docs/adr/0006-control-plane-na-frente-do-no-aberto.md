# 0006 — Control Plane na frente do nó aberto

- **Status:** Aceita
- **Data:** 2026-12-30
- **RFC:** [RFC 002](../rfc/002-control-plane-auth.md)
- **Spec:** [002](../specs/002-control-plane-auth.md)
- **Issue:** https://github.com/IsaacDSC/auditory/issues/5

O projeto passa a entrar no cluster pelo Control Plane, com Basic Auth. O HTTP do nó continua sem autenticação na rede interna, para o data plane e para a operação manual. A porta pública autentica. Quem alcança o nó por dentro ainda grava sem credencial.

## Opções consideradas

- Control Plane autenticado na frente, com o nó aberto na rede interna.
- Manter o nó publicado e sem autenticação, com o Control Plane só como entrada a mais.
- Exigir autenticação também no nó.

## Consequências

`localhost:8080` deixa de publicar o nó e passa a publicar o Control Plane. O data plane continua chamando o nó sem Basic Auth. A proteção vale para quem entra pela porta do projeto.
