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
- [Desempenho e Profiling](./performance.md)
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
go run ./cmd/evaluate -split dev -out evaluation/reports/dev-v3-final.json
go run ./cmd/reranker -folds=4 -artifact=/tmp/ai-agent-reranker-v1.json > /tmp/ai-agent-reranker-report.json
go test ./...
go test -race ./...
go vet ./...
```

Execute o conjunto held-out uma única vez, depois de concluir a implementação e congelar os ajustes de development: `go run ./cmd/evaluate -split test -out evaluation/reports/test-v3-final.json`.

Pergunte `Ele sabe Go?`, depois `Does the profile list GGCompress as a personal project or a job?` e, por fim, `Ele sabe Rust?`. As duas primeiras mostram IDs citados, statements de fonte e o tipo estruturado quando existe; a última demonstra abstenção. O HTTP retorna as mesmas evidências em `POST /ask`.
