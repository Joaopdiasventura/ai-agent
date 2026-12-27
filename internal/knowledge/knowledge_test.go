package knowledge

import (
	"encoding/json"
	"testing"

	"ai-agent/internal/domain"
)

func TestKnowledgeBuildsSuccessfully(t *testing.T) {
	base, err := New()

	if err != nil {
		t.Fatal(err)
	}

	if len(base.Entities()) == 0 {
		t.Fatal("expected entities")
	}

	if len(base.Facts()) == 0 {
		t.Fatal("expected facts")
	}
}

func TestKnowledgeLoadsUpdatedEmploymentTimeline(t *testing.T) {
	base, err := New()
	if err != nil {
		t.Fatal(err)
	}

	checks := []struct {
		id      domain.FactID
		company domain.EntityID
		start   domain.YearMonth
		end     *domain.YearMonth
		current bool
	}{
		{id: "experience-intern-company", company: "representa-online", start: domain.YearMonth{Year: 2024, Month: 5}, end: &domain.YearMonth{Year: 2024, Month: 8}},
		{id: "experience-ufind-junior-company", company: "ufind", start: domain.YearMonth{Year: 2024, Month: 9}, end: &domain.YearMonth{Year: 2025, Month: 5}},
		{id: "experience-ufind-company", company: "ufind", start: domain.YearMonth{Year: 2025, Month: 6}, end: &domain.YearMonth{Year: 2026, Month: 9}},
		{id: "experience-colmeia-company", company: "colmeia", start: domain.YearMonth{Year: 2026, Month: 9}, current: true},
	}

	for _, check := range checks {
		fact, found := base.Fact(check.id)
		if !found {
			t.Fatalf("expected updated timeline fact %s", check.id)
		}
		if fact.Object.Kind != domain.FactObjectEntity || fact.Object.EntityID != check.company {
			t.Errorf("%s company = %s, want %s", check.id, fact.Object.EntityID, check.company)
		}
		if fact.ExperienceKind != domain.ExperienceKindProfessional {
			t.Errorf("%s kind = %s, want professional", check.id, fact.ExperienceKind)
		}
		if fact.Period == nil || fact.Period.Start == nil || *fact.Period.Start != check.start {
			t.Errorf("%s start period = %#v, want %v", check.id, fact.Period, check.start)
			continue
		}
		if check.current != fact.Period.Current {
			t.Errorf("%s current = %t, want %t", check.id, fact.Period.Current, check.current)
		}
		if check.end == nil && fact.Period.End != nil || check.end != nil && (fact.Period.End == nil || *fact.Period.End != *check.end) {
			t.Errorf("%s end period = %#v, want %v", check.id, fact.Period.End, check.end)
		}
	}

	role, found := base.Fact("experience-colmeia-role")
	if !found || role.Object.Kind != domain.FactObjectEntity || role.Object.EntityID != "role-senior-integration-analyst" {
		t.Fatalf("expected current ColmeIA role, got %#v (found=%t)", role, found)
	}
	juniorRole, found := base.Fact("experience-ufind-junior-role")
	if !found || juniorRole.Object.EntityID != "role-full-stack-developer-junior" {
		t.Fatalf("expected junior uFind role, got %#v (found=%t)", juniorRole, found)
	}
}

func TestKnowledgeAllowsConcurrentRolesInDifferentContexts(t *testing.T) {
	if _, err := New(); err != nil {
		t.Fatalf("profile includes valid concurrent volunteer and internship roles: %v", err)
	}
}

func TestKnowledgePreservesExperienceKinds(t *testing.T) {
	base, err := New()
	if err != nil {
		t.Fatal(err)
	}
	checks := []struct {
		id   domain.FactID
		kind domain.ExperienceKind
	}{
		{id: "experience-colmeia-company", kind: domain.ExperienceKindProfessional},
		{id: "project-duraxis-single-instance-concurrency", kind: domain.ExperienceKindPersonalProject},
		{id: "education-etec-course", kind: domain.ExperienceKindAcademic},
	}
	for _, check := range checks {
		fact, found := base.Fact(check.id)
		if !found {
			t.Fatalf("expected fact %s", check.id)
		}
		if fact.ExperienceKind != check.kind {
			t.Errorf("%s kind = %s, want %s", check.id, fact.ExperienceKind, check.kind)
		}
	}
}

func TestStructuredKnowledgeRejectsInvalidReference(t *testing.T) {
	var profile profileFile
	if err := json.Unmarshal(profileJSON, &profile); err != nil {
		t.Fatal(err)
	}
	profile.Facts[0].Subject = "missing-person"
	data, err := json.Marshal(profile)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewFromJSON(data); err == nil {
		t.Fatal("expected missing entity reference to be rejected")
	}
}

