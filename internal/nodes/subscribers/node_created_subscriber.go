package subscribers

import (
	"context"
	"errors"

	"github.com/cronos/keno4min/internal/common"
	"github.com/cronos/keno4min/internal/nodes"
	"github.com/cronos/keno4min/internal/nodes/events"
	"github.com/cronos/keno4min/internal/nodes/usecase"
)

var _ common.DomainEventSubscriber = (*NodeCreatedSubscriber)(nil)

type NodeCreatedSubscriber struct {
	create *usecase.Create
}

func NewNodeCretedSubscriber(create *usecase.Create) *NodeCreatedSubscriber {
	return &NodeCreatedSubscriber{
		create: create,
	}
}

func (h NodeCreatedSubscriber) On(ctx context.Context, domainEvent common.DomainEvent) error {
	event, ok := domainEvent.(events.NodeCreated)
	if !ok {
		return errors.New("domain event isn't NodeCreatedDomainEvent")
	}
	return h.create.Execute(ctx, usecase.CreateParams{
		ID:           event.NodeId,
		ParentId:     event.ParentId,
		Type:         event.NodeType,
		Name:         event.Name,
		Address:      event.Address,
		TimeZone:     event.TimeZone,
		Currency:     event.Currency,
		BalanceCents: event.BalanceCents,
		Active:       event.Active,
		Jackpot:      toJackpot(event.Jackpot),
	})
}

func (n NodeCreatedSubscriber) SubscribeTo() []common.DomainEvent {
	return []common.DomainEvent{events.NodeCreated{}}
}

func (n NodeCreatedSubscriber) Name() string {
	return "cronos.keno4min.node.create_on_node_created"
}

// toJackpot returns nil when the event carries no jackpot, as for admins.
func toJackpot(jackpot *events.NodeCreatedJackpot) *nodes.Jackpot {
	if jackpot == nil {
		return nil
	}
	return &nodes.Jackpot{
		SeedCents:       jackpot.SeedCents,
		MinCents:        jackpot.MinCents,
		MaxCents:        jackpot.MaxCents,
		ContributionBps: jackpot.ContributionBps,
	}
}
