# language: pt
@spec-002
Funcionalidade: Control Plane autenticado como porta de entrada do cluster
  Para o projeto que grava auditoria
  Quero entrar no cluster pelo Control Plane com Basic Auth
  Para que a escrita do projeto nao use o HTTP aberto do no

  Contexto:
    Dado um Control Plane com CONTROL_PROJECTS {"local":[{"user":"local","pass":"local"},{"user":"local-2","pass":"local-2"}]}
    E CONTROL_NODES com os nos node-a e node-b

  @002-01
  Cenário: Ping próprio responde 200 e pong sem autenticação
    Quando o cliente envia GET /ping ao Control Plane sem Authorization
    Então a resposta e 200
    E o corpo e pong
    E nenhum no recebe a chamada

  @002-02
  Cenário: Escrita autenticada com o primeiro par retorna a resposta do nó
    Dado que o no escolhido responde 201 e {"index":1}
    Quando o cliente envia POST /audit ao Control Plane com user "local" e pass "local"
    Então a resposta e 201
    E o corpo e {"index":1}

  @002-03
  Cenário: Escrita autenticada com o segundo par do mesmo projeto retorna a resposta do nó
    Dado que o no escolhido responde 201 e {"index":2}
    Quando o cliente envia POST /audit ao Control Plane com user "local-2" e pass "local-2"
    Então a resposta e 201
    E o corpo e {"index":2}

  @002-04
  Cenário: Escrita sem Authorization retorna 401 e não chama o nó
    Quando o cliente envia POST /audit ao Control Plane sem Authorization
    Então a resposta e 401
    E o corpo e unauthorized
    E o header WWW-Authenticate e Basic realm="auditory"
    E nenhum no recebe a chamada

  @002-05
  Cenário: Escrita com pass incorreto retorna 401 e não chama o nó
    Quando o cliente envia POST /audit ao Control Plane com user "local" e pass "errada"
    Então a resposta e 401
    E o corpo e unauthorized
    E nenhum no recebe a chamada

  @002-06
  Cenário: Escrita com user desconhecido retorna 401 e não chama o nó
    Quando o cliente envia POST /audit ao Control Plane com user "outro" e pass "local"
    Então a resposta e 401
    E o corpo e unauthorized
    E nenhum no recebe a chamada

  @002-07
  Cenário: Bulk autenticado retorna a resposta do nó
    Dado que o no escolhido responde 201 e {"first_index":1,"last_index":2}
    Quando o cliente envia POST /audit/bulk ao Control Plane com user "local" e pass "local"
    Então a resposta e 201
    E o corpo e {"first_index":1,"last_index":2}

  @002-08
  Cenário: Ping com Basic Auth válido é encaminhado ao nó
    Dado que o no escolhido responde 200 e pong
    Quando o cliente envia GET /ping ao Control Plane com user "local" e pass "local"
    Então a resposta e 200
    E o corpo e pong
    E o no escolhido recebe GET /ping

  @002-09
  Cenário: Ping com Authorization inválido retorna 401
    Quando o cliente envia GET /ping ao Control Plane com user "local" e pass "errada"
    Então a resposta e 401
    E o corpo e unauthorized
    E nenhum no recebe a chamada

  @002-10
  Cenário: Rota manual sem auth retorna 401
    Quando o cliente envia POST /manual-backup ao Control Plane sem Authorization
    Então a resposta e 401
    E o corpo e unauthorized
    E nenhum no recebe a chamada

  @002-11
  Cenário: Rota manual com auth retorna 404 e não chama o nó
    Quando o cliente envia POST /manual-backup ao Control Plane com user "local" e pass "local"
    Então a resposta e 404
    E o corpo e not found
    E nenhum no recebe a chamada

  @002-12
  Cenário: O nó não recebe o header Authorization
    Quando o cliente envia POST /audit ao Control Plane com user "local" e pass "local"
    Então o no escolhido recebe POST /audit sem o header Authorization

  @002-13
  Cenário: O JSON de auditoria chega ao nó sem reescrita
    Quando o cliente envia POST /audit ao Control Plane com user "local", pass "local" e key "user:123"
    Então o no escolhido recebe o mesmo JSON
    E a key continua "user:123"

  @002-14
  Cenário: A chamada seguinte vai ao próximo nó do rodízio
    Quando o cliente envia POST /audit autenticado ao Control Plane
    E o cliente envia outro POST /audit autenticado ao Control Plane
    Então a primeira chamada chega em node-a
    E a segunda chamada chega em node-b

  @002-15
  Cenário: Falha de conexão tenta o próximo nó
    Dado que node-a recusa a conexao
    E que node-b responde 201 e {"index":3}
    Quando o cliente envia POST /audit autenticado ao Control Plane
    Então a resposta e 201
    E o corpo e {"index":3}
    E node-b recebe a chamada

  @002-16
  Cenário: Espera acima de 6s retorna 503 e não tenta outro nó
    Dado que node-a aceita a conexao e nao responde em 6s
    Quando o cliente envia POST /audit autenticado ao Control Plane
    Então a resposta e 503
    E o corpo e cluster unavailable
    E node-b nao recebe a chamada

  @002-17
  Cenário: Nenhum nó aceita conexão retorna 503 e cluster unavailable
    Dado que node-a e node-b recusam a conexao
    Quando o cliente envia POST /audit autenticado ao Control Plane
    Então a resposta e 503
    E o corpo e cluster unavailable

  @002-18
  Cenário: 409 do nó volta ao projeto sem outro nó
    Dado que node-a responde 409 e commit unavailable
    Quando o cliente envia POST /audit autenticado ao Control Plane
    Então a resposta e 409
    E o corpo e commit unavailable
    E node-b nao recebe a chamada

  @002-19
  Cenário: 400 do nó volta ao projeto
    Dado que node-a responde 400
    Quando o cliente envia POST /audit autenticado ao Control Plane com corpo "invalid-json"
    Então a resposta e 400
    E node-a recebe o corpo "invalid-json"

  @002-20
  Cenário: CONTROL_PROJECTS ausente impede a subida
    Quando o Control Plane sobe sem CONTROL_PROJECTS
    Então o processo encerra
    E a porta HTTP nao abre

  @002-21
  Cenário: CONTROL_PROJECTS com JSON inválido impede a subida
    Quando o Control Plane sobe com CONTROL_PROJECTS "invalid-json"
    Então o processo encerra
    E a porta HTTP nao abre

  @002-22
  Cenário: User repetido impede a subida
    Quando o Control Plane sobe com CONTROL_PROJECTS {"local":[{"user":"local","pass":"a"}],"outro":[{"user":"local","pass":"b"}]}
    Então o processo encerra
    E a porta HTTP nao abre

  @002-23
  Cenário: User ou pass vazio impede a subida
    Quando o Control Plane sobe com CONTROL_PROJECTS {"local":[{"user":"local","pass":""}]}
    Então o processo encerra
    E a porta HTTP nao abre

  @002-24
  Cenário: CONTROL_NODES ausente impede a subida
    Quando o Control Plane sobe sem CONTROL_NODES
    Então o processo encerra
    E a porta HTTP nao abre

  @002-25
  Cenário: Data plane continua gravando no nó sem passar pelo Control Plane
    Dado o data plane com AUDIT_URL de um no
    Quando o cliente chama o data plane
    Então o no recebe POST /audit do data plane
    E o Control Plane nao recebe essa chamada

  @002-26
  Cenário: Carga chama o Control Plane com Basic Auth
    Dado LOAD_URL do Control Plane, LOAD_USER "local" e LOAD_PASS "local"
    Quando a carga envia POST /audit
    Então o Control Plane recebe a chamada com Basic Auth
    E a resposta commitada e 201

  @002-27
  Cenário: Projeto sem par impede a subida
    Quando o Control Plane sobe com CONTROL_PROJECTS {"local":[]}
    Então o processo encerra
    E a porta HTTP nao abre
