# language: pt
@spec-001
Funcionalidade: Sistema distribuido de auditoria com Raft, WAL e Parquet
  Para o operador do auditory
  Quero gravar eventos num cluster com commit na maioria
  Para que o log confirmado sobreviva a queda da minoria e chegue ao bucket em Parquet

  Contexto:
    Dado um cluster de 5 nos com MinIO
    E o no 1 como lider

  @001-01
  Cenário: Escrita no lider retorna 201 e o indice
    Quando o cliente envia POST /audit ao no 1 com key "user:123", event_name "user.created", request_id "req-123" e correlation_id "corr-456"
    Então a resposta e 201
    E o corpo e {"index":1}

  @001-02
  Cenário: Escrita no follower retorna 201 e o indice
    Quando o cliente envia POST /audit ao no 2 com key "user:123", event_name "user.created", request_id "req-200" e correlation_id "corr-200"
    Então a resposta e 201
    E o corpo contem um index commitado pela maioria

  @001-03
  Cenário: JSON invalido retorna 400
    Quando o cliente envia POST /audit ao no 1 com corpo "invalid-json"
    Então a resposta e 400

  @001-04
  Cenário: Metadata incompleto retorna 400
    Quando o cliente envia POST /audit ao no 1 sem metadata.key
    Então a resposta e 400

  @001-05
  Cenário: Sem maioria a escrita retorna 409
    Dado que os nos 3, 4 e 5 estao parados
    Quando o cliente envia POST /audit ao no 1 com key "user:123", event_name "user.created", request_id "req-409" e correlation_id "corr-409"
    Então a resposta e 409
    E o corpo e commit unavailable

  @001-06
  Cenário: Commit acima de 5s retorna 409
    Dado que a maioria nao confirma o commit em 5s
    Quando o cliente envia POST /audit ao no 1 com key "user:123", event_name "user.created", request_id "req-timeout" e correlation_id "corr-timeout"
    Então a resposta e 409
    E o corpo e commit unavailable

  @001-07
  Cenário: Follower sem lider retorna 503
    Dado que o no 2 nao alcanca o lider
    Quando o cliente envia POST /audit ao no 2 com key "user:123", event_name "user.created", request_id "req-503" e correlation_id "corr-503"
    Então a resposta e 503
    E o corpo e leader unavailable

  @001-08
  Cenário: event_at ausente e preenchido no commit
    Dado que o horario UTC do lider e "2026-12-30T12:00:00Z"
    Quando o cliente envia POST /audit ao no 1 sem metadata.event_at
    Então a resposta e 201
    E a entrada commitada tem event_at "2026-12-30T12:00:00Z"

  @001-09
  Cenário: Reenvio do mesmo evento grava outro indice
    Dado que POST /audit com request_id "req-dup" e correlation_id "corr-dup" ja retornou index 1
    Quando o cliente reenvia o mesmo POST /audit
    Então a resposta e 201
    E o corpo e {"index":2}

  @001-10
  Cenário: Bulk commitado retorna o intervalo de indices
    Quando o cliente envia POST /audit/bulk ao no 1 com 3 eventos validos
    Então a resposta e 201
    E o corpo e {"first_index":1,"last_index":3}

  @001-11
  Cenário: Bulk com item invalido retorna 400 e nao grava
    Quando o cliente envia POST /audit/bulk ao no 1 com 2 eventos validos e 1 evento sem metadata.key
    Então a resposta e 400
    E nenhum dos 3 eventos entra no log

  @001-12
  Cenário: Bulk vazio retorna 400
    Quando o cliente envia POST /audit/bulk ao no 1 com events vazio
    Então a resposta e 400

  @001-13
  Cenário: Bulk com 101 eventos retorna 400
    Quando o cliente envia POST /audit/bulk ao no 1 com 101 eventos validos
    Então a resposta e 400

  @001-14
  Cenário: GET /ping retorna pong
    Quando o cliente envia GET /ping ao no 1
    Então a resposta e 200
    E o corpo e pong

  @001-15
  Cenário: Merge por tempo publica o Parquet
    Dado um POST /audit commitado com index 1
    E TASKS_MERGE_PERIOD igual a 30s
    Quando passam 30s
    Então o bucket contem audits/1-1.parquet
    E o objeto tem as colunas index, key, event_name, request_id, correlation_id, event_at e data

  @001-16
  Cenário: Merge por tamanho publica o Parquet
    Dado TASKS_MERGE_BYTES igual a 8388608
    E entradas commitadas ainda nao publicadas somando 8388608 bytes
    Quando o lider avalia o merge
    Então o bucket contem o Parquet desse intervalo de indices

  @001-17
  Cenário: WAL permanece ate o indice publicado
    Dado um POST /audit commitado com index 1
    E o upload do Parquet ainda nao confirmado
    Quando o no 2 consulta o proprio WAL
    Então a entrada de index 1 ainda esta no diretorio data/node2/

  @001-18
  Cenário: Manual backup no lider publica o Parquet
    Dado um POST /audit commitado com index 1
    Quando o operador envia POST /manual-backup ao no 1
    Então a resposta e 200
    E o corpo informa published true e object "audits/1-1.parquet"
    E o bucket contem audits/1-1.parquet

  @001-19
  Cenário: Manual store no follower encaminha ao lider
    Dado um POST /audit commitado com index 1
    Quando o operador envia POST /manual-store ao no 2
    Então a resposta e 200
    E o bucket contem o Parquet publicado pelo lider

  @001-20
  Cenário: Manual sem entrada nova retorna published false
    Dado que nao ha entrada commitada ainda nao publicada
    Quando o operador envia POST /manual-backup ao no 1
    Então a resposta e 200
    E o corpo e {"published":false}

  @001-21
  Cenário: Falha de upload retorna 500 e nao trunca o WAL
    Dado um POST /audit commitado com index 1
    E o MinIO recusa o PutObject
    Quando o operador envia POST /manual-backup ao no 1
    Então a resposta e 500
    E a entrada de index 1 ainda esta no WAL do no 1

  @001-22
  Cenário: Proxy confirma o request antes de chamar o servico
    Dado o data plane com TARGET_URL do eco e AUDIT_URL do no 1
    Quando o cliente chama o data plane com X-Client-ID "client-1", X-Request-ID "req-p1" e X-Correlation-ID "corr-p1"
    Então o cluster confirma http_request antes do eco receber a chamada
    E a resposta ao cliente e a response do eco

  @001-23
  Cenário: Proxy confirma a response antes de devolver ao cliente
    Dado o data plane com TARGET_URL do eco e AUDIT_URL do no 1
    Quando o cliente chama o data plane com X-Request-ID "req-p2" e X-Correlation-ID "corr-p2"
    Então o cluster confirma http_response antes da response voltar ao cliente
    E http_response repete request_id "req-p2" e correlation_id "corr-p2"

  @001-24
  Cenário: Falha no commit do request retorna 503 e nao chama o servico
    Dado o data plane com AUDIT_URL de um cluster sem maioria
    Quando o cliente chama o data plane
    Então a resposta e 503
    E o corpo e audit commit failed
    E o eco nao recebe a chamada

  @001-25
  Cenário: Falha no commit da response retorna 503 e nao devolve a response
    Dado que o commit de http_request conclui
    E o commit de http_response falha
    Quando o cliente chama o data plane
    Então a resposta e 503
    E o corpo e audit commit failed
    E a response do eco nao volta ao cliente

  @001-26
  Cenário: Proxy mascara header listado antes do cluster
    Dado APP_REPLACED_AUDIT contendo "authorization"
    Quando o cliente chama o data plane com header Authorization "Bearer secret"
    Então o evento http_request commitado leva Authorization mascarado

  @001-27
  Cenário: Proxy preenche ids ausentes
    Quando o cliente chama o data plane sem X-Client-ID, sem X-Request-ID e sem X-Correlation-ID
    Então o evento http_request commitado tem key "unknown"
    E correlation_id "unknown"
    E request_id gerado pelo proxy

  @001-28
  Cenário: Reinicio preserva o log do no
    Dado um POST /audit commitado com index 1
    Quando o no 1 reinicia com o diretorio data/node1/ ja preenchido
    Então o no 1 nao refaz o bootstrap
    E a entrada de index 1 continua no WAL

  @001-29
  Cenário: Carga registra o limite com o no 1 como lider
    Dado o compose com 5 nos a 0.5 CPU e 512 MiB
    E o no 1 como lider
    Quando make load executa POST /audit e POST /audit/bulk em localhost:8080
    Então docs/perf/001-carga-e-custo.md registra a maior taxa em que todas as escritas da etapa foram commitadas

  @001-30
  Cenário: Relatorio soma CPU, memoria e disco observados
    Dado que make load terminou
    Quando o relatorio docs/perf/001-carga-e-custo.md e lido
    Então ele registra CPU media, memoria maxima e disco de cada no e do MinIO
    E o total e a soma dos 5 nos mais o MinIO
