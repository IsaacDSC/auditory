# BDD da spec

O arquivo `docs/specs/NNN-titulo-em-kebab.feature` é a fonte do comportamento. Os testes saem dele antes do código, em Go. A spec Markdown aponta para esse arquivo e não repete os cenários.

## Idioma

Gherkin em português, com `# language: pt`.

Palavras-chave: `Funcionalidade`, `Contexto`, `Cenário`, `Esquema do Cenário`, `Exemplos`, `Dado`, `Quando`, `Então`, `E`, `Mas`.

## Estrutura

```gherkin
# language: pt
@spec-NNN
Funcionalidade: Título da entrega
  Para <quem>
  Quero <capacidade>
  Para que <resultado>

  Contexto:
    Dado <pré-condição comum a todos os cenários>

  @NNN-01
  Cenário: <comportamento observável>
    Dado <estado inicial>
    Quando <ação>
    Então <resultado observável>
    E <outro resultado observável>
```

## Regras dos cenários

- Um cenário descreve um comportamento observável: status HTTP, corpo, arquivo em `tmp/`, objeto no bucket, header ou query já mascarados, ou envio que deixa de acontecer.
- O título diz o resultado, não o nome da função.
- `Dado` prepara o estado. `Quando` é uma ação. `Então` é o que se observa.
- Valores concretos entram no cenário: chave, evento, header, status, campo JSON, env, caminho do objeto.
- As rotas atuais do control-plane não exigem auth. Se a spec introduzir auth, o cenário de sucesso e os cenários de recusa ficam separados.
- Erro explícito do contrato tem cenário próprio. `404` genérico não substitui um erro que a spec nomeou.
- Falha temporária e falha permanente ficam em cenários diferentes quando o contrato as trata de modo diferente.
- Não escreva passo de implementação (`Quando o service chama Upsert`). Escreva o que o cliente ou o operador faz e o que vê.
- Não use `;` dentro do texto do passo.
- Cada cenário leva a tag `@NNN-NN`. A tag é o identificador da tabela da seção 8 da spec. Não reutilize número. Cenário removido não libera o número para outro comportamento.
- `Esquema do Cenário` só quando a mesma regra vale para uma tabela pequena de entradas e o mesmo resultado, mudando só o valor.

## Cobertura mínima

Inclua cenário quando o contrato tiver o caso:

- fluxo principal de cada objetivo
- validação de entrada
- auth e permissão, se o contrato tiver
- recurso ausente
- erro explícito
- idempotência, retry ou duplicata, se o contrato falar disso
- limite (tamanho de corpo, TTL, janela de tempo, retenção)
- comportamento com a task ou o período desligado, se houver env de ativação
- control-plane e data-plane, quando os dois mudam: o cenário diz de qual lado é a observação

## Ligação com o teste

O teste gerado no TDD cita a tag no nome ou no comentário do caso, no formato `NNN-NN`. Um cenário pode virar mais de um teste quando control-plane e data-plane observam o mesmo comportamento em pacotes diferentes. Todo cenário tem pelo menos um teste. Todo teste novo desta entrega aponta para um cenário.
