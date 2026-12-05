package http

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"testing"
	"time"
	"uuid"

	"github.com/cronos/keno4min/internal/platform/auth"
	"github.com/cronos/keno4min/internal/tickets"
	"github.com/cronos/keno4min/internal/tickets/ports"
	"github.com/cronos/keno4min/internal/tickets/usecase"
	"github.com/gofiber/fiber/v3"
)

// jackpotRepository serves the reads and the update of the handlers under test.
type jackpotRepository struct {
	ports.Repository
	tickets []*tickets.Ticket
}

func (r jackpotRepository) GetByID(_ context.Context, id uuid.UUID) (*tickets.Ticket, error) {
	for _, ticket := range r.tickets {
		if ticket.ID == id {
			return ticket, nil
		}
	}
	return nil, ports.ErrTicketNotFound
}

func (r jackpotRepository) GetByCoupon(context.Context, string) (*tickets.Ticket, error) {
	return r.tickets[0], nil
}

func (r jackpotRepository) GetByIDs(context.Context, []uuid.UUID) ([]*tickets.Ticket, error) {
	return r.tickets, nil
}

func (r jackpotRepository) ListByNode(context.Context, ports.ListParams) (ports.TicketPage, error) {
	return ports.TicketPage{Items: r.tickets}, nil
}

func (r jackpotRepository) Update(context.Context, *tickets.Ticket) error { return nil }

type okBalance struct{}

func (okBalance) Credit(context.Context, ports.BalanceMovement) (ports.BalanceResult, error) {
	return ports.BalanceResult{BalanceAfterCents: 9000}, nil
}
func (okBalance) Debit(context.Context, ports.BalanceMovement) (ports.BalanceResult, error) {
	return ports.BalanceResult{}, nil
}

func newJackpotApp(repository ports.Repository) *fiber.App {
	app := fiber.New()
	app.Use(auth.New())
	pay := usecase.NewPay(repository, okBalance{})
	NewRoutes(nil,
		NewListTicketsHandler(usecase.NewList(repository)),
		NewGetTicketHandler(usecase.NewGet(repository)),
		NewGetTicketByCouponHandler(usecase.NewGetByCoupon(repository)),
		NewLookupTicketsHandler(usecase.NewLookup(repository)),
		nil, nil,
		NewPayTicketHandler(pay),
		NewPayAllTicketsHandler(usecase.NewPayAll(repository, pay)),
	).Register(app)
	return app
}

func jackpotTicket(t *testing.T, node uuid.UUID, prize, jackpot int64) *tickets.Ticket {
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

func post(t *testing.T, app *fiber.App, path, token string, body any) (int, []byte) {
	t.Helper()
	payload, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(fiber.MethodPost, path, bytes.NewReader(payload))
	request.Header.Set(fiber.HeaderAuthorization, "Bearer "+token)
	request.Header.Set(fiber.HeaderContentType, fiber.MIMEApplicationJSON)
	response, err := app.Test(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, raw
}

func decode(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var result map[string]any
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatalf("body %s: %v", raw, err)
	}
	return result
}

func firstItem(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	items, ok := decode(t, raw)["items"].([]any)
	if !ok || len(items) != 1 {
		t.Fatalf("body %s has no single item", raw)
	}
	return items[0].(map[string]any)
}

// ticketViews returns the same ticket as every read endpoint shows it.
func ticketViews(t *testing.T, ticket *tickets.Ticket) map[string]map[string]any {
	t.Helper()
	app := newJackpotApp(jackpotRepository{tickets: []*tickets.Ticket{ticket}})
	token := testToken(t, ticket.NodeID)
	views := map[string]map[string]any{}

	_, raw := get(t, app, "/tickets/"+ticket.ID.String(), token)
	views["detail"] = decode(t, []byte(raw))
	_, raw = get(t, app, "/tickets/coupon/0001", token)
	views["coupon"] = decode(t, []byte(raw))
	from := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	status, raw := get(t, app, "/tickets?from="+from.Format(time.RFC3339)+"&to="+from.Add(time.Hour).Format(time.RFC3339), token)
	if status != fiber.StatusOK {
		t.Fatalf("list status = %d; body %s", status, raw)
	}
	views["list"] = firstItem(t, []byte(raw))
	status, rawBytes := post(t, app, "/tickets/lookup", token, map[string]any{"ids": []string{ticket.ID.String()}})
	if status != fiber.StatusOK {
		t.Fatalf("lookup status = %d; body %s", status, rawBytes)
	}
	views["lookup"] = firstItem(t, rawBytes)
	return views
}

func TestTicketReadResponsesCarryPrizeAndJackpot(t *testing.T) {
	ticket := jackpotTicket(t, uuid.NewV7(), 2000, 100000)

	for name, view := range ticketViews(t, ticket) {
		if view["prizeCents"] != float64(2000) || view["jackpotCents"] != float64(100000) {
			t.Fatalf("%s = %v, want prizeCents 2000 and jackpotCents 100000", name, view)
		}
	}
}

func TestTicketReadResponsesAlwaysCarryJackpotCents(t *testing.T) {
	ticket := jackpotTicket(t, uuid.NewV7(), 2000, 0)

	for name, view := range ticketViews(t, ticket) {
		value, present := view["jackpotCents"]
		if !present || value != float64(0) || view["prizeCents"] != float64(2000) {
			t.Fatalf("%s = %v, want jackpotCents 0 present and prizeCents 2000", name, view)
		}
	}
}

func TestPayTicketResponseCarriesJackpotOnlyPayment(t *testing.T) {
	node := uuid.NewV7()
	ticket := jackpotTicket(t, node, 0, 100000)
	app := newJackpotApp(jackpotRepository{tickets: []*tickets.Ticket{ticket}})

	status, raw := post(t, app, "/tickets/"+ticket.ID.String()+"/pay", testToken(t, node), nil)

	if status != fiber.StatusOK {
		t.Fatalf("status = %d; body %s", status, raw)
	}
	body := decode(t, raw)
	if body["prizeCents"] != float64(0) || body["jackpotCents"] != float64(100000) || body["balanceCents"] != float64(9000) {
		t.Fatalf("body = %s, want prizeCents 0, jackpotCents 100000, balanceCents 9000", raw)
	}
}

func TestPayAllResponseKeepsPrizeAndJackpotTotalsSeparate(t *testing.T) {
	node := uuid.NewV7()
	withPrize := jackpotTicket(t, node, 2000, 0)
	jackpotOnly := jackpotTicket(t, node, 0, 100000)
	app := newJackpotApp(jackpotRepository{tickets: []*tickets.Ticket{withPrize, jackpotOnly}})
	from := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)

	status, raw := post(t, app, "/tickets/pay", testToken(t, node), map[string]any{"from": from, "to": from.Add(time.Hour)})

	if status != fiber.StatusOK {
		t.Fatalf("status = %d; body %s", status, raw)
	}
	body := decode(t, raw)
	if body["totalPrizeCents"] != float64(2000) || body["totalJackpotCents"] != float64(100000) {
		t.Fatalf("body = %s, want totalPrizeCents 2000 and totalJackpotCents 100000", raw)
	}
	paid := body["paid"].([]any)
	if len(paid) != 2 {
		t.Fatalf("paid = %v, want 2 tickets", paid)
	}
	first, second := paid[0].(map[string]any), paid[1].(map[string]any)
	if first["prizeCents"] != float64(2000) || first["jackpotCents"] != float64(0) ||
		second["prizeCents"] != float64(0) || second["jackpotCents"] != float64(100000) {
		t.Fatalf("paid = %v, want each ticket with its own prizeCents and jackpotCents", paid)
	}
}
