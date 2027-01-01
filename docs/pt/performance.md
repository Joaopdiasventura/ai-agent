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

# Escala sintética em JSON: 1 mil e 10 mil fatos variados
# 100 buscas de aquecimento e 1.000 buscas cronometradas por corpus/concorrência
go run ./cmd/perf -requests=1000 -warmup=100 -concurrency=1,4 > /tmp/ai-agent-perf.json

# Avaliação de qualidade development existente; grava relatório fora do repositório
go run ./cmd/evaluate -split dev -out /tmp/ai-agent-dev.json

# Observação conservadora da produção: destino fixo, máximo de 120 requests,
# concorrência 1 e no máximo 1 request/s; exige confirmação explícita
go run ./cmd/http-bench --confirm-production > /tmp/ai-agent-http-bench.json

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

# Perfis de CPU e alocação da busca vetorial sintética com 10 mil fatos
go test ./internal/retrieval -run '^$' \
  -bench '^BenchmarkSyntheticVectorSearch/10000_facts$' \
  -benchmem -benchtime=1s \
  -cpuprofile=/tmp/ai-agent-vector.cpu -memprofile=/tmp/ai-agent-vector.mem \
  -o /tmp/ai-agent-vector.test
go tool pprof -top /tmp/ai-agent-vector.cpu
go tool pprof -top -alloc_space /tmp/ai-agent-vector.mem
```

`go test -benchmem` informa `ns/op`, `B/op` e `allocs/op`; o inverso de `ns/op` dá uma aproximação da vazão por operação. O benchmark HTTP concorrente executa o serviço e o middleware no processo, com um token bucket fixo sem limite. Não é um teste de carga de rede ou implantação.

O JSON de `cmd/perf` separa duração e alocações da construção dos índices lexical e vetorial das buscas contínuas. Cada configuração de corpus e workers passa por aquecimento antes da medição. Cada percentil inclui sua contagem de amostras. A latência por request mede `VectorRetriever.Search` dentro do worker e exclui a espera na fila; a vazão inclui o custo de despacho e coleta da fase cronometrada. Os totais de alocação incluem os canais de tarefas e resultados, workers e harness de medição; use `go test -benchmem` para alocações por operação.

`cmd/http-bench` é um benchmark separado de observação da produção, medido pelo cliente. O único destino da CLI é `https://ai.joaopdias.dev.br/ask`; `--confirm-production` é obrigatório. Os padrões são 120 requests no total, concorrência 1 e 1 request/s. Os limites máximos são 120 requests, concorrência 2 e 5 requests/s. Cada request tem timeout de 12 segundos. Ele envia o campo JSON existente `content`, descarta o corpo da resposta, não faz retry e para após falhas repetidas 429, 5xx ou de transporte. Progresso e JSON não incluem texto de resposta nem evidências. As viagens de ida e volta incluem rede, TLS, servidor e tempo do provider; esta observação de baixa taxa não é um teste de capacidade ou stress.

## Resultados medidos

As medições foram feitas com Go 1.27.3, Linux/amd64 em WSL2, AMD Ryzen 5 4600G, 12 CPUs lógicas (`GOMAXPROCS=12`) e 7,5 GiB de memória total (4,6 GiB reportados como disponíveis). Variáveis de providers estavam vazias. Os benchmarks usaram o baseline local de feature hash com 256 dimensões. Os resultados são locais ao processo e variam com agendamento da CPU e carga de fundo.

A tabela de componentes preserva baselines registrados anteriormente e informa resultados do checkout atual. A comparação direta desta mudança de top-K limitado, com comandos e fixtures correspondentes, aparece separadamente abaixo.

| Caminho | Antes | Depois | Mudança |
| --- | ---: | ---: | ---: |
| Análise de query | 16,41 ms, 6.630.807 B, 94.062 alocações/op | 0,77 ms, 22.521 B, 442 alocações/op | 95% menos tempo, 99,7% menos bytes |
| Retrieval vetorial | 0,903 ms, 38.307 B, 18 alocações/op | 0,076 ms, 15.776 B, 18 alocações/op | 92% menos tempo, 59% menos bytes |
| `Service.Answer` completo | 5,414 ms, 1.802.810 B, 22.491 alocações/op | 1,055 ms, 530.836 B, 3.066 alocações/op | 81% menos tempo, 71% menos bytes |

Outros resultados atuais de componentes, obtidos com o mesmo comando de benchmark de três segundos:

