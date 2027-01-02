# Agent, CLI e HTTP

[Índice](./README.md) | [English](../en/interfaces.md)

`agent.Service` é o contrato compartilhado da aplicação. `New()` carrega os fatos e constrói os índices uma vez. `Answer(question)` retorna resposta, idioma, score de auditoria, evidência selecionada e claims estruturadas com os IDs de fatos citados por claim. `Debug(question)` é uma interface interna de avaliação e não aparece nas rotas HTTP padrão.

O CLI chama o mesmo método `Answer` e imprime evidências junto de respostas suportadas. Execute `go run ./cmd/ai-agent`, pergunte `Ele sabe Go?` e depois `Ele sabe Rust?` para ver uma abstenção.

O binário HTTP é `go run ./cmd/ai-agent-http` (endereço padrão `:8080`, configurável por `AI_AGENT_HTTP_ADDR`). `POST /ask` aceita `{ "content": "Does João know Go?" }`. A resposta contém `response`, `has_response`, evidência selecionada e `claims` quando houver suporte. Cada claim contém `text` e `fact_ids`. Antes de retornar, o serviço valida cada ID contra as evidências selecionadas para a requisição. Perguntas sem evidência retornam HTTP 200 com `has_response: false`; entrada inválida, limites, falhas de serviço/provider e rotas desconhecidas usam códigos JSON. O body tem limite de 2048 bytes, timeout de handler de 10 segundos e um token bucket global permite burst de 60 requisições e recarrega a 60 por segundo. O servidor define também timeouts de leitura, escrita e conexão ociosa.

CORS permite `https://joaopdias.dev.br` e `http://localhost:4200`. Logs de requisição registram modos de retrieval/geração, se o embedding é externo, nome/estado configurado do provider, códigos de fallback, latência e códigos de erro sanitizados. Não registram perguntas, evidências, endpoints, credenciais ou strings de modelo. Quando embeddings externos estão configurados, statements não sensíveis do perfil são enviados ao construir o índice e o texto da query é enviado durante a busca. Quando um LLM está configurado, a pergunta e a evidência selecionada são enviadas ao endpoint escolhido.
