package dynamodb

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"uuid"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
)

type capturedGetItem struct {
	TableName                string
	Key                      map[string]map[string]string
	ProjectionExpression     string
	ExpressionAttributeNames map[string]string
	ConsistentRead           bool
}

func newJackpotRepository(t *testing.T, status int, body string) (Repository, *capturedGetItem) {
	t.Helper()
	captured := &capturedGetItem{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(captured); err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "application/x-amz-json-1.0")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	client := dynamodb.New(dynamodb.Options{
		Region:           "us-east-1",
		BaseEndpoint:     aws.String(server.URL),
		Credentials:      aws.AnonymousCredentials{},
		RetryMaxAttempts: 1,
	})
	return Repository{client: client, tableName: "nodes-test"}, captured
}

func TestFindJackpotAccumulatedAsksOnlyForTheAccumulatedAttribute(t *testing.T) {
	club := uuid.NewV7()
	repository, captured := newJackpotRepository(t, http.StatusOK, `{"Item":{"accumulatedCents":{"N":"10250000"}}}`)

	cents, found, err := repository.FindJackpotAccumulatedCents(t.Context(), club)
	if err != nil {
		t.Fatal(err)
	}

	if cents != 10250000 || !found {
		t.Fatalf("cents = %d found = %v, want 10250000 and true", cents, found)
	}
	if captured.Key["PK"]["S"] != "NODE#"+club.String() || captured.Key["SK"]["S"] != "JACKPOT" {
		t.Fatalf("key = %v, want NODE#%s / JACKPOT", captured.Key, club)
	}
	if captured.ProjectionExpression != "accumulatedCents" || len(captured.ExpressionAttributeNames) != 0 {
		t.Fatalf("projection = %q names = %v, want only accumulatedCents", captured.ProjectionExpression, captured.ExpressionAttributeNames)
	}
	if strings.Contains(captured.ProjectionExpression, "targetCents") {
		t.Fatal("the secret target must not be requested")
	}
	if captured.TableName != "nodes-test" || !captured.ConsistentRead {
		t.Fatalf("table = %q consistent = %v", captured.TableName, captured.ConsistentRead)
	}
}

func TestFindJackpotAccumulatedDistinguishesZeroFromAbsent(t *testing.T) {
	zero, _ := newJackpotRepository(t, http.StatusOK, `{"Item":{"accumulatedCents":{"N":"0"}}}`)
	cents, found, err := zero.FindJackpotAccumulatedCents(t.Context(), uuid.NewV7())
	if err != nil || cents != 0 || !found {
		t.Fatalf("zero: cents = %d found = %v err = %v, want 0, true, nil", cents, found, err)
	}

	absent, _ := newJackpotRepository(t, http.StatusOK, `{}`)
	cents, found, err = absent.FindJackpotAccumulatedCents(t.Context(), uuid.NewV7())
	if err != nil || cents != 0 || found {
		t.Fatalf("absent: cents = %d found = %v err = %v, want 0, false, nil", cents, found, err)
	}
}

func TestFindJackpotAccumulatedPropagatesTheReadError(t *testing.T) {
	repository, _ := newJackpotRepository(t, http.StatusBadRequest,
		`{"__type":"com.amazonaws.dynamodb.v20120810#ResourceNotFoundException","message":"missing"}`)

	_, found, err := repository.FindJackpotAccumulatedCents(t.Context(), uuid.NewV7())

	if err == nil || found {
		t.Fatalf("found = %v err = %v, want an error", found, err)
	}
}