| Caminho | Latência | Bytes alocados/op | Alocações/op |
| --- | ---: | ---: | ---: |
| Retrieval lexical | 0,274 ms | 210.505 | 540 |
| Retrieval híbrido | 0,463 ms | 284.234 | 856 |
| Ranking híbrido | 0,256 ms | 222.362 | 1.589 |
| Handler HTTP concorrente (`GOMAXPROCS=12`) | 0,426 ms/op | 541.715 | 3.117 |

Para a mudança do top-K limitado, os mesmos 24 casos de development foram executados com a implementação vetorial versionada no commit e novamente depois da mudança. A qualidade híbrida foi idêntica: Recall@5 1,000, MRR 0,844, proxy de answerability 1,000, grounding 1,000, acurácia de abstenção 1,000, idioma 1,000, zero respostas falsas e zero abstenções desnecessárias. Esta execução local ao processo mediu 3,413 ms / 648.101 B por caso antes e 1,830 ms / 625.002 B depois. As medidas são ruidosas e incluem contabilidade da avaliação/debug; as métricas de qualidade e os testes focados de equivalência verificam o comportamento. Os dados de avaliação não mudaram.

O relatório held-out versionado permanece inalterado e contém 18 casos. É apenas dado de referência; não foi executado novamente nem usado para ajustar esta mudança.

As execuções diretas antes/depois abaixo usaram o mesmo comando, ambiente, fixture sintética variada, 100 buscas de aquecimento e 1.000 buscas cronometradas por corpus/concorrência. O fixture compartilhado em `internal/perfdata` é usado por `cmd/perf` e pelos benchmarks Go de retrieval. O embedder local `feature-hash-token-v1` usa 256 dimensões e a versão de índice `profile-v1/feature-hash-token-v1`. Cada corpus contém 10% de fatos sobre processamento de mensagens Kafka relevantes à query fixa e 90% de tópicos distratores variados, com sufixos únicos nas frases. Esses fatos sintéticos existem apenas nos fixtures de benchmark; isso mede desempenho de retrieval, não qualidade de resposta. Todos os percentis abaixo usam 1.000 amostras.

| Fatos | Concorrência | Vazão antes → depois | p50 antes → depois | p95 antes → depois | p99 antes → depois | B/busca antes → depois* |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 1.000 | 1 | 1.350,8 → 3.164,0/s | 0,665 → 0,276 ms | 0,895 → 0,365 ms | 1,996 → 0,491 ms | 138.992 → 7.920 |
| 1.000 | 4 | 5.321,2 → 14.262,0/s | 0,605 → 0,238 ms | 1,201 → 0,298 ms | 2,876 → 0,471 ms | 138.994 → 7.926 |
| 10.000 | 1 | 115,0 → 343,7/s | 8,208 → 2,825 ms | 10,360 → 3,108 ms | 13,863 → 3,306 ms | 1.294.064 → 7.920 |
| 10.000 | 4 | 325,9 → 1.310,0/s | 11,726 → 2,904 ms | 15,215 → 3,551 ms | 28,412 → 3,860 ms | 1.294.064 → 7.920 |

\*A alocação é o delta de `TotalAlloc` do processo dividido pelos requests cronometrados e inclui canais de tarefas/resultados, workers e o harness de medição. O benchmark Go padrão continua sendo a medida principal de alocação por operação. `cmd/perf` mede retrieval vetorial; `Service` continua usando o perfil versionado, em vez de registros sintéticos.

O benchmark sintético sem profiling, `go test -benchmem`, mediu estes resultados com `-benchtime=2s`:

| Fatos | Antes do top-K | Depois do top-K |
| ---: | ---: | ---: |
| 1.000 | 0,671 ms, 138.992 B, 21 alocações/op | 0,254 ms, 7.920 B, 20 alocações/op |
| 10.000 | 11,289 ms, 1.294.064 B, 21 alocações/op | 2,820 ms, 7.920 B, 20 alocações/op |

O `BenchmarkVectorRetrieval` no perfil versionado pequeno mediu 82,7 µs / 40.352 B / 19 alocações antes e 73,9 µs / 15.776 B / 18 alocações na repetição final de dois segundos. Uma repetição anterior depois da mudança mediu 86,2 µs. A latência varia neste perfil pequeno, então não afirmamos uma melhora estável; a alocação caiu 61%. O workload sintético demonstra o caso de muitos candidatos em que o heap limitado reduz alocações e tempo de busca.

