package knowledge

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"

	"ai-agent/internal/domain"
)

type Knowledge struct {
	entities map[domain.EntityID]domain.Entity
	facts    map[domain.FactID]domain.Fact
}

type profileFile struct {
	Version  string          `json:"version"`
	Sources  []SourceRecord  `json:"sources"`
	Entities []domain.Entity `json:"entities"`
	Facts    []domain.Fact   `json:"facts"`
}

type SourceRecord struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
}

//go:embed data/profile.json
var profileJSON []byte

func New() (*Knowledge, error) {
	return NewFromJSON(profileJSON)
}

func NewFromJSON(data []byte) (*Knowledge, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var profile profileFile
	if err := decoder.Decode(&profile); err != nil {
		return nil, fmt.Errorf("decode profile knowledge: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return nil, fmt.Errorf("decode profile knowledge: expected one JSON value")
	}
	if profile.Version != "profile-v1" {
		return nil, fmt.Errorf("unsupported profile schema version %q", profile.Version)
	}
	if len(profile.Entities) == 0 || len(profile.Facts) == 0 {
		return nil, fmt.Errorf("profile schema requires entities and facts")
	}
	sources := make(map[string]struct{}, len(profile.Sources))
	for _, source := range profile.Sources {
		if !stableID(source.ID) || source.Kind != "resume" {
			return nil, fmt.Errorf("source id and kind are required")
		}
		if _, exists := sources[source.ID]; exists {
			return nil, fmt.Errorf("duplicated source id: %s", source.ID)
		}
		sources[source.ID] = struct{}{}
	}

	entities := make(map[domain.EntityID]domain.Entity, len(profile.Entities))

	for _, entity := range profile.Entities {
		if !stableID(string(entity.ID)) {
			return nil, fmt.Errorf("entity id is required")
		}
		if !validEntityType(entity.Type) {
			return nil, fmt.Errorf("entity %s has invalid type", entity.ID)
		}
		if strings.TrimSpace(entity.Name.PT) == "" || strings.TrimSpace(entity.Name.EN) == "" {
			return nil, fmt.Errorf("entity %s requires Portuguese and English names", entity.ID)
		}
		for lang, aliases := range entity.Aliases {
			if lang != domain.LanguageUnknown && !lang.IsSupported() {
				return nil, fmt.Errorf("entity %s has unsupported alias language %q", entity.ID, lang)
			}
			for _, alias := range aliases {
				if strings.TrimSpace(alias) == "" {
					return nil, fmt.Errorf("entity %s has an empty alias", entity.ID)
				}
			}
		}

		if _, exists := entities[entity.ID]; exists {
			return nil, fmt.Errorf(
				"duplicated entity id: %s",
				entity.ID,
			)
		}

		entities[entity.ID] = entity
	}

	facts := make(map[domain.FactID]domain.Fact, len(profile.Facts))

	for _, fact := range profile.Facts {
		if !stableID(string(fact.ID)) {
			return nil, fmt.Errorf("fact id %q is invalid", fact.ID)
		}
		if !validCategory(fact.Category) || !validRelation(fact.Predicate) {
			return nil, fmt.Errorf("fact %s has invalid category or predicate", fact.ID)
		}
		if err := fact.Validate(); err != nil {
			return nil, fmt.Errorf(
				"invalid fact %s: %w",
				fact.ID,
				err,
			)
		}

		if strings.TrimSpace(fact.Source) == "" {
			return nil, fmt.Errorf(
				"fact %s has no source",
				fact.ID,
			)
		}
		if _, exists := sources[fact.Source]; !exists {
			return nil, fmt.Errorf("fact %s references unknown source %s", fact.ID, fact.Source)
		}

		if _, exists := facts[fact.ID]; exists {
			return nil, fmt.Errorf(
				"duplicated fact id: %s",
				fact.ID,
			)
		}

		if _, exists := entities[fact.Subject]; !exists {
			return nil, fmt.Errorf(
				"fact %s references unknown subject %s",
				fact.ID,
				fact.Subject,
			)
		}

		if fact.Object.Kind == domain.FactObjectEntity {
			if _, exists := entities[fact.Object.EntityID]; !exists {
				return nil, fmt.Errorf(
					"fact %s references unknown object %s",
					fact.ID,
					fact.Object.EntityID,
				)
			}
		}

		for _, contextID := range fact.Context {
			if _, exists := entities[contextID]; !exists {
				return nil, fmt.Errorf(
					"fact %s references unknown context %s",
					fact.ID,
					contextID,
				)
			}
		}

		for _, concept := range fact.Concepts {
			if concept == "" {
				return nil, fmt.Errorf(
					"fact %s contains empty concept",
					fact.ID,
				)
			}
		}

		if strings.TrimSpace(fact.Statement.PT) == "" {
			return nil, fmt.Errorf(
				"fact %s has no portuguese statement",
				fact.ID,
			)
		}

		if strings.TrimSpace(fact.Statement.EN) == "" {
			return nil, fmt.Errorf(
				"fact %s has no english statement",
				fact.ID,
			)
		}
		if fact.Object.Kind == domain.FactObjectText && (strings.TrimSpace(fact.Object.Text.PT) == "" || strings.TrimSpace(fact.Object.Text.EN) == "") {
			return nil, fmt.Errorf("fact %s requires Portuguese and English object text", fact.ID)
		}

		if err := validateCategoryKind(fact); err != nil {
			return nil, fmt.Errorf("invalid fact %s: %w", fact.ID, err)
		}
		facts[fact.ID] = fact
	}
	if err := validateContradictions(profile.Facts); err != nil {
		return nil, err
	}

	return &Knowledge{
		entities: entities,
		facts:    facts,
	}, nil
}

func stableID(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-') {
			return false
		}
	}
	return value[0] != '-' && value[len(value)-1] != '-'
}

