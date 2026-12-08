package agent

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

// spendSink keeps the session and the turns' results.
type spendSink struct {
	capsSink
	sess    model.Session
	results []*model.Result
}

func (s *spendSink) Meta(fn func(*model.Session)) { fn(&s.sess) }
func (s *spendSink) Put(it *model.Item) {
	if it.Kind == model.KindResult {
		s.results = append(s.results, it.Result)
	}
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func lineOf(s model.Session, m string) model.ModelSpend {
	for _, l := range s.Spend {
		if l.Model == m {
			return l
		}
	}
	return model.ModelSpend{}
}

// checkSum: the lines add up to the session's cost.
func checkSum(t *testing.T, s model.Session) {
	t.Helper()
	if !near(model.SpendCost(s.Spend), s.CostUSD) {
		t.Fatalf("the lines cost %v, the session %v: %+v", model.SpendCost(s.Spend), s.CostUSD, s.Spend)
	}
}

func TestClaudeSpendSinceLastResult(t *testing.T) {
	s := &spendSink{}
	c := NewClaude(Config{}, s)
	c.noPlan = true
	line := func(j string) { c.onLine([]byte(j)) }

	line(`{"type":"result","subtype":"success","total_cost_usd":0.51,
		"modelUsage":{"claude-opus-5-5":{"inputTokens":100,"outputTokens":50,"cacheReadInputTokens":1000,"cacheCreationInputTokens":200,"costUSD":0.5},"claude-haiku-4-5":{"inputTokens":10,"outputTokens":5,"costUSD":0.01}},
		"model_usage_since_last_result":{"claude-opus-5-5":{"inputTokens":100,"outputTokens":50,"cacheReadInputTokens":1000,"cacheCreationInputTokens":200,"costUSD":0.5},"claude-haiku-4-5":{"inputTokens":10,"outputTokens":5,"costUSD":0.01}}}`)
	line(`{"type":"result","subtype":"success","total_cost_usd":0.76,
		"modelUsage":{"claude-opus-5-5":{"inputTokens":150,"outputTokens":80,"costUSD":0.75},"claude-haiku-4-5":{"inputTokens":10,"outputTokens":5,"costUSD":0.01}},
		"model_usage_since_last_result":{"claude-opus-5-5":{"inputTokens":50,"outputTokens":30,"costUSD":0.25}}}`)
	if !near(s.sess.CostUSD, 0.76) || len(s.sess.Spend) != 2 {
		t.Fatalf("after two turns: $%v %+v", s.sess.CostUSD, s.sess.Spend)
	}
	opus := lineOf(s.sess, "claude-opus-5-5")
	if opus.Input != 150 || opus.Output != 80 || opus.CacheRead != 1000 || opus.CacheWrite != 200 || !near(opus.CostUSD, 0.75) || opus.By != model.SpendByAgent {
		t.Fatalf("opus: %+v", opus)
	}
	if !near(s.results[1].CostUSD, 0.25) {
		t.Fatalf("the second turn cost %v", s.results[1].CostUSD)
	}
	checkSum(t, s.sess)

	// Resumed in a new process: the running totals start from the earlier
	// process's, which the session counted already.
	c = NewClaude(Config{Resume: true}, s)
	c.noPlan = true
	c.onLine([]byte(`{"type":"result","subtype":"success","total_cost_usd":0.86,
		"modelUsage":{"claude-opus-5-5":{"inputTokens":170,"outputTokens":90,"costUSD":0.85},"claude-haiku-4-5":{"inputTokens":10,"outputTokens":5,"costUSD":0.01}},
		"model_usage_since_last_result":{"claude-opus-5-5":{"inputTokens":20,"outputTokens":10,"costUSD":0.1}}}`))
	if !near(s.sess.CostUSD, 0.86) || !near(lineOf(s.sess, "claude-opus-5-5").CostUSD, 0.85) {
		t.Fatalf("after resuming: $%v %+v", s.sess.CostUSD, s.sess.Spend)
	}
	// A result written by hand says nothing of its calls.
	c.onLine([]byte(`{"type":"result","subtype":"error_during_execution","is_error":true,"total_cost_usd":0.9,"modelUsage":{}}`))
	if !near(s.sess.CostUSD, 0.86) {
		t.Fatalf("an error result counted: $%v", s.sess.CostUSD)
	}
	checkSum(t, s.sess)
}

func TestClaudeSpendFromRunningTotals(t *testing.T) {
	s := &spendSink{sess: model.Session{Model: "opus"}}
	c := NewClaude(Config{}, s)
	c.noPlan = true
	line := func(j string) { c.onLine([]byte(j)) }

	// An older Claude Code: only running totals.
	line(`{"type":"result","subtype":"success","total_cost_usd":1,"modelUsage":{"claude-opus-5-5":{"inputTokens":100,"outputTokens":10,"costUSD":1}}}`)
	line(`{"type":"result","subtype":"success","total_cost_usd":1.7,"modelUsage":{"claude-opus-5-5":{"inputTokens":160,"outputTokens":20,"costUSD":1.5},"claude-haiku-4-5":{"inputTokens":7,"costUSD":0.2}}}`)
	if !near(s.sess.CostUSD, 1.7) || lineOf(s.sess, "claude-opus-5-5").Input != 160 || !near(lineOf(s.sess, "claude-haiku-4-5").CostUSD, 0.2) {
		t.Fatalf("from running totals: $%v %+v", s.sess.CostUSD, s.sess.Spend)
	}
	// The totals started again (a new process).
	line(`{"type":"result","subtype":"success","total_cost_usd":0.4,"modelUsage":{"claude-opus-5-5":{"inputTokens":40,"costUSD":0.4}}}`)
	if !near(s.sess.CostUSD, 2.1) || !near(lineOf(s.sess, "claude-opus-5-5").CostUSD, 1.9) {
		t.Fatalf("after the totals started again: $%v %+v", s.sess.CostUSD, s.sess.Spend)
	}
	// A cost without models goes to the session's model.
	line(`{"type":"result","subtype":"success","total_cost_usd":0.5}`)
	if !near(s.sess.CostUSD, 2.2) || !near(lineOf(s.sess, "opus").CostUSD, 0.1) {
		t.Fatalf("a cost without models: $%v %+v", s.sess.CostUSD, s.sess.Spend)
	}
	checkSum(t, s.sess)
}

func tokenCount(c *Codex, total, last codexCount) {
	count := func(n codexCount) map[string]any {
		return map[string]any{"inputTokens": n.Input, "cachedInputTokens": n.Cached, "cacheWriteInputTokens": n.CacheWrite, "outputTokens": n.Output, "totalTokens": n.Input + n.Output}
	}
	b, _ := json.Marshal(map[string]any{"method": "thread/tokenUsage/updated", "params": map[string]any{
		"tokenUsage": map[string]any{"total": count(total), "last": count(last), "modelContextWindow": 500000}}})
	c.onLine(b)
}

func TestCodexSpend(t *testing.T) {
	s := &spendSink{}
	c := NewCodex(Config{}, s)
	c.model, c.turnID = "gpt-6.2-sol", "t1"

	// Two calls ($2 in, $0.10 cached, $2.50 cache writes, $10 out a million).
	first := codexCount{Input: 16316, Output: 90}
	tokenCount(c, first, first)
	tokenCount(c, codexCount{Input: 32794, Cached: 16256, CacheWrite: 100, Output: 156}, codexCount{Input: 16478, Cached: 16256, CacheWrite: 100, Output: 66})
	want := (16316*2.0+90*10)/1e6 + (122*2.0+16256*0.10+100*2.50+66*10)/1e6
	l := lineOf(s.sess, "gpt-6.2-sol")
	if !near(s.sess.CostUSD, want) || l.Input != 16316+122 || l.CacheRead != 16256 || l.CacheWrite != 100 || l.Output != 156 || l.By != model.SpendByCollie {
		t.Fatalf("two calls: $%v (want %v) %+v", s.sess.CostUSD, want, s.sess.Spend)
	}
	c.onLine([]byte(`{"method":"turn/completed","params":{"turn":{"id":"t1","status":"completed"}}}`))
	if len(s.results) != 1 || !near(s.results[0].CostUSD, want) {
		t.Fatalf("the turn's result: %+v", s.results)
	}

	// A call with more than 272K input tokens costs long-context prices.
	c.turnID = "t2"
	big := codexCount{Input: 32794 + 300000, Cached: 16256, CacheWrite: 100, Output: 256}
	tokenCount(c, big, codexCount{Input: 300000, Output: 100})
	long := (300000*2.0*2 + 100*10*1.5) / 1e6
	if !near(s.sess.CostUSD, want+long) {
		t.Fatalf("a long call: $%v, want %v", s.sess.CostUSD, want+long)
	}

	// The thread resumed in a new process: its first count, out of a
	// turn, is what the earlier process counted.
	before := s.sess.CostUSD
	c = NewCodex(Config{Resume: true}, s)
	c.model = "gpt-6.2-sol"
	tokenCount(c, big, codexCount{Input: 300000, Output: 100})
	if !near(s.sess.CostUSD, before) {
		t.Fatalf("a resumed thread's count counted again: $%v, was %v", s.sess.CostUSD, before)
	}
	c.turnID = "t3"
	tokenCount(c, codexCount{Input: big.Input + 1000, Cached: big.Cached, CacheWrite: big.CacheWrite, Output: big.Output + 10}, codexCount{Input: 1000, Output: 10})
	if !near(s.sess.CostUSD, before+(1000*2.0+10*10)/1e6) {
		t.Fatalf("after resuming: $%v", s.sess.CostUSD)
	}

	// A model whose prices Collie doesn't know: its tokens, no cost.
	c.model = "codex-auto-review"
	tokenCount(c, codexCount{Input: big.Input + 3000, Cached: big.Cached, CacheWrite: big.CacheWrite, Output: big.Output + 20}, codexCount{Input: 2000, Output: 10})
	if u := lineOf(s.sess, "codex-auto-review"); u.Input != 2000 || u.Output != 10 || u.CostUSD != 0 || u.By != model.SpendUnpriced {
		t.Fatalf("an unknown model: %+v", u)
	}
	checkSum(t, s.sess)
}

func TestOpenAIPrice(t *testing.T) {
	for m, ok := range map[string]bool{"gpt-5.5-2026-04-23": true, "GPT-6.2-Sol": true, "gpt-6.2-sol": true, "codex-auto-review": false, "gpt-reserve": false, "": false} {
		if _, got := openAIPrice(m); got != ok {
			t.Errorf("openAIPrice(%q) = %v", m, got)
		}
	}
	// Before GPT-5.6, cache writes cost the input price.
	if r, _ := openAIPrice("gpt-5.5"); r.Write != r.In {
		t.Errorf("gpt-5.5's cache writes: %+v", r)
	}
}

func TestAddSpendLeavesTheListAlone(t *testing.T) {
	a := []model.ModelSpend{{Model: "m", Input: 1, CostUSD: 1, By: model.SpendByAgent}}
	b := model.AddSpend(a, model.ModelSpend{Model: "m", Input: 2, CostUSD: 2, By: model.SpendByAgent})
	if a[0].Input != 1 || b[0].Input != 3 || !near(b[0].CostUSD, 3) {
		t.Fatalf("a %+v, b %+v", a, b)
	}
	if c := model.AddSpend(b, model.ModelSpend{Model: "m", By: model.SpendByAgent}); len(c) != 1 || &c[0] != &b[0] {
		t.Fatalf("an empty line changed the list: %+v", c)
	}
}
