package usecase

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/cronos/keno4min/internal/tickets"
	"github.com/cronos/keno4min/internal/tickets/ports"
)

// afterVersionConflict picks the error to answer once a write was rejected because the
// ticket changed after it was read. The balance has already been reversed. It rereads
// the ticket and applies the operation to that copy only to learn why it no longer
// holds: if it is invalid now, that domain error is the answer; if it would still be
// valid, or the reread fails, the answer is the conflict. The operation is never
// repeated.
func afterVersionConflict(ctx context.Context, repository ports.Repository, id uuid.UUID, conflict error, apply func(*tickets.Ticket) error) error {
	reread, err := repository.GetByID(ctx, id)
	if err != nil {
		return conflict
	}
	if err := apply(reread); err != nil {
		return err
	}
	return conflict
}

// failedWrite builds the error of a write that failed after the balance moved. A
// version conflict becomes the error of afterVersionConflict, unless the reversal also
// failed: then the conflict is not typed, so the failed reversal is not hidden behind a 409.
func failedWrite(ctx context.Context, repository ports.Repository, id uuid.UUID, writeErr, reversalErr error, apply func(*tickets.Ticket) error) error {
	if !errors.Is(writeErr, ports.ErrTicketVersionConflict) {
		return errors.Join(writeErr, reversalErr)
	}
	if reversalErr != nil {
		return errors.Join(fmt.Errorf("%s", writeErr), reversalErr)
	}
	return afterVersionConflict(ctx, repository, id, writeErr, apply)
}
