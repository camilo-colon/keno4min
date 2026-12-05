package dynamodb

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cronos/keno4min/internal/tickets"
)

func TestSaveSendsFiveOperationsWithTheTicketFirst(t *testing.T) {
	repository, captured := newCapturingRepository(t)
	ticket := newPendingTicket(t)

	if err := repository.Save(t.Context(), ticket, 10); err != nil {
		t.Fatal(err)
	}

	if len(captured.TransactItems) != 5 {
		t.Fatalf("operations = %d, want 5", len(captured.TransactItems))
	}
	first := captured.TransactItems[0].Put
	if first == nil || first.Item["PK"].S != "TICKET#"+ticket.ID.String() {
		t.Fatalf("first operation = %+v, want the ticket put", captured.TransactItems[0])
	}
	if captured.TransactItems[4].Update == nil {
		t.Fatal("last operation is not the counter update")
	}
}

func TestSaveAddsTheTicketTotalToTheSalesCounter(t *testing.T) {
	repository, captured := newCapturingRepository(t)
	ticket := newPendingTicket(t) // total 258 cents

	if err := repository.Save(t.Context(), ticket, 10); err != nil {
		t.Fatal(err)
	}

	updates := salesCounterUpdates(captured)
	if len(updates) != 1 {
		t.Fatalf("sales counter updates = %d, want 1", len(updates))
	}
	update := updates[0]
	wantKey := map[string]capturedValue{
		"PK": {S: "SALES#TIR#4321"},
		"SK": {S: "NODE#" + ticket.NodeID.String()},
	}
	if !reflect.DeepEqual(update.Key, wantKey) {
		t.Fatalf("key = %+v, want %+v", update.Key, wantKey)
	}
	if want := "ADD soldCents :total SET contributionBps = :bps, #ttl = :ttl"; update.UpdateExpression != want {
		t.Fatalf("expression = %q, want %q", update.UpdateExpression, want)
	}
	if want := map[string]string{"#ttl": "ttl"}; !reflect.DeepEqual(update.ExpressionAttributeNames, want) {
		t.Fatalf("names = %v, want %v", update.ExpressionAttributeNames, want)
	}
	wantTTL := strconv.FormatInt(ticket.CreatedAt.Add(24*time.Hour).Unix(), 10)
	wantValues := map[string]capturedValue{
		":total": {N: "258"},
		":bps":   {N: "10"},
		":ttl":   {N: wantTTL},
	}
	if !reflect.DeepEqual(update.ExpressionAttributeValues, wantValues) {
		t.Fatalf("values = %+v, want %+v", update.ExpressionAttributeValues, wantValues)
	}
}

func TestSaveWithoutContributionStillWritesTheCounterWithZeroBps(t *testing.T) {
	repository, captured := newCapturingRepository(t)

	if err := repository.Save(t.Context(), newPendingTicket(t), 0); err != nil {
		t.Fatal(err)
	}

	updates := salesCounterUpdates(captured)
	if len(updates) != 1 {
		t.Fatalf("sales counter updates = %d, want 1", len(updates))
	}
	if got := updates[0].ExpressionAttributeValues[":bps"].N; got != "0" {
		t.Fatalf(":bps = %q, want 0", got)
	}
}

func TestSaveReturnsTheErrorOfARejectedTransaction(t *testing.T) {
	repository, captured := newRejectingRepository(t)

	err := repository.Save(t.Context(), newPendingTicket(t), 10)

	if err == nil {
		t.Fatal("Save succeeded although the transaction was rejected")
	}
	if len(captured.TransactItems) != 5 {
		t.Fatalf("operations sent = %d, want 5", len(captured.TransactItems))
	}
}

