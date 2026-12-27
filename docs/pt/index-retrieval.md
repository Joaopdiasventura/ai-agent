# Indexação e Retrieval

[Índice](./README.md) | [English](../en/index-retrieval.md) | [Matemática](./mathematics.md)

`internal/index` constrói um documento em português e um em inglês para cada fato. Documentos têm campos ponderados: `statement`, `subject`, `object`, `concept`, `context`, `predicate` e `category`. O índice armazena postings, document frequencies, vocabulário, mapas de termo por n-gram, médias de tamanho de documento, médias por campo e índices estruturais por sujeito, entidade, conceito, categoria e contexto.

`retrieval.HybridRetriever.Search` executa retrievers lexical, entity, concept, fuzzy e vector de forma independente. Rankings separados preservam a fonte para fusão e avaliação. O índice vetorial processa os statements em português e inglês uma vez na inicialização do serviço. `ModeLexical`, `ModeVector` e `ModeHybrid` permitem comparar esses caminhos nos mesmos casos.

O embedder padrão `feature-hash-token-v1` aplica hash local em tokens e bigramas para gerar vetores normalizados. É uma baseline determinística de features, não um modelo semântico pré-treinado. Não faz chamadas de rede. `Embedder` é a interface do modelo; um embedder em lote compatível com OpenAI pode ser configurado com `AI_AGENT_EMBEDDING_API_KEY`, `AI_AGENT_EMBEDDING_MODEL` e, opcionalmente, `AI_AGENT_EMBEDDING_ENDPOINT`. Vetores precisam ser não vazios, finitos, diferentes de zero e ter dimensões consistentes. A busca calcula cosine similarity real, portanto o provider não precisa retornar vetores normalizados. A indexação externa e a busca têm timeouts limitados. Fatos de contato não entram no índice vetorial. Falha de inferência durante a busca omite candidatos vetoriais e mantém os rankings lexicais, de entidade, conceito e fuzzy. Se a construção externa do índice falhar, o serviço reconstrói explicitamente com o baseline local e registra um código de fallback; configuração explícita malformada ainda interrompe a inicialização. O índice local atual é `profile-v1/feature-hash-token-v1`.

A avaliação held-out não mostrou melhora de retrieval do vector-only sobre o lexical-only. Consulte [os resultados da avaliação](./evaluation-testing.md) antes de afirmar melhora. O hash local não tem custo de hospedagem de modelo. Um embedder externo envia a query e statements não sensíveis do perfil para fora do host, além de adicionar latência e cobrança; o benchmark registra esse uso, mas não estima o custo.

Retrieval lexical usa BM25F. A contribuição central de termo é:

$$
S_{\operatorname{BM25F}}(t,d)
=
w_t\cdot\operatorname{IDF}(t)\cdot
\frac{\operatorname{wf}(t,d)(k_1+1)}{\operatorname{wf}(t,d)+k_1}
$$

Termos numéricos recebem peso $1.35$, termos com tamanho até dois recebem $1.15$ e os demais recebem $1.0$. Os campos mais fortes são subject, concept, object e context.

Retrieval por entidade usa entidades explícitas da query e índices estruturais de entidade. Entidades de pessoa são intencionalmente fracas com peso $0.25$, enquanto projetos e tecnologias são fortes. Essa é uma das proteções contra uma pergunta contendo João recuperar fatos arbitrários sobre João.

Retrieval por conceito usa conceitos da query e índices estruturais de conceito. Conceitos diretos são mais fortes que conceitos expandidos. A importância do fato entra no score.

Retrieval fuzzy é separado da extração fuzzy de entidades. Ele considera apenas termos da query com tamanho mínimo quatro e sem postings exatos, obtém candidatos por n-grams de caracteres, aplica thresholds sensíveis ao tamanho e pontua com similaridade, IDF, peso de campo e frequência.
