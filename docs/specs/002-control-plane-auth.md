# 002 — Control Plane autenticado como porta de entrada do cluster

- **Status:** Implementada
- **Autor:** IsaacDSC
- **Data:** 2026-12-30
- **RFC relacionada:** [RFC 002](../rfc/002-control-plane-auth.md)
- **Specs relacionadas:** [001](001-sistema-distribuido-raft-wal-parquet.md)
- **BDD:** [002-control-plane-auth.feature](002-control-plane-auth.feature)

## 1. Contexto e problema

O cluster sobe em `cmd/node`. `cmd/node/main.go` registra `POST /audit`, `POST /audit/bulk`, `POST /manual-backup`, `POST /manual-store` e `GET /ping`. Nenhuma dessas rotas verifica autenticação. O compose publica o HTTP do nó 1 em `localhost:8080`.

O data plane sobe em `cmd/data-plane/main.go`. Ele exige `TARGET_URL` e `AUDIT_URL`, lê `PORT` com default `8080` e envia `http_request` e `http_response` para `AUDIT_URL`. O compose publica esse proxy em `localhost:8082` e aponta `AUDIT_URL` para `http://node1:8080`.

`make load` chama `POST /audit` e `POST /audit/bulk` em `LOAD_URL`, com default `http://localhost:8080`. A espera inicial faz `GET /ping` nesse endereço. O relatório em `docs/perf/001-carga-e-custo.md` soma CPU, memória e disco dos 5 nós e do MinIO.

A RFC 002 decidiu um Control Plane separado. O projeto entra por esse processo com Basic Auth. O nó continua sem autenticação na rede interna. O data plane continua falando com o nó. Hoje não existe `cmd/control-plane`.

## 2. Objetivos e não-objetivos

Objetivos:

- Subir o Control Plane em `cmd/control-plane`, separado do nó e do data plane.
- Exigir `CONTROL_PROJECTS` e `CONTROL_NODES`. Cadastro ausente, inválido ou com user repetido encerra o processo.
- Autenticar com Basic Auth as rotas encaminhadas e as rotas desconhecidas.
- Encaminhar `POST /audit`, `POST /audit/bulk` e `GET /ping` ao nó escolhido, sem reescrever o JSON e sem o header `Authorization`.
- Responder `GET /ping` próprio com `200` e `pong`, sem autenticação.
- Responder `401` e `WWW-Authenticate: Basic realm="auditory"` quando a credencial falta ou não confere.
- Fazer rodízio entre os nós. Tentar o próximo só quando a conexão falha antes da resposta HTTP.
- Responder `503` e `cluster unavailable` quando nenhum nó puder ser chamado, ou quando a resposta não chegar em 6s depois do envio.
- Publicar o Control Plane em `localhost:8083`. O nó 1 continua publicado em `localhost:8080`, sem auth, para o teste local.
- Fazer `make load` chamar o Control Plane com Basic Auth e incluir esse processo no relatório de recurso.

Não-objetivos:

- Módulo `async`.
- Autenticação no nó ou no data plane.
- Reescrever `key`, `X-Client-ID` ou o JSON de auditoria.
- Encaminhar `POST /manual-backup` e `POST /manual-store`.
- Leitura de eventos.
- Hash da senha e TLS.
- SDK de cliente.
- Deduplicar a escrita no cluster.

## 3. Solução

`cmd/control-plane` lê o cadastro JSON e a lista de nós, e só então escuta HTTP. `GET /ping` responde no próprio processo. As outras rotas exigem Basic Auth. Com credencial válida, `POST /audit`, `POST /audit/bulk` e `GET /ping` seguem ao próximo nó do rodízio. O nó devolve status, headers e corpo, e o Control Plane repassa essa resposta. O compose publica o Control Plane em `localhost:8083` e mantém o nó 1 em `localhost:8080` para o teste local sem auth. O data plane continua com `AUDIT_URL=http://node1:8080`.

## 4. Fluxo

```mermaid
sequenceDiagram
    participant Projeto
    participant ControlPlane as Control Plane
    participant No as No do cluster

    Projeto->>ControlPlane: GET /ping
    ControlPlane-->>Projeto: 200 e pong

    Projeto->>ControlPlane: POST /audit com Basic Auth
    alt credencial ausente ou inválida
        ControlPlane-->>Projeto: 401 unauthorized e WWW-Authenticate
    else credencial válida
        ControlPlane->>No: mesma chamada, sem Authorization
        alt o nó responde
            No-->>ControlPlane: status, headers e corpo
            ControlPlane-->>Projeto: a mesma resposta
        else conexão falha antes da resposta
            ControlPlane->>No: tenta o próximo nó
        else nenhum nó responde ou a espera passa de 6s
            ControlPlane-->>Projeto: 503 e cluster unavailable
        end
    end
```