func TestUpdateOfCancelledTicketSendsFourOperationsAndSubtractsTheTotal(t *testing.T) {
	repository, captured := newCapturingRepository(t)
	ticket := newPendingTicket(t)
	// A ticket read from the table carries no pending events, only the cancellation's.
	ticket.PullDomainEvents()
	if err := ticket.Cancel("cashier", time.Now()); err != nil {
		t.Fatal(err)
	}

	if err := repository.Update(t.Context(), ticket); err != nil {
		t.Fatal(err)
	}

	if len(captured.TransactItems) != 4 {
		t.Fatalf("operations = %d, want 4", len(captured.TransactItems))
	}
	first := captured.TransactItems[0].Put
	if first == nil || first.Item["PK"].S != "TICKET#"+ticket.ID.String() {
		t.Fatalf("first operation = %+v, want the ticket put", captured.TransactItems[0])
	}
	updates := salesCounterUpdates(captured)
	if len(updates) != 1 {
		t.Fatalf("sales counter updates = %d, want 1", len(updates))
	}
	update := updates[0]
	wantKey := map[string]capturedValue{
		"PK": {S: "SALES#TIR#4321"},
		"SK": {S: "NODE#" + ticket.NodeID.String()},
	}
	if !reflect.DeepEqual(update.Key, wantKey) {
		t.Fatalf("key = %+v, want %+v", update.Key, wantKey)
	}
	if want := "ADD soldCents :negTotal SET #ttl = :ttl"; update.UpdateExpression != want {
		t.Fatalf("expression = %q, want %q", update.UpdateExpression, want)
	}
	if want := map[string]string{"#ttl": "ttl"}; !reflect.DeepEqual(update.ExpressionAttributeNames, want) {
		t.Fatalf("names = %v, want %v", update.ExpressionAttributeNames, want)
	}
	wantTTL := strconv.FormatInt(ticket.CreatedAt.Add(24*time.Hour).Unix(), 10)
	wantValues := map[string]capturedValue{
		":negTotal": {N: "-258"},
		":ttl":      {N: wantTTL},
	}
	if !reflect.DeepEqual(update.ExpressionAttributeValues, wantValues) {
		t.Fatalf("values = %+v, want %+v", update.ExpressionAttributeValues, wantValues)
	}
	if _, present := update.ExpressionAttributeValues[":bps"]; present {
		t.Fatal("cancellation must not set contributionBps")
	}
}

func TestUpdateOfPaidTicketDoesNotTouchTheSalesCounter(t *testing.T) {
	repository, captured := newCapturingRepository(t)
	ticket := newPendingTicket(t)
	ticket.Status = tickets.StatusPaid

	if err := repository.Update(t.Context(), ticket); err != nil {
		t.Fatal(err)
	}

	if len(captured.TransactItems) == 0 {
		t.Fatal("no transaction was sent")
	}
	for _, write := range captured.TransactItems {
		if write.Update != nil {
			t.Fatalf("payment sent an update: %+v", write.Update)
		}
	}
	if updates := salesCounterUpdates(captured); len(updates) != 0 {
		t.Fatalf("sales counter updates = %d, want 0", len(updates))
	}
}

// keno4min never writes the jackpot state or the node items: they belong to draw-engine.
func TestSaleCancellationAndPaymentNeverTouchNodeOrJackpotItems(t *testing.T) {
	cases := map[string]func(t *testing.T, repository Repository) error{
		"sale": func(t *testing.T, repository Repository) error {
			return repository.Save(t.Context(), newPendingTicket(t), 10)
		},
		"cancellation": func(t *testing.T, repository Repository) error {
			ticket := newPendingTicket(t)
			if err := ticket.Cancel("cashier", time.Now()); err != nil {
				t.Fatal(err)
			}
			return repository.Update(t.Context(), ticket)
		},
		"payment": func(t *testing.T, repository Repository) error {
			ticket := newPendingTicket(t)
			ticket.Status = tickets.StatusPaid
			return repository.Update(t.Context(), ticket)
		},
	}
	for name, operate := range cases {
		t.Run(name, func(t *testing.T) {
			repository, captured := newCapturingRepository(t)
			if err := operate(t, repository); err != nil {
				t.Fatal(err)
			}
			if len(captured.TransactItems) == 0 {
				t.Fatal("no transaction was sent")
			}
			for _, write := range captured.TransactItems {
				var keys []map[string]capturedValue
				switch {
				case write.Put != nil:
					keys = append(keys, write.Put.Item)
				case write.Update != nil:
					keys = append(keys, write.Update.Key)
				case write.Delete != nil:
					keys = append(keys, write.Delete.Key)
				}
				for _, key := range keys {
					if strings.HasPrefix(key["PK"].S, "NODE#") || key["SK"].S == "JACKPOT" {
						t.Fatalf("operation targets %s / %s", key["PK"].S, key["SK"].S)
					}
				}
			}
		})
	}
}
