package usecase

import (
	"context"
	"testing"
	"time"
	"uuid"

	draw "github.com/cronos/keno4min/internal/draws"
	drawports "github.com/cronos/keno4min/internal/draws/ports"
	"github.com/cronos/keno4min/internal/nodes"
	"github.com/cronos/keno4min/internal/tickets"
	"github.com/cronos/keno4min/internal/tickets/ports"
)

// fakeDraws implements only GetCurrent.
type fakeDraws struct {
	drawports.Repository
	current *draw.Draw
}

func (f fakeDraws) GetCurrent(context.Context) (*draw.Draw, error) { return f.current, nil }

type fakeNodes struct {
	node  *nodes.Node
	reads int
}

func (f *fakeNodes) FindById(context.Context, uuid.UUID) (*nodes.Node, error) {
	f.reads++
	return f.node, nil
}
func (f *fakeNodes) Save(context.Context, *nodes.Node) error { panic("not used") }

type fakeBalance struct{}

func (fakeBalance) Debit(context.Context, ports.BalanceMovement) (ports.BalanceResult, error) {
	return ports.BalanceResult{BalanceAfterCents: 1000}, nil
}
func (fakeBalance) Credit(context.Context, ports.BalanceMovement) (ports.BalanceResult, error) {
	return ports.BalanceResult{}, nil
}

type savedSale struct {
	ticket          *tickets.Ticket
	contributionBps int64
}

// saleRepository implements only what a sale and a repetition use.
type saleRepository struct {
	ports.Repository
	original *tickets.Ticket
	saved    []savedSale
}

func (r *saleRepository) GenerateCoupon(context.Context) (string, error) { return "0002", nil }
func (r *saleRepository) Save(_ context.Context, ticket *tickets.Ticket, contributionBps int64) error {
	r.saved = append(r.saved, savedSale{ticket: ticket, contributionBps: contributionBps})
	return nil
}
func (r *saleRepository) GetByID(context.Context, uuid.UUID) (*tickets.Ticket, error) {
	return r.original, nil
}

func newSaleFixture(t *testing.T, config *nodes.JackpotConfig) (*Create, *saleRepository, *fakeNodes, *nodes.Node) {
	t.Helper()
	parent := uuid.NewV7()
	club := nodes.New(uuid.NewV7(), &parent, nodes.Club, "Club", "Calle 1", "America/Bogota", "USD", 0, true, config)
	now := time.Now().UTC()
	current := &draw.Draw{
		ID: uuid.NewV7(), TIR: 4321, Status: draw.StatusOpen,
		StartsAt: now.Add(-time.Minute), ClosesAt: now.Add(time.Minute),
	}
	repository := &saleRepository{}
	nodeRepository := &fakeNodes{node: club}
	create := NewCreate(repository, fakeDraws{current: current}, nodeRepository, fakeBalance{})
	return create, repository, nodeRepository, club
}

func saleBets() []tickets.Bet {
	return []tickets.Bet{{Nums: []uint{1, 2, 3}, ValueCents: 500}}
}

func TestSaleOfClubWithJackpotConfigPassesItsContributionBps(t *testing.T) {
	create, repository, nodeRepository, club := newSaleFixture(t, &nodes.JackpotConfig{
		SeedCents: 1000000, MinCents: 5000000, MaxCents: 10000000, ContributionBps: 10,
	})

	if _, err := create.Execute(t.Context(), CreateParams{NodeID: club.ID, CreatedBy: "cashier", Bets: saleBets()}); err != nil {
		t.Fatal(err)
	}

	if len(repository.saved) != 1 || repository.saved[0].contributionBps != 10 {
		t.Fatalf("saved = %+v, want one sale with contributionBps 10", repository.saved)
	}
	if nodeRepository.reads != 1 {
		t.Fatalf("FindById calls = %d, want 1", nodeRepository.reads)
	}
}

func TestSaleOfClubWithoutJackpotConfigPassesZeroContributionBps(t *testing.T) {
	create, repository, nodeRepository, club := newSaleFixture(t, nil)

	if _, err := create.Execute(t.Context(), CreateParams{NodeID: club.ID, CreatedBy: "cashier", Bets: saleBets()}); err != nil {
		t.Fatal(err)
	}

	if len(repository.saved) == 1 && repository.saved[0].ticket.JackpotCents != 0 {
		t.Fatalf("new ticket jackpot = %d, want 0", repository.saved[0].ticket.JackpotCents)
	}
	if len(repository.saved) != 1 || repository.saved[0].contributionBps != 0 {
		t.Fatalf("saved = %+v, want one sale with contributionBps 0", repository.saved)
	}
	if nodeRepository.reads != 1 {
		t.Fatalf("FindById calls = %d, want 1", nodeRepository.reads)
	}
}

func TestRepeatGoesThroughTheSaleAndPassesContributionBps(t *testing.T) {
	create, repository, nodeRepository, club := newSaleFixture(t, &nodes.JackpotConfig{ContributionBps: 10})
	original, err := tickets.Create(uuid.NewV7(), "0001", club.ID, *club.ParentId, 4000, saleBets(), "cashier")
	if err != nil {
		t.Fatal(err)
	}
	original.JackpotCents = 100000
	repository.original = original

	_, err = NewRepeat(repository, create).Execute(t.Context(), RepeatParams{
		TicketID: original.ID, NodeID: club.ID, CreatedBy: "cashier",
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(repository.saved) != 1 {
		t.Fatalf("sales saved = %d, want 1", len(repository.saved))
	}
	sale := repository.saved[0]
	if sale.contributionBps != 10 || sale.ticket.TIR != 4321 || sale.ticket.TotalCents() != 500 {
		t.Fatalf("sale = %+v (tir %d, total %d), want bps 10, tir 4321, total 500",
			sale, sale.ticket.TIR, sale.ticket.TotalCents())
	}
	if sale.ticket.JackpotCents != 0 {
		t.Fatalf("repeated ticket jackpot = %d, want 0", sale.ticket.JackpotCents)
	}
	if nodeRepository.reads != 1 {
		t.Fatalf("FindById calls = %d, want 1", nodeRepository.reads)
	}
}

func (f *fakeNodes) FindJackpotAccumulatedCents(context.Context, uuid.UUID) (int64, bool, error) {
	panic("not used")
}
