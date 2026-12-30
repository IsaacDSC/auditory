# Carga e custo local

## Limite medido

limite medido: 200 req/s
A lideranca permaneceu no no 1 durante a medicao.

A maior taxa em que todas as escritas da etapa foram commitadas: 200 req/s.

Ultima etapa: requests 600, success 1.00, latencia media 22.384906ms.

## Recurso observado

CPU media, memoria maxima e disco de cada no e do MinIO.

| Servico | CPU | memoria | disco |
| --- | --- | --- | --- |
| node1 | 14.20% | 16.68 MiB | 1.39 MiB |
| node2 | 6.64% | 11.31 MiB | 0.72 MiB |
| node3 | 7.02% | 11.22 MiB | 0.72 MiB |
| node4 | 6.21% | 11.80 MiB | 0.72 MiB |
| node5 | 6.34% | 11.18 MiB | 0.72 MiB |
| MinIO | 2.06% | 72.16 MiB | 0.52 MiB |

total: CPU 42.47%, memoria 134.35 MiB, disco 4.80 MiB. O total e a soma dos 5 nos mais o MinIO.

Custo operacional local: a conta usa o CPU, a memoria e o disco observados. Nao ha preco de nuvem.
