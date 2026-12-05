package tickets

import (
	"encoding/json"
	"errors"
	"testing"
	"time"
	"uuid"
)

func newTicketWithStatus(t *testing.T, status Status, prizeCents, jackpotCents int64) *Ticket {
	t.Helper()
	ticket, err := Create(uuid.NewV7(), "0001", uuid.NewV7(), uuid.NewV7(), 4321,
		[]Bet{{Nums: []uint{1, 2, 3}, ValueCents: 500}}, "cashier")
	if err != nil {
		t.Fatal(err)
	}
	ticket.PullDomainEvents()
	ticket.Status = status
	ticket.PrizeCents = prizeCents
	ticket.JackpotCents = jackpotCents
	return ticket
}

func TestPayAcceptsAWinningTicketWithOnlyJackpot(t *testing.T) {
	ticket := newTicketWithStatus(t, StatusWinning, 0, 100000)

	if err := ticket.Pay("cashier", time.Now()); err != nil {
		t.Fatal(err)
	}
	if ticket.Status != StatusPaid || ticket.JackpotCents != 100000 {
		t.Fatalf("status = %s jackpot = %d, want paid with the jackpot kept", ticket.Status, ticket.JackpotCents)
	}
}

func TestPayAcceptsAWinningTicketWithOnlyPrize(t *testing.T) {
	ticket := newTicketWithStatus(t, StatusWinning, 2000, 0)

	if err := ticket.Pay("cashier", time.Now()); err != nil {
		t.Fatal(err)
	}
	if ticket.Status != StatusPaid {
		t.Fatalf("status = %s, want paid", ticket.Status)
	}
}

func TestPayRejectsAWinningTicketWithoutAnyAmount(t *testing.T) {
	ticket := newTicketWithStatus(t, StatusWinning, 0, 0)

	err := ticket.Pay("cashier", time.Now())

	if !errors.Is(err, ErrTicketNotPayable) {
		t.Fatalf("error = %v, want ErrTicketNotPayable", err)
	}
	if ticket.Status != StatusWinning {
		t.Fatalf("status = %s, want winning", ticket.Status)
	}
}

func TestPayRejectsNonWinningStatusesEvenWithJackpot(t *testing.T) {
	for _, status := range []Status{StatusPending, StatusLost, StatusCancelled} {
		ticket := newTicketWithStatus(t, status, 0, 100000)

		err := ticket.Pay("cashier", time.Now())

		if !errors.Is(err, ErrTicketNotPayable) {
			t.Fatalf("status %s: error = %v, want ErrTicketNotPayable", status, err)
		}
	}
	paid := newTicketWithStatus(t, StatusPaid, 0, 100000)
	if err := paid.Pay("cashier", time.Now()); !errors.Is(err, ErrTicketAlreadyPaid) {
		t.Fatalf("paid: error = %v, want ErrTicketAlreadyPaid", err)
	}
}

func TestPaidEventKeepsPrizeAndJackpotSeparate(t *testing.T) {
	cases := []struct {
		name                         string
		prize, jackpot, wantP, wantJ int64
	}{
		{"prize and jackpot", 2000, 100000, 2000, 100000},
		{"only jackpot", 0, 100000, 0, 100000},
		{"no jackpot", 2000, 0, 2000, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ticket := newTicketWithStatus(t, StatusWinning, c.prize, c.jackpot)
			if err := ticket.Pay("cashier", time.Now()); err != nil {
				t.Fatal(err)
			}
			events := ticket.PullDomainEvents()
			if len(events) != 1 {
				t.Fatalf("events = %d, want 1", len(events))
			}
			raw, err := json.Marshal(events[0])
			if err != nil {
				t.Fatal(err)
			}
			var detail map[string]any
			if err := json.Unmarshal(raw, &detail); err != nil {
				t.Fatal(err)
			}
			if detail["prizeCents"] != float64(c.wantP) || detail["jackpotCents"] != float64(c.wantJ) {
				t.Fatalf("detail = %s, want prizeCents %d and jackpotCents %d", raw, c.wantP, c.wantJ)
			}
		})
	}
}
