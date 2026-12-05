package usecase

import (
	"context"
	"math"
	"time"
	"uuid"

	"github.com/cronos/keno4min/internal/draws/ports"
	nodeports "github.com/cronos/keno4min/internal/nodes/ports"
)

type GetRuntime struct {
	repository ports.Repository
	nodes      nodeports.Repository
}

func NewGetRuntime(repository ports.Repository, nodes nodeports.Repository) *GetRuntime {
	return &GetRuntime{repository: repository, nodes: nodes}
}

type HistoryResult struct {
	Tir   uint64 `json:"tir"`
	Balls []int  `json:"balls"`
}

type GetRuntimeResult struct {
	T2         int             `json:"t2"`
	Tir        uint64          `json:"tir"`
	TimeRound  int             `json:"time_round"`
	TimeWait   int             `json:"time_wait"`
	TimeBetOff int             `json:"time_betoff"`
	Idv        string          `json:"idv"`
	Balls      []int           `json:"balls"`
	Jp1        int64           `json:"jp1"`
	History    []HistoryResult `json:"history"`
}

// Execute builds the runtime the cashier of a club sees; jp1 is the jackpot of that club.
func (g *GetRuntime) Execute(ctx context.Context, clubID uuid.UUID) (*GetRuntimeResult, error) {
	runtime, err := g.repository.GetRuntime(ctx)
	if err != nil {
		return nil, err
	}

	draws, err := g.repository.GetLatestDraws(ctx)
	if err != nil {
		return nil, err
	}

	jackpot, err := g.jackpotOf(ctx, clubID)
	if err != nil {
		return nil, err
	}

	remaining := time.Until(runtime.Current.ClosesAt)
	t2 := int(math.Ceil(remaining.Seconds()))

	history := make([]HistoryResult, 0, len(draws))
	for _, draw := range draws {
		history = append(history, HistoryResult{
			Tir:   draw.TIR,
			Balls: draw.Balls,
		})
	}

	result := &GetRuntimeResult{
		T2:         t2,
		Tir:        runtime.Current.Tir,
		Balls:      []int{},
		TimeRound:  157,
		TimeWait:   -23,
		TimeBetOff: -10,
		Jp1:        jackpot,
		History:    history,
	}

	if t2 > 0 && runtime.LatestResult != nil {
		result.Tir = runtime.LatestResult.Tir
	}

	if last := runtime.LatestResult; last != nil {
		result.Balls = last.Balls
		result.Idv = last.Idv
	}

	return result, nil
}

// jackpotOf shows the accumulated jackpot of the club. Only while draw-engine has not
// created its item does it fall back to the seed of the club configuration, which is
// read only then; a club without configuration shows 0. Showing the seed writes nothing.
func (g *GetRuntime) jackpotOf(ctx context.Context, clubID uuid.UUID) (int64, error) {
	accumulated, found, err := g.nodes.FindJackpotAccumulatedCents(ctx, clubID)
	if err != nil {
		return 0, err
	}
	if found {
		return accumulated, nil
	}
	node, err := g.nodes.FindById(ctx, clubID)
	if err != nil {
		return 0, err
	}
	if node == nil || node.JackpotConfig == nil {
		return 0, nil
	}
	return node.JackpotConfig.SeedCents, nil
}
