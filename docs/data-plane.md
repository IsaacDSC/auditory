# Data plane

O data plane é um proxy HTTP. Ele fica na frente de um serviço e grava no cluster de auditoria o request e a response de cada chamada. O cliente passa a chamar o proxy. O proxy fala com o cluster e com o serviço de destino.

No ambiente local, o proxy escuta em `http://localhost:8082`. O nó 1 escuta em `http://localhost:8080`, sem auth. O Control Plane escuta em `http://localhost:8083` e exige Basic Auth. O data plane envia o evento a `http://node1:8080`. O destino do compose é o eco, que devolve o método, o caminho e o corpo recebidos.

## Para que serve

O cluster grava o evento que alguém envia em `POST /audit` ou `POST /audit/bulk`. Esse caminho serve quando a aplicação já conhece o evento de negócio, por exemplo `user.created`, e monta o JSON com `key`, `event_name`, `request_id` e `correlation_id`.

O data plane serve quando a auditoria precisa sair da chamada HTTP em si. O serviço de destino continua sendo um serviço HTTP. O cliente continua fazendo a mesma chamada. O proxy observa method, path, query, headers e body do request, espera o commit de `http_request`, encaminha a chamada, observa status, headers e body da response, espera o commit de `http_response` e só então devolve a resposta ao cliente.

Os dois eventos usam a mesma `key`, igual ao `X-Client-ID` ou `unknown`, e o mesmo `request_id` e `correlation_id`. Sem `X-Request-ID`, o proxy gera o id no formato `20060102150405.000000000` e encaminha esse header ao serviço. Sem `X-Correlation-ID`, a correlation fica `unknown`.

A gravação no cluster é síncrona. O cliente espera os dois commits. O evento enviado ao cluster é um JSON de auditoria: o body original entra no campo `data` desse JSON.

## Como a chamada acontece

1. O cliente chama o data plane.
2. O proxy monta `http_request` e faz `POST /audit` no `AUDIT_URL`.
3. O cluster responde `201` depois do commit na maioria.
4. O proxy encaminha o HTTP ao `TARGET_URL`.
5. O serviço responde.
6. O proxy monta `http_response` e faz outro `POST /audit`.
7. Depois do segundo `201`, o cliente recebe a resposta do serviço.

Se o cluster não devolver `201`, ou se o proxy não alcançar o `AUDIT_URL`, a resposta ao cliente é `503` e `audit commit failed`. Na falha do request, o serviço de destino não é chamado. Na falha da response, o serviço já executou e a resposta dele não volta ao cliente.

## Pontos positivos

- O serviço de destino não precisa conhecer o auditory nem montar evento de auditoria.
- O cliente HTTP também não precisa montar o JSON de `POST /audit`. A chamada que ele já faria é a fonte do evento.
- O request e a response da mesma chamada ficam ligados pelos mesmos ids.
- A chamada e o evento têm o mesmo resultado no caminho do proxy: sem commit, o cliente não recebe sucesso.
- Headers e query com nome listado em `APP_REPLACED_AUDIT` entram mascarados no evento. A comparação ignora maiúscula. No compose, a lista é `authorization`, e o valor vira uma sequência de asteriscos do mesmo tamanho.
- O proxy gera `X-Request-ID` quando o cliente não envia, então o evento ainda tem `request_id`.
- O mesmo proxy aceita qualquer método e qualquer caminho. `/orders` no compose é só um exemplo de chamada.

## Pontos negativos

- Cada chamada espera dois commits na maioria. A latência do proxy inclui a latência do cluster duas vezes.
- Sem maioria, ou com o cluster inacessível, o serviço de destino deixa de ser alcançado por esse caminho.
- Se o request já foi commitado e o serviço já respondeu, uma falha no commit da response devolve `503` ao cliente. O efeito no serviço permanece. Um reenvio pode repetir a operação no serviço e gravar outro par de eventos, porque o cluster não deduplica.
- O evento registra a conversa HTTP. Ele não registra o significado de negócio. `http_request` em `POST /orders` não diz, por si, que um pedido foi criado.
- O body do request e o body da response entram no log. Chamadas grandes aumentam o WAL e o Parquet.
- A máscara de header altera o mapa de headers do request antes do encaminhamento. O serviço de destino recebe o valor já mascarado. A máscara de query vale para o evento; a query encaminhada ao serviço permanece a original.
- A máscara da response não está implementada. Headers e body da response entram no evento como o serviço os devolveu.
- O proxy guarda o request em memória até a response, chaveado pelo `request_id`. Esse estado vale para o processo que recebeu a chamada.
- As rotas seguem sem autenticação. Quem alcança o proxy consegue disparar a chamada auditada.
- Esta entrega não expõe leitura. O `200` do proxy confirma que os dois eventos foram commitados. A consulta posterior fica no Parquet publicado pelo líder.
- O compose sobe um data plane. Esse processo fica no caminho de toda chamada auditada.

## Quando usar cada entrada

Use o data plane quando o sistema a auditar já fala HTTP e a equipe quer o registro da chamada sem alterar esse serviço.

Use `POST /audit` ou `POST /audit/bulk` quando a aplicação já decidiu o evento de negócio e quer gravá-lo ela mesma, com o `event_name` e o `data` que ela escolheu.

Os dois caminhos gravam no mesmo cluster. O proxy é um cliente de `POST /audit`.

## Caso de uso real

Uma empresa já opera um serviço de pedidos em `http://pedidos:8080`. O aplicativo do lojista chama `POST /orders` com o token no header `Authorization`. A operação precisa saber, depois, qual cliente chamou, qual pedido foi enviado e qual status o serviço devolveu. Alterar o serviço de pedidos para publicar evento de auditoria exigiria mudar um sistema que já está em produção.

A equipe coloca o data plane na frente desse serviço:

- `TARGET_URL=http://pedidos:8080`
- `AUDIT_URL` aponta para um nó do cluster
- `APP_REPLACED_AUDIT=authorization`

O aplicativo passa a chamar o data plane. Em `POST /orders`, o proxy grava `http_request` com a key do `X-Client-ID`, o path, o body do pedido e o `Authorization` mascarado. Depois do commit, encaminha a chamada ao serviço de pedidos. Quando o serviço responde `201`, o proxy grava `http_response` com o status e o body e só então devolve o `201` ao aplicativo.

Se o cluster estiver sem maioria, o aplicativo recebe `503` e `audit commit failed`. O pedido não segue ao serviço enquanto o request não estiver commitado. Se o pedido já tiver sido criado e o commit da response falhar, o aplicativo recebe `503` mesmo com o pedido criado; o reenvio fica a cargo do cliente, e o serviço de pedidos precisa tratar essa repetição.

Nesse desenho, o cluster continua sendo o lugar da gravação durável. O data plane é a porta de entrada de quem só quer chamar o serviço e deixar a chamada auditada.
