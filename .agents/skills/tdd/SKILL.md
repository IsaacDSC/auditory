---
name: tdd
description: Gera os testes do BDD da spec antes do código, um caso por cenário, e confirma que eles falham. Use quando o usuário pedir TDD, testes antes da implementação, ou rodar /tdd.
argument-hint: número ou caminho da spec
when-to-use: TDD, testes antes do código, casos de teste da spec, /tdd
---

# TDD a partir do BDD

O `.feature` é a fonte dos casos de teste. Esta etapa escreve os testes e os deixa falhando. O código de produção vem depois, em `/implement-spec`.

Pedido: `$ARGUMENTS`

Leia `.agents/skills/write-spec/references/bdd.md`.

## Passos

1. Resolva o par `docs/specs/NNN-....md` e `docs/specs/NNN-....feature`. Sem `.feature`, pare e peça `/spec`.
2. Se a spec não estiver `Pronta para implementar`, ou se a seção 10 tiver pergunta aberta, pare.
3. Leia os testes do pacote que a spec altera. Siga o estilo que já existe: `testing`, tabela quando o pacote já usa tabela, `httptest` no handler, mock `go.uber.org/mock` no service, `clock.SetNow` quando o pacote já fixa o tempo.
4. Não introduza Godog, Cucumber nem outra dependência. O repositório testa em Go.
5. Para cada tag `@NNN-NN`, escreva pelo menos um teste. O nome ou o comentário do caso contém `NNN-NN`. Um cenário observado no control-plane e no data-plane vira teste em cada lado.
6. O teste afirma o `Então` do cenário: status, corpo, erro, arquivo em `tmp/`, objeto no bucket, ou efeito que não acontece. Não afirme detalhe que o cenário e a spec não pedem.
7. Não altere código de produção nesta skill.
8. Rode os testes novos. Eles devem falhar porque o comportamento ainda não existe. Se um teste novo já passar, diga qual tag passou e por quê. Não marque a spec como implementada.
9. Rode `go test -v -race ./...`. Teste de S3 segue o pacote atual: mock de `S3Client` via `NewS3BucketStoreWithClient`, salvo se a spec pedir um teste contra o bucket.
10. Deixe o status em `Pronta para implementar`.
11. Responda em português com a tabela tag → teste, o comando que rodou, e a falha esperada de cada teste novo.

`/spec-tests` usa esta mesma skill. No fluxo novo, os testes nascem aqui, antes de `/implement-spec`.
