package eventstream

import "github.com/muidea/workorch/internal/pkg/repository"

type eventStreamTestBoundRecords struct {
	repository.EventRecordRepository
	binding repository.OwnerRepositoryBinding
}

func (r eventStreamTestBoundRecords) OwnerRepositoryBinding() repository.OwnerRepositoryBinding {
	return r.binding
}

type eventStreamTestBackend struct {
	binding repository.OwnerRepositoryBinding
	records repository.EventRecordRepository
}

func (b eventStreamTestBackend) EventStreamOwnerBinding() repository.OwnerRepositoryBinding {
	return b.binding
}
func (b eventStreamTestBackend) EventStreamOwnerEventRecords() repository.EventRecordRepository {
	return b.records
}

func eventStreamTestOwnerRepositories(records repository.EventRecordRepository) repository.EventStreamOwnerRepositories {
	binding := repository.NewEventStreamOwnerRepositoryBinding()
	owner, err := repository.NewEventStreamOwnerRepositories(eventStreamTestBackend{
		binding: binding,
		records: eventStreamTestBoundRecords{EventRecordRepository: records, binding: binding},
	})
	if err != nil {
		panic(err)
	}
	return owner
}
