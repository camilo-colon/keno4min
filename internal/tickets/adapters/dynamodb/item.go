package dynamodb

import (
	"fmt"
	"strconv"
	"time"
	"uuid"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/cronos/keno4min/internal/tickets"
)

type ticketItem struct {
	PK           string    `dynamodbav:"PK"`
	SK           string    `dynamodbav:"SK"`
	GSI1PK       string    `dynamodbav:"GSI1PK"`
	GSI1SK       string    `dynamodbav:"GSI1SK"`
	GSI2PK       string    `dynamodbav:"GSI2PK"`
	GSI2SK       string    `dynamodbav:"GSI2SK"`
	TicketID     string    `dynamodbav:"ticketId"`
	Coupon       string    `dynamodbav:"coupon"`
	NodeID       string    `dynamodbav:"nodeId"`
	AdminID      string    `dynamodbav:"adminId,omitempty"`
	TIR          uint64    `dynamodbav:"tir"`
	Bets         []betItem `dynamodbav:"bets"`
	Status       string    `dynamodbav:"status"`
	PrizeCents   int64     `dynamodbav:"prizeCents"`
	Version      int64     `dynamodbav:"version"`
	JackpotCents int64     `dynamodbav:"jackpotCents,omitempty"`
	Balls        []uint    `dynamodbav:"balls,omitempty"`
	CreatedBy    string    `dynamodbav:"createdBy"`
	CreatedAt    string    `dynamodbav:"createdAt"`
	PaidBy       string    `dynamodbav:"paidBy,omitempty"`
	PaidAt       string    `dynamodbav:"paidAt,omitempty"`
}

// createdAtLayout fixes the millisecond width so lexical order matches chronological order.
const createdAtLayout = "2006-01-02T15:04:05.000Z07:00"

func formatCreatedAt(t time.Time) string {
	return t.UTC().Format(createdAtLayout)
}

// formatPaidAt keeps paidAt absent while the ticket is open.
func formatPaidAt(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return formatCreatedAt(t)
}

func formatAdminID(id uuid.UUID) string {
	if id == uuid.Nil() {
		return ""
	}
	return id.String()
}

func parseAdminID(value string) (uuid.UUID, error) {
	if value == "" {
		return uuid.Nil(), nil
	}
	return uuid.Parse(value)
}

type betItem struct {
	Nums       []uint `dynamodbav:"nums"`
	ValueCents int64  `dynamodbav:"valueCents"`
}

type couponItem struct {
	PK       string `dynamodbav:"PK"`
	SK       string `dynamodbav:"SK"`
	TicketID string `dynamodbav:"ticketId"`
}

func ticketKey(id uuid.UUID) map[string]types.AttributeValue {
	return map[string]types.AttributeValue{
		"PK": &types.AttributeValueMemberS{Value: "TICKET#" + id.String()},
		"SK": &types.AttributeValueMemberS{Value: "META"},
	}
}

func couponPK(coupon string) string {
	return "COUPON#" + coupon
}

func couponKey(coupon string) map[string]types.AttributeValue {
	return map[string]types.AttributeValue{
		"PK": &types.AttributeValueMemberS{Value: couponPK(coupon)},
		"SK": &types.AttributeValueMemberS{Value: "META"},
	}
}

func toItem(ticket *tickets.Ticket) ticketItem {
	bets := make([]betItem, len(ticket.Bets))
	for i, bet := range ticket.Bets {
		bets[i] = betItem{Nums: bet.Nums, ValueCents: bet.ValueCents}
	}

	createdAt := formatCreatedAt(ticket.CreatedAt)
	return ticketItem{
		PK:           "TICKET#" + ticket.ID.String(),
		SK:           "META",
		GSI1PK:       "TICKETS#TIR#" + strconv.FormatUint(ticket.TIR, 10),
		GSI1SK:       "TICKET#" + ticket.ID.String(),
		GSI2PK:       "TICKETS#NODE#" + ticket.NodeID.String(),
		GSI2SK:       createdAt,
		TicketID:     ticket.ID.String(),
		Coupon:       ticket.Coupon,
		NodeID:       ticket.NodeID.String(),
		AdminID:      formatAdminID(ticket.AdminID),
		TIR:          ticket.TIR,
		Bets:         bets,
		Status:       string(ticket.Status),
		PrizeCents:   ticket.PrizeCents,
		JackpotCents: ticket.JackpotCents,
		Version:      ticket.Version,
		Balls:        toBallItems(ticket.Balls),
		CreatedBy:    ticket.CreatedBy,
		CreatedAt:    createdAt,
		PaidBy:       ticket.PaidBy,
		PaidAt:       formatPaidAt(ticket.PaidAt),
	}
}

func fromItem(item ticketItem) (*tickets.Ticket, error) {
	id, err := uuid.Parse(item.TicketID)
	if err != nil {
		return nil, fmt.Errorf("decode ticket id %q: %w", item.TicketID, err)
	}
	nodeID, err := uuid.Parse(item.NodeID)
	if err != nil {
		return nil, fmt.Errorf("decode node id of ticket %s: %w", id, err)
	}
	adminID, err := parseAdminID(item.AdminID)
	if err != nil {
		return nil, fmt.Errorf("decode admin id of ticket %s: %w", id, err)
	}

	bets := make([]tickets.Bet, len(item.Bets))
	for i, bet := range item.Bets {
		bets[i] = tickets.Bet{Nums: bet.Nums, ValueCents: bet.ValueCents}
	}

	createdAt, err := time.Parse(time.RFC3339Nano, item.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("decode creation date of ticket %s: %w", id, err)
	}

	var paidAt time.Time
	if item.PaidAt != "" {
		if paidAt, err = time.Parse(time.RFC3339Nano, item.PaidAt); err != nil {
			return nil, fmt.Errorf("decode paid date of ticket %s: %w", id, err)
		}
	}

	return &tickets.Ticket{
		Version:      item.Version,
		ID:           id,
		Coupon:       item.Coupon,
		NodeID:       nodeID,
		AdminID:      adminID,
		TIR:          item.TIR,
		Bets:         bets,
		Status:       tickets.Status(item.Status),
		PrizeCents:   item.PrizeCents,
		JackpotCents: item.JackpotCents,
		Balls:        fromBallItems(item.Balls),
		CreatedBy:    item.CreatedBy,
		CreatedAt:    createdAt.UTC(),
		PaidBy:       item.PaidBy,
		PaidAt:       paidAt.UTC(),
	}, nil
}

// toBallItems uses []uint so balls are stored as a List of Number, not as the binary of []uint8.
func toBallItems(balls []uint8) []uint {
	if len(balls) == 0 {
		return nil
	}
	result := make([]uint, len(balls))
	for i, ball := range balls {
		result[i] = uint(ball)
	}
	return result
}

func fromBallItems(balls []uint) []uint8 {
	result := make([]uint8, len(balls))
	for i, ball := range balls {
		result[i] = uint8(ball)
	}
	return result
}
