package events

import (
	"testing"

	catalogmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
)

func TestConcreteSkillResultsCloneDetachedOwnerState(t *testing.T) {
	item := &catalogmodel.Skill{TriggerRules: []string{"owner"}}
	created := (CreateSkillResult{Skill: item}).Clone()
	got := (GetSkillResult{Skill: item}).Clone()
	listed := (ListSkillsResult{Skills: []*catalogmodel.Skill{item}, NextCursor: "skill-1"}).Clone()
	item.TriggerRules[0] = "mutated"
	if created.Skill.TriggerRules[0] != "owner" || got.Skill.TriggerRules[0] != "owner" || listed.Skills[0].TriggerRules[0] != "owner" || listed.NextCursor != "skill-1" {
		t.Fatal("concrete Skill result clone shares owner state")
	}
}

func TestSkillContractInventoryIncludesBoundedPreparationObservation(t *testing.T) {
	contracts := Contracts()
	if len(contracts) != 24 || len(MessageContracts()) != 24 {
		t.Fatalf("Catalog contracts = %d/%d, want 24 concrete topics", len(contracts), len(MessageContracts()))
	}
	want := map[string]bool{TopicSkillCommandCreate: true, TopicObserveRegistryCatalog: true}
	for _, contract := range contracts {
		delete(want, contract.Topic)
	}
	if len(want) != 0 {
		t.Fatalf("missing Skill topics: %+v", want)
	}
}
