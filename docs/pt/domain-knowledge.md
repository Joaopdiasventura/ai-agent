# Domain e Knowledge

[Índice](./README.md) | [English](../en/domain-knowledge.md)

`internal/domain` define contratos compartilhados: `Entity`, `Fact`, `Query`, matches, relações, categorias de fato, intents, query targets, períodos, escopos temporais, texto localizado e sinais de evidência.

Uma `Entity` tem ID, tipo, nome localizado e aliases. Tipos de entidade são semanticamente importantes: idiomas humanos usam `EntityTypeLanguage`, enquanto tecnologias usam `EntityTypeTechnology`. Essa separação impede que Português e Inglês sejam tratados como Java, Go, JavaScript ou TypeScript.

Um `Fact` é o átomo de evidência. Ele possui sujeito, predicado, objeto, categoria, conceitos, contexto, statement localizado, período opcional, importância e fonte. A validação verifica IDs, formato do objeto, consistência de período atual, statements localizados e faixa de importância.

`internal/knowledge/data/profile.json` é a fonte versionada de verdade, embutida no binário e carregada por `knowledge.New()`. A inicialização valida a versão do schema, IDs estáveis de entidades e fatos, referências, variantes em português e inglês, fontes de provenance, categorias, tipos de experiência e contradições sobre cargos/localização com períodos sobrepostos. Experiência profissional, projetos pessoais e registros acadêmicos são distinguidos. Fatos não são sintetizados a partir de registros adjacentes. Fatos de skills são explícitos, não gerados para toda tecnologia.

Os períodos armazenam apenas ano e mês. O currículo registra setembro de 2026 como mês final na uFind e mês inicial na ColmeIA; os dados preservam essas datas, mas não identificam o dia da transição. Registros de cargo no mesmo contexto que compartilham somente um mês de limite são aceitos como ambíguos; sobreposições mais longas no mesmo contexto são rejeitadas. Cargos em contextos diferentes podem coexistir, como mentoria voluntária durante um estágio.

Fatos de contato têm a marca `sensitive`. Podem ser usados em perguntas diretas sobre contato, mas ficam fora da evidência opcional enviada a um LLM em outras intenções. O app não grava perguntas nem evidências brutas em logs.

A invariante principal da knowledge é comportamento consciente de ausência. Se não há fato sobre idade, data de nascimento, salário, altura, estado civil, comida favorita, jogo favorito ou preferência explícita, o agente deve abster em vez de responder com fatos não relacionados de João.
