package subscribers

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"uuid"

	"github.com/cronos/keno4min/internal/common"
	"github.com/cronos/keno4min/internal/nodes"
	"github.com/cronos/keno4min/internal/nodes/events"
	"github.com/cronos/keno4min/internal/nodes/usecase"
	"github.com/cronos/keno4min/internal/platform/workerfx"
)

// clubBogotaDetail is the detail of a node.created event captured from the
// core outbox, with the jackpot configuration of the club.
const clubBogotaDetail = `{"name": "Club Bogotá", "active": true, "nodeId": "7a08489f-6f3a-4482-bead-7fdd8bf96ffe", "number": 3, "address": "Calle 100 # 15-20", "eventId": "510141b1-eb18-4d54-982e-154f3e7ee601", "jackpot": {"maxCents": 100000000, "minCents": 50000000, "seedCents": 10000000, "contributionBps": 100}, "currency": "USD", "nodeType": "Club", "parentId": "f6aa1c1a-d6d6-43e2-af00-e1ccaef6e5d5", "timeZone": "America/Bogota", "occurredOnUtc": "2026-12-01T13:44:54.144121Z"}`

const adminDetail = `{"name": "Admin", "active": true, "nodeId": "f6aa1c1a-d6d6-43e2-af00-e1ccaef6e5d5", "number": 1, "address": "Calle 1", "eventId": "0f3a9a0e-3f43-4a8c-9a47-2f0f0d1b6b11", "jackpot": null, "currency": "USD", "nodeType": "Admin", "parentId": null, "timeZone": "America/Bogota", "occurredOnUtc": "2026-12-01T13:00:00.000000Z"}`

// deserialize decodes a detail through the same path the worker uses.
func deserialize(t *testing.T, detail string) events.NodeCreated {
	t.Helper()
	deserializer, err := workerfx.NewDomainEventJSONDeserializer([]common.DomainEvent{events.NodeCreated{}})
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]json.RawMessage{
		"detail-type": json.RawMessage(`"` + events.NodeCreatedType + `"`),
		"detail":      json.RawMessage(detail),
	})
	if err != nil {
		t.Fatal(err)
	}
	event, err := deserializer.Deserialize(body)
	if err != nil {
		t.Fatal(err)
	}
	created, ok := event.(events.NodeCreated)
	if !ok {
		t.Fatalf("event = %T, want NodeCreated", event)
	}
	return created
}

func TestNodeCreatedCarriesTheJackpotOfTheOutbox(t *testing.T) {
	event := deserialize(t, clubBogotaDetail)

	if event.NodeType != nodes.Club {
		t.Fatalf("nodeType = %q, want Club", event.NodeType)
	}
	want := events.NodeCreatedJackpot{SeedCents: 10000000, MinCents: 50000000, MaxCents: 100000000, ContributionBps: 100}
	if event.Jackpot == nil || *event.Jackpot != want {
		t.Fatalf("jackpot = %+v, want %+v", event.Jackpot, want)
	}
}

func TestNodeCreatedWithNullOrAbsentJackpotHasNone(t *testing.T) {
	absent := strings.Replace(adminDetail, `"jackpot": null, `, "", 1)
	if absent == adminDetail {
		t.Fatal("fixture still has the jackpot key")
	}
	for name, detail := range map[string]string{"null": adminDetail, "absent": absent} {
		t.Run(name, func(t *testing.T) {
			if got := deserialize(t, detail).Jackpot; got != nil {
				t.Fatalf("jackpot = %+v, want nil", got)
			}
		})
	}
}

type memoryRepository struct {
	saved []*nodes.Node
}

func (r *memoryRepository) FindById(context.Context, uuid.UUID) (*nodes.Node, error) {
	return nil, nil
}

func (r *memoryRepository) Save(_ context.Context, node *nodes.Node) error {
	r.saved = append(r.saved, node)
	return nil
}

func TestSubscriberPassesTheJackpotToTheSavedNode(t *testing.T) {
	repository := &memoryRepository{}
	subscriber := NewNodeCretedSubscriber(usecase.NewCreate(repository))

	// The admin has no parent, so the use case does not look the parent up.
	if err := subscriber.On(t.Context(), deserialize(t, adminDetail)); err != nil {
		t.Fatal(err)
	}
	if got := repository.saved[0].Jackpot; got != nil {
		t.Fatalf("admin jackpot = %+v, want nil", got)
	}

	// The fake repository finds no parent, so the club is delivered as a root.
	want := &nodes.Jackpot{SeedCents: 10000000, MinCents: 50000000, MaxCents: 100000000, ContributionBps: 100}
	event := deserialize(t, clubBogotaDetail)
	event.ParentId = nil
	if err := subscriber.On(t.Context(), event); err != nil {
		t.Fatal(err)
	}
	got := repository.saved[1].Jackpot
	if got == nil || *got != *want {
		t.Fatalf("club jackpot = %+v, want %+v", got, want)
	}
	if repository.saved[1].Type != nodes.Club {
		t.Fatalf("type = %q, want Club", repository.saved[1].Type)
	}
}
