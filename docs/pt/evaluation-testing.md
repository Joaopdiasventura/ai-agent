# Evaluation e Testing

[Índice](./README.md) | [English](../en/evaluation-testing.md)

`internal/evaluation/data/dev.json` e `test.json` são arquivos separados, sem IDs de casos compartilhados. Use development para iterar. O arquivo held-out serve para medição final; não altere configurações com base nos resultados dele. Os dois conjuntos incluem português e inglês, paráfrases, um erro de digitação, perguntas subespecificadas e desconhecidas, abstenção e texto parecido com prompt injection fora do escopo.

Execute o benchmark reproduzível para imprimir um resumo legível e salvar um relatório JSON:

```bash
go run ./cmd/evaluate -split dev -out /tmp/ai-agent-dev.json
go run ./cmd/evaluate -split test -out /tmp/ai-agent-test.json
```

Cada conjunto é executado em retrieval lexical-only, vector-only e híbrido com os mesmos exemplos. O híbrido combina candidatos lexical, entidade, conceito, fuzzy e vetor. O generator determinístico é medido nos três modos. Se as variáveis de um LLM estiverem configuradas, o comando também roda o provider nos mesmos casos híbridos e registra provider/modelo e versão do prompt. Essa medição precisa de um provider real configurado; providers falsos nos testes validam o comportamento, mas não contam como avaliação de modelo.

Definições:

- `recall_at_5` é a média de Recall@5 nos casos respondíveis; `mrr` é a média do inverso da posição do primeiro fato esperado.
- `answer_correctness` é um proxy do corpus: a resposta deve ou não existir conforme esperado, e uma resposta respondível deve citar todos os IDs de fatos esperados. Não é uma avaliação semântica humana.
- `grounded_answers` é a proporção de respostas retornadas com IDs citados não vazios e statements de origem correspondentes. Mede o fluxo de evidência; não significa que cada claim foi avaliada manualmente.
- `abstention_accuracy` considera apenas casos marcados como não respondíveis. `answerable_cases`, `answered_cases` e `abstention_cases` mostram os denominadores.
- `language_accuracy` compara o idioma retornado com o rótulo do caso.
- A lista `failures` distingue falhas de retrieval (`retrieval_miss_at_5`) de falhas na resposta, como `gold_fact_not_cited`, resposta sem suporte, evidência inválida e idioma divergente. Cada item inclui IDs recuperados e citados.
- Latência é tempo de parede por caso. Alocação é a diferença de `TotalAlloc` do processo por caso, não o pico de memória residente.

As medições de development justificaram manter hybrid como padrão: lexical-only teve Recall@5 0,833 / MRR 0,567, vector-only 0,667 / 0,621 e hybrid 1,000 / 0,917. No held-out atual (10 casos, 8 respondíveis):

| Retrieval | Recall@5 | MRR | Proxy de resposta correta | Respostas com evidência | Abstenção | Idioma | ms/caso | MB alocados/caso |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| Lexical | 1,000 | 0,844 | 0,900 | 1,000 | 1,000 | 1,000 | 8,08 | 4,51 |
| Vector | 0,625 | 0,580 | 1,000 | 1,000 | 1,000 | 1,000 | 7,71 | 4,48 |
| Hybrid | 1,000 | 0,754 | 1,000 | 1,000 | 1,000 | 1,000 | 8,39 | 4,84 |

O vetor feature-hash não melhorou a qualidade de retrieval no held-out em relação ao lexical: perdeu o fato esperado no top 5 em 3 dos 8 casos respondíveis. Hybrid empatou com lexical em Recall@5 e teve MRR menor. Uma resposta de projeto no modo lexical não citou o fato esperado. O relatório marca o provider LLM como não configurado; portanto não há comparação medida entre LLM e geração determinística. O corpus é pequeno e os resultados são descritivos, não uma medida de desempenho geral. Os snapshots estão em [development](../../evaluation/reports/dev-baseline.json) e [held-out](../../evaluation/reports/heldout-baseline.json); latência e alocação variam por máquina.

Os testes cobrem validação e rejeição de contradições no schema, fusão de retrieval e fallback quando o vetor falha, validação de evidências e falhas de provider, abstenção e requisições HTTP concorrentes. Execute:

```bash
go test ./...
go test -race ./...
```

O confidence score é uma heurística de auditoria, não uma probabilidade calibrada. O projeto não foi fine-tuned nem colocado em produção, e não afirma eliminar alucinações.
