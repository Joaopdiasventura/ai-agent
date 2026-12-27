package query

import (
	"ai-agent/internal/domain"
	"ai-agent/internal/knowledge"
)

type SignalDetector struct{ base *knowledge.Knowledge }

func NewSignalDetector(base *knowledge.Knowledge) *SignalDetector {
	return &SignalDetector{base: base}
}

func (d *SignalDetector) Detect(normalized string, intent domain.Intent, target domain.QueryTarget, entities []domain.EntityMatch) domain.QuerySignals {
	roleRequested := hasAnyPhrase(normalized, roleQuestionMarkers) || d.hasExplicitEntityType(entities, domain.EntityTypeRole)
	employerRequested := hasAnyPhrase(normalized, employerQuestionMarkers) || (roleRequested && d.hasExplicitEntityType(entities, domain.EntityTypeCompany) && hasAnyPhrase(normalized, []string{"current", "atual"}))
	scopedEntity := d.hasScopedEntity(entities)
	compound := d.hasMultipleScopedEntities(entities) && hasAnyPhrase(normalized, []string{" and ", " e ", "também", "also"})
	broadSkillList := intent == domain.IntentList && (target == domain.QueryTargetSkill || target == domain.QueryTargetTechnology) && !scopedEntity
	experienceKindRequested := hasAnyPhrase(normalized, experienceKindMarkers)
	return domain.QuerySignals{RoleRequested: roleRequested, EmployerRequested: employerRequested, BroadSkillList: broadSkillList, Compound: compound, ExperienceKindRequested: experienceKindRequested}
}

var roleQuestionMarkers = []string{
	"cargo", "cargos", "função", "funcoes", "funções", "posição", "posicao", "position", "positions", "role", "roles", "job title",
}

var employerQuestionMarkers = []string{
	"onde trabalha", "onde trabalhou", "onde atua", "where does", "where did", "where has", "where is", "employer", "company", "which company",
}

var experienceKindMarkers = []string{
	"personal project", "personal projects", "project or a job", "job or project", "academic coursework", "academic institution", "workplace", "professional experience or", "personal or professional", "project or work",
	"projeto pessoal", "projetos pessoais", "projeto academico", "projeto acadêmico", "instituicao academica", "instituição acadêmica", "trabalho ou projeto", "projeto ou trabalho", "profissional ou academico", "profissional ou acadêmico",
}

func (d *SignalDetector) hasScopedEntity(entities []domain.EntityMatch) bool {
	for _, match := range entities {
		if !match.Explicit {
			continue
		}
		entity, found := d.base.Entity(match.EntityID)
		if found && entity.Type != domain.EntityTypePerson {
			return true
		}
	}
	return false
}

func (d *SignalDetector) hasMultipleScopedEntities(entities []domain.EntityMatch) bool {
	count := 0
	for _, match := range entities {
		if !match.Explicit {
			continue
		}
		entity, found := d.base.Entity(match.EntityID)
		if !found || entity.Type == domain.EntityTypePerson {
			continue
		}
		count++
		if count > 1 {
			return true
		}
	}
	return false
}

func (d *SignalDetector) hasExplicitEntityType(entities []domain.EntityMatch, entityType domain.EntityType) bool {
	for _, match := range entities {
		if !match.Explicit {
			continue
		}
		entity, found := d.base.Entity(match.EntityID)
		if found && entity.Type == entityType {
			return true
		}
	}
	return false
}
