package workorchruntimecontract

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/muidea/workorch/internal/pkg/common"
)

const (
	RuntimeImplementationWorkInformationAction        = "provide_implementation_work_facts"
	MaxImplementationWorkInformationResolutionsPerCWI = 2
)

// RuntimeImplementationWorkInformation carries a Decision-owner factual
// resolution bound to one exact inconclusive implementation-purpose review. It
// is neither validation approval nor a Goal/DoD/policy modification.
type RuntimeImplementationWorkInformation struct {
	CoverageWorkItemID common.CoverageWorkItemID `json:"coverageWorkItemId"`
	PurposeRef         string                    `json:"purposeRef"`
	TicketID           common.TicketID           `json:"ticketId"`
	ResolutionID       common.ResolutionID       `json:"resolutionId"`
	Summary            string                    `json:"summary"`
}

func (i RuntimeImplementationWorkInformation) Validate() error {
	if i.CoverageWorkItemID == "" || i.PurposeRef == "" || i.TicketID == "" || i.ResolutionID == "" ||
		i.Summary == "" || strings.TrimSpace(i.Summary) != i.Summary || !utf8.ValidString(i.Summary) || len(i.Summary) > RuntimeValidationInputReviewMaxReasonBytes {
		return fmt.Errorf("implementation work information requires exact source identity and bounded facts")
	}
	return nil
}

// RuntimeSemanticImplementationWorkInformationForObligations filters resolved
// implementation-work information strictly to CWIs whose current obligation has
// active ImplementationWork vocabulary, preventing unrelated CWIs from seeing or
// binding another CWI's Decision facts.
func RuntimeSemanticImplementationWorkInformationForObligations(values []RuntimeImplementationWorkInformation, obligations []RuntimeSemanticProofObligation) []RuntimeImplementationWorkInformation {
	if len(values) == 0 || len(obligations) == 0 {
		return nil
	}
	allowedCWIs := make(map[common.CoverageWorkItemID]bool, len(obligations))
	for _, obligation := range obligations {
		if obligation.ImplementationWork != nil {
			allowedCWIs[obligation.CoverageWorkItemID] = true
		}
	}
	var ret []RuntimeImplementationWorkInformation
	for _, value := range values {
		if allowedCWIs[value.CoverageWorkItemID] {
			ret = append(ret, value)
		}
	}
	sort.Slice(ret, func(i, j int) bool {
		if ret[i].CoverageWorkItemID != ret[j].CoverageWorkItemID {
			return ret[i].CoverageWorkItemID < ret[j].CoverageWorkItemID
		}
		if ret[i].ResolutionID != ret[j].ResolutionID {
			return ret[i].ResolutionID < ret[j].ResolutionID
		}
		return ret[i].PurposeRef < ret[j].PurposeRef
	})
	return ret
}

func validateRuntimeSemanticImplementationWorkInformation(m RuntimeSemanticPlanManifest) error {
	if len(m.ImplementationWorkInformation) == 0 {
		return nil
	}
	if !reflect.DeepEqual(m.ImplementationWorkInformation, RuntimeSemanticImplementationWorkInformationForObligations(m.ImplementationWorkInformation, m.ProofObligations)) {
		return fmt.Errorf("semantic manifest binds unrelated or unordered implementation work information")
	}
	seenResolutions := make(map[common.ResolutionID]struct{}, len(m.ImplementationWorkInformation))
	perCWICounts := make(map[common.CoverageWorkItemID]int, len(m.ImplementationWorkInformation))
	for _, value := range m.ImplementationWorkInformation {
		if err := value.Validate(); err != nil {
			return err
		}
		if _, duplicate := seenResolutions[value.ResolutionID]; duplicate {
			return fmt.Errorf("semantic manifest duplicates implementation work information resolution %q", value.ResolutionID)
		}
		seenResolutions[value.ResolutionID] = struct{}{}
		perCWICounts[value.CoverageWorkItemID]++
		if perCWICounts[value.CoverageWorkItemID] > MaxImplementationWorkInformationResolutionsPerCWI {
			return fmt.Errorf("semantic manifest exceeds implementation work information budget for CWI %q", value.CoverageWorkItemID)
		}
	}
	return nil
}

func writeRuntimeSemanticImplementationWorkInformationHash(h interface{ Write([]byte) (int, error) }, values []RuntimeImplementationWorkInformation) {
	if len(values) == 0 {
		return
	}
	writeHashString(h, "implementation-work-information/v1")
	for _, value := range values {
		writeHashString(h, string(value.CoverageWorkItemID))
		writeHashString(h, value.PurposeRef)
		writeHashString(h, string(value.TicketID))
		writeHashString(h, string(value.ResolutionID))
		writeHashString(h, value.Summary)
	}
}
