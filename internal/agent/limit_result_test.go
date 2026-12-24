package agent

import (
	"testing"

	"github.com/tattsun/collie/internal/model"
)

type resultSink struct {
	capsSink
	results []*model.Result
}

func (s *resultSink) Put(it *model.Item) {
	if it.Kind == model.KindResult {
		s.results = append(s.results, it.Result)
	}
}
func (s *resultSink) Meta(func(*model.Session)) {}
func (s *resultSink) Usage(model.Usage)         {}

func TestClaudeUsageLimitResult(t *testing.T) {
	s := &resultSink{}
	c := NewClaude(Config{}, s)
	c.noPlan = true // no get_usage requests (there is no process)
	line := func(j string) { c.onLine([]byte(j)) }
	last := func() *model.Result { return s.results[len(s.results)-1] }

	// The rate limit said rejected, then the turn failed.
	line(`{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","resetsAt":1764658800,"rateLimitType":"five_hour"}}`)
	line(`{"type":"result","subtype":"success","is_error":true,"result":"5-hour limit reached ∙ resets 3pm"}`)
	if r := last(); !r.Limit || r.ResetsAt != 1764658800000 {
		t.Fatalf("after a rejected rate limit: %+v", r)
	}

	// Next turn: a different failure is not the limit (the rejection was
	// this turn's).
	line(`{"type":"result","subtype":"error_max_turns","is_error":true,"result":""}`)
	if r := last(); r.Limit || r.ResetsAt != 0 {
		t.Fatalf("max turns taken for the limit: %+v", r)
	}

	// Without an event: the text says so, with the reset time after "|".
	line(`{"type":"result","subtype":"success","is_error":true,"result":"Claude AI usage limit reached|1764662400"}`)
	if r := last(); !r.Limit || r.ResetsAt != 1764662400000 {
		t.Fatalf("from the text: %+v", r)
	}

	// An allowed rate limit event, then a successful turn.
	line(`{"type":"rate_limit_event","rate_limit_info":{"status":"allowed_warning","resetsAt":1764658800}}`)
	line(`{"type":"result","subtype":"success","is_error":false,"result":"done"}`)
	if r := last(); r.Limit || r.IsError {
		t.Fatalf("a good turn: %+v", r)
	}

	// A window, not the event, says when it resets.
	line(`{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","unifiedWindows":{"seven_day":{"utilization":1,"resetsAt":1765000000,"status":"rejected"},"five_hour":{"utilization":0.2,"resetsAt":1764600000}}}}`)
	line(`{"type":"result","subtype":"success","is_error":true,"result":"API Error"}`)
	if r := last(); !r.Limit || r.ResetsAt != 1765000000000 {
		t.Fatalf("from the windows: %+v", r)
	}
}

func TestUsageLimitText(t *testing.T) {
	for text, want := range map[string]bool{
		"Claude AI usage limit reached|1751871600":      true,
		"You've hit your limit · resets 1am":            true,
		"Weekly limit reached ∙ resets Oct 9":           true,
		"You've hit your session limit · resets 3:45pm": true,
		"You've hit your Opus limit · resets 3:45pm":    true,
		"You're out of extra usage":                     true,
		"OAuth access token is invalid":                 false,
		"Prompt is too long":                            false,
		// rate and context limits are not the plan's usage limit
		"Rate limit reached for gpt-5 in organization org-x on tokens per min": false,
		"Context limit reached": false,
	} {
		if got, _ := usageLimitText(text); got != want {
			t.Errorf("%q: %v, want %v", text, got, want)
		}
	}
	if _, at := usageLimitText("usage limit reached|abc"); at != 0 {
		t.Errorf("bad reset time read as %d", at)
	}
}
