---
name: implement-from-spec
description: Implementa no código do auditory o que a spec de docs/specs já fechou, depois dos testes de TDD, e repete até os testes e o make ci passarem. Use quando o usuário pedir para implementar a spec, codar a spec, ou rodar /implement-spec ou /implement-from-spec.
argument-hint: número ou caminho da spec
when-to-use: implementar spec, implementar a spec, codar a spec, /implement-spec
---

# Implementar a partir da spec

A spec é o contrato. O código segue a seção 6 e os contratos da seção 5. Os testes dos cenários já existem e falham, porque `/tdd` rodou antes.

Pedido: `$ARGUMENTS`

## Passos

1. Resolva o arquivo: número `NNN`, caminho `.md`, ou caminho `.feature`. Leia o par `docs/specs/NNN-....md` e `docs/specs/NNN-....feature`.
2. Se o status não for `Pronta para implementar`, ou se a seção 10 tiver pergunta aberta, pare e mostre o que falta. Não complete o contrato no código.
3. Se algum cenário `@NNN-NN` ainda não tiver teste, pare e peça `/tdd` com o mesmo número.
4. Se o PR em draft desta entrega já existir, implemente na branch dele. Não abra outro PR e não tire o draft.
5. Leia `AGENTS.md` e os arquivos citados na seção 6.
6. Implemente só o que a spec descreve. Rota nova do control-plane entra no `main.go` desse binário, com o padrão que o handler devolve. O data-plane continua um proxy: mudança de auditoria HTTP passa pelos callbacks de request e response.
7. Se o código atual impedir um detalhe da spec, pare e diga o conflito. Não mude a spec em silêncio.
8. Atualize `README.md` e `AGENTS.md` somente quando a seção 6 pedir.
9. Rode os testes dos cenários: `go test -v -race ./...`. Se a interface mockada mudou, rode `make mocks` antes. Se falhar, corrija o código e rode de novo. Se a mesma falha voltar, pare e pergunte.
10. Com os testes dos cenários verdes, rode `make ci` na raiz. Se falhar, corrija e rode de novo. Não marque a spec como implementada com `make ci` vermelho.
11. Quando todos os cenários tiverem teste passando e `make ci` estiver verde, mude o status da spec para `Implementada`.
12. Responda em português com os arquivos alterados, o resultado dos testes e o resultado de `make ci`. Deixar o PR para review é a última etapa de `/run`, depois da confirmação.
