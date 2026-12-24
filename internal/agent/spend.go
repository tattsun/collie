package agent

import (
	"sort"

	"github.com/tattsun/collie/internal/model"
)

// claudeSpend reads Claude Code's usage by model (a result's modelUsage or
// model_usage_since_last_result): each model's tokens and what Claude Code
// says they cost, in the models' order.
func claudeSpend(mu map[string]any) []model.ModelSpend {
	var out []model.ModelSpend
	for name, v := range mu {
		m, ok := v.(map[string]any)
		if !ok {
			continue
		}
		l := model.ModelSpend{
			Model:      name,
			Input:      int64(num(m, "inputTokens")),
			CacheRead:  int64(num(m, "cacheReadInputTokens")),
			CacheWrite: int64(num(m, "cacheCreationInputTokens")),
			Output:     int64(num(m, "outputTokens")),
			CostUSD:    max(0, num(m, "costUSD")),
			By:         model.SpendByAgent,
		}
		if l.CostUSD == 0 && l.Tokens() > 0 {
			l.By = model.SpendUnpriced
		}
		out = model.AddSpend(out, l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Model < out[j].Model })
	return out
}

// spendSince is what the running totals cur have more than last, by model
// (all of cur when the totals started again).
func spendSince(cur, last []model.ModelSpend, restarted bool) []model.ModelSpend {
	var out []model.ModelSpend
	for _, c := range cur {
		if !restarted {
			for _, l := range last {
				if l.Model == c.Model {
					c.Input, c.CacheRead, c.CacheWrite, c.Output = max(0, c.Input-l.Input), max(0, c.CacheRead-l.CacheRead), max(0, c.CacheWrite-l.CacheWrite), max(0, c.Output-l.Output)
					c.CostUSD = max(0, c.CostUSD-l.CostUSD)
					break
				}
			}
		}
		out = model.AddSpend(out, c)
	}
	return out
}

// addSpend adds what a session's agent spent to it: lines by model, and
// cost, what they cost, at least. Cost the lines don't account for (an
// agent that says what it spent but not on what) goes to the session's
// model.
func addSpend(s *model.Session, lines []model.ModelSpend, cost float64) {
	for _, l := range lines {
		s.Spend = model.AddSpend(s.Spend, l)
	}
	if rest := cost - model.SpendCost(lines); rest > 1e-9 {
		s.Spend = model.AddSpend(s.Spend, model.ModelSpend{Model: s.Model, CostUSD: rest, By: model.SpendByAgent})
	} else {
		cost = model.SpendCost(lines)
	}
	s.CostUSD += cost
}

// codexCount is a count of Codex's tokens (thread/tokenUsage/updated): its
// input counts the cache's too.
type codexCount struct {
	Input, Cached, CacheWrite, Output int64
}

func codexCountOf(m map[string]any) codexCount {
	return codexCount{
		Input:      int64(num(m, "inputTokens")),
		Cached:     int64(num(m, "cachedInputTokens")),
		CacheWrite: int64(num(m, "cacheWriteInputTokens")),
		Output:     int64(num(m, "outputTokens")),
	}
}

func (a codexCount) minus(b codexCount) codexCount {
	return codexCount{max(0, a.Input-b.Input), max(0, a.Cached-b.Cached), max(0, a.CacheWrite-b.CacheWrite), max(0, a.Output-b.Output)}
}

func (a codexCount) less(b codexCount) bool {
	return a.Input+a.Output < b.Input+b.Output
}

// spend prices the tokens of calls to model m at its list prices, when
// Collie knows them (long: they are one call's, with more input than
// long-context prices start at).
func (a codexCount) spend(m string, long bool) model.ModelSpend {
	l := model.ModelSpend{
		Model:      m,
		Input:      max(0, a.Input-a.Cached-a.CacheWrite),
		CacheRead:  a.Cached,
		CacheWrite: a.CacheWrite,
		Output:     a.Output,
		By:         model.SpendUnpriced,
	}
	if p, ok := openAIPrice(m); ok {
		l.CostUSD, l.By = p.cost(l, long), model.SpendByCollie
	}
	return l
}
