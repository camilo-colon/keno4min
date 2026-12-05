package common

type Aggregate interface {
	PullDomainEvents() []DomainEvent
}

var _ Aggregate = (*AggregateRoot)(nil)

type AggregateRoot struct {
	// Version is the optimistic-lock token of the persisted aggregate: zero means it was
	// never saved. Only the repository changes it, after a write is confirmed.
	Version int64

	domainEvents []DomainEvent
}

func (a *AggregateRoot) Record(event DomainEvent) {
	a.domainEvents = append(a.domainEvents, event)
}

func (a *AggregateRoot) PullDomainEvents() []DomainEvent {
	events := a.domainEvents
	a.domainEvents = nil
	return events
}
