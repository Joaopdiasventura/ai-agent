# Desempenho e Profiling

[Índice da documentação](./README.md) | [English](../en/performance.md)

## Comandos reproduzíveis

Os benchmarks usam perguntas determinísticas e o embedder local `feature-hash-token-v1`. Eles não chamam providers externos de geração ou embedding. A preparação fica fora dos benchmarks Go de execução contínua, exceto quando o benchmark mede explicitamente a construção do índice.

```bash
# Análise da query, retrieval, ranking, resposta completa e HTTP concorrente
go test ./internal/query ./internal/retrieval ./internal/ranking ./internal/agent ./server \
  -run '^$' \
  -bench 'Benchmark(QueryAnalysis|LexicalRetrieval|VectorRetrieval|HybridRetrieval|HybridRanking|ServiceAnswer|HTTPConcurrentRequests)$' \
  -benchmem -benchtime=3s -count=1

# Construção de índice lexical sintético e busca vetorial contínua
go test ./internal/retrieval -run '^$' \
  -bench '^BenchmarkSynthetic(IndexConstruction|VectorSearch)$' \
  -benchmem -benchtime=1x -count=1

# Escala sintética em JSON: 1 mil e 10 mil fatos, 200 buscas com concorrência 1 e 4
go run ./cmd/perf -requests=200 -concurrency=1,4 > /tmp/ai-agent-perf.json

# Perfis de CPU e alocação da análise de query
go test ./internal/query -run '^$' -bench '^BenchmarkQueryAnalysis$' \
  -benchmem -benchtime=3s \
  -cpuprofile=/tmp/ai-agent-query.cpu -memprofile=/tmp/ai-agent-query.mem \
  -o /tmp/ai-agent-query.test
go tool pprof -top /tmp/ai-agent-query.cpu
go tool pprof -top -alloc_space /tmp/ai-agent-query.mem

# Perfis de CPU e alocação do caminho completo de resposta
go test ./internal/agent -run '^$' -bench '^BenchmarkServiceAnswer$' \
  -benchmem -benchtime=3s \
  -cpuprofile=/tmp/ai-agent-service.cpu -memprofile=/tmp/ai-agent-service.mem \
  -o /tmp/ai-agent-service.test
go tool pprof -top /tmp/ai-agent-service.cpu
go tool pprof -top -alloc_space /tmp/ai-agent-service.mem
```

`go test -benchmem` informa `ns/op`, `B/op` e `allocs/op`; o inverso de `ns/op` dá uma aproximação da vazão por operação. O benchmark HTTP executa o serviço e o middleware HTTP no processo, com um token bucket fixo sem limite para que a taxa configurada em produção não limite o benchmark. Não é um teste de carga de rede ou implantação.

O JSON de `cmd/perf` separa duração e alocações da construção dos índices lexical e vetorial das buscas contínuas. Vazão e p50/p95/p99 vêm desse harness local. Os totais de alocação incluem o canal de tarefas e o harness de workers. Os percentis são das buscas cronometradas no processo, não de tráfego de produção.

## Resultados medidos

As medições foram feitas com Go 1.27.3, Linux/amd64 em WSL2, AMD Ryzen 5 4600G, 12 CPUs lógicas (`GOMAXPROCS=12`) e 7,5 GiB de memória total (5,0 GiB reportados como disponíveis). Variáveis de providers estavam vazias. Os benchmarks usaram o baseline local de feature hash com 256 dimensões. Os resultados são locais ao processo e variam com agendamento da CPU e carga de fundo.

Os benchmarks de componentes usam as mesmas perguntas fixas antes e depois. As execuções antigas e atuais de análise/resposta duraram três segundos. O baseline vetorial foi medido novamente com a implementação antiga e o mesmo comando de três segundos; a execução atual usa o índice normalizado.

| Caminho | Antes | Depois | Mudança |
| --- | ---: | ---: | ---: |
| Análise de query | 16,41 ms, 6.630.807 B, 94.062 alocações/op | 0,77 ms, 22.521 B, 442 alocações/op | 95% menos tempo, 99,7% menos bytes |
| Retrieval vetorial | 0,903 ms, 38.307 B, 18 alocações/op | 0,086 ms, 40.352 B, 19 alocações/op | 90% menos tempo; uma alocação extra do vetor da query |
| `Service.Answer` completo | 5,414 ms, 1.802.810 B, 22.491 alocações/op | 1,069 ms, 555.419 B, 3.067 alocações/op | 80% menos tempo, 69% menos bytes |

Outros resultados atuais de componentes, obtidos com o mesmo comando de benchmark de três segundos:

