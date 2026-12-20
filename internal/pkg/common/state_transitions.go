package common

func RunStateIsTerminal(state RunState) bool {
	switch state {
	case RunStateCompleted, RunStateFailed, RunStateCancelled, RunStateSuperseded:
		return true
	default:
		return false
	}
}
