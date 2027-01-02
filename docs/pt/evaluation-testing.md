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

### Experimento de qualidade revisado por pessoas

Os JSONs existentes de development e held-out não registram identidade de revisor, data de aprovação, adjudicação ou julgamentos de claims. Seus rótulos servem como proxies derivados do corpus, mas não são tratados como verdade de referência revisada por pessoas. `evaluation/human-review/reviewed-v1.json` está intencionalmente vazio. `candidates-v1.json` contém 48 perguntas bilíngues em 24 grupos pareados por idioma; as categorias propostas são dicas para a revisão, e cada item continua com `review_status: draft`, `split: unassigned`, `answerability: unreviewed` e IDs relevantes nulos. Nenhum draft é pontuado. Use a [planilha de revisão](../../evaluation/human-review/worksheet-v1.md) e os JSON Schemas versionados para aprovar casos sem alterar o código Go.

Execute a comparação de development revisada e grave um relatório com novo nome:

```bash
go run ./cmd/evaluate-reviewed -split dev
```

Depois que os casos tiverem answerability e fatos gold aprovados, gere um pacote local com os claims exatos e a evidência selecionada que a pessoa precisa revisar:

```bash
go run ./cmd/evaluate-reviewed -split dev \
  -out /tmp/ai-agent-human-review-run.json \
  -review-packet-out /tmp/ai-agent-human-claim-review-v1.json
```

Esse pacote contém texto de respostas/evidências pessoais. Mantenha-o local e fora do controle de versão. Copie os julgamentos concluídos para `claim_reviews` de cada caso em `reviewed-v1.json`; o evaluator associa o texto exato do claim aos IDs de fatos citados.

O comando compara retrieval lexical, vetor local feature-hash e híbrido nos mesmos casos aprovados. Reporta Recall@5, MRR, nDCG@5, acerto de resposta/abstenção, respostas falsas, abstenções desnecessárias, cobertura de citações dos fatos gold, cobertura de citações por claim, validade dos IDs citados e julgamentos humanos exatos dos claims. O reranker pairwise é avaliado out-of-fold em grupos de development e continua experimental; o baseline permanece padrão. Os outputs por caso contêm IDs, booleanos e fingerprints de claims, sem gravar texto bruto de respostas. Os agrupamentos por categoria e idioma aparecem quando há casos aprovados suficientes. O relatório JSON registra versão do Go, SO/arquitetura, `GOMAXPROCS` e configuração padrão de embeddings/geração.

Para gravar opcionalmente o artefato treinado apenas nos casos revisados de development, use um caminho fora do repositório:

```bash
go run ./cmd/evaluate-reviewed -split dev \
  -artifact /tmp/ai-agent-human-reranker-v1.json
```

Depois de congelar o sistema e os limiares, a verificação final do conjunto humano held-out pode treinar somente nos grupos de development aprovados e avaliar os grupos held-out aprovados uma única vez:

```bash
go run ./cmd/evaluate-reviewed -split heldout \
  -out evaluation/reports/human-review-v1-heldout.json
```

A comparação opcional com embeddings fornecidos por provider fica desativada por padrão. Para autorizar o envio de statements não sensíveis do perfil na construção do índice e de perguntas revisadas durante as requisições para um provider de embedding já configurado, passe `--authorize-external-embedding`. Sem a flag ou sem a configuração, o relatório diz “not run”; credenciais nunca são impressas. A comparação padrão usa o feature-hash local e não faz chamadas externas.

O critério de sucesso é fixado antes de coletar resultados revisados: a métrica primária é a taxa de entailment de claims julgada por pessoas. Todo claim produzido e todo julgamento registrado nos grupos pareados precisa corresponder antes de a comparação poder passar. O candidato precisa de intervalo bootstrap pareado por grupo de 95% acima de zero (2.000 reamostragens determinísticas, seed 1), ao menos cinco grupos com julgamentos de claims correspondentes nos dois sistemas e aumento de no máximo 5 pontos percentuais em respostas falsas e na taxa combinada de claims contraditos/unsupported. Os relatórios incluem vitórias, regressões, empates e recortes por categoria/idioma. Amostras menores ficam como inconclusivas; o intervalo é descritivo e não é chamado de significância estatística. Proveniência de citações é reportada separadamente e não comprova entailment semântico.

O relatório atual é [human-review-v1 development](../../evaluation/reports/human-review-v1-dev.json): **incomplete**, zero casos aprovados, 48 drafts não revisados excluídos da pontuação e nenhuma melhoria demonstrada. Nenhum provider semântico foi consultado. A comparação de qualidade humana e a avaliação de generalização do reranker continuam aguardando revisão; não há justificativa para alterar o comportamento padrão ou afirmar ganho de qualidade.

