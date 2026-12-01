package nodes

import "uuid"

type NodeType string

const (
	Admin NodeType = "Admin"
	Club  NodeType = "Club"
)

// Jackpot is the per-node jackpot configuration. Amounts are in cents of the
// node currency; ContributionBps is in basis points (1% = 100).
type Jackpot struct {
	SeedCents       int64
	MinCents        int64
	MaxCents        int64
	ContributionBps int64
}

type Node struct {
	ID           uuid.UUID
	ParentId     *uuid.UUID
	Type         NodeType
	Name         string
	Address      string
	TimeZone     string
	Currency     string
	BalanceCents int
	Active       bool
	Jackpot      *Jackpot
}

func New(id uuid.UUID, parentId *uuid.UUID, nodeType NodeType, name, address, timeZone, currency string, balanceCents int, active bool, jackpot *Jackpot) *Node {
	return &Node{
		ID:           id,
		ParentId:     parentId,
		Type:         nodeType,
		Name:         name,
		TimeZone:     timeZone,
		Address:      address,
		Currency:     currency,
		BalanceCents: balanceCents,
		Active:       active,
		Jackpot:      jackpot,
	}
}