func TestStructuredKnowledgeRejectsInvalidPeriod(t *testing.T) {
	var profile profileFile
	if err := json.Unmarshal(profileJSON, &profile); err != nil {
		t.Fatal(err)
	}
	profile.Facts[0].Period = &domain.Period{Start: &domain.YearMonth{Year: 2024, Month: 13}}
	data, err := json.Marshal(profile)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewFromJSON(data); err == nil {
		t.Fatal("expected invalid month to be rejected")
	}
}

func TestStructuredKnowledgeRejectsContradictoryLocations(t *testing.T) {
	var profile profileFile
	if err := json.Unmarshal(profileJSON, &profile); err != nil {
		t.Fatal(err)
	}
	profile.Entities = append(profile.Entities, domain.Entity{ID: "fixture-location", Type: domain.EntityTypeLocation, Name: domain.LocalizedText{PT: "Local de teste", EN: "Test location"}})
	for _, fact := range profile.Facts {
		if fact.ID != "profile-location" {
			continue
		}
		conflict := fact
		conflict.ID = "fixture-location-conflict"
		conflict.Object = domain.EntityObject("fixture-location")
		conflict.Statement = domain.LocalizedText{PT: "Local de teste.", EN: "Test location."}
		profile.Facts = append(profile.Facts, conflict)
		break
	}
	data, err := json.Marshal(profile)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewFromJSON(data); err == nil {
		t.Fatal("expected overlapping contradictory facts to be rejected")
	}
}

func TestStructuredKnowledgeRejectsOverlappingRolesInSameContext(t *testing.T) {
	var profile profileFile
	if err := json.Unmarshal(profileJSON, &profile); err != nil {
		t.Fatal(err)
	}
	var juniorRole domain.Fact
	var colmeiaRole domain.Fact
	for _, fact := range profile.Facts {
		switch fact.ID {
		case "experience-ufind-junior-role":
			juniorRole = fact
		case "experience-colmeia-role":
			colmeiaRole = fact
		}
	}
	conflict := colmeiaRole
	conflict.ID = "fixture-overlapping-role"
	conflict.Context = juniorRole.Context
	conflict.Period = &domain.Period{
		Start: &domain.YearMonth{Year: 2024, Month: 10},
		End:   &domain.YearMonth{Year: 2025, Month: 3},
	}
	profile.Facts = append(profile.Facts, conflict)
	data, err := json.Marshal(profile)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewFromJSON(data); err == nil {
		t.Fatal("expected conflicting same-context roles to be rejected")
	}
}

func TestStructuredKnowledgeAllowsAmbiguousSameMonthRoleTransition(t *testing.T) {
	var profile profileFile
	if err := json.Unmarshal(profileJSON, &profile); err != nil {
		t.Fatal(err)
	}
	var juniorRole domain.Fact
	var colmeiaRole domain.Fact
	for _, fact := range profile.Facts {
		switch fact.ID {
		case "experience-ufind-junior-role":
			juniorRole = fact
		case "experience-colmeia-role":
			colmeiaRole = fact
		}
	}
	transition := colmeiaRole
	transition.ID = "fixture-same-month-role-transition"
	transition.Context = juniorRole.Context
	transition.Period = &domain.Period{
		Start: &domain.YearMonth{Year: 2025, Month: 5},
		End:   &domain.YearMonth{Year: 2025, Month: 6},
	}
	profile.Facts = append(profile.Facts, transition)
	data, err := json.Marshal(profile)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewFromJSON(data); err != nil {
		t.Fatalf("same-month transition is ambiguous at month granularity: %v", err)
	}
}

func TestStructuredKnowledgeRequiresExperienceDistinction(t *testing.T) {
	var profile profileFile
	if err := json.Unmarshal(profileJSON, &profile); err != nil {
		t.Fatal(err)
	}
	for i := range profile.Facts {
		if profile.Facts[i].Category == domain.FactCategoryProject {
			profile.Facts[i].ExperienceKind = "professional"
			break
		}
	}
	data, err := json.Marshal(profile)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewFromJSON(data); err == nil {
		t.Fatal("expected project kind mismatch to be rejected")
	}
}

func TestKnowledgeMarksContactFactsSensitive(t *testing.T) {
	base, err := New()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []domain.FactID{"profile-email", "profile-phone"} {
		fact, found := base.Fact(id)
		if !found || !fact.Sensitive {
			t.Fatalf("expected %s to be explicitly sensitive", id)
		}
	}
}

func TestKnowledgeContainsJoao(t *testing.T) {
	base, err := New()

	if err != nil {
		t.Fatal(err)
	}

	entity, found := base.Entity(EntityJoao)

	if !found {
		t.Fatal("expected joao entity")
	}

	if entity.Type != domain.EntityTypePerson {
		t.Fatalf(
			"expected person entity, got %s",
			entity.Type,
		)
	}
}

