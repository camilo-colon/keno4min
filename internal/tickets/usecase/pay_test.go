package usecase

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/cronos/keno4min/internal/tickets"
	"github.com/cronos/keno4min/internal/tickets/ports"
)

type recordingBalance struct {
	credits []ports.BalanceMovement
	debits  []ports.BalanceMovement
}

func (b *recordingBalance) Credit(_ context.Context, m ports.BalanceMovement) (ports.BalanceResult, error) {
	b.credits = append(b.credits, m)
	return ports.BalanceResult{BalanceAfterCents: 5000}, nil
}

func (b *recordingBalance) Debit(_ context.Context, m ports.BalanceMovement) (ports.BalanceResult, error) {
	b.debits = append(b.debits, m)
	return ports.BalanceResult{}, nil
}

// payRepository implements only what Pay and PayAll use.
type payRepository struct {
	ports.Repository
	byID      map[uuid.UUID]*tickets.Ticket
	listed    []*tickets.Ticket
	updateErr error
	updated   []*tickets.Ticket
}

func (r *payRepository) GetByID(_ context.Context, id uuid.UUID) (*tickets.Ticket, error) {
	ticket, ok := r.byID[id]
	if !ok {
		return nil, ports.ErrTicketNotFound
	}
	return ticket, nil
}

func (r *payRepository) ListByNode(context.Context, ports.ListParams) (ports.TicketPage, error) {
	return ports.TicketPage{Items: r.listed}, nil
}

func (r *payRepository) Update(_ context.Context, ticket *tickets.Ticket) error {
	if r.updateErr != nil {
		return r.updateErr
	}
	r.updated = append(r.updated, ticket)
	return nil
}

var payFrom = time.Date(2026, time.November, 20, 15, 0, 0, 0, time.UTC)

func winningTicket(t *testing.T, node uuid.UUID, prize, jackpot int64) *tickets.Ticket {
	t.Helper()
	ticket, err := tickets.Create(uuid.NewV7(), "0001", node, uuid.NewV7(), 4321,
		[]tickets.Bet{{Nums: []uint{1, 2, 3}, ValueCents: 500}}, "cashier")
	if err != nil {
		t.Fatal(err)
	}
	ticket.Status = tickets.StatusWinning
	ticket.PrizeCents = prize
	ticket.JackpotCents = jackpot
	return ticket
}

func TestPayCreditsPrizePlusJackpot(t *testing.T) {
	node := uuid.NewV7()
	ticket := winningTicket(t, node, 2000, 100000)
	repository := &payRepository{byID: map[uuid.UUID]*tickets.Ticket{ticket.ID: ticket}}
	balance := &recordingBalance{}

	result, err := NewPay(repository, balance).Execute(t.Context(), PayParams{TicketID: ticket.ID, NodeID: node, PaidBy: "cashier"})
	if err != nil {
		t.Fatal(err)
	}

	if len(balance.credits) != 1 || balance.credits[0].AmountCents != 102000 {
		t.Fatalf("credits = %+v, want one of 102000", balance.credits)
	}
	if result.PrizeCents != 2000 || result.JackpotCents != 100000 {
		t.Fatalf("result = %+v, want prize 2000 and jackpot 100000", result)
	}
	if len(repository.updated) != 1 || repository.updated[0].JackpotCents != 100000 {
		t.Fatalf("updated = %+v, want the paid ticket keeping its jackpot", repository.updated)
	}
}

func TestPayOfJackpotOnlyTicketCreditsTheJackpot(t *testing.T) {
	node := uuid.NewV7()
	ticket := winningTicket(t, node, 0, 100000)
	repository := &payRepository{byID: map[uuid.UUID]*tickets.Ticket{ticket.ID: ticket}}
	balance := &recordingBalance{}

	result, err := NewPay(repository, balance).Execute(t.Context(), PayParams{TicketID: ticket.ID, NodeID: node, PaidBy: "cashier"})
	if err != nil {
		t.Fatal(err)
	}

	if len(balance.credits) != 1 || balance.credits[0].AmountCents != 100000 {
		t.Fatalf("credits = %+v, want one of 100000", balance.credits)
	}
	if result.PrizeCents != 0 || result.JackpotCents != 100000 {
		t.Fatalf("result = %+v, want prize 0 and jackpot 100000", result)
	}
}

