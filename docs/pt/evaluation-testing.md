# Avaliação e Testing

[Índice](./README.md) | [English](../en/evaluation-testing.md)

`internal/evaluation/data/dev.json` e `test.json` são conjuntos separados, sem casos compartilhados. O corpus candidato expandido tem 24 casos de development e 18 casos held-out, em português e inglês. Inclui paráfrases, erro de digitação, perguntas compostas e subespecificadas, atributos desconhecidos, pedidos fora do escopo, perguntas sobre cargo/empresa e linha do tempo, uso de tecnologia e distinções entre experiência profissional, projeto pessoal e experiência acadêmica. O loader valida IDs únicos, idioma e categoria suportados, consistência entre answerability e IDs gold, e existência de cada fato gold no perfil versionado.

Use development para ajustar o sistema. Execute o conjunto held-out uma única vez, depois de concluir e congelar os ajustes:

```bash
go test ./...
go test -race ./...
go vet ./...
go run ./cmd/evaluate -split dev -out /tmp/ai-agent-dev.json
# Experimento opcional de reranker pairwise. O comando lê somente dev.json
# e grava o artefato fora do repositório por padrão.
go run ./cmd/reranker -folds=4 -artifact=/tmp/ai-agent-reranker-v1.json > /tmp/ai-agent-reranker-report.json
# Execute uma única vez, após concluir os ajustes de development:
go run ./cmd/evaluate -split test -out /tmp/ai-agent-heldout-final.json
```

Cada conjunto compara retrieval lexical-only, vector-only e híbrido nos mesmos casos. O híbrido combina candidatos lexicais, de entidade, conceito, fuzzy e vetor. A geração determinística roda nos três modos. Se variáveis de provider estiverem configuradas, o benchmark também mede esse provider no híbrido e registra se ele gerou uma resposta ou acionou fallback. Providers falsos testam o comportamento sem credenciais e não contam como avaliação de modelo.

Definições das métricas:

- `recall_at_5` e `mrr` medem retrieval nos casos respondíveis. MRR usa o rank do primeiro fato gold. `ndcg_at_5` desconta fatos relevantes mais abaixo no ranking. `gold_fact_citation_coverage` mede a fração dos IDs relevantes rotulados que aparecem nas citações das respostas respondíveis.
- `answerability_proxy` compara apenas o estado respondido/abstido com o rótulo existente. `false_answers` e `unnecessary_abstentions` mostram as duas direções de erro. São proxies dos rótulos do corpus, não avaliações semânticas humanas.
- `abstention_accuracy` é calculada somente nos casos não respondíveis.
- `claim_citation_coverage` é a fração de claims estruturadas com ao menos uma citação válida. `citation_validity` é a fração de referências que apontam para fatos conhecidos presentes no plano selecionado e na evidência retornada. `unsupported_answers` conta respostas sem claims ou com falha de proveniência. `grounded_answers` exige cobertura de citação por claim e encadeamento da evidência selecionada. Nenhuma dessas métricas comprova entailment semântico.
- `rejected_provider_outputs` conta outputs de provider rejeitados por estrutura, idioma ou suporte lexical antes do fallback determinístico. Não é uma contagem de alucinações.
- `language_accuracy` compara o idioma retornado com o rótulo do caso. Os relatórios agrupam retrieval e resposta por categoria e idioma.
- Metadados por caso incluem IDs recuperados e citados, códigos de fallback de provider/retrieval e falhas como `retrieval_miss_at_5`, `gold_fact_not_cited` e `language_mismatch`.
- Latência é tempo de parede por caso. Alocação é o delta de `TotalAlloc` do processo por caso, não memória residente máxima. Os dois medem o caminho de serviço atual e variam por máquina.

O gerador atual retorna claims estruturadas `{text, fact_ids}`. Claims do provider são verificadas por idioma, suporte lexical em evidência, IDs selecionados e consistência entre resposta e claims. O gerador determinístico representa sua resposta concisa como um claim composto com os IDs usados na realização. O verificador valida proveniência e suporte lexical conservador; não prova entailment nem resolve contradições semânticas.

### Formato futuro para revisão humana

Os arquivos existentes `dev.json` e `test.json` permanecem inalterados. Julgamentos humanos futuros devem ficar em arquivo separado com o formato `human-review-v1` abaixo. Não adicione registros antes de uma pessoa revisar o rótulo de resposta, todos os IDs de fatos relevantes do perfil e o julgamento de cada claim. Os campos documentam apenas o formato; este documento não adiciona exemplos.

| Campo | Tipo | Regra de revisão |
| --- | --- | --- |
| `schema_version` | string fixa `human-review-v1` | Marcador obrigatório da versão. |
| `case_id`, `question`, `language`, `category` | valores string | Preserve a pergunta exata revisada e registre idioma/categoria. |
| `answerability` | `answerable` ou `abstain` | Uma pessoa decide se o perfil dá suporte à resposta. |
| `relevant_fact_ids` | array de IDs de fatos do perfil | Inclua todos os fatos necessários; use array vazio para pergunta sem suporte. |
| `claim_reviews` | array com `claim_text`, `evidence_fact_ids` e `judgment` | `judgment` usa `entailed`, `partial`, `contradicted` ou `unsupported`, atribuído por uma pessoa. |
| `reviewer_id`, `adjudicated` | string e boolean | Identifique quem revisou e se divergências foram resolvidas. |

Mantenha registros revisados por pessoas separados dos relatórios proxy derivados do corpus até que exista um conjunto realmente revisado. Atualmente nenhuma métrica de revisão semântica é reportada.

### Reranker aprendido, somente em development

