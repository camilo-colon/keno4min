package dynamodb

import (
	"testing"
	"uuid"

	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/cronos/keno4min/internal/nodes"
)

func newClub(jackpot *nodes.Jackpot) *nodes.Node {
	parent := uuid.NewV7()
	return nodes.New(uuid.NewV7(), &parent, nodes.Club, "Club Bogotá", "Calle 100 # 15-20",
		"America/Bogota", "USD", 0, true, jackpot)
}

func TestItemRoundTripKeepsTheJackpot(t *testing.T) {
	jackpot := &nodes.Jackpot{SeedCents: 10000000, MinCents: 50000000, MaxCents: 100000000, ContributionBps: 100}
	node := newClub(jackpot)

	av, err := attributevalue.MarshalMap(toItem(node))
	if err != nil {
		t.Fatal(err)
	}
	stored, ok := av["jackpot"].(*types.AttributeValueMemberM)
	if !ok {
		t.Fatalf("jackpot attribute = %T, want a map", av["jackpot"])
	}
	for key, want := range map[string]string{"seedCents": "10000000", "minCents": "50000000", "maxCents": "100000000", "contributionBps": "100"} {
		number, ok := stored.Value[key].(*types.AttributeValueMemberN)
		if !ok || number.Value != want {
			t.Fatalf("jackpot.%s = %v, want N %s", key, stored.Value[key], want)
		}
	}

	var item nodeItem
	if err := attributevalue.UnmarshalMap(av, &item); err != nil {
		t.Fatal(err)
	}
	got, err := fromItem(item)
	if err != nil {
		t.Fatal(err)
	}
	if got.Jackpot == nil || *got.Jackpot != *jackpot {
		t.Fatalf("jackpot = %+v, want %+v", got.Jackpot, jackpot)
	}
}

func TestItemWithoutJackpotOmitsTheAttribute(t *testing.T) {
	av, err := attributevalue.MarshalMap(toItem(newClub(nil)))
	if err != nil {
		t.Fatal(err)
	}
	if _, present := av["jackpot"]; present {
		t.Fatal("jackpot attribute present for a node without jackpot")
	}

	var item nodeItem
	if err := attributevalue.UnmarshalMap(av, &item); err != nil {
		t.Fatal(err)
	}
	got, err := fromItem(item)
	if err != nil {
		t.Fatal(err)
	}
	if got.Jackpot != nil {
		t.Fatalf("jackpot = %+v, want nil", got.Jackpot)
	}
}

// The item written by the manual `aws dynamodb update-item` documented in
// docs/data-model/node-access-patterns.md must decode into the domain.
func TestItemWithJackpotSetByUpdateItemDecodes(t *testing.T) {
	id := uuid.NewV7()
	av := map[string]types.AttributeValue{
		"PK":           &types.AttributeValueMemberS{Value: "NODE#" + id.String()},
		"SK":           &types.AttributeValueMemberS{Value: "META"},
		"id":           &types.AttributeValueMemberS{Value: id.String()},
		"type":         &types.AttributeValueMemberS{Value: "Club"},
		"balanceCents": &types.AttributeValueMemberN{Value: "0"},
		"active":       &types.AttributeValueMemberBOOL{Value: true},
		"jackpot": &types.AttributeValueMemberM{Value: map[string]types.AttributeValue{
			"seedCents":       &types.AttributeValueMemberN{Value: "10000000"},
			"minCents":        &types.AttributeValueMemberN{Value: "50000000"},
			"maxCents":        &types.AttributeValueMemberN{Value: "100000000"},
			"contributionBps": &types.AttributeValueMemberN{Value: "100"},
		}},
	}

	var item nodeItem
	if err := attributevalue.UnmarshalMap(av, &item); err != nil {
		t.Fatal(err)
	}
	got, err := fromItem(item)
	if err != nil {
		t.Fatal(err)
	}
	want := nodes.Jackpot{SeedCents: 10000000, MinCents: 50000000, MaxCents: 100000000, ContributionBps: 100}
	if got.Type != nodes.Club || got.Jackpot == nil || *got.Jackpot != want {
		t.Fatalf("node = %+v jackpot = %+v, want Club with %+v", got, got.Jackpot, want)
	}
}