func TestKnowledgeContainsProjects(t *testing.T) {
	base, err := New()

	if err != nil {
		t.Fatal(err)
	}

	expected := []domain.EntityID{
		EntityAuronix,
		EntityXTube,
		EntityGGCompress,
		EntityVox,
	}

	for _, id := range expected {
		entity, found := base.Entity(id)

		if !found {
			t.Fatalf(
				"expected project %s",
				id,
			)
		}

		if entity.Type != domain.EntityTypeProject {
			t.Fatalf(
				"expected %s to be project",
				id,
			)
		}
	}
}

func TestGGCompressHasFacts(t *testing.T) {
	base, err := New()

	if err != nil {
		t.Fatal(err)
	}

	facts := base.FactsBySubject(EntityGGCompress)

	if len(facts) == 0 {
		t.Fatal("expected ggcompress facts")
	}
}

func TestConcurrencyFactsExist(t *testing.T) {
	base, err := New()

	if err != nil {
		t.Fatal(err)
	}

	facts := base.FactsByConcept(
		domain.ConceptID("concurrency"),
	)

	if len(facts) == 0 {
		t.Fatal("expected concurrency facts")
	}
}

func TestFinancialVolumeUsesGreaterThan(t *testing.T) {
	base, err := New()

	if err != nil {
		t.Fatal(err)
	}

	fact, found := base.Fact(
		domain.FactID(
			"achievement-ufind-financial-volume",
		),
	)

	if !found {
		t.Fatal("expected financial volume fact")
	}

	if fact.Object.Kind != domain.FactObjectNumber {
		t.Fatal("expected numeric fact")
	}

	if fact.Object.Number != 1000000 {
		t.Fatalf(
			"expected 1000000, got %f",
			fact.Object.Number,
		)
	}

	if fact.Object.Operator != domain.NumberOperatorGreaterThan {
		t.Fatalf(
			"expected greater_than, got %s",
			fact.Object.Operator,
		)
	}
}

func TestGGCompressThroughput(t *testing.T) {
	base, err := New()

	if err != nil {
		t.Fatal(err)
	}

	fact, found := base.Fact(
		domain.FactID(
			"project-ggcompress-throughput",
		),
	)

	if !found {
		t.Fatal("expected ggcompress throughput fact")
	}

	if fact.Object.Number != 1.23 {
		t.Fatalf(
			"expected 1.23, got %f",
			fact.Object.Number,
		)
	}

	if fact.Object.Unit != "GB/s" {
		t.Fatalf(
			"expected GB/s, got %s",
			fact.Object.Unit,
		)
	}

	if fact.Object.Operator != domain.NumberOperatorUpTo {
		t.Fatalf(
			"expected up_to, got %s",
			fact.Object.Operator,
		)
	}
}

func TestVoxVoterCount(t *testing.T) {
	base, err := New()

	if err != nil {
		t.Fatal(err)
	}

	fact, found := base.Fact(
		domain.FactID("project-vox-voters"),
	)

	if !found {
		t.Fatal("expected vox voter fact")
	}

	if fact.Object.Number != 500 {
		t.Fatalf(
			"expected 500, got %f",
			fact.Object.Number,
		)
	}

	if fact.Object.Operator != domain.NumberOperatorGreaterThan {
		t.Fatalf(
			"expected greater_than, got %s",
			fact.Object.Operator,
		)
	}
}

func TestAllFactsHaveBothLanguages(t *testing.T) {
	base, err := New()

	if err != nil {
		t.Fatal(err)
	}

	for _, fact := range base.Facts() {
		if fact.Statement.PT == "" {
			t.Fatalf(
				"fact %s has no portuguese statement",
				fact.ID,
			)
		}

		if fact.Statement.EN == "" {
			t.Fatalf(
				"fact %s has no english statement",
				fact.ID,
			)
		}
	}
}

func TestFactsByContext(t *testing.T) {
	base, err := New()

	if err != nil {
		t.Fatal(err)
	}

	facts := base.FactsByContext(EntityUFind)

	if len(facts) == 0 {
		t.Fatal("expected ufind context facts")
	}

	for _, fact := range facts {
		found := false

		for _, context := range fact.Context {
			if context == EntityUFind {
				found = true
				break
			}
		}

		if !found {
			t.Fatalf(
				"fact %s should contain ufind context",
				fact.ID,
			)
		}
	}
}

func TestFactsAreOrderedByImportance(t *testing.T) {
	base, err := New()

	if err != nil {
		t.Fatal(err)
	}

	facts := base.FactsBySubject(EntityGGCompress)

	for i := 1; i < len(facts); i++ {
		if facts[i].Importance > facts[i-1].Importance {
			t.Fatalf(
				"facts are not ordered by importance",
			)
		}
	}
}