As medidas separadas de construção dos índices nos JSON locais foram: corpus de 1 mil fatos, lexical 43,2 ms / 14,69 MB antes e 43,1 ms / 14,69 MB na repetição final, vetorial 26,7 ms / 11,46 MB antes e 27,3 ms / 11,46 MB na repetição final; corpus de 10 mil fatos, lexical 876,6 ms / 165,30 MB antes e 992,7 ms / 165,31 MB na repetição final, vetorial 214,0 ms / 117,41 MB antes e 256,0 ms / 117,41 MB na repetição final. Esses tempos de uma execução são ruidosos e não mostram melhora consistente; o top-K altera apenas a retenção de candidatos nas buscas contínuas.

Também foram coletados perfis de CPU e alocação antes/depois para o benchmark padrão de 10 mil fatos, com `-benchtime=1s`. Antes da mudança, `VectorRetriever.SearchContext` correspondia a 272,09 MB (19,9%) do `alloc_space` amostrado; depois, não apareceu entre as maiores fontes de alocação. O benchmark perfilado mediu 14,153 ms / 1.294.064 B antes e 2,693 ms / 7.920 B depois; esses tempos incluem overhead do profiler e não devem ser comparados com a tabela sem profiling. O perfil atual de CPU mostrou dot products normalizados como maior custo de CPU do retrieval vetorial. Não tentamos 100 mil fatos: as construções medidas de 10 mil já alocaram cerca de 165 MB para o índice lexical e 117 MB para o vetorial.

O comando de smoke em produção rodou com os padrões no ambiente acima, contra `https://ai.joaopdias.dev.br/ask`, iniciando em `2027-01-01T23:01:31.085483056Z`. Dois requests foram enviados com cerca de um segundo de intervalo e ambos retornaram HTTP 429; o benchmark parou ao repetir o rate limit. O relatório registrou 0 sucessos, 2 falhas, 2 respostas rate-limited, 2 respostas não 2xx, nenhum timeout e `{"429":2}` na distribuição de status. O p50 observado pelo cliente foi 19,391 ms e p95/p99 foram 403,455 ms (2 amostras cada); a vazão foi 1,961 respostas concluídas/s durante essa execução curta. Esta observação de rate limit com duas amostras não estima a latência de respostas bem-sucedidas da API.

Exemplo de trecho do relatório:

```json
{
  "target_url": "https://ai.joaopdias.dev.br/ask",
  "started_at_utc": "2027-01-01T23:01:31.085483056Z",
  "go_version": "go1.27.3",
  "goos": "linux",
  "goarch": "amd64",
  "gomaxprocs": 12,
  "configured_request_count": 120,
  "request_count": 2,
  "concurrency": 1,
  "configured_rate_per_second": 1,
  "successful_requests": 0,
  "failed_requests": 2,
  "rate_limited_requests": 2,
  "non_2xx_responses": 2,
  "timed_out_requests": 0,
  "http_status_distribution": {"429": 2},
  "throughput_requests_per_second": 1.961,
  "p50_ns": 19390923,
  "p95_ns": 403454672,
  "p99_ns": 403454672,
  "p50_sample_count": 2,
  "p95_sample_count": 2,
  "p99_sample_count": 2,
  "stopped_early": true,
  "stop_reason": "repeated_http_429"
}
```

## Mudanças e custos restantes

Os perfis identificaram normalização fuzzy, criação de n-gramas e alocação de scratch Levenshtein repetidas na análise. Os aliases de conceito e entidade agora mantêm dados fuzzy preparados; o Levenshtein usa linhas scratch na stack para termos curtos; e a busca de frase não cria strings temporárias preenchidas com espaços. O score fuzzy e as regras de limite entre tokens foram mantidos.

O perfil do serviço também mostrou cálculo repetido de normas cosine dos documentos. O índice vetorial agora guarda cópias normalizadas de vetores de documento validados, e a busca normaliza a query uma vez antes de calcular dot products. O índice copia os slices do embedder antes de normalizá-los. Validação de dimensão e valores finitos/não nulos, cancelamento, versões de modelo/índice e cosine para vetores não unitários de providers seguem cobertos por testes focados.

Depois dessas mudanças, fusão de candidatos, BM25 e pontuação de features aparecem entre as fontes de alocação restantes no perfil completo. Não adicionamos pooling nem reescrevemos o ranking porque o perfil não justificou uma mudança mais complexa. O corpus é pequeno, o benchmark HTTP roda dentro do processo e nenhum desses resultados representa percentis de latência de produção.
