# Carga e custo local

## Limite medido

limite medido: 200 req/s
A lideranca permaneceu no no 1 durante a medicao.

A maior taxa em que todas as escritas da etapa foram commitadas: 200 req/s.

Ultima etapa: requests 602, success 1.00, latencia media 4.808089ms.

## Recurso observado

CPU media, memoria maxima e disco de cada no, do MinIO e do Control Plane.

| Servico | CPU | memoria | disco |
| --- | --- | --- | --- |
| node1 | 7.31% | 15.30 MiB | 1.39 MiB |
| node2 | 3.62% | 9.75 MiB | 0.73 MiB |
| node3 | 3.63% | 12.16 MiB | 0.73 MiB |
| node4 | 3.69% | 14.14 MiB | 0.73 MiB |
| node5 | 3.74% | 12.62 MiB | 0.73 MiB |
| MinIO | 0.54% | 152.00 MiB | 0.95 MiB |
| control-plane | 2.12% | 8.41 MiB | 0.00 MiB |

total: CPU 24.65%, memoria 224.38 MiB, disco 5.27 MiB. O total e a soma dos 5 nos, do MinIO e do Control Plane.

Custo operacional local: a conta usa o CPU, a memoria e o disco observados. Nao ha preco de nuvem.