Na verificação do baseline do checkout atual, a execução determinística local de `cmd/evaluate -split dev` em 2027-01-01 bateu exatamente com o relatório v3 versionado: 24 casos / 18 respondíveis; R@5/MRR/nDCG@5 lexical `0,639/0,612/0,588`, vetor local feature-hash `0,472/0,478/0,423` e híbrido `1,000/0,844/0,877`. Houve 0 respostas falsas nos três modos; vetor teve uma abstenção desnecessária e lexical/híbrido tiveram 0. Ambiente: Go 1.27.3, Linux/amd64, `GOMAXPROCS=12` (padrão do Go, sem override), feature-hash local de 256 dimensões, sem provider de geração ou embedding. Esses valores continuam sendo proxies dos rótulos do corpus e não são um resultado humano baseline-versus-candidato.

### Formato futuro para revisão humana

Os arquivos existentes `dev.json` e `test.json` permanecem inalterados. Julgamentos humanos ficam no arquivo separado `human-review-v1`. Não copie um draft para ele até que uma pessoa confira answerability, todos os IDs de fatos relevantes e os julgamentos de cada claim factual. Mantenha cada grupo de paráfrases em um único split e fold.

| Campo | Tipo | Regra de revisão |
| --- | --- | --- |
| `schema_version` | string fixa `human-review-v1` | Marcador obrigatório da versão. |
| `case_id`, `group_id`, `question`, `language`, `category`, `split` | valores string | Preserve o texto exato; agrupe paráfrases e mantenha o grupo inteiro em `dev` ou `heldout`. |
| `answerability` | `answerable` ou `abstain` | Uma pessoa decide se o perfil dá suporte à resposta. |
| `relevant_fact_ids` | array de IDs de fatos do perfil | Inclua todos os fatos necessários; use array vazio para pergunta sem suporte. |
| `claim_reviews` | array com `system_variant`, `claim_text`, `fact_ids`, `judgment` e `reviewer_id` | `judgment` usa `entailed`, `partial`, `contradicted` ou `unsupported`, avaliado contra a evidência citada. |
| `review_status`, `reviewer_id`, `reviewed_at`, `adjudicated` | aprovação, revisor, data RFC3339, boolean | O loader pontua somente registros aprovados e adjudicados com proveniência. |

Mantenha registros revisados por pessoas separados dos relatórios proxy derivados do corpus até que exista um conjunto realmente revisado. Atualmente nenhuma métrica de revisão semântica é reportada.

### Reranker aprendido, somente em development

`cmd/reranker` gera pares somente quando um candidato manualmente rotulado como relevante e um candidato não relevante aparecem juntos na lista de candidatos baseline da mesma pergunta development. Usa quatro folds determinísticos agrupados por case ID, para que candidatos de uma pergunta não passem entre treino e validação. Cada fold reporta Recall@5, MRR e nDCG@5 baseline e learned, além de vitórias, regressões e empates por pergunta. O artefato final é treinado em todos os casos development somente depois da comparação out-of-fold. O artefato inclui schema, features ordenadas, pesos finitos, fingerprint dos dados de treino e checksum SHA-256. O serviço normal não o carrega; o ranker existente continua sendo o padrão e fallback.

`cmd/reranker` usa case IDs porque os JSONs do corpus não têm grupos de paráfrases revisados. `cmd/evaluate-reviewed` usa `group_id` dos registros aprovados e rejeita grupos que cruzem development e held-out. A validação cruzada em um conjunto humano pequeno continua exploratória e não estabelece generalização.

Uma nova verificação do reranker somente com rótulos do corpus em development usou 24 casos, 24 grupos por case ID, quatro folds e 918 pares de treino:

```bash
go run ./cmd/reranker -folds=4 \
  -artifact=/tmp/ai-agent-reranker-v1.json \
  > /tmp/ai-agent-reranker-report.json
```

Recall@5 / MRR / nDCG@5 baseline out-of-fold foi `1,000/0,844/0,877`; o learned mediu `0,917/0,836/0,842`, com 2 vitórias, 3 regressões e 13 empates por caso respondível. Esses rótulos existentes de development não têm proveniência humana verificada, então isso não é comparação de qualidade humana nem atende ao critério do conjunto revisado. O reranker aprendido permanece opcional e fora do caminho padrão.

`evaluation/reports/heldout-baseline.json` é um snapshot histórico do corpus anterior, com 10 casos. Ele foi preservado e não representa o conjunto candidato expandido de 18 casos. Os relatórios v2 usam novos nomes de arquivo para não sobrescrever o baseline histórico. No v2, `answerability_proxy` combinava concordância na decisão de resposta/abstenção com citação de todos os fatos gold; o v3 separa resposta/abstenção de `gold_fact_citation_coverage`. Os resultados são descritivos para corpora pequenos e não estabelecem desempenho geral.

