package governance

import (
	"strings"
	"testing"

	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
)

func TestContractChangeMaterialValidationDoesNotNormalizeOrGrantReadiness(t *testing.T) {
	original := contractChangeCommandForTest().Proposal
	if err := original.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*governancemodel.ContractChangeProposal){
		"schema":               func(p *governancemodel.ContractChangeProposal) { p.SchemaVersion++ },
		"baseline":             func(p *governancemodel.ContractChangeProposal) { p.BaseStartupInputHash = "" },
		"missing reason":       func(p *governancemodel.ContractChangeProposal) { p.WhyChange = "" },
		"missing evidence gap": func(p *governancemodel.ContractChangeProposal) { p.EvidenceGaps = "" },
		"invalid UTF8":         func(p *governancemodel.ContractChangeProposal) { p.Differences[0].OriginalText = string([]byte{0xff}) },
		"duplicate difference": func(p *governancemodel.ContractChangeProposal) {
			p.Differences = append(p.Differences, p.Differences[0])
		},
		"unknown impact": func(p *governancemodel.ContractChangeProposal) { p.Impacts[0].ProposedHandling = "no_impact" },
		"empty final hash": func(p *governancemodel.ContractChangeProposal) {
			p.FinalCandidate = &governancemodel.ContractChangeCandidate{ID: "candidate", Revision: 1}
		},
		"over boundary": func(p *governancemodel.ContractChangeProposal) {
			p.WhyChange = strings.Repeat("x", governancemodel.ContractChangeDocumentByteLimit)
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := original.Clone()
			change(&p)
			if p.Validate() == nil {
				t.Fatal("缺失材料或超界被接受")
			}
		})
	}
	p := original.Clone()
	p.BaseDefinitionRevision, p.BaseStartupInputHash = "", ""
	p.BaseInputRevision, p.BaseInputHash = 2, "input-hash"
	if err := p.Validate(); err != nil {
		t.Fatalf("真实无Run输入scope=%v", err)
	}
	p.RunID = "run-without-sealed-definition"
	if p.Validate() == nil {
		t.Fatal("Run提案缺封存基线")
	}
	p = original.Clone()
	p.WhyChange = strings.ReplaceAll(p.WhyChange, "\r\n", "\n")
	if p.Hash() == original.Hash() {
		t.Fatal("hash抹去原文差异")
	}
}
