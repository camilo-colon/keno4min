package dynamodb

import (
	"context"
	"fmt"
	"uuid"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// FindJackpotAccumulatedCents reads NODE#<club> / JACKPOT, which draw-engine owns.
// It projects only accumulatedCents so the secret target never enters the process.
func (r Repository) FindJackpotAccumulatedCents(ctx context.Context, clubID uuid.UUID) (int64, bool, error) {
	output, err := r.client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(r.tableName),
		Key: map[string]types.AttributeValue{
			"PK": &types.AttributeValueMemberS{Value: "NODE#" + clubID.String()},
			"SK": &types.AttributeValueMemberS{Value: "JACKPOT"},
		},
		ProjectionExpression: aws.String("accumulatedCents"),
		ConsistentRead:       aws.Bool(true),
	})
	if err != nil {
		return 0, false, fmt.Errorf("get jackpot of club %s: %w", clubID, err)
	}
	// An item without accumulatedCents projects to an empty result and counts as absent.
	if len(output.Item) == 0 {
		return 0, false, nil
	}
	var item struct {
		AccumulatedCents int64 `dynamodbav:"accumulatedCents"`
	}
	if err := attributevalue.UnmarshalMap(output.Item, &item); err != nil {
		return 0, false, fmt.Errorf("unmarshal jackpot of club %s: %w", clubID, err)
	}
	return item.AccumulatedCents, true, nil
}
