package dynamodb

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"
	"uuid"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/cronos/keno4min/internal/config"
	"github.com/cronos/keno4min/internal/platform/outbox"
	"github.com/cronos/keno4min/internal/tickets"
	"github.com/cronos/keno4min/internal/tickets/ports"
)

var _ ports.Repository = (*Repository)(nil)

type Repository struct {
	client    *dynamodb.Client
	tableName string
}

func NewDynamodbRepository(client *dynamodb.Client, cfg *config.Config) *Repository {
	return &Repository{client: client, tableName: cfg.Dynamodb.TableName}
}

func (r Repository) GenerateCoupon(ctx context.Context) (string, error) {
	const maxCounter uint64 = 9_999_999_999_999_999

	result, err := r.client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: aws.String(r.tableName),
		Key: map[string]types.AttributeValue{
			"PK": &types.AttributeValueMemberS{Value: "COUNTER#TICKET"},
			"SK": &types.AttributeValueMemberS{Value: "META"},
		},
		UpdateExpression: aws.String("ADD #value :one"),
		ConditionExpression: aws.String(
			"attribute_exists(PK) AND #value >= :zero AND #value < :max",
		),
		ExpressionAttributeNames: map[string]string{
			"#value": "value",
		},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":zero": &types.AttributeValueMemberN{Value: "0"},
			":one":  &types.AttributeValueMemberN{Value: "1"},
			":max":  &types.AttributeValueMemberN{Value: strconv.FormatUint(maxCounter, 10)},
		},
		ReturnValues: types.ReturnValueUpdatedNew,
	})
	if err != nil {
		return "", fmt.Errorf("increment coupon counter: %w", err)
	}

	value, ok := result.Attributes["value"].(*types.AttributeValueMemberN)
	if !ok {
		return "", errors.New("coupon counter value is missing or invalid")
	}

	counter, err := strconv.ParseUint(value.Value, 10, 64)
	if err != nil {
		return "", fmt.Errorf("decode coupon counter: %w", err)
	}
	if counter == 0 || counter > maxCounter {
		return "", errors.New("coupon counter is outside the allowed range")
	}

	return fmt.Sprintf("%04d", counter), nil
}

func (r Repository) Save(ctx context.Context, ticket *tickets.Ticket, contributionBps int64) error {
	if ticket == nil {
		return errors.New("ticket is required")
	}

	item, err := attributevalue.MarshalMap(toItem(ticket))
	if err != nil {
		return fmt.Errorf("marshal ticket %s: %w", ticket.ID, err)
	}
	coupon, err := attributevalue.MarshalMap(couponItem{
		PK:       couponPK(ticket.Coupon),
		SK:       "META",
		TicketID: ticket.ID.String(),
	})
	if err != nil {
		return fmt.Errorf("marshal coupon for ticket %s: %w", ticket.ID, err)
	}
	betsRecord, err := attributevalue.MarshalMap(toBetsRecordItem(ticket))
	if err != nil {
		return fmt.Errorf("marshal bets record for ticket %s: %w", ticket.ID, err)
	}

	transactItems := []types.TransactWriteItem{
		{Put: &types.Put{
			TableName:           aws.String(r.tableName),
			Item:                item,
			ConditionExpression: aws.String("attribute_not_exists(PK)"),
		}},
		{Put: &types.Put{
			TableName:           aws.String(r.tableName),
			Item:                coupon,
			ConditionExpression: aws.String("attribute_not_exists(PK)"),
		}},
		{Put: &types.Put{
			TableName:           aws.String(r.tableName),
			Item:                betsRecord,
			ConditionExpression: aws.String("attribute_not_exists(PK)"),
		}},
	}
	outboxItems, err := outbox.TransactItems(r.tableName, ticket)
	if err != nil {
		return fmt.Errorf("outbox for ticket %s: %w", ticket.ID, err)
	}

	// The ticket stays first and the counter goes last: callers read
	// CancellationReasons by position.
	transactItems = append(transactItems, outboxItems...)
	transactItems = append(transactItems, r.saleCounterUpdate(ticket, contributionBps))

	_, err = r.client.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{
		TransactItems: transactItems,
	})
	if err != nil {
		return fmt.Errorf("save ticket %s: %w", ticket.ID, err)
	}
	return nil
}

