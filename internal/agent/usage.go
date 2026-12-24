package agent

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/tattsun/collie/internal/model"
)

// Plan usage (rate-limit windows) as the agents report it.

// claudeRateLimit reads a `rate_limit_event`'s rate_limit_info. Claude Code
// emits one whenever a window's usage, reset time or status moves; the
// figures come from the API's response headers, so they arrive with any
// claude.ai login (including `claude setup-token` tokens).
func claudeRateLimit(info map[string]any, now int64) (model.Usage, bool) {
	if info == nil {
		return model.Usage{}, false
	}
	u := model.Usage{Status: str(info, "status"), UpdatedAt: now}
	seen := map[string]bool{}
	// Every window the account has (utilization is a fraction; resetsAt in
	// unix seconds).
	for id, x := range obj(info, "unifiedWindows") {
		w, ok := x.(map[string]any)
		if !ok {
			continue
		}
		f, ok := w["utilization"].(float64)
		if !ok {
			continue
		}
		u.Windows = append(u.Windows, model.UsageWindow{ID: id, Pct: f * 100, ResetsAt: secs(w, "resetsAt"), Status: str(w, "status")})
		seen[id] = true
	}
	// The window currently limiting the account (older CLIs only send this).
	if id := str(info, "rateLimitType"); id != "" && id != "overage" && !seen[id] {
		w := model.UsageWindow{ID: id, ResetsAt: secs(info, "resetsAt"), Status: u.Status}
		f, ok := info["utilization"].(float64)
		switch {
		case ok:
			w.Pct = f * 100
		case u.Status == "rejected":
			w.Pct = 100
		}
		if ok || u.Status == "rejected" {
			u.Windows = append(u.Windows, w)
		}
	}
	return u, len(u.Windows) > 0 || u.Status != ""
}

// claudePlanWindows are the windows of a get_usage answer worth showing.
var claudePlanWindows = []string{"five_hour", "seven_day", "seven_day_opus", "seven_day_sonnet"}

// claudePlanUsage reads the answer to a `get_usage` control request (the
// data behind /usage). It only has plan limits for logins whose token may
// read the account's usage, which `claude setup-token` tokens may not.
func claudePlanUsage(resp map[string]any, now int64) (model.Usage, bool) {
	if ok, _ := resp["rate_limits_available"].(bool); !ok {
		return model.Usage{}, false
	}
	rl := obj(resp, "rate_limits")
	u := model.Usage{Plan: str(resp, "subscription_type"), UpdatedAt: now}
	for _, id := range claudePlanWindows {
		w := obj(rl, id)
		pct, ok := w["utilization"].(float64) // already 0-100 here
		if !ok {
			continue
		}
		var reset int64
		if t, err := time.Parse(time.RFC3339, str(w, "resets_at")); err == nil {
			reset = t.UnixMilli()
		}
		u.Windows = append(u.Windows, model.UsageWindow{ID: id, Pct: pct, ResetsAt: reset})
	}
	return u, len(u.Windows) > 0
}

// codexRateLimits reads a Codex RateLimitSnapshot (from
// account/rateLimits/read or account/rateLimits/updated). Updates are
// sparse: a window that is null is unknown, not cleared, so it is left out.
func codexRateLimits(snap map[string]any) []model.UsageWindow {
	if snap == nil {
		return nil
	}
	prefix, label := "", ""
	if id := str(snap, "limitId"); id != "" && id != "codex" {
		prefix, label = id+":", str(snap, "limitName")
		if label == "" {
			label = id
		}
	}
	var out []model.UsageWindow
	for _, k := range []string{"primary", "secondary"} {
		w := obj(snap, k)
		pct, ok := w["usedPercent"].(float64)
		if !ok {
			continue
		}
		out = append(out, model.UsageWindow{ID: prefix + k, Label: label, Pct: pct,
			ResetsAt: secs(w, "resetsAt"), Mins: int64(num(w, "windowDurationMins"))})
	}
	return out
}

