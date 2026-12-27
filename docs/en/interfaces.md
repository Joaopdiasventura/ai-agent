# Agent, CLI, and HTTP

[Index](./README.md) | [Português](../pt/interfaces.md)

`agent.Service` is the shared application contract. `New()` loads knowledge and builds the indexes once; `Answer(question)` returns the answer, language, confidence audit score, and the cited evidence IDs, source IDs, and selected statements. `Debug(question)` is an internal evaluation interface and is not exposed by the default HTTP routes.

The CLI uses the same `Answer` method and prints evidence beside a supported answer. Run `go run ./cmd/ai-agent`, ask `Ele sabe Go?`, then ask `Ele sabe Rust?` to see an abstention.

The optional HTTP binary is `go run ./cmd/ai-agent-http` (default address `:8080`, configurable with `AI_AGENT_HTTP_ADDR`). `POST /ask` accepts `{ "content": "Does João know Go?" }`. The response contains `response`, `has_response`, and selected evidence for supported answers. Unsupported questions return HTTP 200 with `has_response: false`; invalid input, limits, provider/service errors, and unknown paths use JSON error codes. Request bodies are limited to 2048 bytes, handler timeout is 10 seconds, and the process accepts at most 60 requests per second. The HTTP server also sets read, write, and idle timeouts.

CORS allows `https://joaopdias.dev.br` and `http://localhost:4200`. No query or profile evidence is written to application logs. When external embeddings are configured, non-sensitive profile statements are sent during index construction and query text is sent during search. When an LLM provider is configured, selected evidence and the question leave the host for that endpoint.
