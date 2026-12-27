# Documentação do AI Agent

[English](../en/README.md) | [README do projeto](../../README.md)

`ai-agent` é um agente de Q&A em Go, em português e inglês, cujo único propósito para o usuário é responder perguntas sobre João Paulo Dias usando fatos verificados do perfil. Ele não responde como assistente geral nem faz busca externa.

## Mapa

- [Arquitetura](./architecture.md)
- [Domínio e Knowledge](./domain-knowledge.md)
- [Language e Query](./language-query.md)
- [Ontologia](./ontology.md)
- [Indexação e Retrieval](./index-retrieval.md)
- [Ranking](./ranking.md)
- [Reasoning](./reasoning.md)
- [Planning e Generation](./planning-generation.md)
- [Confidence](./confidence.md)
- [Agent, CLI e HTTP](./interfaces.md)
- [Evaluation e Testing](./evaluation-testing.md)
- [Matemática](./mathematics.md)
- [Matemática e Invariantes](./mathematics-invariants.md)

```mermaid
flowchart LR
  Q[Pergunta] --> QA[Análise de escopo e query]
  QA --> R[Retrieval lexical, entidade, conceito e vetor]
  R --> F[Fusão e ranking]
  F --> E[Suficiência de evidência]
  E --> G[Generation determinística ou restrita]
  G --> V[Validação de claims e IDs]
  V --> A[Resposta com evidências ou abstenção]
```

## Início rápido

```bash
go run ./cmd/ai-agent
go run ./cmd/ai-agent-http
go run ./cmd/evaluate -split dev -out /tmp/ai-agent-dev.json
go run ./cmd/evaluate -split test -out /tmp/ai-agent-test.json
go test ./...
go test -race ./...
```

No CLI, `Ele sabe Go?` mostra evidências e `Ele sabe Rust?` mostra uma abstenção. O HTTP retorna as mesmas evidências em `POST /ask`.