func (r Repository) Update(ctx context.Context, ticket *tickets.Ticket) error {
	if ticket == nil {
		return errors.New("ticket is required")
	}

	item, err := attributevalue.MarshalMap(toItem(ticket))
	if err != nil {
		return fmt.Errorf("marshal ticket %s: %w", ticket.ID, err)
	}
	// The adapter owns the version: it writes the next one and checks the one that was read.
	nextVersion := ticket.Version + 1
	item["version"] = &types.AttributeValueMemberN{Value: strconv.FormatInt(nextVersion, 10)}
	transactItems := []types.TransactWriteItem{{Put: versionedPut(r.tableName, item, ticket.Version)}}
	if ticket.Status == tickets.StatusCancelled {
		transactItems = append(transactItems, types.TransactWriteItem{Delete: &types.Delete{
			TableName: aws.String(r.tableName),
			Key:       betsRecordKey(ticket),
		}})
	}
	outboxItems, err := outbox.TransactItems(r.tableName, ticket)
	if err != nil {
		return fmt.Errorf("outbox for ticket %s: %w", ticket.ID, err)
	}

	transactItems = append(transactItems, outboxItems...)
	if ticket.Status == tickets.StatusCancelled {
		transactItems = append(transactItems, r.cancelCounterUpdate(ticket))
	}

	_, err = r.client.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{
		TransactItems: transactItems,
	})
	if err != nil {
		if isTicketVersionConflict(err) {
			return fmt.Errorf("update ticket %s: %w", ticket.ID, ports.ErrTicketVersionConflict)
		}
		return fmt.Errorf("update ticket %s: %w", ticket.ID, err)
	}
	ticket.Version = nextVersion
	return nil
}

// versionedPut rewrites the ticket only if it still has the version that was read. Items
// older than the version have no attribute, which counts as 0; draw-engine's ADD on such
// an item leaves 1, which no longer matches.
func versionedPut(tableName string, item map[string]types.AttributeValue, readVersion int64) *types.Put {
	put := &types.Put{
		TableName:                aws.String(tableName),
		Item:                     item,
		ExpressionAttributeNames: map[string]string{"#version": "version"},
	}
	if readVersion > 0 {
		put.ConditionExpression = aws.String("#version = :read")
		put.ExpressionAttributeValues = map[string]types.AttributeValue{
			":read": &types.AttributeValueMemberN{Value: strconv.FormatInt(readVersion, 10)},
		}
		return put
	}
	put.ConditionExpression = aws.String("attribute_exists(PK) AND (attribute_not_exists(#version) OR #version = :zero)")
	put.ExpressionAttributeValues = map[string]types.AttributeValue{
		":zero": &types.AttributeValueMemberN{Value: "0"},
	}
	return put
}

// isTicketVersionConflict reports whether the ticket put, always the first operation,
// was the one that failed its condition. Any other reason (a hot counter, a write in
// progress, throttling) stays a generic failure.
func isTicketVersionConflict(err error) bool {
	canceled, ok := errors.AsType[*types.TransactionCanceledException](err)
	if !ok || len(canceled.CancellationReasons) == 0 {
		return false
	}
	code := canceled.CancellationReasons[0].Code
	return code != nil && *code == "ConditionalCheckFailed"
}

func (r Repository) GetByID(ctx context.Context, id uuid.UUID) (*tickets.Ticket, error) {
	output, err := r.client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName:      aws.String(r.tableName),
		Key:            ticketKey(id),
		ConsistentRead: aws.Bool(true),
	})
	if err != nil {
		return nil, fmt.Errorf("get ticket %s: %w", id, err)
	}
	if len(output.Item) == 0 {
		return nil, fmt.Errorf("%w: %s", ports.ErrTicketNotFound, id)
	}

	var item ticketItem
	if err := attributevalue.UnmarshalMap(output.Item, &item); err != nil {
		return nil, fmt.Errorf("unmarshal ticket %s: %w", id, err)
	}
	return fromItem(item)
}