func TestPayReversesTheSameAmountWhenUpdateFails(t *testing.T) {
	node := uuid.NewV7()
	ticket := winningTicket(t, node, 2000, 100000)
	updateErr := errors.New("dynamodb down")
	repository := &payRepository{byID: map[uuid.UUID]*tickets.Ticket{ticket.ID: ticket}, updateErr: updateErr}
	balance := &recordingBalance{}

	_, err := NewPay(repository, balance).Execute(t.Context(), PayParams{TicketID: ticket.ID, NodeID: node, PaidBy: "cashier"})

	if !errors.Is(err, updateErr) {
		t.Fatalf("error = %v, want the update error", err)
	}
	if len(balance.debits) != 1 || balance.debits[0].AmountCents != 102000 ||
		balance.debits[0].Reason != ports.ReasonTicketPaymentReversal {
		t.Fatalf("debits = %+v, want one reversal of 102000", balance.debits)
	}
}

func TestPayRejectsAWinningTicketWithoutPrizeNorJackpot(t *testing.T) {
	node := uuid.NewV7()
	ticket := winningTicket(t, node, 0, 0)
	repository := &payRepository{byID: map[uuid.UUID]*tickets.Ticket{ticket.ID: ticket}}
	balance := &recordingBalance{}

	_, err := NewPay(repository, balance).Execute(t.Context(), PayParams{TicketID: ticket.ID, NodeID: node, PaidBy: "cashier"})

	if !errors.Is(err, tickets.ErrTicketNotPayable) || len(balance.credits) != 0 {
		t.Fatalf("error = %v credits = %d, want ErrTicketNotPayable and no credit", err, len(balance.credits))
	}
}

func TestPayAllPaysJackpotOnlyWinnersAndTotalsStaySeparate(t *testing.T) {
	node := uuid.NewV7()
	withPrize := winningTicket(t, node, 2000, 0)
	jackpotOnly := winningTicket(t, node, 0, 100000)
	repository := &payRepository{listed: []*tickets.Ticket{withPrize, jackpotOnly}}
	balance := &recordingBalance{}
	pay := NewPay(repository, balance)

	result, err := NewPayAll(repository, pay).Execute(t.Context(), PayAllParams{
		NodeID: node, PaidBy: "cashier", From: payFrom, To: payFrom.Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(result.Paid) != 2 || len(result.Failed) != 0 {
		t.Fatalf("paid = %d failed = %d, want 2 and 0", len(result.Paid), len(result.Failed))
	}
	if len(balance.credits) != 2 || balance.credits[0].AmountCents != 2000 || balance.credits[1].AmountCents != 100000 {
		t.Fatalf("credits = %+v, want 2000 and 100000", balance.credits)
	}
	if result.TotalPrizeCents() != 2000 || result.TotalJackpotCents() != 100000 {
		t.Fatalf("totals = %d / %d, want prize 2000 and jackpot 100000", result.TotalPrizeCents(), result.TotalJackpotCents())
	}
	if result.Paid[1].PrizeCents != 0 || result.Paid[1].JackpotCents != 100000 {
		t.Fatalf("jackpot-only paid ticket = %+v", result.Paid[1])
	}
}

func TestPayAllReversesTheSameAmountWhenUpdateFails(t *testing.T) {
	node := uuid.NewV7()
	ticket := winningTicket(t, node, 2000, 100000)
	repository := &payRepository{listed: []*tickets.Ticket{ticket}, updateErr: errors.New("dynamodb down")}
	balance := &recordingBalance{}

	result, err := NewPayAll(repository, NewPay(repository, balance)).Execute(t.Context(), PayAllParams{
		NodeID: node, PaidBy: "cashier", From: payFrom, To: payFrom.Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(result.Failed) != 1 || len(result.Paid) != 0 {
		t.Fatalf("paid = %d failed = %d, want 0 and 1", len(result.Paid), len(result.Failed))
	}
	if len(balance.debits) != 1 || balance.debits[0].AmountCents != 102000 {
		t.Fatalf("debits = %+v, want one reversal of 102000", balance.debits)
	}
}
