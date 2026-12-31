# RFC 002 — Control Plane autenticado como porta de entrada do cluster

- **Status:** Decidida
- **Autor:** IsaacDSC
- **Data:** 2026-12-30
- **Issue:** https://github.com/IsaacDSC/auditory/issues/5
- **Specs relacionadas:** [002](../specs/002-control-plane-auth.md)

## 1. Contexto

O cluster aceita escrita HTTP em qualquer nó. `POST /audit`, `POST /audit/bulk`, `POST /manual-backup`, `POST /manual-store` e `GET /ping` não verificam autenticação. O data plane é um processo separado: audita o request, chama o serviço de destino e audita a response, enviando cada evento a um nó por HTTP. O compose publica o nó 1 e o data plane. A carga local chama o nó publicado.

A issue 5 pede um Control Plane separado, no mesmo estilo do data plane. Ele é a porta de entrada dos projetos que precisam falar com o cluster. O primeiro módulo autentica com Basic Auth. Uma env cadastra vários projetos, e cada projeto pode ter vários pares `user:pass`. Depois da autenticação, a chamada segue ao cluster. O módulo `async` fica para depois. O caminho do data plane continua separado: esse projeto não passa pelo Control Plane.

## 2. Objetivo

- Subir o Control Plane como processo próprio, separado do nó e do data plane.
- Autenticar a chamada do projeto com Basic Auth antes de falar com o cluster.
- Cadastrar vários projetos em uma env JSON, com vários pares `user:pass` em cada projeto.
- Encaminhar ao cluster `POST /audit`, `POST /audit/bulk` e `GET /ping` depois da autenticação.
- Fazer o projeto entrar só pelo Control Plane. O HTTP do nó segue sem autenticação na rede interna.
- Distribuir as chamadas em rodízio entre os nós cadastrados.
- Medir a carga local pela porta do Control Plane, com Basic Auth.

## 3. Não-objetivo

- O módulo `async` não entra nesta entrega.
- O data plane não passa a autenticar pelo Control Plane. Ele continua falando com o cluster na rede interna.
- O Control Plane não vira nó do cluster e não guarda WAL.
- Esta entrega não cria leitura de eventos.
- O Control Plane não reescreve o JSON de auditoria e não grava o nome do projeto na `key` nem em `X-Client-ID`.
- `POST /manual-backup` e `POST /manual-store` não entram na porta do projeto.
- SDK de cliente fica fora desta entrega.
- O nó não passa a exigir autenticação.
- A senha não entra protegida por hash nesta entrega.

## 4. Tradeoffs

### Cadastro dos projetos

| Abordagem | Ganha | Perde | Exige da stack atual |
| --- | --- | --- | --- |
| Uma env com JSON | Vários projetos e vários pares cabem numa variável. A senha pode conter `:` e `,` | O valor da env deixa de ser uma lista simples | O processo lê e valida o JSON na subida |
| Uma env em texto delimitado | Cadastro curto para o caso pequeno | Senha com o separador quebra o cadastro | Parser próprio e regra de escape |
| Uma env por projeto | Isola o cadastro de cada projeto | A lista de projetos deixa de estar num lugar só | O processo descobre quais envs existem |

Escolha: uma env com JSON.

### Rotas da porta do projeto

| Abordagem | Ganha | Perde | Exige da stack atual |
| --- | --- | --- | --- |
| Encaminhar escrita e `GET /ping` | O projeto grava e consulta a saúde do cluster pela mesma porta | A publicação manual fica fora dessa porta | O Control Plane repassa essas três rotas |
| Encaminhar todas as rotas HTTP do nó | Um único endereço para projeto e operação | A publicação manual fica disponível a qualquer projeto autenticado | O Control Plane repassa também as rotas manuais |
| Encaminhar só as duas escritas | Superfície menor | O projeto não vê a saúde do cluster por essa porta | `GET /ping` fica só no nó |

Escolha: `POST /audit`, `POST /audit/bulk` e `GET /ping`, depois do Basic Auth. O Control Plane também responde um `GET /ping` próprio, sem autenticação, só para dizer que o processo está de pé.

### Exposição do nó

| Abordagem | Ganha | Perde | Exige da stack atual |
| --- | --- | --- | --- |
| Projeto entra só pelo Control Plane. O nó segue sem auth na rede interna | O Basic Auth passa a ser a porta do projeto | Quem alcança o nó na rede interna ainda grava sem credencial | O compose deixa de publicar o nó como entrada do projeto |
| Nó continua publicado e sem auth | Nada muda no acesso local atual | O Basic Auth do Control Plane pode ser contornado | O compose continua publicando o nó |
| Nó também exige autenticação | A rede interna também recusa chamada sem credencial | O data plane e o próprio Control Plane precisam de credencial para o nó | Nova autenticação no processo do nó |

