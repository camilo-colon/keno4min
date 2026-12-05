package subscribers

import (
	"encoding/json"
	"testing"

	"github.com/cronos/keno4min/internal/nodes"
	"github.com/cronos/keno4min/internal/nodes/events"
)

func TestToJackpotConfigMapsTheFourEventFields(t *testing.T) {
	got := toJackpotConfig(&events.NodeCreatedJackpot{
		SeedCents: 10000000, MinCents: 50000000, MaxCents: 100000000, ContributionBps: 10,
	})

	want := nodes.JackpotConfig{SeedCents: 10000000, MinCents: 50000000, MaxCents: 100000000, ContributionBps: 10}
	if got == nil || *got != want {
		t.Fatalf("config = %+v, want %+v", got, want)
	}
}

func TestToJackpotConfigOfNilIsNil(t *testing.T) {
	if got := toJackpotConfig(nil); got != nil {
		t.Fatalf("config = %+v, want nil", got)
	}
}

// The event keeps its JSON key `jackpot`; only the stored attribute was renamed.
func TestNodeCreatedEventKeepsTheJackpotJSONKey(t *testing.T) {
	var event events.NodeCreated
	raw := `{"jackpot":{"seedCents":1,"minCents":2,"maxCents":3,"contributionBps":4}}`
	if err := json.Unmarshal([]byte(raw), &event); err != nil {
		t.Fatal(err)
	}

	got := toJackpotConfig(event.Jackpot)

	if got == nil || *got != (nodes.JackpotConfig{SeedCents: 1, MinCents: 2, MaxCents: 3, ContributionBps: 4}) {
		t.Fatalf("config = %+v", got)
	}
}
