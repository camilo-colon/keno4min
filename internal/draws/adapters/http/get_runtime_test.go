package http

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"uuid"

	draw "github.com/cronos/keno4min/internal/draws"
	"github.com/cronos/keno4min/internal/draws/ports"
	"github.com/cronos/keno4min/internal/draws/usecase"
	"github.com/cronos/keno4min/internal/nodes"
	"github.com/cronos/keno4min/internal/platform/auth"
	"github.com/gofiber/fiber/v3"
)

type runtimeDraws struct{ ports.Repository }

func (runtimeDraws) GetRuntime(context.Context) (*ports.Runtime, error) {
	return &ports.Runtime{Current: ports.CurrentDraw{ClosesAt: time.Now().Add(time.Minute), Tir: 4321}}, nil
}
func (runtimeDraws) GetLatestDraws(context.Context) ([]draw.Draw, error) { return nil, nil }

// jackpotNodes holds the accumulated per club; a TargetCents it never exposes would
// live in the table, not in this port.
type jackpotNodes struct {
	accumulated map[uuid.UUID]int64
	err         error
}

func (j jackpotNodes) FindJackpotAccumulatedCents(_ context.Context, id uuid.UUID) (int64, bool, error) {
	if j.err != nil {
		return 0, false, j.err
	}
	cents, ok := j.accumulated[id]
	return cents, ok, nil
}
func (jackpotNodes) FindById(context.Context, uuid.UUID) (*nodes.Node, error) { return nil, nil }
func (jackpotNodes) Save(context.Context, *nodes.Node) error                  { panic("not used") }

func runtimeApp(repository jackpotNodes, withAuth bool) *fiber.App {
	app := fiber.New()
	if withAuth {
		app.Use(auth.New())
	}
	handler := NewGetRuntimeHandler(usecase.NewGetRuntime(runtimeDraws{}, repository))
	NewRoutes(handler).Register(app)
	return app
}

func runtimeGet(t *testing.T, app *fiber.App, token string) (int, string) {
	t.Helper()
	request := httptest.NewRequest(fiber.MethodGet, "/draws/runtime", nil)
	if token != "" {
		request.Header.Set(fiber.HeaderAuthorization, "Bearer "+token)
	}
	response, err := app.Test(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, string(body)
}

func clubToken(t *testing.T, nodeID uuid.UUID) string {
	t.Helper()
	payload, err := json.Marshal(map[string]string{
		"sub": uuid.NewV7().String(), "unique_name": "cashier", "role": "cashier", "node_id": nodeID.String(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return "e30." + base64.RawURLEncoding.EncodeToString(payload) + ".signature"
}

func TestRuntimeAnswersEachClubItsOwnJackpot(t *testing.T) {
	first, second := uuid.NewV7(), uuid.NewV7()
	app := runtimeApp(jackpotNodes{accumulated: map[uuid.UUID]int64{first: 10250000, second: 777}}, true)

	for club, want := range map[uuid.UUID]float64{first: 10250000, second: 777} {
		status, body := runtimeGet(t, app, clubToken(t, club))
		if status != fiber.StatusOK {
			t.Fatalf("status = %d; body %s", status, body)
		}
		var decoded map[string]any
		if err := json.Unmarshal([]byte(body), &decoded); err != nil {
			t.Fatal(err)
		}
		if decoded["jp1"] != want {
			t.Fatalf("jp1 = %v, want %v; body %s", decoded["jp1"], want, body)
		}
	}
}

func TestRuntimeKeepsTheKeysAndNeverExposesTheTarget(t *testing.T) {
	club := uuid.NewV7()
	app := runtimeApp(jackpotNodes{accumulated: map[uuid.UUID]int64{club: 10250000}}, true)

	_, body := runtimeGet(t, app, clubToken(t, club))

	var keys map[string]json.RawMessage
	if err := json.Unmarshal([]byte(body), &keys); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"t2", "tir", "time_round", "time_wait", "time_betoff", "idv", "balls", "jp1", "history"} {
		if _, ok := keys[key]; !ok {
			t.Fatalf("key %q missing from %s", key, body)
		}
	}
	if len(keys) != 9 || string(keys["jp1"]) != "10250000" {
		t.Fatalf("body = %s, want the same 9 keys and an integer jp1", body)
	}
	if strings.Contains(strings.ToLower(body), "target") {
		t.Fatalf("body mentions the target: %s", body)
	}
}

func TestRuntimeWithoutIdentityIsUnauthorized(t *testing.T) {
	app := runtimeApp(jackpotNodes{}, false)

	status, body := runtimeGet(t, app, "")

	if status != fiber.StatusUnauthorized {
		t.Fatalf("status = %d, want 401; body %s", status, body)
	}
}

func TestRuntimeAnswersInternalErrorWhenTheJackpotReadFails(t *testing.T) {
	app := runtimeApp(jackpotNodes{err: errors.New("dynamodb down")}, true)

	status, _ := runtimeGet(t, app, clubToken(t, uuid.NewV7()))

	if status != fiber.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", status)
	}
}
