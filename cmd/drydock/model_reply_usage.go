package main

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

type modelTokenCounts struct {
	Input  *int64 `json:"input,omitempty"`
	Output *int64 `json:"output,omitempty"`
	Total  *int64 `json:"total,omitempty"`
}

type modelReplyMetrics struct {
	ElapsedMS int64             `json:"elapsedMs"`
	Tokens    *modelTokenCounts `json:"tokens,omitempty"`
}

type replyUsageKey struct{}

func measuredModelReply(r *http.Request, complete textChat, messages []chatTurn) (string, *modelReplyMetrics, error) {
	metrics := &modelReplyMetrics{}
	ctx := context.WithValue(r.Context(), replyUsageKey{}, metrics)
	start := time.Now()
	reply, err := complete(r.WithContext(ctx), messages)
	metrics.ElapsedMS = time.Since(start).Milliseconds()
	return reply, metrics, err
}

// Usage is optional. A malformed usage object must not hide valid reply text.
func recordModelUsage(ctx context.Context, provider string, raw json.RawMessage) {
	metrics, ok := ctx.Value(replyUsageKey{}).(*modelReplyMetrics)
	if !ok || len(raw) == 0 {
		return
	}
	var upstream struct {
		Prompt   *int64 `json:"prompt_tokens"`
		Reply    *int64 `json:"completion_tokens"`
		Total    *int64 `json:"total_tokens"`
		Input    *int64 `json:"input_tokens"`
		Output   *int64 `json:"output_tokens"`
		CacheNew *int64 `json:"cache_creation_input_tokens"`
		CacheHit *int64 `json:"cache_read_input_tokens"`
	}
	if json.Unmarshal(raw, &upstream) != nil {
		return
	}
	valid := func(n *int64) *int64 {
		if n == nil || *n < 0 || *n > 1_000_000_000_000 {
			return nil
		}
		return n
	}
	usage := &modelTokenCounts{Input: valid(upstream.Prompt), Output: valid(upstream.Reply), Total: valid(upstream.Total)}
	if provider == "anthropic" {
		usage.Input, usage.Output, usage.Total = valid(upstream.Input), valid(upstream.Output), nil
		if usage.Input != nil {
			total := *usage.Input
			for _, cached := range []*int64{upstream.CacheNew, upstream.CacheHit} {
				if cached != nil {
					if valid(cached) == nil {
						usage.Input = nil
						break
					}
					total += *cached
				}
			}
			if usage.Input != nil {
				usage.Input = &total
			}
		}
	}
	if usage.Total == nil && usage.Input != nil && usage.Output != nil {
		total := *usage.Input + *usage.Output
		usage.Total = &total
	}
	if usage.Input != nil || usage.Output != nil || usage.Total != nil {
		metrics.Tokens = usage
	}
}
