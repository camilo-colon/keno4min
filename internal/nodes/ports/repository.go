package ports

import (
	"context"
	"uuid"

	"github.com/cronos/keno4min/internal/nodes"
)

type Repository interface {
	// FindById returns (nil, nil) when the node does not exist.
	FindById(context.Context, uuid.UUID) (*nodes.Node, error)
	Save(context.Context, *nodes.Node) error
	// FindJackpotAccumulatedCents returns the accumulated jackpot of a club, owned by
	// draw-engine. found is false when the club has no jackpot item yet, which is not
	// the same as an accumulated 0. The secret target is never read.
	FindJackpotAccumulatedCents(ctx context.Context, clubID uuid.UUID) (cents int64, found bool, err error)
}