Escolha: o projeto entra só pelo Control Plane. O nó permanece sem autenticação na rede interna.

### Identidade depois do Basic Auth

| Abordagem | Ganha | Perde | Exige da stack atual |
| --- | --- | --- | --- |
| Encaminhar a chamada sem reescrever o JSON | O contrato atual de auditoria continua no cliente | Um projeto autenticado pode gravar qualquer `key` | O Control Plane autentica e repassa |
| Gravar o nome do projeto na chamada | O evento passa a carregar o projeto | O Control Plane altera o contrato que o cliente enviou | Reescrita de header ou de JSON |
| Recusar `key` diferente do projeto | A `key` fica presa ao projeto | O cliente atual precisa alinhar `key` e projeto | Validação nova antes do encaminhamento |

Escolha: encaminhar método, caminho, query, headers e body sem reescrever o JSON. O header `Authorization` não segue até o nó.

### Recusa de autenticação

| Abordagem | Ganha | Perde | Exige da stack atual |
| --- | --- | --- | --- |
| `401` e `WWW-Authenticate: Basic` | É a recusa padrão de Basic Auth. O cluster não é chamado | O cliente vê que a porta pede Basic Auth | O Control Plane responde antes do encaminhamento |
| `401` sem `WWW-Authenticate` | A resposta não anuncia o esquema | Cliente e ferramenta precisam conhecer o esquema por fora | Mesma checagem, resposta mais seca |
| `403` | Não distingue ausência e credencial inválida | Foge do contrato usual de Basic Auth | O cliente trata outro status |

Escolha: `401`, header `WWW-Authenticate: Basic`, e o cluster não é chamado.

### Subida sem cadastro

| Abordagem | Ganha | Perde | Exige da stack atual |
| --- | --- | --- | --- |
| Não sobe | Uma porta sem projeto cadastrado não aceita chamada | O processo local exige a env desde o primeiro start | Encerrar na subida, como o data plane sem a URL obrigatória |
| Sobe e recusa tudo | O processo fica de pé para inspeção | A porta parece disponível e não autentica ninguém | Estado vazio em memória |
| Sobe e encaminha sem auth | Facilita o teste sem cadastro | A porta deixa de autenticar | Caminho sem Basic Auth |

Escolha: o processo não sobe quando o cadastro está ausente ou inválido. Usuário repetido no cadastro também impede a subida.

### Endereço do cluster

| Abordagem | Ganha | Perde | Exige da stack atual |
| --- | --- | --- | --- |
| Uma URL de um nó | Igual ao data plane. Qualquer nó aceita a escrita | Um nó concentra as chamadas do Control Plane | Uma URL obrigatória |
| Lista de nós com balanceamento | As chamadas se espalham pelos nós cadastrados | O Control Plane passa a escolher o nó | Lista obrigatória e política de escolha |
| Só o líder | Um salto a menos quando o líder é estável | O Control Plane precisa descobrir a troca de líder | Descoberta de líder |

Escolha: lista de nós, em rodízio. Se o nó escolhido não responder, o Control Plane tenta o próximo. Resposta HTTP do nó, inclusive `409` e `503`, volta ao projeto sem tentar outro nó. Se nenhum nó responder, o Control Plane responde `503` e `cluster unavailable`.

### Carga local

| Abordagem | Ganha | Perde | Exige da stack atual |
| --- | --- | --- | --- |
| Carga no Control Plane, com Basic Auth | Mede a porta que o projeto usa | A carga passa a incluir autenticação e um salto HTTP | A carga deixa de chamar o nó publicado |
| Carga no nó, pela rede interna | Mantém a medição atual do cluster | Não mede a porta do projeto | Publicar o nó só para a carga, ou chamar por dentro da rede |
| As duas cargas | Separa custo do cluster e custo da porta | Duas medições na mesma entrega | Manter os dois alvos |

Escolha: a carga local chama o Control Plane com Basic Auth.

## 5. Solução escolhida

Em 2026-12-30, IsaacDSC escolheu este desenho para a issue 5.

