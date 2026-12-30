# Carga e custo local

## Limite medido

limite medido: 200 req/s
A lideranca permaneceu no no 1 durante a medicao.

A maior taxa em que todas as escritas da etapa foram commitadas: 200 req/s.

Ultima etapa: requests 601, success 1.00, latencia media 2.706325ms.

## Recurso observado

CPU media, memoria maxima e disco de cada no e do MinIO.

| Servico | CPU | memoria | disco |
| --- | --- | --- | --- |
| node1 | 8.61% | 15.26 MiB | 1.39 MiB |
| node2 | 3.57% | 9.17 MiB | 0.73 MiB |
| node3 | 3.74% | 11.74 MiB | 0.73 MiB |
| node4 | 3.65% | 9.27 MiB | 0.73 MiB |
| node5 | 3.59% | 11.34 MiB | 0.73 MiB |
| MinIO | 1.02% | 151.70 MiB | 0.77 MiB |

total: CPU 24.17%, memoria 208.49 MiB, disco 5.06 MiB. O total e a soma dos 5 nos mais o MinIO.

Custo operacional local: a conta usa o CPU, a memoria e o disco observados. Nao ha preco de nuvem.
