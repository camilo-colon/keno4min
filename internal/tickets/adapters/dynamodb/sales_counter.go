package dynamodb

import (
	"strconv"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/cronos/keno4min/internal/tickets"
)

// salesCounterKey addresses the sold total of a club in a draw. draw-engine reads
// it after betting closes and deletes it.
func salesCounterKey(ticket *tickets.Ticket) map[string]types.AttributeValue {
	return map[string]types.AttributeValue{
		"PK": &types.AttributeValueMemberS{Value: "SALES#TIR#" + strconv.FormatUint(ticket.TIR, 10)},
		"SK": &types.AttributeValueMemberS{Value: "NODE#" + ticket.NodeID.String()},
	}
}

// saleCounterUpdate adds the ticket total and fixes the contribution rate. It is
// written even for clubs without jackpot (rate 0) so a later cancellation never
// subtracts what the sale did not add.
func (r Repository) saleCounterUpdate(ticket *tickets.Ticket, contributionBps int64) types.TransactWriteItem {
	return types.TransactWriteItem{Update: &types.Update{
		TableName:        aws.String(r.tableName),
		Key:              salesCounterKey(ticket),
		UpdateExpression: aws.String("ADD soldCents :total SET contributionBps = :bps, #ttl = :ttl"),
		ExpressionAttributeNames: map[string]string{
			"#ttl": "ttl",
		},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":total": &types.AttributeValueMemberN{Value: strconv.FormatInt(ticket.TotalCents(), 10)},
			":bps":   &types.AttributeValueMemberN{Value: strconv.FormatInt(contributionBps, 10)},
			":ttl":   &types.AttributeValueMemberN{Value: strconv.FormatInt(salesCounterExpiry(ticket), 10)},
		},
	}}
}

// cancelCounterUpdate subtracts the ticket total. It does not touch contributionBps:
// a cancellation does not read the node, so it cannot know the rate.
func (r Repository) cancelCounterUpdate(ticket *tickets.Ticket) types.TransactWriteItem {
	return types.TransactWriteItem{Update: &types.Update{
		TableName:        aws.String(r.tableName),
		Key:              salesCounterKey(ticket),
		UpdateExpression: aws.String("ADD soldCents :negTotal SET #ttl = :ttl"),
		ExpressionAttributeNames: map[string]string{
			"#ttl": "ttl",
		},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":negTotal": &types.AttributeValueMemberN{Value: strconv.FormatInt(-ticket.TotalCents(), 10)},
			":ttl":      &types.AttributeValueMemberN{Value: strconv.FormatInt(salesCounterExpiry(ticket), 10)},
		},
	}}
}

// salesCounterExpiry is a safety net for counters nobody deletes. It follows the
// ticket creation, like the bets record, not the moment of the write.
func salesCounterExpiry(ticket *tickets.Ticket) int64 {
	return ticket.CreatedAt.Add(betsRecordLifetime).Unix()
}