- O Control Plane sobe como processo separado, no mesmo estilo do data plane. O módulo desta entrega é a autenticação. O módulo `async` fica para depois.
- Uma env JSON cadastra vários projetos. Cada projeto tem vários pares `user:pass`. A senha fica em texto nessa env. O usuário é único no cadastro inteiro. Cadastro ausente, inválido ou com usuário repetido impede a subida.
- O projeto chama o Control Plane com Basic Auth. Credencial ausente ou inválida responde `401` e `WWW-Authenticate: Basic`, e o cluster não é chamado.
- Depois da autenticação, o Control Plane encaminha `POST /audit`, `POST /audit/bulk` e `GET /ping` sem reescrever o JSON e sem levar o header `Authorization` ao nó. A resposta do nó volta ao projeto.
- O Control Plane responde um `GET /ping` próprio, sem autenticação.
- O projeto não usa o HTTP do nó como entrada. O nó continua sem autenticação na rede interna. O data plane continua enviando o evento a um nó nessa rede.
- O Control Plane recebe a lista de nós e faz rodízio. Nó que não responde leva à tentativa no próximo. Nenhum nó respondendo vira `503` e `cluster unavailable`.
- A carga local passa a chamar o Control Plane com Basic Auth.

Riscos aceitos: senha em texto na env; Basic Auth em HTTP no ambiente local; nó ainda aberto na rede interna; projeto autenticado grava qualquer `key`; um salto HTTP a mais em toda chamada do projeto; rodízio pode cair num follower e pagar o encaminhamento ao líder.

## 6. Como

```mermaid
flowchart LR
    ProjectX[Projeto do Control Plane] --> ControlPlane[Control Plane]
    ControlPlane --> Cluster[Cluster]
    Cluster --> ControlPlane
    ProjectY[Projeto do data plane] --> DataPlane[Data plane]
    DataPlane --> Cluster
    Cluster --> DataPlane
```

```mermaid
sequenceDiagram
    participant Projeto
    participant ControlPlane as Control Plane
    participant No as No do cluster

    Projeto->>ControlPlane: GET /ping
    ControlPlane-->>Projeto: ping do processo, sem auth

    Projeto->>ControlPlane: POST /audit, POST /audit/bulk ou GET /ping com Basic Auth
    ControlPlane->>ControlPlane: confere user e pass no cadastro JSON
    alt credencial ausente ou inválida
        ControlPlane-->>Projeto: 401 e WWW-Authenticate Basic
    else credencial válida
        ControlPlane->>No: encaminha a chamada, sem Authorization, a um nó do rodízio
        alt o nó responde
            No-->>ControlPlane: resposta do nó
            ControlPlane-->>Projeto: a mesma resposta
        else nenhum nó responde
            ControlPlane-->>Projeto: 503 e cluster unavailable
        end
    end
```

O cadastro vive numa env JSON. Cada projeto tem vários pares `user:pass`. O usuário não se repete entre projetos. O processo não sobe se esse cadastro estiver ausente, inválido ou com usuário repetido.

Depois do Basic Auth, o Control Plane encaminha `POST /audit`, `POST /audit/bulk` e `GET /ping` sem reescrever o JSON e sem o header `Authorization`. A resposta do nó volta ao projeto, com o mesmo status e o mesmo corpo. Credencial ausente ou inválida responde `401` com `WWW-Authenticate: Basic`, e o nó não é chamado.

O `GET /ping` próprio do Control Plane responde sem autenticação e não chama o cluster.

O projeto não usa o HTTP do nó como entrada. O compose publica o Control Plane e deixa de publicar o nó como entrada do projeto. O nó continua sem autenticação na rede interna. O data plane continua enviando o evento a um nó nessa rede.

O Control Plane recebe a lista de nós e escolhe o próximo em rodízio. Se esse nó não responder, tenta o seguinte da lista. Resposta HTTP do nó volta ao projeto e não dispara outra tentativa. Se nenhum nó responder, a resposta é `503` e `cluster unavailable`.

A carga local chama o Control Plane com Basic Auth.

## 7. Débitos aceitos

- A senha fica em texto na env JSON. Quem lê o ambiente do processo lê a credencial.
- O ambiente local usa Basic Auth em HTTP. A credencial não vai protegida por TLS nesta entrega.
- O HTTP do nó continua sem autenticação na rede interna. Quem alcança o nó grava sem passar pelo Control Plane.
- O projeto autenticado pode gravar qualquer `key`. O Control Plane não prende o evento ao projeto.
- O rodízio pode escolher um follower. Essa chamada ainda paga o encaminhamento do follower ao líder.
- O módulo `async` não existe nesta entrega.

## 8. Questões em aberto

Nenhuma.
