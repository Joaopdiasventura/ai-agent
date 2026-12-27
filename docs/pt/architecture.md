# Arquitetura

[Índice](./README.md) | [English](../en/architecture.md)

`agent.New()` carrega e valida `internal/knowledge/data/profile.json`, depois constrói uma vez a ontologia e os índices imutáveis lexical, estrutural e vetorial. O processo HTTP cria um serviço e reutiliza esses índices em cada requisição. CLI e HTTP chamam `agent.Service.Answer`.

```mermaid
flowchart TD
  DATA[Perfil JSON versionado] --> K[Validação do schema]
  K --> I[Índices lexical e vetorial]
  Q[Pergunta] --> A[Idioma, intenção, entidade e escopo]
  A --> R[Retrieval lexical + entidade + conceito + vetor]
  I --> R
  R --> F[Fusão RRF e reranking]
  F --> S[Suficiência de evidência e escopo]
  S --> P[Plano e fatos selecionados]
  P --> DET[Generator determinístico]
  P --> L[LLM opcional, via interface]
  L --> V[Claims estruturadas e validação de IDs]
  V -->|válido| O[Resposta com citações]
  V -->|falha| DET
  DET --> O
  S -->|insuficiente| X[Abstenção]
```

O vetor local usa hash de tokens e bigramas, com versão `feature-hash-token-v1`. Ele não é um modelo semântico pré-treinado. É combinado com as fontes de retrieval existentes; quando falha, as fontes determinísticas continuam disponíveis. `profile-v1/feature-hash-token-v1` identifica a configuração atual do índice.

A interface opcional de geração recebe apenas a pergunta e a evidência selecionada no idioma de saída. A evidência selecionada inclui a classificação estruturada `experience_kind` quando existe, permitindo distinguir experiência profissional, projetos pessoais e registros acadêmicos. Ela exige claims estruturadas com IDs de fatos. O validador determinístico verifica os IDs citados, idioma, suporte dos termos, contribuição de cada citação e se a resposta é exatamente a concatenação das claims validadas. Paráfrases simples são aceitas; isso não é uma garantia de entailment semântico. Falhas do provider acionam a geração determinística e ficam visíveis por códigos de fallback. Fatos de contato sensíveis são excluídos, exceto quando a intenção detectada é contato. Diagnósticos estruturados registram modo, identidade/versão do provider, fallback, latência e código de erro sanitizado, sem perguntas ou evidências brutas.

O provider de geração usa `AI_AGENT_LLM_API_KEY`, `AI_AGENT_LLM_MODEL` e, opcionalmente, `AI_AGENT_LLM_ENDPOINT`. Embeddings externos podem ser configurados com `AI_AGENT_EMBEDDING_API_KEY`, `AI_AGENT_EMBEDDING_MODEL` e, opcionalmente, `AI_AGENT_EMBEDDING_ENDPOINT`. Se todas as variáveis opcionais estiverem ausentes, geração determinística e hash local continuam ativos. Configuração explícita parcial ou malformada interrompe a inicialização com erro seguro e acionável. Um endpoint de embeddings configurado recebe statements não sensíveis do perfil na inicialização e o texto da query durante a busca; fatos de contato não são indexados externamente. Se a construção externa do índice falhar, o serviço reconstrói o vetor com hash local e registra `embedding_index_unavailable`; falhas vetoriais durante a busca preservam retrieval lexical, de entidade, conceito e fuzzy e também são registradas. Um endpoint de LLM recebe a pergunta e as evidências selecionadas. O benchmark registra provider/modelo, estado configurado/usado, versões de embedding e índice, versão do prompt e códigos de fallback; não estima cobrança externa.

O confidence score continua sendo uma heurística de auditoria, não uma probabilidade calibrada. Não há memória de conversa.
