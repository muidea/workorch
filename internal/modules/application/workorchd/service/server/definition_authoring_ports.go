package server

import (
	"context"

	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
)

type ReadDefinitionAuthoringSuccessAuditFunc func(context.Context, string, string) (workorchdefinitioncontract.DefinitionAuthoringSuccessAuditView, error)
type ReadDefinitionAuthoringDiagnosticFunc func(context.Context, string, string) (workorchdefinitioncontract.DefinitionAuthoringDiagnosticView, error)
type ReadDefinitionAuthoringPreparationDiagnosticFunc func(context.Context, string, string) (workorchdefinitioncontract.DefinitionAuthoringPreparationDiagnosticView, error)

type CreateDefinitionAuthoringFunc func(context.Context, string, string, workorchdefinitioncontract.DefinitionAuthoringCreate) (workorchdefinitioncontract.DefinitionAuthoringView, error)
type ReadDefinitionAuthoringFunc func(context.Context, string) (workorchdefinitioncontract.DefinitionAuthoringView, error)
type CompileDefinitionAuthoringFunc func(context.Context, string, workorchdefinitioncontract.DefinitionAuthoringCompile) (workorchdefinitioncontract.DefinitionAuthoringView, error)
type SaveDefinitionAuthoringFunc func(context.Context, string, workorchdefinitioncontract.DefinitionAuthoringSave) (workorchdefinitioncontract.DefinitionAuthoringView, error)
type ConfirmDefinitionAuthoringFunc func(context.Context, string, workorchdefinitioncontract.DefinitionAuthoringConfirm) (workorchdefinitioncontract.DefinitionAuthoringView, error)

type DefinitionAuthoringPorts struct {
	Create                    CreateDefinitionAuthoringFunc
	Read                      ReadDefinitionAuthoringFunc
	Save                      SaveDefinitionAuthoringFunc
	Compile                   CompileDefinitionAuthoringFunc
	Confirm                   ConfirmDefinitionAuthoringFunc
	ReadSuccessAudit          ReadDefinitionAuthoringSuccessAuditFunc
	ReadDiagnostic            ReadDefinitionAuthoringDiagnosticFunc
	ReadPreparationDiagnostic ReadDefinitionAuthoringPreparationDiagnosticFunc
}