// GetByCoupon resolves the coupon reservation written by Save and then reads its ticket.
func (r Repository) GetByCoupon(ctx context.Context, coupon string) (*tickets.Ticket, error) {
	output, err := r.client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName:      aws.String(r.tableName),
		Key:            couponKey(coupon),
		ConsistentRead: aws.Bool(true),
	})
	if err != nil {
		return nil, fmt.Errorf("get coupon %s: %w", coupon, err)
	}
	if len(output.Item) == 0 {
		return nil, fmt.Errorf("%w: coupon %s", ports.ErrTicketNotFound, coupon)
	}

	var item couponItem
	if err := attributevalue.UnmarshalMap(output.Item, &item); err != nil {
		return nil, fmt.Errorf("unmarshal coupon %s: %w", coupon, err)
	}
	ticketID, err := uuid.Parse(item.TicketID)
	if err != nil {
		return nil, fmt.Errorf("decode ticket id of coupon %s: %w", coupon, err)
	}
	return r.GetByID(ctx, ticketID)
}

func (r Repository) GetByIDs(ctx context.Context, ids []uuid.UUID) ([]*tickets.Ticket, error) {
	if len(ids) == 0 {
		return nil, nil
	}

	keys := make([]map[string]types.AttributeValue, len(ids))
	for i, id := range ids {
		keys[i] = ticketKey(id)
	}
	output, err := r.client.BatchGetItem(ctx, &dynamodb.BatchGetItemInput{
		RequestItems: map[string]types.KeysAndAttributes{
			r.tableName: {Keys: keys, ConsistentRead: aws.Bool(true)},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("batch get tickets: %w", err)
	}
	// Failing is safer than answering without some tickets; the client can retry.
	if len(output.UnprocessedKeys) > 0 {
		return nil, errors.New("batch get tickets: some keys were not processed")
	}

	var items []ticketItem
	if err := attributevalue.UnmarshalListOfMaps(output.Responses[r.tableName], &items); err != nil {
		return nil, fmt.Errorf("unmarshal tickets: %w", err)
	}
	result := make([]*tickets.Ticket, len(items))
	for i, item := range items {
		ticket, err := fromItem(item)
		if err != nil {
			return nil, err
		}
		result[i] = ticket
	}
	return result, nil
}

func (r Repository) ListByNode(ctx context.Context, params ports.ListParams) (ports.TicketPage, error) {
	partition := "TICKETS#NODE#" + params.NodeID.String()

	startKey, err := decodeCursor(params.Cursor)
	if err != nil {
		return ports.TicketPage{}, err
	}
	result, err := r.client.Query(ctx, &dynamodb.QueryInput{
		TableName:              aws.String(r.tableName),
		IndexName:              aws.String("GSI2"),
		KeyConditionExpression: aws.String("GSI2PK = :pk AND GSI2SK BETWEEN :from AND :to"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":pk":   &types.AttributeValueMemberS{Value: partition},
			":from": &types.AttributeValueMemberS{Value: formatCreatedAt(params.From)},
			":to":   &types.AttributeValueMemberS{Value: formatCreatedAt(params.To.Add(-time.Millisecond))},
		},
		ExclusiveStartKey: startKey,
		Limit:             aws.Int32(params.Limit),
		ScanIndexForward:  aws.Bool(false),
	})
	if err != nil {
		return ports.TicketPage{}, fmt.Errorf("list tickets of node %s: %w", params.NodeID, err)
	}

	var items []ticketItem
	if err := attributevalue.UnmarshalListOfMaps(result.Items, &items); err != nil {
		return ports.TicketPage{}, fmt.Errorf("unmarshal tickets of node %s: %w", params.NodeID, err)
	}
	page := ports.TicketPage{Items: make([]*tickets.Ticket, len(items))}
	for i, item := range items {
		if page.Items[i], err = fromItem(item); err != nil {
			return ports.TicketPage{}, err
		}
	}
	if page.NextCursor, err = encodeCursor(result.LastEvaluatedKey); err != nil {
		return ports.TicketPage{}, err
	}
	return page, nil
}
