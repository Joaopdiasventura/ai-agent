// Package perfdata contains deterministic synthetic records used only by
// performance benchmarks. It is separate from the profile and evaluation data.
package perfdata

import (
	"encoding/json"
	"fmt"

	"ai-agent/internal/domain"
	"ai-agent/internal/knowledge"
)

type syntheticProfile struct {
	Version  string                   `json:"version"`
	Sources  []knowledge.SourceRecord `json:"sources"`
	Entities []domain.Entity          `json:"entities"`
	Facts    []domain.Fact            `json:"facts"`
}

// SyntheticKnowledge builds a deterministic, varied benchmark corpus. One in
// ten facts matches SyntheticQuery's topic; the remaining facts cover varied
// distractor topics. No evaluation or profile data is read or changed.
func SyntheticKnowledge(count int) (*knowledge.Knowledge, error) {
	if count < 0 {
		return nil, fmt.Errorf("synthetic fact count must not be negative: %d", count)
	}
	profile := syntheticProfile{
		Version: "profile-v1",
		Sources: []knowledge.SourceRecord{{ID: "synthetic-source", Kind: "resume"}},
		Entities: []domain.Entity{{
			ID: "synthetic-person", Type: domain.EntityTypePerson,
			Name: domain.LocalizedText{PT: "João", EN: "João"},
		}},
		Facts: make([]domain.Fact, count),
	}
	for index := range profile.Facts {
		statementPT, statementEN, objectPT, objectEN := syntheticStatement(index)
		profile.Facts[index] = domain.Fact{
			ID:         domain.FactID(fmt.Sprintf("synthetic-fact-%06d", index)),
			Subject:    "synthetic-person",
			Predicate:  domain.RelationHasSkill,
			Object:     domain.TextObject(domain.LocalizedText{PT: objectPT, EN: objectEN}),
			Category:   domain.FactCategorySkill,
			Statement:  domain.LocalizedText{PT: statementPT, EN: statementEN},
			Importance: 0.5,
			Source:     "synthetic-source",
		}
	}
	data, err := json.Marshal(profile)
	if err != nil {
		return nil, err
	}
	return knowledge.NewFromJSON(data)
}

// SyntheticQuery returns the fixed query used by the synthetic vector corpus.
func SyntheticQuery() domain.Query {
	return domain.Query{
		Original: "Which synthetic platform uses Kafka for message processing?",
		Language: domain.LanguageEnglish,
	}
}

func syntheticStatement(index int) (statementPT, statementEN, objectPT, objectEN string) {
	if index%10 == 0 {
		return fmt.Sprintf("Plataforma sintetica usa Kafka para processamento de mensagens segmento %d", index),
			fmt.Sprintf("Synthetic platform uses Kafka for message processing segment %d", index),
			fmt.Sprintf("plataforma sintetica %d", index), fmt.Sprintf("synthetic platform %d", index)
	}
	topics := []struct{ pt, en string }{
		{"arquivo restaura documentos antigos", "archive storage restores older documents"},
		{"livro razao reconcilia transacoes financeiras", "ledger reconciles financial transactions"},
		{"pagina web organiza catalogo de produtos", "web page organizes product catalog"},
		{"sensor registra coordenadas de localizacao", "sensor records location coordinates"},
		{"migracao valida esquema de banco de dados", "migration validates database schema"},
		{"imagem redimensiona arquivos de midia", "image pipeline resizes media files"},
	}
	topic := topics[(index/10)%len(topics)]
	return fmt.Sprintf("Registro sintetico documenta %s item %d", topic.pt, index),
		fmt.Sprintf("Synthetic record documents %s item %d", topic.en, index), topic.pt, topic.en
}
