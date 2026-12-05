package dynamodb

import (
	"testing"
	"uuid"

	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/cronos/keno4min/internal/nodes"
)

func newClub(jackpotConfig *nodes.JackpotConfig) *nodes.Node {
	parent := uuid.NewV7()
	return nodes.New(uuid.NewV7(), &parent, nodes.Club, "Club Bogotá", "Calle 100 # 15-20",
		"America/Bogota", "USD", 0, true, jackpotConfig)
}

func TestItemRoundTripKeepsTheJackpotConfig(t *testing.T) {
	jackpotConfig := &nodes.JackpotConfig{SeedCents: 10000000, MinCents: 50000000, MaxCents: 100000000, ContributionBps: 10}
	node := newClub(jackpotConfig)

	av, err := attributevalue.MarshalMap(toItem(node))
	if err != nil {
		t.Fatal(err)
	}
	stored, ok := av["jackpotConfig"].(*types.AttributeValueMemberM)
	if !ok {
		t.Fatalf("jackpotConfig attribute = %T, want a map", av["jackpotConfig"])
	}
	for key, want := range map[string]string{"seedCents": "10000000", "minCents": "50000000", "maxCents": "100000000", "contributionBps": "10"} {
		number, ok := stored.Value[key].(*types.AttributeValueMemberN)
		if !ok || number.Value != want {
			t.Fatalf("jackpotConfig.%s = %v, want N %s", key, stored.Value[key], want)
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
	if got.JackpotConfig == nil || *got.JackpotConfig != *jackpotConfig {
		t.Fatalf("jackpot = %+v, want %+v", got.JackpotConfig, jackpotConfig)
	}
}

func TestItemWithoutJackpotConfigOmitsTheAttribute(t *testing.T) {
	av, err := attributevalue.MarshalMap(toItem(newClub(nil)))
	if err != nil {
		t.Fatal(err)
	}
	if _, present := av["jackpotConfig"]; present {
		t.Fatal("jackpotConfig attribute present for a node without jackpot config")
	}

	var item nodeItem
	if err := attributevalue.UnmarshalMap(av, &item); err != nil {
		t.Fatal(err)
	}
	got, err := fromItem(item)
	if err != nil {
		t.Fatal(err)
	}
	if got.JackpotConfig != nil {
		t.Fatalf("jackpotConfig = %+v, want nil", got.JackpotConfig)
	}
}

// An item written by hand with `aws dynamodb update-item` must decode into the domain.
func TestItemWithJackpotConfigSetByUpdateItemDecodes(t *testing.T) {
	id := uuid.NewV7()
	av := map[string]types.AttributeValue{
		"PK":           &types.AttributeValueMemberS{Value: "NODE#" + id.String()},
		"SK":           &types.AttributeValueMemberS{Value: "META"},
		"id":           &types.AttributeValueMemberS{Value: id.String()},
		"type":         &types.AttributeValueMemberS{Value: "Club"},
		"balanceCents": &types.AttributeValueMemberN{Value: "0"},
		"active":       &types.AttributeValueMemberBOOL{Value: true},
		"jackpotConfig": &types.AttributeValueMemberM{Value: map[string]types.AttributeValue{
			"seedCents":       &types.AttributeValueMemberN{Value: "10000000"},
			"minCents":        &types.AttributeValueMemberN{Value: "50000000"},
			"maxCents":        &types.AttributeValueMemberN{Value: "100000000"},
			"contributionBps": &types.AttributeValueMemberN{Value: "10"},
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
	want := nodes.JackpotConfig{SeedCents: 10000000, MinCents: 50000000, MaxCents: 100000000, ContributionBps: 10}
	if got.Type != nodes.Club || got.JackpotConfig == nil || *got.JackpotConfig != want {
		t.Fatalf("node = %+v jackpot = %+v, want Club with %+v", got, got.JackpotConfig, want)
	}
}

// Items written before the rename only carry the `jackpot` attribute; it is not read.
func TestItemWithOnlyTheLegacyJackpotAttributeHasNoJackpotConfig(t *testing.T) {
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
	if got.JackpotConfig != nil {
		t.Fatalf("jackpotConfig = %+v, want nil", got.JackpotConfig)
	}
}

// The creation of a club with jackpot writes jackpotConfig and never the old attribute.
func TestItemWithJackpotConfigDoesNotWriteTheLegacyJackpotAttribute(t *testing.T) {
	node := newClub(&nodes.JackpotConfig{SeedCents: 10000000, MinCents: 50000000, MaxCents: 100000000, ContributionBps: 10})

	av, err := attributevalue.MarshalMap(toItem(node))
	if err != nil {
		t.Fatal(err)
	}
	if _, present := av["jackpot"]; present {
		t.Fatal("legacy jackpot attribute written for a node with jackpot config")
	}
	if _, present := av["jackpotConfig"]; !present {
		t.Fatal("jackpotConfig attribute missing")
	}
}
