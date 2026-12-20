package readmodelports

func (c OwnerReaderCandidates) RunStatusReaders(owner OwnerReaders) RunStatusReaders {
	if c.Matches(owner) {
		return owner.RunStatusReaders()
	}
	return RunStatusReaders{
		Runs:      c.Runs,
		Tickets:   c.Tickets,
		Approvals: c.Approvals,
	}
}
