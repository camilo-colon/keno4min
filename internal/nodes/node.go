package nodes

import "uuid"

type NodeType string

const (
	Admin NodeType = "Admin"
	Club  NodeType = "Club"
)

type JackpotConfig struct {
	SeedCents       int64
	MinCents        int64
	MaxCents        int64
	ContributionBps int64 //ContributionBps is in basis points (1% = 100)
}

type Node struct {
	ID            uuid.UUID
	ParentId      *uuid.UUID
	Type          NodeType
	Name          string
	Address       string
	TimeZone      string
	Currency      string
	BalanceCents  int
	Active        bool
	JackpotConfig *JackpotConfig
}

func New(id uuid.UUID, parentId *uuid.UUID, nodeType NodeType, name, address, timeZone, currency string, balanceCents int, active bool, jackpotConfig *JackpotConfig) *Node {
	return &Node{
		ID:            id,
		ParentId:      parentId,
		Type:          nodeType,
		Name:          name,
		TimeZone:      timeZone,
		Address:       address,
		Currency:      currency,
		BalanceCents:  balanceCents,
		Active:        active,
		JackpotConfig: jackpotConfig,
	}
}
