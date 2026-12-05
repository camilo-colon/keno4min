package usecase

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
	"uuid"

	draw "github.com/cronos/keno4min/internal/draws"
	"github.com/cronos/keno4min/internal/draws/ports"
	"github.com/cronos/keno4min/internal/nodes"
)

type fakeDrawRepository struct {
	ports.Repository
}

func (fakeDrawRepository) GetRuntime(context.Context) (*ports.Runtime, error) {
	return &ports.Runtime{Current: ports.CurrentDraw{ClosesAt: time.Now().Add(time.Minute), Tir: 4321}}, nil
}

func (fakeDrawRepository) GetLatestDraws(context.Context) ([]draw.Draw, error) { return nil, nil }

type jackpotItem struct {
	accumulated int64
}

type fakeNodeRepository struct {
	jackpots     map[uuid.UUID]jackpotItem
	nodes        map[uuid.UUID]*nodes.Node
	jackpotErr   error
	findErr      error
	findByIdCall int
}

func (f *fakeNodeRepository) FindJackpotAccumulatedCents(_ context.Context, id uuid.UUID) (int64, bool, error) {
	if f.jackpotErr != nil {
		return 0, false, f.jackpotErr
	}
	item, ok := f.jackpots[id]
	return item.accumulated, ok, nil
}

func (f *fakeNodeRepository) FindById(_ context.Context, id uuid.UUID) (*nodes.Node, error) {
	f.findByIdCall++
	if f.findErr != nil {
		return nil, f.findErr
	}
	return f.nodes[id], nil
}

func (f *fakeNodeRepository) Save(context.Context, *nodes.Node) error { panic("not used") }

func club(seed int64) *nodes.Node {
	parent := uuid.NewV7()
	return nodes.New(uuid.NewV7(), &parent, nodes.Club, "Club", "Calle 1", "America/Bogota", "USD", 0, true,
		&nodes.JackpotConfig{SeedCents: seed, MinCents: 5000000, MaxCents: 10000000, ContributionBps: 10})
}

func TestRuntimeShowsTheAccumulatedOfEachClub(t *testing.T) {
	first, second := uuid.NewV7(), uuid.NewV7()
	repository := &fakeNodeRepository{jackpots: map[uuid.UUID]jackpotItem{
		first: {accumulated: 10250000}, second: {accumulated: 777},
	}}
	useCase := NewGetRuntime(fakeDrawRepository{}, repository)

	got, err := useCase.Execute(t.Context(), first)
	if err != nil {
		t.Fatal(err)
	}
	other, err := useCase.Execute(t.Context(), second)
	if err != nil {
		t.Fatal(err)
	}

	if got.Jp1 != 10250000 || other.Jp1 != 777 {
		t.Fatalf("jp1 = %d and %d, want 10250000 and 777", got.Jp1, other.Jp1)
	}
	if repository.findByIdCall != 0 {
		t.Fatalf("FindById calls = %d, want 0 when the accumulated exists", repository.findByIdCall)
	}
}

func TestRuntimeShowsAnAccumulatedOfZeroWithoutFallingBackToTheSeed(t *testing.T) {
	node := club(1000000)
	repository := &fakeNodeRepository{
		jackpots: map[uuid.UUID]jackpotItem{node.ID: {accumulated: 0}},
		nodes:    map[uuid.UUID]*nodes.Node{node.ID: node},
	}

	got, err := NewGetRuntime(fakeDrawRepository{}, repository).Execute(t.Context(), node.ID)
	if err != nil {
		t.Fatal(err)
	}

	if got.Jp1 != 0 || repository.findByIdCall != 0 {
		t.Fatalf("jp1 = %d, FindById calls = %d, want 0 and 0", got.Jp1, repository.findByIdCall)
	}
}

func TestRuntimeShowsTheSeedWhileTheJackpotItemDoesNotExist(t *testing.T) {
	node := club(1000000)
	repository := &fakeNodeRepository{nodes: map[uuid.UUID]*nodes.Node{node.ID: node}}

	got, err := NewGetRuntime(fakeDrawRepository{}, repository).Execute(t.Context(), node.ID)
	if err != nil {
		t.Fatal(err)
	}

	if got.Jp1 != 1000000 {
		t.Fatalf("jp1 = %d, want the seed 1000000", got.Jp1)
	}
}

func TestRuntimeShowsZeroWithoutItemAndWithoutConfig(t *testing.T) {
	withoutConfig := nodes.New(uuid.NewV7(), nil, nodes.Club, "Club", "Calle 1", "America/Bogota", "USD", 0, true, nil)
	repository := &fakeNodeRepository{nodes: map[uuid.UUID]*nodes.Node{withoutConfig.ID: withoutConfig}}
	useCase := NewGetRuntime(fakeDrawRepository{}, repository)

	got, err := useCase.Execute(t.Context(), withoutConfig.ID)
	if err != nil || got.Jp1 != 0 {
		t.Fatalf("without config: jp1 = %v err = %v, want 0", got, err)
	}
	got, err = useCase.Execute(t.Context(), uuid.NewV7()) // no such node
	if err != nil || got.Jp1 != 0 {
		t.Fatalf("without node: jp1 = %v err = %v, want 0", got, err)
	}
}

func TestRuntimeFailsWhenAnyJackpotReadFails(t *testing.T) {
	boom := errors.New("dynamodb down")

	_, err := NewGetRuntime(fakeDrawRepository{}, &fakeNodeRepository{jackpotErr: boom}).Execute(t.Context(), uuid.NewV7())
	if !errors.Is(err, boom) {
		t.Fatalf("accumulated read: error = %v, want %v", err, boom)
	}
	_, err = NewGetRuntime(fakeDrawRepository{}, &fakeNodeRepository{findErr: boom}).Execute(t.Context(), uuid.NewV7())
	if !errors.Is(err, boom) {
		t.Fatalf("node read: error = %v, want %v", err, boom)
	}
}

func TestRuntimeResultKeepsTheJSONShape(t *testing.T) {
	node := club(0)
	repository := &fakeNodeRepository{jackpots: map[uuid.UUID]jackpotItem{node.ID: {accumulated: 10250000}}}
	got, err := NewGetRuntime(fakeDrawRepository{}, repository).Execute(t.Context(), node.ID)
	if err != nil {
		t.Fatal(err)
	}

	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(raw, &keys); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"t2", "tir", "time_round", "time_wait", "time_betoff", "idv", "balls", "jp1", "history"} {
		if _, ok := keys[key]; !ok {
			t.Fatalf("key %q missing from %s", key, raw)
		}
	}
	if len(keys) != 9 || string(keys["jp1"]) != "10250000" {
		t.Fatalf("body = %s, want the same 9 keys with jp1 as an integer", raw)
	}
}
