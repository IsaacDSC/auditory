# Modelo da spec de implementação

Uma spec nova vive em `docs/specs/NNN-titulo-em-kebab.md`. O BDD vive no arquivo irmão `docs/specs/NNN-titulo-em-kebab.feature`. Os dois nascem juntos e descrevem a mesma entrega.

A primeira spec usa `001`. A próxima usa o próximo número livre, com três dígitos.

RFC continua em `docs/rfc/`. Toda issue nova passa por RFC. A RFC decide o desenho, o tradeoff e o contrato de alto nível. A spec traduz a RFC decidida em arquivos, assinaturas, rotas e cenários. Se a RFC ainda não estiver `Decidida`, a spec não começa.

## Cabeçalho

```markdown
# NNN — Título

- **Status:** Rascunho | Pronta para implementar | Implementada
- **Autor:** IsaacDSC
- **Data:** AAAA-MM-DD
- **RFC relacionada:** [RFC NNN](../rfc/NNN-....md) ou nenhuma
- **Specs relacionadas:** [NNN](NNN-....md) ou nenhuma
- **BDD:** [NNN-titulo-em-kebab.feature](NNN-titulo-em-kebab.feature)
```

`Rascunho` enquanto houver pergunta que muda arquivo, rota, campo, erro ou cenário. `Pronta para implementar` só quando a seção 10 estiver vazia ou cada item restante estiver marcado como débito aceito. `Implementada` depois que os testes dos cenários passarem, o código existir e `make ci` estiver verde.

## Seções obrigatórias

Use exatamente estes títulos, nesta ordem.

```markdown
## 1. Contexto e problema
## 2. Objetivos e não-objetivos
## 3. Solução
## 4. Fluxo
## 5. Contratos
## 6. Detalhes de implementação
## 7. Impactos
## 8. BDD
## 9. Rollout
## 10. Questões em aberto
## 11. Débitos aceitos
```

### 1. Contexto e problema

O comportamento atual, com caminho de arquivo e nome de função ou rota. O problema que a mudança resolve. Restrições que o código já impõe: dois binários, arquivo local em `tmp/` relativo ao diretório de execução, idempotência em memória, bucket S3/MinIO, e o data-plane que só grava o arquivo local.

### 2. Objetivos e não-objetivos

Objetivos verificáveis. Não-objetivos que alguém poderia esperar nesta entrega.

### 3. Solução

A solução escolhida em poucas frases. Sem alternativas longas: tradeoff de armazenamento ou de produto fica na RFC.

### 4. Fluxo

Um diagrama Mermaid de sequência ou de fluxo por comportamento principal. O visualizador usa Mermaid 10.2.3. Em diagrama de sequência, a mensagem não leva `;`, porque o Mermaid trata `;` como separador.

O diagrama mostra o contrato que o texto não precisa repetir. O texto guarda só o que o diagrama não mostra: rota, default, JSON, código de erro.

### 5. Contratos

Para cada rota nova ou alterada do control-plane:

- método e caminho reais, como o handler devolve hoje (`POST /audit`, `POST /manual-backup`, `POST /manual-store`, `GET /ping`)
- quem pode chamar
- status e corpo de sucesso
- status e corpo de cada erro explícito
- exemplo JSON

Para o data-plane: o que o proxy observa na request e na response, quais headers identificam o evento, e o que fica gravado.

Para cada env nova: prefixo (`APP_`, `BUCKET_` ou `TASKS_`), nome, default, valores aceitos, o que acontece se faltar.

Para cada mudança de arquivo local ou de objeto no bucket: caminho, chave e quando o dado sai do disco.

### 6. Detalhes de implementação

Esta seção é o roteiro do código. Cada item cita o arquivo que muda ou o arquivo novo.

Cubra, quando a mudança tocar o ponto:

- handler do control-plane e o registro em `cmd/control-plane/main.go`
- proxy e callbacks do data-plane
- service em `internal/backup`
- modelo em `internal/audit`
- store de arquivo, idempotência ou S3
- env em `internal/cfg/app.go`
- task em `cmd/control-plane/internal/tasks`
- mock gerado por `go generate`
- `README.md`, se o comportamento publicado mudar
- `AGENTS.md`, se a arquitetura ou o comando de teste mudar

Inclua assinatura Go quando a interface ou a função pública mudar. Inclua o caminho do arquivo e a chave do objeto quando a persistência mudar. Inclua a ordem das operações quando a ordem alterar o resultado: gravar o arquivo e só então marcar a idempotência, enviar ao bucket e só então apagar o arquivo local.

Não deixe "decidir na implementação". Se o arquivo, o nome, o default ou o erro ainda não estão fechados, isso é pergunta da seção 10, e o status permanece `Rascunho`.

### 7. Impactos

Breaking change de rota, JSON, env, arquivo local ou objeto no bucket. Auth. Falha e o que o cliente observa. Log. O que continua igual.

### 8. BDD

Não copie os cenários para o Markdown. Esta seção só aponta o `.feature` e lista os identificadores:

```markdown
O comportamento está em [NNN-titulo-em-kebab.feature](NNN-titulo-em-kebab.feature).

| ID | Cenário |
| --- | --- |
| NNN-01 | ... |
```

Cada objetivo da seção 2 e cada erro da seção 5 tem pelo menos um cenário. Cada cenário tem um identificador estável `NNN-NN`, usado depois no nome do teste em Go.

### 9. Rollout

Ordem de deploy entre control-plane, data-plane e env. Migração de dado, ou a frase de que não há migração. Rollback. O que quebra se só um lado subir.

### 10. Questões em aberto

Lista numerada. Cada item é uma pergunta que muda implementação ou cenário. Quando a resposta entrar nas seções 4 a 8, o item sai daqui.

### 11. Débitos aceitos

O que esta versão não faz, o risco aceito, e como isso será visto: log, métrica, teste, ou trabalho fora da aplicação.

## O que a spec não faz

- Não substitui a RFC quando a decisão de armazenamento ou de tradeoff ainda está aberta.
- Não descreve o código antigo como se fosse o contrato novo.
- Não deixa o BDD só em prosa.
- Não inventa rota, env ou default que o usuário não confirmou e que o código atual não obriga.
