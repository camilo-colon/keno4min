package events

import (
	"uuid"

	"github.com/cronos/keno4min/internal/common"
	"github.com/cronos/keno4min/internal/nodes"
)

var _ common.DomainEvent = (*NodeCreated)(nil)

const NodeCreatedType = "cronos.core.node.created"

type NodeCreated struct {
	common.BaseEvent

	NodeId       uuid.UUID           `json:"nodeId"`
	ParentId     *uuid.UUID          `json:"parentId"`
	NodeType     nodes.NodeType      `json:"nodeType"`
	Number       int                 `json:"number"`
	Name         string              `json:"name"`
	Address      string              `json:"address"`
	TimeZone     string              `json:"timeZone"`
	Currency     string              `json:"currency"`
	BalanceCents int                 `json:"balanceCents"`
	Active       bool                `json:"active"`
	Jackpot      *NodeCreatedJackpot `json:"jackpot"`
}

// NodeCreatedJackpot is the jackpot configuration carried by the event. It is
// absent or null for nodes without one, such as admins.
type NodeCreatedJackpot struct {
	SeedCents       int64 `json:"seedCents"`
	MinCents        int64 `json:"minCents"`
	MaxCents        int64 `json:"maxCents"`
	ContributionBps int64 `json:"contributionBps"`
}

// ToDomain returns nil for a nil receiver.
func (j *NodeCreatedJackpot) ToDomain() *nodes.Jackpot {
	if j == nil {
		return nil
	}
	return &nodes.Jackpot{
		SeedCents:       j.SeedCents,
		MinCents:        j.MinCents,
		MaxCents:        j.MaxCents,
		ContributionBps: j.ContributionBps,
	}
}

func (n NodeCreated) Type() string {
	return NodeCreatedType
}
