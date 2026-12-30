# Carga e custo local

## Limite medido

limite medido: 200 req/s
A lideranca permaneceu no no 1 durante a medicao.

A maior taxa em que todas as escritas da etapa foram commitadas: 200 req/s.

Ultima etapa: requests 600, success 1.00, latencia media 2.497603ms.

## Recurso observado

CPU media, memoria maxima e disco de cada no e do MinIO.

| Servico | CPU | memoria | disco |
| --- | --- | --- | --- |
| node1 | 8.84% | 15.36 MiB | 1.39 MiB |
| node2 | 3.61% | 11.41 MiB | 0.72 MiB |
| node3 | 3.68% | 11.37 MiB | 0.72 MiB |
| node4 | 3.50% | 9.41 MiB | 0.72 MiB |
| node5 | 3.55% | 11.43 MiB | 0.72 MiB |
| MinIO | 1.02% | 147.70 MiB | 0.65 MiB |

total: CPU 24.20%, memoria 206.68 MiB, disco 4.93 MiB. O total e a soma dos 5 nos mais o MinIO.

Custo operacional local: a conta usa o CPU, a memoria e o disco observados. Nao ha preco de nuvem.
