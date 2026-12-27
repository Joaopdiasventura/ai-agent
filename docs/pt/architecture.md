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

A interface opcional de geração recebe apenas a pergunta e a evidência selecionada no idioma de saída. Ela exige JSON com claims e IDs de fatos. Cada claim deve citar evidência selecionada e corresponder a texto presente nela; se a validação falhar, a geração determinística responde. Isso não elimina todos os riscos de alucinação. Fatos de contato são marcados como sensíveis e ficam fora da evidência enviada ao provider, exceto quando a intenção detectada é contato. O app não registra perguntas ou evidências brutas em logs.

O provider de geração usa `AI_AGENT_LLM_API_KEY`, `AI_AGENT_LLM_MODEL` e, opcionalmente, `AI_AGENT_LLM_ENDPOINT`. Embeddings externos podem ser configurados com `AI_AGENT_EMBEDDING_API_KEY`, `AI_AGENT_EMBEDDING_MODEL` e, opcionalmente, `AI_AGENT_EMBEDDING_ENDPOINT`. Sem configuração completa, a geração determinística e o hash local continuam ativos. Um endpoint de embeddings configurado recebe statements não sensíveis do perfil na inicialização e o texto da query durante a busca; fatos de contato não são indexados externamente. Um endpoint de LLM recebe a pergunta e as evidências selecionadas para a resposta. O benchmark registra provider/modelo, versões do embedding e índice, versão do prompt e configurações da geração; não estima cobrança externa.

O confidence score continua sendo uma heurística de auditoria, não uma probabilidade calibrada. Não há memória de conversa.
