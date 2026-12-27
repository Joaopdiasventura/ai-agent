# Avaliação e Testing

[Índice](./README.md) | [English](../en/evaluation-testing.md)

`internal/evaluation/data/dev.json` e `test.json` são conjuntos separados, sem casos compartilhados. O corpus candidato expandido tem 24 casos de development e 18 casos held-out, em português e inglês. Inclui paráfrases, erro de digitação, perguntas compostas e subespecificadas, atributos desconhecidos, pedidos fora do escopo, perguntas sobre cargo/empresa e linha do tempo, uso de tecnologia e distinções entre experiência profissional, projeto pessoal e experiência acadêmica. O loader valida IDs únicos, idioma e categoria suportados, consistência entre answerability e IDs gold, e existência de cada fato gold no perfil versionado.

Use development para ajustar o sistema. Execute o conjunto held-out uma única vez, depois de concluir e congelar os ajustes:

```bash
go test ./...
go test -race ./...
go vet ./...
go run ./cmd/evaluate -split dev -out evaluation/reports/dev-v2-final.json
# Execute uma única vez, após concluir os ajustes de development:
go run ./cmd/evaluate -split test -out evaluation/reports/test-v2-final.json
```

Cada conjunto compara retrieval lexical-only, vector-only e híbrido nos mesmos casos. O híbrido combina candidatos lexicais, de entidade, conceito, fuzzy e vetor. A geração determinística roda nos três modos. Se variáveis de provider estiverem configuradas, o benchmark também mede esse provider no híbrido e registra se ele gerou uma resposta ou acionou fallback. Providers falsos testam o comportamento sem credenciais e não contam como avaliação de modelo.

Definições das métricas:

- `recall_at_5` e `mrr` medem retrieval nos casos respondíveis. MRR usa o rank do primeiro fato gold.
- `answerability_proxy` é um proxy do corpus: o estado de resposta deve corresponder ao rótulo e uma resposta respondível precisa citar todos os IDs gold. Não é julgamento semântico humano.
- `false_answers` conta respostas em casos sem resposta suportada. `unnecessary_abstentions` conta abstenções em casos respondíveis. `abstention_accuracy` é calculada nos casos não respondíveis.
- `grounded_answers` verifica se cada ID retornado tem um statement de fonte selecionado. Isso valida o encadeamento da evidência, não entailment semântico avaliado por pessoas.
- `language_accuracy` compara o idioma retornado com o rótulo do caso. Os relatórios agrupam retrieval e resposta por categoria e idioma.
- Metadados por caso incluem IDs recuperados e citados, códigos de fallback de provider/retrieval e falhas como `retrieval_miss_at_5`, `gold_fact_not_cited` e `language_mismatch`.
- Latência é tempo de parede por caso. Alocação é o delta de `TotalAlloc` do processo por caso, não memória residente máxima. Os dois medem o caminho de serviço atual e variam por máquina.

`evaluation/reports/heldout-baseline.json` é um snapshot histórico do corpus anterior, com 10 casos. Ele foi preservado e não representa o conjunto candidato expandido de 18 casos. Os relatórios v2 usam novos nomes de arquivo para não sobrescrever o baseline histórico. Os resultados são descritivos para corpora pequenos e não estabelecem desempenho geral.

No conjunto expandido de development, o caminho híbrido determinístico mediu Recall@5 1,000 / MRR 0,844, proxy de answerability 1,000, grounding 1,000, acurácia de abstenção 1,000 e idioma 1,000 em 24 casos (18 respondíveis). Lexical-only mediu 0,639 / 0,612; vector-only mediu 0,472 / 0,478 e teve uma abstenção desnecessária. O híbrido não teve respostas falsas nem abstenções desnecessárias nesse corpus. Resultados por categoria/idioma e latência/alocação estão no [relatório v2 de development](../../evaluation/reports/dev-v2-final.json). Esses valores seguem rótulos do corpus, não julgamento semântico humano.

O conjunto candidato de teste foi executado uma vez depois de congelar a implementação, sem ajustes baseados nos resultados. Em 18 casos (13 respondíveis), lexical-only mediu Recall@5 0,923 / MRR 0,773 / proxy de answerability 0,778; vector-only mediu 0,769 / 0,738 / 0,833; híbrido mediu 0,923 / 0,746 / 0,833. No híbrido, grounding e idioma foram 1,000, acurácia de abstenção foi 0,800, houve uma resposta falsa e nenhuma abstenção desnecessária. Em inglês, o híbrido mediu Recall@5 1,000 / MRR 0,806 / proxy 1,000; em português, 0,857 / 0,695 / 0,667, com uma resposta falsa. Os resultados por categoria estão no [relatório final do teste candidato](../../evaluation/reports/test-v2-final.json); as categorias project, timeline e unknown contêm os erros do proxy híbrido. A latência híbrida foi 10,07 ms por caso e a alocação foi 5.004.320 bytes por caso nesta execução. As três falhas híbridas foram: uma resposta sobre concorrência no GGCompress que omitiu o fato gold, uma pergunta sobre função e meses na Representa Online que não recuperou os fatos gold no top 5 e uma pergunta sem suporte sobre experiência profissional com Python que recebeu resposta sem evidência gold. Esses resultados mostram lacunas de seleção de resposta e abstenção. Qualquer ajuste futuro baseado nesta medição deve usar um novo conjunto de teste, escrito de forma independente e ainda não usado para ajustes.

O valor de confidence é uma heurística determinística de diagnóstico, não uma probabilidade calibrada; o score numérico não define o limite de resposta/abstenção. O projeto não foi fine-tuned nem implantado em produção e não afirma eliminar alucinações.