`cmd/reranker` gera pares somente quando um candidato manualmente rotulado como relevante e um candidato não relevante aparecem juntos na lista de candidatos baseline da mesma pergunta development. Usa quatro folds determinísticos agrupados por case ID, para que candidatos de uma pergunta não passem entre treino e validação. Cada fold reporta Recall@5, MRR e nDCG@5 baseline e learned, além de vitórias, regressões e empates por pergunta. O artefato final é treinado em todos os casos development somente depois da comparação out-of-fold. O artefato inclui schema, features ordenadas, pesos finitos, fingerprint dos dados de treino e checksum SHA-256. O serviço normal não o carrega; o ranker existente continua sendo o padrão e fallback.

Case IDs são os únicos rótulos de agrupamento disponíveis. Não existem IDs revisados de famílias de paráfrases, então perguntas semanticamente relacionadas ainda podem cair em folds diferentes. Validação cruzada em 24 casos development é exploratória e não estabelece generalização.

`evaluation/reports/heldout-baseline.json` é um snapshot histórico do corpus anterior, com 10 casos. Ele foi preservado e não representa o conjunto candidato expandido de 18 casos. Os relatórios v2 usam novos nomes de arquivo para não sobrescrever o baseline histórico. No v2, `answerability_proxy` combinava concordância na decisão de resposta/abstenção com citação de todos os fatos gold; o v3 separa resposta/abstenção de `gold_fact_citation_coverage`. Os resultados são descritivos para corpora pequenos e não estabelecem desempenho geral.

No conjunto expandido de development, o caminho híbrido determinístico mediu Recall@5 1,000 / MRR 0,844, proxy de answerability 1,000, grounding 1,000, acurácia de abstenção 1,000 e idioma 1,000 em 24 casos (18 respondíveis). Lexical-only mediu 0,639 / 0,612; vector-only mediu 0,472 / 0,478 e teve uma abstenção desnecessária. O híbrido não teve respostas falsas nem abstenções desnecessárias nesse corpus. Resultados por categoria/idioma e latência/alocação estão no [relatório v2 de development](../../evaluation/reports/dev-v2-final.json). Esses valores seguem rótulos do corpus, não julgamento semântico humano.

O conjunto candidato de teste foi executado uma vez depois de congelar a implementação, sem ajustes baseados nos resultados. Em 18 casos (13 respondíveis), lexical-only mediu Recall@5 0,923 / MRR 0,773 / proxy de answerability 0,778; vector-only mediu 0,769 / 0,738 / 0,833; híbrido mediu 0,923 / 0,746 / 0,833. No híbrido, grounding e idioma foram 1,000, acurácia de abstenção foi 0,800, houve uma resposta falsa e nenhuma abstenção desnecessária. Em inglês, o híbrido mediu Recall@5 1,000 / MRR 0,806 / proxy 1,000; em português, 0,857 / 0,695 / 0,667, com uma resposta falsa. Os resultados por categoria estão no [relatório final do teste candidato](../../evaluation/reports/test-v2-final.json); as categorias project, timeline e unknown contêm os erros do proxy híbrido. A latência híbrida foi 10,07 ms por caso e a alocação foi 5.004.320 bytes por caso nesta execução. As três falhas híbridas foram: uma resposta sobre concorrência no GGCompress que omitiu o fato gold, uma pergunta sobre função e meses na Representa Online que não recuperou os fatos gold no top 5 e uma pergunta sem suporte sobre experiência profissional com Python que recebeu resposta sem evidência gold. Esses resultados mostram lacunas de seleção de resposta e abstenção. Qualquer ajuste futuro baseado nesta medição deve usar um novo conjunto de teste, escrito de forma independente e ainda não usado para ajustes.

### Relatórios v3 atuais

Depois de congelar as mudanças de validação de claims e benchmarks, o conjunto de development foi executado novamente. Uma revisão final apertou a proteção para claims ausentes; o relatório held-out foi gerado novamente depois dessa proteção para corresponder ao código final. A execução held-out anterior não foi usada para ajustes, e nenhum limiar ou comportamento foi alterado a partir de nenhum dos resultados held-out. Perguntas, rótulos e IDs esperados permaneceram iguais. Os relatórios machine-readable estão em [development v3](../../evaluation/reports/dev-v3-final.json) e [held-out v3](../../evaluation/reports/test-v3-final.json).

Em development (24 casos, 18 respondíveis), Recall@5 lexical / vetor feature-hash / híbrido foi `0,639 / 0,472 / 1,000`, MRR `0,612 / 0,478 / 0,844` e nDCG@5 `0,588 / 0,423 / 0,877`. Proxy de answerability e cobertura de fatos gold citados no híbrido foram `1,000`. Os 18 claims retornados tinham citações válidas da evidência selecionada, validade de citação `1,000` e 0 respostas unsupported. Inglês híbrido teve 11 casos (8 respondíveis), Recall@5 `1,000`, MRR `0,838`; português teve 13 casos (10 respondíveis), Recall@5 `1,000`, MRR `0,850`.

Na verificação held-out final (18 casos, 13 respondíveis), Recall@5 lexical / vetor / híbrido foi `0,923 / 0,769 / 0,923`, MRR `0,773 / 0,738 / 0,746` e nDCG@5 `0,804 / 0,731 / 0,781`. Proxy de answerability híbrido foi `0,944`, cobertura de fatos gold citados `0,846`, cobertura de citações por claim e validade de citação foram `1,000`, e respostas unsupported foram 0; houve uma resposta falsa e nenhuma abstenção desnecessária. Esses rótulos e verificações de citação ainda não medem entailment semântico. As métricas held-out não foram usadas para ajustar o reranker ou o comportamento de resposta.

O valor de confidence é uma heurística determinística de diagnóstico, não uma probabilidade calibrada; o score numérico não define o limite de resposta/abstenção. O projeto não foi fine-tuned nem implantado em produção e não afirma eliminar alucinações.
