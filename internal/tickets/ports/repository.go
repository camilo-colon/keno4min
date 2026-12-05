package ports

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/cronos/keno4min/internal/tickets"
)

var (
	ErrInvalidCursor  = errors.New("invalid pagination cursor")
	ErrTicketNotFound = errors.New("ticket not found")
	// ErrTicketVersionConflict means the ticket changed after it was read, so the write was rejected.
	ErrTicketVersionConflict = errors.New("ticket changed since it was read")
)

type ListParams struct {
	NodeID uuid.UUID
	From   time.Time
	To     time.Time
	Limit  int32
	Cursor string
}

type TicketPage struct {
	Items      []*tickets.Ticket
	NextCursor string
}

type Repository interface {
	GenerateCoupon(context.Context) (string, error)
	// Save stores a new ticket and adds its total to the sales counter of its club
	// and draw, fixing the contribution rate (0 for a club without jackpot).
	Save(ctx context.Context, ticket *tickets.Ticket, contributionBps int64) error
	// Update rewrites an existing ticket with its pending events. Cancelling it also
	// subtracts its total from the sales counter.
	Update(context.Context, *tickets.Ticket) error
	GetByID(context.Context, uuid.UUID) (*tickets.Ticket, error)
	GetByCoupon(context.Context, string) (*tickets.Ticket, error)
	// GetByIDs omits missing tickets and does not preserve the order of ids.
	GetByIDs(context.Context, []uuid.UUID) ([]*tickets.Ticket, error)
	ListByNode(context.Context, ListParams) (TicketPage, error)
}