func validEntityType(value domain.EntityType) bool {
	switch value {
	case domain.EntityTypePerson, domain.EntityTypeCompany, domain.EntityTypeProject, domain.EntityTypeTechnology, domain.EntityTypeInstitution, domain.EntityTypeCertification, domain.EntityTypeRole, domain.EntityTypeLocation, domain.EntityTypeLanguage:
		return true
	default:
		return false
	}
}

func validCategory(value domain.FactCategory) bool {
	switch value {
	case domain.FactCategoryProfile, domain.FactCategorySkill, domain.FactCategoryExperience, domain.FactCategoryProject, domain.FactCategoryEducation, domain.FactCategoryCertification, domain.FactCategoryLanguage, domain.FactCategoryContact, domain.FactCategoryAchievement:
		return true
	default:
		return false
	}
}

func validRelation(value domain.Relation) bool {
	switch value {
	case domain.RelationIs, domain.RelationWorksAt, domain.RelationWorkedAt, domain.RelationHasRole, domain.RelationCreated, domain.RelationWorkedOn, domain.RelationLed, domain.RelationUses, domain.RelationBuiltWith, domain.RelationDemonstrates, domain.RelationImplemented, domain.RelationDeveloped, domain.RelationDesigned, domain.RelationProcesses, domain.RelationStoresIn, domain.RelationDeploysOn, domain.RelationIntegratesWith, domain.RelationImproved, domain.RelationAutomated, domain.RelationAchieved, domain.RelationStudiedAt, domain.RelationCertifiedIn, domain.RelationSpeaks, domain.RelationLocatedIn, domain.RelationHasSkill, domain.RelationHasExperience:
		return true
	default:
		return false
	}
}

func validateCategoryKind(fact domain.Fact) error {
	want := map[domain.FactCategory]domain.ExperienceKind{
		domain.FactCategoryExperience: domain.ExperienceKindProfessional,
		domain.FactCategoryProject:    domain.ExperienceKindPersonalProject,
		domain.FactCategoryEducation:  domain.ExperienceKindAcademic,
	}[fact.Category]
	if want != "" && fact.ExperienceKind != want {
		return fmt.Errorf("category %q requires experience_kind %q", fact.Category, want)
	}
	if want == "" && fact.ExperienceKind != "" {
		return fmt.Errorf("experience_kind is not valid for category %q", fact.Category)
	}
	return nil
}

func validateContradictions(facts []domain.Fact) error {
	for i, left := range facts {
		if left.Predicate != domain.RelationLocatedIn && left.Predicate != domain.RelationHasRole {
			continue
		}
		for _, right := range facts[i+1:] {
			if left.Subject != right.Subject || left.Predicate != right.Predicate || objectKey(left.Object) == objectKey(right.Object) {
				continue
			}
			// Different roles can coexist when they belong to different contexts,
			// such as João's volunteer mentoring and internship. A same-context
			// role transition that shares only one month is also ambiguous because
			// the profile stores dates at month granularity.
			if left.Predicate == domain.RelationHasRole && (!sameContext(left.Context, right.Context) || sameTransitionMonth(left.Period, right.Period)) {
				continue
			}
			if !periodsOverlap(left.Period, right.Period) {
				continue
			}
			return fmt.Errorf("contradictory facts %s and %s: overlapping %s values for %s", left.ID, right.ID, left.Predicate, left.Subject)
		}
	}
	return nil
}