O `GET /ping` próprio não chama o cluster. O `GET /ping` encaminhado é o ping do nó e exige Basic Auth. Nesta entrega, os dois respondem `200` e `pong`.

Rota fora das três encaminhadas, inclusive `POST /manual-backup` e `POST /manual-store`, responde `401` sem credencial válida. Com credencial válida, responde `404` e o nó não é chamado.

## 5. Contratos

### Rotas do Control Plane

`GET /ping`

- Sem `Authorization`: qualquer cliente. Sucesso `200` e corpo `pong`. O nó não é chamado.
- Com Basic Auth válido: a chamada segue ao nó. O sucesso é a resposta do nó, `200` e `pong`.
- Com `Authorization` inválido: `401`, corpo `unauthorized` e `WWW-Authenticate: Basic realm="auditory"`.

`POST /audit`

- Quem chama: projeto com Basic Auth de um par cadastrado.
- Sucesso: o status e o corpo do nó. Com commit, `201` e `{"index":<n>}`.
- O Control Plane não valida o JSON. JSON inválido ou metadata incompleto seguem ao nó, e a resposta do nó volta ao projeto. No nó, esses casos continuam `400`.
- Sem maioria, o nó responde `409` e `commit unavailable`. O Control Plane repassa essa resposta e não tenta outro nó.
- Follower sem líder: o nó responde `503` e `leader unavailable`. O Control Plane repassa e não tenta outro nó.

`POST /audit/bulk`

- Mesma autenticação e mesmo encaminhamento de `POST /audit`.
- Sucesso do nó: `201` e `{"first_index":<n>,"last_index":<m>}`.
- Lote vazio, lote acima de 100 e item inválido continuam sendo recusa do nó. O Control Plane repassa essa resposta.

`GET /ping` usa o mesmo caminho para as duas saúdes. Sem header `Authorization`, a resposta é o ping próprio: `200` e `pong`, sem chamar o nó. Com Basic Auth válido, a chamada segue ao nó e a resposta do nó volta ao projeto. Com `Authorization` presente e inválido, a resposta é `401` e o nó não é chamado.

Erros do Control Plane:

| Caso | Status | Corpo | Header |
| --- | --- | --- | --- |
| `Authorization` ausente, esquema diferente de Basic, user desconhecido ou pass incorreto | `401` | `unauthorized` | `WWW-Authenticate: Basic realm="auditory"` |
| Credencial válida em rota que não é `POST /audit`, `POST /audit/bulk` nem `GET /ping` | `404` | `not found` | nenhum de autenticação |
| Nenhum nó aceitou a conexão, ou a resposta não chegou em 6s | `503` | `cluster unavailable` | nenhum |

O corpo de erro segue `http.Error`: o texto e uma quebra de linha.

Exemplo de escrita:

```http
POST /audit HTTP/1.1
Authorization: Basic bG9jYWw6bG9jYWw=
Content-Type: application/json
X-Request-ID: req-1
X-Correlation-ID: corr-1

{"metadata":{"key":"user:123","event_name":"user.created","request_id":"req-1","correlation_id":"corr-1"},"data":{"name":"Ada"}}
```

O nó recebe o mesmo método, caminho, query, headers e corpo, sem `Authorization`. A resposta ao projeto conserva status, headers e corpo do nó.

### Env

| Env | Default | Valores aceitos | Se faltar ou for inválida |
| --- | --- | --- | --- |
| `CONTROL_PROJECTS` | nenhum | JSON objeto. Cada chave é o nome do projeto. O valor é uma lista de objetos com `user` e `pass` | o processo encerra na subida |
| `CONTROL_NODES` | nenhum | URLs HTTP separadas por vírgula, sem espaço obrigatório nas pontas | o processo encerra na subida |
| `PORT` | `8080` | porta sem `:` | usa o default |
| `LOAD_USER` | nenhum | user de um par cadastrado | `make load` encerra |
| `LOAD_PASS` | nenhum | pass desse user | `make load` encerra |

`CONTROL_PROJECTS` inválido:

- JSON que não é objeto
- objeto vazio
- projeto com lista vazia
- item sem `user` ou sem `pass`
- `user` ou `pass` vazio
- o mesmo `user` em dois itens, no mesmo projeto ou em projetos diferentes

`user` e `pass` comparam o valor exato. A senha pode conter `:`.

Exemplo:

