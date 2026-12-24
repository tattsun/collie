package agent

import (
	"regexp"
	"strings"

	"github.com/tattsun/collie/internal/model"
)

// What Codex's calls cost at OpenAI's list prices, which Codex doesn't say:
// Collie prices the tokens it counts. The prices are OpenAI's Standard
// prices (https://developers.openai.com/api/docs/pricing and the models'
// own pages, read on 2026-12-08), in dollars per million tokens: input,
// cached input (reads), cache writes (GPT-5.6 and later bill them apart, at
// 1.25 times the input price for the default 30 minutes), output (which
// counts the reasoning). A call with more than 272K input tokens costs
// twice as much for its input and 1.5 times for its output, on the models
// with long-context prices.
//
// Not counted: Fast (priority) processing, Flex and Batch, regional
// processing, 12-hour cache writes (priced as 30-minute ones). Models
// OpenAI publishes no price for (codex-auto-review, gpt-reserve…) aren't
// priced at all. On a ChatGPT plan none of it is billed.

// openAIRates are a model's prices.
type openAIRates struct {
	In, Cached, Write, Out float64
	// Long: it has long-context prices.
	Long bool
}

// openAILong is how many input tokens a call may have before it costs
// long-context prices.
const openAILong = 272_000

// cost is what l's tokens cost, as one call's or more (long: at
// long-context prices).
func (r openAIRates) cost(l model.ModelSpend, long bool) float64 {
	in, out := 1.0, 1.0
	if long && r.Long {
		in, out = 2, 1.5
	}
	return (float64(l.Input)*r.In*in + float64(l.CacheRead)*r.Cached*in + float64(l.CacheWrite)*r.Write*in + float64(l.Output)*r.Out*out) / 1e6
}

// oldRates: a model before GPT-5.6, which bills no cache writes (as input).
func oldRates(in, cached, out float64, long bool) openAIRates {
	return openAIRates{In: in, Cached: cached, Write: in, Out: out, Long: long}
}

// newRates: GPT-5.6 and later: cache writes cost 1.25 times the input, and
// every one has long-context prices.
func newRates(in, cached, out float64) openAIRates {
	return openAIRates{In: in, Cached: cached, Write: in * 1.25, Out: out, Long: true}
}

var openAIPrices = map[string]openAIRates{
	"gpt-6.2-sol":   newRates(2, 0.10, 10),
	"gpt-6.2-astra": newRates(8, 0.40, 40),
	"gpt-6.1-terra": newRates(1, 0.05, 5),
	"gpt-6.1-sol":   newRates(2, 0.10, 10),
	"gpt-6-astra":   newRates(10, 1, 50),
	"gpt-6-sol":     newRates(2, 0.20, 10),
	"gpt-6-luna":    newRates(0.10, 0.01, 0.50),
	"gpt-5.6-sol":   newRates(5, 0.50, 30),
	"gpt-5.6":       newRates(5, 0.50, 30), // gpt-5.6-sol
	"gpt-5.6-terra": newRates(2, 0.20, 12),
	"gpt-5.6-luna":  newRates(0.20, 0.02, 1.20),

	"gpt-5.5":            oldRates(5, 0.50, 30, true),
	"gpt-5.4":            oldRates(2.50, 0.25, 15, true),
	"gpt-5.4-mini":       oldRates(0.75, 0.075, 4.50, false),
	"gpt-5.3-codex":      oldRates(1.75, 0.175, 14, false),
	"gpt-5.2":            oldRates(1.75, 0.175, 14, false),
	"gpt-5.2-codex":      oldRates(1.75, 0.175, 14, false),
	"gpt-5.1":            oldRates(1.25, 0.125, 10, false),
	"gpt-5.1-codex":      oldRates(1.25, 0.125, 10, false),
	"gpt-5.1-codex-max":  oldRates(1.25, 0.125, 10, false),
	"gpt-5.1-codex-mini": oldRates(0.25, 0.025, 2, false),
	"gpt-5":              oldRates(1.25, 0.125, 10, false),
	"gpt-5-codex":        oldRates(1.25, 0.125, 10, false),
	"gpt-5-mini":         oldRates(0.25, 0.025, 2, false),
}

// snapshot is the date a model's snapshot ID ends with (gpt-5.5-2026-04-23).
var snapshot = regexp.MustCompile(`-\d{4}-\d{2}-\d{2}$`)

// openAIPrice is model m's prices, if Collie knows them.
func openAIPrice(m string) (openAIRates, bool) {
	m = snapshot.ReplaceAllString(strings.ToLower(strings.TrimSpace(m)), "")
	r, ok := openAIPrices[m]
	return r, ok
}