| Caminho | Latência | Bytes alocados/op | Alocações/op |
| --- | ---: | ---: | ---: |
| Retrieval lexical | 0,265 ms | 210.504 | 540 |
| Retrieval híbrido | 0,484 ms | 308.809 | 857 |
| Ranking híbrido | 0,255 ms | 222.361 | 1.589 |
| Handler HTTP concorrente (`GOMAXPROCS=12`) | 0,394 ms/op | 566.921 | 3.120 |

O harness de avaliação rodou nos mesmos 24 casos de development antes e depois. O retrieval híbrido permaneceu com Recall@5 1,000, MRR 0,844, proxy de answerability 1,000, grounding 1,000, acurácia de abstenção 1,000 e idioma 1,000. A latência/alocação reportada por caso caiu de 13,896 ms / 4.913.474 B para 1,692 ms / 647.806 B. Esses números incluem a saída `Debug` e a contabilidade de alocação do runtime por caso; por isso diferem dos números do benchmark `Service.Answer`. Nenhuma pergunta ou rótulo mudou.

O conjunto held-out foi executado uma vez como regressão final, depois de concluir o trabalho com development. As métricas de qualidade coincidiram com o relatório existente de 18 casos: Recall@5 híbrido 0,923, MRR 0,746, proxy de answerability 0,833, grounding 1,000, acurácia de abstenção 0,800 e idioma 1,000, com uma resposta falsa e nenhuma abstenção desnecessária. Esta execução mediu 1,899 ms / 641.784 B por caso. Nenhum limite ou código foi ajustado com base no held-out; o relatório versionado não foi alterado.

Os resultados abaixo usam vetores de 256 dimensões de `feature-hash-token-v1`, um registro sintético por fato e 200 buscas vetoriais contínuas por nível de concorrência. O statement de cada perfil é repetido de propósito. Isso mede desempenho, não qualidade de resposta.

| Fatos | Construção do índice lexical | Construção do índice vetorial | Concorrência | Vazão | p50 | p95 | p99 | Bytes alocados/busca* |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 1.000 | 22,2 ms / 8,34 MB | 22,3 ms / 9,97 MB | 1 | 3.214 buscas/s | 0,263 ms | 0,372 ms | 0,726 ms | 138.896 |
| 1.000 | 22,2 ms / 8,34 MB | 22,3 ms / 9,97 MB | 4 | 9.272 buscas/s | 0,259 ms | 1,187 ms | 1,599 ms | 138.958 |
| 10.000 | 709,8 ms / 100,43 MB | 187,5 ms / 102,32 MB | 1 | 300 buscas/s | 3,097 ms | 3,887 ms | 5,350 ms | 1.293.969 |
| 10.000 | 709,8 ms / 100,43 MB | 187,5 ms / 102,32 MB | 4 | 818 buscas/s | 4,107 ms | 8,712 ms | 15,919 ms | 1.293.973 |

\*A alocação é o delta de `TotalAlloc` do processo dividido pelas buscas e inclui o harness. O comando sintético mede apenas retrieval vetorial. Hoje `Service` é inicializado pelo perfil versionado do repositório; portanto, a resposta completa é medida com esse perfil em vez de injetar fatos sintéticos numa arquitetura separada. O maior corpus sintético medido foi de 10.000 fatos: a construção do índice lexical alocou cerca de 100 MB e a construção vetorial cerca de 102 MB. Não medimos 100.000 fatos porque os índices atuais mantêm documentos e postings por idioma e a construção maior aumentaria bastante o pico de memória neste ambiente.

## Mudanças e custos restantes

Os perfis identificaram normalização fuzzy, criação de n-gramas e alocação de scratch Levenshtein repetidas na análise. Os aliases de conceito e entidade agora mantêm dados fuzzy preparados; o Levenshtein usa linhas scratch na stack para termos curtos; e a busca de frase não cria strings temporárias preenchidas com espaços. O score fuzzy e as regras de limite entre tokens foram mantidos.

O perfil do serviço também mostrou cálculo repetido de normas cosine dos documentos. O índice vetorial agora guarda cópias normalizadas de vetores de documento validados, e a busca normaliza a query uma vez antes de calcular dot products. O índice copia os slices do embedder antes de normalizá-los. Validação de dimensão e valores finitos/não nulos, cancelamento, versões de modelo/índice e cosine para vetores não unitários de providers seguem cobertos por testes focados.

Depois dessas mudanças, fusão de candidatos, BM25 e pontuação de features aparecem entre as fontes de alocação restantes no perfil completo. Não adicionamos pooling nem reescrevemos o ranking porque o perfil não justificou uma mudança mais complexa. O corpus é pequeno, o benchmark HTTP roda dentro do processo e nenhum desses resultados representa percentis de latência de produção.