```json
{"local":[{"user":"local","pass":"local"},{"user":"local-2","pass":"local-2"}]}
```

`CONTROL_NODES` inválido: lista vazia, item vazio ou URL que não seja HTTP ou HTTPS com host.

Exemplo do compose:

```text
CONTROL_NODES=http://node1:8080,http://node2:8080,http://node3:8080,http://node4:8080,http://node5:8080
```

### Compose, Bruno e carga

- O serviço `control-plane` usa a mesma imagem, o comando `/control-plane`, `0.5` CPU e `512M`.
- Publica `8083:8080`.
- `node1` continua publicando `8080:8080`, sem auth.
- `data-plane` continua com `AUDIT_URL=http://node1:8080` e publicação `8082:8080`.
- O cadastro local do compose é `{"local":[{"user":"local","pass":"local"}]}`.
- O Bruno de escrita, recusa, ping e publicação continua em `http://localhost:8080`, sem auth, apontando para o nó.
- A pasta `bruno/auditory/control-plane` chama `http://localhost:8083` com Basic Auth `local` / `local`.
- `POST /manual-backup` e `POST /manual-store` continuam no nó. O Control Plane não encaminha essas rotas.
- `make load` chama o Control Plane em `http://localhost:8083` com Basic Auth. A carga envia `LOAD_USER` e `LOAD_PASS`.
- A espera da carga faz `GET /ping` no Control Plane, sem auth, e continua conferindo pelos logs se o nó 1 é o líder.
- O relatório passa a incluir CPU média, memória máxima e disco do Control Plane. O disco desse processo é `0`, porque ele não monta `/data`. O total soma os 5 nós, o MinIO e o Control Plane.

## 6. Detalhes de implementação

- Criar `cmd/control-plane/main.go`. O processo lê `PORT`, `CONTROL_PROJECTS` e `CONTROL_NODES`. Não chama `cfg.InitConfig`. Encerra com log fatal se o cadastro ou a lista de nós for inválida. Escuta `:` mais a porta.
- Criar `cmd/control-plane/internal/auth/catalog.go`. `ParseProjects(raw string) (Catalog, error)` decodifica o JSON e aplica as recusas da seção 5. `Catalog.Accept(user, pass string) bool` compara user e pass. A comparação do pass usa `subtle.ConstantTimeCompare` depois de achar o user.
- Criar `cmd/control-plane/internal/forward/balancer.go`. `ParseNodes(raw string) ([]*url.URL, error)` lê `CONTROL_NODES`. O rodízio guarda o próximo índice em memória. `Next()` devolve o nó seguinte e avança o índice.
- Criar `cmd/control-plane/internal/handle/proxy.go`. O handler registra as rotas em `http.ServeMux` a partir do padrão que ele devolve, no mesmo estilo de `cmd/node`. `GET /ping` sem `Authorization` responde `pong`. Qualquer outra chamada sem Basic Auth válido responde `401`. Com auth válido, só `POST /audit`, `POST /audit/bulk` e `GET /ping` são encaminhados. Outra rota responde `404` e `not found`.
- O encaminhamento copia método, caminho, query, headers e corpo. Remove `Authorization` antes de chamar o nó. Usa `http.Client` com timeout de 6s. Erro de conexão antes da resposta HTTP tenta o próximo nó, até percorrer a lista uma vez a partir do nó escolhido. Timeout ou erro depois que a conexão já produziu espera de resposta não tenta outro nó e responde `503` com `cluster unavailable`. Resposta HTTP do nó é copiada ao projeto, com status, headers e corpo, e encerra a tentativa.
- `Dockerfile` compila `./cmd/control-plane` para `/control-plane`.
- `docker-compose.yml` adiciona `control-plane`, remove a publicação HTTP de `node1` e mantém o data plane apontando para `http://node1:8080`.
- `cmd/load/main.go` passa a enviar Basic Auth, exigir `LOAD_USER` e `LOAD_PASS`, e medir o container do Control Plane. `docs/perf/001-carga-e-custo.md` só muda quando `make load` rodar de novo.
- `bruno/auditory/environments/local.yml` e as requests de escrita, recusa e ping passam a usar o Control Plane e o Basic Auth local. As requests manuais deixam de apontar para o host.
- `README.md`, `AGENTS.md` e `docs/data-plane.md` passam a descrever o Control Plane como entrada autenticada do projeto, a porta `8080`, e o nó sem publicação no host. O data plane continua cliente HTTP do nó na rede interna.
- Não há mock novo se o handler depender de uma interface pequena do encaminhador. Se essa interface existir, `make mocks` gera o mock ao lado dela.
- Testes do catálogo, do rodízio e do handler ficam junto desses pacotes, com `httptest` para o nó falso. Teste de processo cobre a subida recusada.

