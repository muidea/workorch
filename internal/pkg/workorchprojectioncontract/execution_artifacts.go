package workorchprojectioncontract

//workorch:gen value_ops=clone
type Artifact struct {
	ID                 string         `json:"id"`
	WorkspaceID        string         `json:"workspaceId"`
	RunID              string         `json:"runId,omitempty"`
	ResultID           string         `json:"resultId,omitempty"`
	StepID             string         `json:"stepId,omitempty"`
	ToolCallID         string         `json:"toolCallId,omitempty"`
	PatchID            string         `json:"patchId,omitempty"`
	ValidationResultID string         `json:"validationResultId,omitempty"`
	ArtifactType       string         `json:"artifactType"`
	Category           string         `json:"category,omitempty"`
	Name               string         `json:"name,omitempty"`
	Summary            string         `json:"summary,omitempty"`
	URI                string         `json:"uri,omitempty"`
	ContentType        string         `json:"contentType,omitempty"`
	State              string         `json:"state"`
	EvidenceRefs       []string       `json:"evidenceRefs,omitempty"`
	Metadata           map[string]any `json:"metadata,omitempty"`
	CreatedAt          string         `json:"createdAt,omitempty"`
	UpdatedAt          string         `json:"updatedAt,omitempty"`
}

//workorch:gen value_ops=clone
type ArtifactContinuation struct {
	ID                string         `json:"id"`
	WorkspaceID       string         `json:"workspaceId"`
	RunID             string         `json:"runId"`
	RootStepID        string         `json:"rootStepId,omitempty"`
	ArtifactID        string         `json:"artifactId"`
	TargetRef         string         `json:"targetRef"`
	Operation         string         `json:"operation,omitempty"`
	State             string         `json:"state"`
	ExpectedSequence  int            `json:"expectedSequence,omitempty"`
	ReceivedSequences []int          `json:"receivedSequences,omitempty"`
	FinalReceived     bool           `json:"finalReceived,omitempty"`
	BytesWritten      int64          `json:"bytesWritten,omitempty"`
	RollingHash       string         `json:"rollingHash,omitempty"`
	LastChunkHash     string         `json:"lastChunkHash,omitempty"`
	CoverageTargets   []string       `json:"coverageTargets,omitempty"`
	EvidenceRefs      []string       `json:"evidenceRefs,omitempty"`
	FailureReason     string         `json:"failureReason,omitempty"`
	CreatedAt         string         `json:"createdAt,omitempty"`
	UpdatedAt         string         `json:"updatedAt,omitempty"`
	Progress          map[string]any `json:"progress,omitempty"`
}

func CloneArtifacts(items []Artifact) []Artifact {
	if items == nil {
		return nil
	}
	ret := make([]Artifact, 0, len(items))
	for _, item := range items {
		item.EvidenceRefs = append([]string(nil), item.EvidenceRefs...)
		item.Metadata = cloneJSONMap(item.Metadata)
		ret = append(ret, item)
	}
	return ret
}

func CloneArtifactContinuations(items []ArtifactContinuation) []ArtifactContinuation {
	if items == nil {
		return nil
	}
	ret := make([]ArtifactContinuation, 0, len(items))
	for _, item := range items {
		item.ReceivedSequences = append([]int(nil), item.ReceivedSequences...)
		item.CoverageTargets = append([]string(nil), item.CoverageTargets...)
		item.EvidenceRefs = append([]string(nil), item.EvidenceRefs...)
		item.Progress = cloneJSONMap(item.Progress)
		ret = append(ret, item)
	}
	return ret
}

func cloneJSONMap(input map[string]any) map[string]any {
	if input == nil {
		return nil
	}
	ret := make(map[string]any, len(input))
	for key, value := range input {
		ret[key] = cloneJSONValue(value)
	}
	return ret
}

func cloneJSONValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return cloneJSONMap(typed)
	case []any:
		ret := make([]any, len(typed))
		for index, item := range typed {
			ret[index] = cloneJSONValue(item)
		}
		return ret
	case []map[string]any:
		return cloneJSONMaps(typed)
	case []string:
		return append([]string(nil), typed...)
	case []int:
		return append([]int(nil), typed...)
	case []float64:
		return append([]float64(nil), typed...)
	case []bool:
		return append([]bool(nil), typed...)
	case map[string]string:
		ret := make(map[string]string, len(typed))
		for key, item := range typed {
			ret[key] = item
		}
		return ret
	case map[string]int:
		ret := make(map[string]int, len(typed))
		for key, item := range typed {
			ret[key] = item
		}
		return ret
	default:
		return typed
	}
}