// codexUsage reads the answer to account/rateLimits/read.
func codexUsage(res map[string]any, now int64) (model.Usage, bool) {
	u := model.Usage{UpdatedAt: now}
	snaps := []map[string]any{obj(res, "rateLimits")}
	if by := obj(res, "rateLimitsByLimitId"); len(by) > 0 {
		snaps = snaps[:0]
		for _, x := range by {
			if m, ok := x.(map[string]any); ok {
				snaps = append(snaps, m)
			}
		}
	}
	for _, s := range snaps {
		u.Windows = append(u.Windows, codexRateLimits(s)...)
		if p := str(s, "planType"); p != "" && u.Plan == "" {
			u.Plan = p
		}
	}
	return u, len(u.Windows) > 0
}

// secs reads a unix-seconds timestamp as unix ms (0 when absent).
func secs(m map[string]any, k string) int64 {
	if v, ok := m[k].(float64); ok && v > 0 {
		return int64(v) * 1000
	}
	return 0
}

// claudeRejected reads whether a rate_limit_event says the account hit its
// plan's usage limit, and when that resets (unix ms; 0 if not known).
func claudeRejected(info map[string]any) (bool, int64) {
	if str(info, "status") != "rejected" {
		return false, 0
	}
	resets := secs(info, "resetsAt")
	if resets == 0 {
		for _, x := range obj(info, "unifiedWindows") {
			w, ok := x.(map[string]any)
			if !ok {
				continue
			}
			if f, _ := w["utilization"].(float64); str(w, "status") == "rejected" || f >= 1 {
				resets = max(resets, secs(w, "resetsAt"))
			}
		}
	}
	return true, resets
}

// usageLimitWords are in the messages of a turn that failed because the
// plan's usage limit was hit ("Claude AI usage limit reached|1751871600",
// "You've hit your limit"...); usageLimitWindow matches those that name
// the window ("5-hour limit reached ∙ resets 3pm", "You've hit your weekly
// limit · resets Mon 12:00am"). A bare "limit reached"
// is not enough: rate and context limits say it too.
var usageLimitWords = []string{"usage limit", "hit your limit", "out of extra usage"}

var usageLimitWindow = regexp.MustCompile(`(?i)\b(5-hour|five-hour|weekly|daily|session|opus|sonnet|haiku|fable)( weekly)? limit reached|\bhit your (5-hour|five-hour|weekly|daily|session|opus|sonnet|haiku|fable)( weekly)? limit\b`)

// IsUsageLimit reports whether text is an agent's word that the plan's
// usage limit was hit (short: not a reply that mentions one).
func IsUsageLimit(text string) bool {
	hit, _ := usageLimitText(text)
	return hit && len(text) < 400
}

// usageLimitText reports whether an error text is the usage limit's, and
// the reset time some put after a "|" (unix seconds, returned as ms).
func usageLimitText(text string) (bool, int64) {
	low := strings.ToLower(text)
	hit := usageLimitWindow.MatchString(text)
	for _, w := range usageLimitWords {
		if strings.Contains(low, w) {
			hit = true
			break
		}
	}
	if !hit {
		return false, 0
	}
	var resets int64
	if i := strings.LastIndexByte(text, '|'); i >= 0 {
		if n, err := strconv.ParseInt(strings.TrimSpace(text[i+1:]), 10, 64); err == nil && n > 1e9 && n < 1e11 {
			resets = n * 1000
		}
	}
	return true, resets
}

// claudeUsageLimit reads whether a failed result is the plan's usage limit
// (the turn's last rate_limit_event said so, or the text does) and when it
// resets.
func claudeUsageLimit(o map[string]any, limited bool, resets int64) (bool, int64) {
	text := str(o, "result")
	for _, e := range arr(o, "errors") {
		text += "\n" + fmt.Sprint(e)
	}
	hit, at := usageLimitText(text)
	if !limited && !hit {
		return false, 0
	}
	if resets == 0 {
		resets = at
	}
	return true, resets
}