Ordem na chamada autenticada:

1. Ler Basic Auth.
2. Recusar com `401` se o par não estiver no cadastro.
3. Recusar com `404` se a rota não for encaminhada.
4. Escolher o próximo nó.
5. Enviar a chamada sem `Authorization`.
6. Em falha de conexão, repetir o passo 5 no próximo nó ainda não tentado.
7. Copiar a resposta do nó, ou responder `503` e `cluster unavailable`.

## 7. Impactos

- `localhost:8080` continua sendo o nó, sem auth. O Control Plane fica em `localhost:8083` e responde `401` sem Basic Auth.
- `POST /audit` e `POST /audit/bulk` no nó continuam iguais na rede interna. O data plane não muda de contrato.
- A senha local do compose fica em texto na env do container.
- A carga deixa de medir a escrita direta no nó e passa a medir a porta autenticada.
- O relatório de recurso ganha a linha do Control Plane. O arquivo atual de perf só muda numa nova execução de `make load`.
- Log de subida inválida encerra o processo. Log de `401` não inclui a senha.

## 8. BDD

O comportamento está em [002-control-plane-auth.feature](002-control-plane-auth.feature).

| ID | Cenário |
| --- | --- |
| 002-01 | Ping próprio responde 200 e pong sem autenticação |
| 002-02 | Escrita autenticada com o primeiro par retorna a resposta do nó |
| 002-03 | Escrita autenticada com o segundo par do mesmo projeto retorna a resposta do nó |
| 002-04 | Escrita sem Authorization retorna 401 e não chama o nó |
| 002-05 | Escrita com pass incorreto retorna 401 e não chama o nó |
| 002-06 | Escrita com user desconhecido retorna 401 e não chama o nó |
| 002-07 | Bulk autenticado retorna a resposta do nó |
| 002-08 | Ping com Basic Auth válido é encaminhado ao nó |
| 002-09 | Ping com Authorization inválido retorna 401 |
| 002-10 | Rota manual sem auth retorna 401 |
| 002-11 | Rota manual com auth retorna 404 e não chama o nó |
| 002-12 | O nó não recebe o header Authorization |
| 002-13 | O JSON de auditoria chega ao nó sem reescrita |
| 002-14 | A chamada seguinte vai ao próximo nó do rodízio |
| 002-15 | Falha de conexão tenta o próximo nó |
| 002-16 | Espera acima de 6s retorna 503 e não tenta outro nó |
| 002-17 | Nenhum nó aceita conexão retorna 503 e cluster unavailable |
| 002-18 | 409 do nó volta ao projeto sem outro nó |
| 002-19 | 400 do nó volta ao projeto |
| 002-20 | CONTROL_PROJECTS ausente impede a subida |
| 002-21 | CONTROL_PROJECTS com JSON inválido impede a subida |
| 002-22 | User repetido impede a subida |
| 002-23 | User ou pass vazio impede a subida |
| 002-24 | CONTROL_NODES ausente impede a subida |
| 002-25 | Data plane continua gravando no nó sem passar pelo Control Plane |
| 002-26 | Carga chama o Control Plane com Basic Auth |
| 002-27 | Projeto sem par impede a subida |

## 9. Rollout

Subir primeiro os nós e o MinIO. Subir o Control Plane com `CONTROL_PROJECTS` e `CONTROL_NODES`. O data plane continua subindo com `AUDIT_URL` de um nó. Não há migração de dado.

Rollback: publicar de novo o HTTP do nó 1 em `localhost:8080` e parar o Control Plane. O cliente que já envia Basic Auth volta a chamar o nó sem esse header.

Se só o Control Plane subir e os nós não responderem, o ping próprio continua `200` e a escrita autenticada responde `503` e `cluster unavailable`. Se só os nós subirem, o data plane interno continua gravando, e a porta `8080` do host não atende o projeto.

## 10. Questões em aberto

Nenhuma.

## 11. Débitos aceitos

- A senha fica em texto em `CONTROL_PROJECTS`.
- O ambiente local usa Basic Auth em HTTP.
- O HTTP do nó continua sem autenticação na rede interna.
- O projeto autenticado pode gravar qualquer `key`.
- O rodízio pode escolher um follower.
- A carga espera o ping próprio do Control Plane. Esse ping não prova que o cluster aceita escrita. A conferência de líder continua nos logs do nó 1.
- O módulo `async` fica para depois.