No conjunto expandido de development, o caminho híbrido determinístico mediu Recall@5 1,000 / MRR 0,844, proxy de answerability 1,000, grounding 1,000, acurácia de abstenção 1,000 e idioma 1,000 em 24 casos (18 respondíveis). Lexical-only mediu 0,639 / 0,612; vector-only mediu 0,472 / 0,478 e teve uma abstenção desnecessária. O híbrido não teve respostas falsas nem abstenções desnecessárias nesse corpus. Resultados por categoria/idioma e latência/alocação estão no [relatório v2 de development](../../evaluation/reports/dev-v2-final.json). Esses valores seguem rótulos do corpus, não julgamento semântico humano.

O conjunto candidato de teste foi executado uma vez depois de congelar a implementação, sem ajustes baseados nos resultados. Em 18 casos (13 respondíveis), lexical-only mediu Recall@5 0,923 / MRR 0,773 / proxy de answerability 0,778; vector-only mediu 0,769 / 0,738 / 0,833; híbrido mediu 0,923 / 0,746 / 0,833. No híbrido, grounding e idioma foram 1,000, acurácia de abstenção foi 0,800, houve uma resposta falsa e nenhuma abstenção desnecessária. Em inglês, o híbrido mediu Recall@5 1,000 / MRR 0,806 / proxy 1,000; em português, 0,857 / 0,695 / 0,667, com uma resposta falsa. Os resultados por categoria estão no [relatório final do teste candidato](../../evaluation/reports/test-v2-final.json); as categorias project, timeline e unknown contêm os erros do proxy híbrido. A latência híbrida foi 10,07 ms por caso e a alocação foi 5.004.320 bytes por caso nesta execução. As três falhas híbridas foram: uma resposta sobre concorrência no GGCompress que omitiu o fato gold, uma pergunta sobre função e meses na Representa Online que não recuperou os fatos gold no top 5 e uma pergunta sem suporte sobre experiência profissional com Python que recebeu resposta sem evidência gold. Esses resultados mostram lacunas de seleção de resposta e abstenção. Qualquer ajuste futuro baseado nesta medição deve usar um novo conjunto de teste, escrito de forma independente e ainda não usado para ajustes.

### Relatórios v3 atuais

Depois de congelar as mudanças de validação de claims e benchmarks, o conjunto de development foi executado novamente. Uma revisão final apertou a proteção para claims ausentes; o relatório held-out foi gerado novamente depois dessa proteção para corresponder ao código final. A execução held-out anterior não foi usada para ajustes, e nenhum limiar ou comportamento foi alterado a partir de nenhum dos resultados held-out. Perguntas, rótulos e IDs esperados permaneceram iguais. Os relatórios machine-readable estão em [development v3](../../evaluation/reports/dev-v3-final.json) e [held-out v3](../../evaluation/reports/test-v3-final.json).

Em development (24 casos, 18 respondíveis), Recall@5 lexical / vetor feature-hash / híbrido foi `0,639 / 0,472 / 1,000`, MRR `0,612 / 0,478 / 0,844` e nDCG@5 `0,588 / 0,423 / 0,877`. Proxy de answerability e cobertura de fatos gold citados no híbrido foram `1,000`. Os 18 claims retornados tinham citações válidas da evidência selecionada, validade de citação `1,000` e 0 respostas unsupported. Inglês híbrido teve 11 casos (8 respondíveis), Recall@5 `1,000`, MRR `0,838`; português teve 13 casos (10 respondíveis), Recall@5 `1,000`, MRR `0,850`.

Na verificação held-out final (18 casos, 13 respondíveis), Recall@5 lexical / vetor / híbrido foi `0,923 / 0,769 / 0,923`, MRR `0,773 / 0,738 / 0,746` e nDCG@5 `0,804 / 0,731 / 0,781`. Proxy de answerability híbrido foi `0,944`, cobertura de fatos gold citados `0,846`, cobertura de citações por claim e validade de citação foram `1,000`, e respostas unsupported foram 0; houve uma resposta falsa e nenhuma abstenção desnecessária. Esses rótulos e verificações de citação ainda não medem entailment semântico. As métricas held-out não foram usadas para ajustar o reranker ou o comportamento de resposta.

O valor de confidence é uma heurística determinística de diagnóstico, não uma probabilidade calibrada; o score numérico não define o limite de resposta/abstenção. O projeto não foi fine-tuned nem implantado em produção e não afirma eliminar alucinações.