func sameContext(left, right []domain.EntityID) bool {
	if len(left) != len(right) {
		return false
	}
	for _, id := range left {
		found := false
		for _, other := range right {
			if id == other {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func sameTransitionMonth(left, right *domain.Period) bool {
	if left == nil || right == nil {
		return false
	}
	return (left.End != nil && right.Start != nil && *left.End == *right.Start) ||
		(right.End != nil && left.Start != nil && *right.End == *left.Start)
}

func objectKey(object domain.FactObject) string {
	return fmt.Sprintf("%s|%s|%s|%g|%t|%s", object.Kind, object.EntityID, object.Text.PT, object.Number, object.Boolean, object.Unit)
}

func periodsOverlap(left, right *domain.Period) bool {
	if left == nil || right == nil {
		return true
	}
	if left.End != nil && right.Start != nil && left.End.Before(*right.Start) {
		return false
	}
	if right.End != nil && left.Start != nil && right.End.Before(*left.Start) {
		return false
	}
	return true
}

func (k *Knowledge) Entity(id domain.EntityID) (domain.Entity, bool) {
	entity, found := k.entities[id]
	return entity, found
}

func (k *Knowledge) Fact(id domain.FactID) (domain.Fact, bool) {
	fact, found := k.facts[id]
	return fact, found
}

func (k *Knowledge) IsRoleFact(fact domain.Fact) bool {
	if fact.Predicate == domain.RelationHasRole {
		return true
	}
	if fact.Predicate != domain.RelationHasExperience || fact.Object.Kind != domain.FactObjectText {
		return false
	}
	for _, entity := range k.EntitiesByType(domain.EntityTypeRole) {
		if strings.EqualFold(strings.TrimSpace(fact.Object.Text.PT), strings.TrimSpace(entity.Name.PT)) ||
			strings.EqualFold(strings.TrimSpace(fact.Object.Text.EN), strings.TrimSpace(entity.Name.EN)) {
			return true
		}
	}
	return false
}

func (k *Knowledge) Entities() []domain.Entity {
	result := make([]domain.Entity, 0, len(k.entities))

	for _, entity := range k.entities {
		result = append(result, entity)
	}

	sort.Slice(result, func(i int, j int) bool {
		return result[i].ID < result[j].ID
	})

	return result
}

func (k *Knowledge) Facts() []domain.Fact {
	result := make([]domain.Fact, 0, len(k.facts))

	for _, fact := range k.facts {
		result = append(result, fact)
	}

	sort.Slice(result, func(i int, j int) bool {
		return result[i].ID < result[j].ID
	})

	return result
}

func (k *Knowledge) EntitiesByType(
	entityType domain.EntityType,
) []domain.Entity {
	result := make([]domain.Entity, 0)

	for _, entity := range k.entities {
		if entity.Type == entityType {
			result = append(result, entity)
		}
	}

	sort.Slice(result, func(i, j int) bool {
		return result[i].ID < result[j].ID
	})

	return result
}

func (k *Knowledge) FactsBySubject(
	subject domain.EntityID,
) []domain.Fact {
	result := make([]domain.Fact, 0)

	for _, fact := range k.facts {
		if fact.Subject == subject {
			result = append(result, fact)
		}
	}

	sortFacts(result)

	return result
}

func (k *Knowledge) FactsByCategory(
	category domain.FactCategory,
) []domain.Fact {
	result := make([]domain.Fact, 0)

	for _, fact := range k.facts {
		if fact.Category == category {
			result = append(result, fact)
		}
	}

	sortFacts(result)

	return result
}

func (k *Knowledge) FactsByConcept(
	concept domain.ConceptID,
) []domain.Fact {
	result := make([]domain.Fact, 0)

	for _, fact := range k.facts {
		for _, factConcept := range fact.Concepts {
			if factConcept == concept {
				result = append(result, fact)
				break
			}
		}
	}

	sortFacts(result)

	return result
}

func (k *Knowledge) FactsByContext(
	context domain.EntityID,
) []domain.Fact {
	result := make([]domain.Fact, 0)

	for _, fact := range k.facts {
		for _, contextID := range fact.Context {
			if contextID == context {
				result = append(result, fact)
				break
			}
		}
	}

	sortFacts(result)

	return result
}

func sortFacts(facts []domain.Fact) {
	sort.Slice(facts, func(i int, j int) bool {
		if facts[i].Importance != facts[j].Importance {
			return facts[i].Importance > facts[j].Importance
		}

		return facts[i].ID < facts[j].ID
	})
}
