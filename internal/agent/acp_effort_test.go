package agent

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/model"
)

// optionsSet are the options the driver set, in order ("model=prov/big").
func optionsSet(t *testing.T, log string) []string {
	t.Helper()
	var out []string
	for line := range strings.Lines(sentLines(t, log)) {
		if !strings.Contains(line, `"session/set_config_option"`) {
			continue
		}
		out = append(out, jsonField(line, "configId")+"="+jsonField(line, "value"))
	}
	return out
}

func jsonField(line, name string) string {
	_, rest, _ := strings.Cut(line, `"`+name+`":"`)
	v, _, _ := strings.Cut(rest, `"`)
	return v
}

// turn sends a message, waits for its turn to end and returns the model
// and effort it ran with ("prov/big effort=high").
func turn(t *testing.T, c *ACP, s *recSink, log string) string {
	t.Helper()
	ends := func() (n int) {
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, it := range s.items {
			if it.Kind == model.KindResult {
				n++
			}
		}
		return n
	}
	before := ends()
	if err := c.Send(Input{Text: "again"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the turn's end", func() bool { return ends() > before && s.lastStatus() == model.StatusIdle })
	last := ""
	for line := range strings.Lines(sentLines(t, log)) {
		if v, ok := strings.CutPrefix(line, "TURN "); ok {
			last = strings.TrimSpace(v)
		}
	}
	return last
}

func (s *recSink) effort() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sess.Effort
}

// OpenCode runs a model at the first of its efforts unless told otherwise,
// and goes back to it with each change of the model: a session without an
// effort runs at the model's own default, and one with an effort keeps it.
func TestACPEffortOfTheModel(t *testing.T) {
	t.Setenv(fakeEffortsEnv, "opencode")
	for _, tc := range []struct {
		name string
		cfg  Config
		want string
		sent []string
	}{
		{"none chosen", Config{Model: "prov/big"}, "prov/big effort=default", []string{"model=prov/big", "effort=default"}},
		{"chosen, from a model without efforts", Config{Model: "prov/big", Effort: "high"}, "prov/big effort=high", []string{"model=prov/big", "effort=high"}},
		{"the first, chosen", Config{Model: "prov/big", Effort: "low"}, "prov/big effort=low", []string{"model=prov/big"}},
		// Left at its first, a model whose efforts start at "none" wouldn't
		// reason at all.
		{"none chosen, none the first", Config{Model: "prov/other"}, "prov/other effort=default", []string{"model=prov/other", "effort=default"}},
		{"none chosen, an effort named default", Config{Model: "prov/named"}, "prov/named effort=default", []string{"model=prov/named"}},
		{"thinking", Config{Model: "prov/named", Effort: "thinking"}, "prov/named effort=thinking", []string{"model=prov/named", "effort=thinking"}},
		{"a model without efforts", Config{}, "prov/small effort=", nil},
		{"resumed, none chosen", Config{Model: "prov/big", Ref: "s1", Resume: true}, "prov/big effort=default", []string{"effort=default"}},
		{"resumed, chosen", Config{Model: "prov/big", Effort: "max", Ref: "s1", Resume: true}, "prov/big effort=max", []string{"effort=max"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newRecSink()
			s.sess.Effort = tc.cfg.Effort
			c, s, log := startFakeACPWith(t, tc.cfg, s)
			if got := turn(t, c, s, log); got != tc.want {
				t.Errorf("the turn ran with %q, want %q", got, tc.want)
			}
			if got := optionsSet(t, log); !slices.Equal(got, tc.sent) {
				t.Errorf("set %q, want %q", got, tc.sent)
			}
			if s.effort() != tc.cfg.Effort {
				t.Errorf("the session shows effort %q, want %q", s.effort(), tc.cfg.Effort)
			}
			if n := s.find(func(it *model.Item) bool { return it.Kind == model.KindNotice }); n != nil {
				t.Errorf("notice: %s", n.Text)
			}
		})
	}
	t.Run("loaded", func(t *testing.T) {
		t.Setenv(fakeNoResumeEnv, "1")
		c, s, log := startFakeACP(t, Config{Model: "prov/big", Ref: "s1", Resume: true})
		if !strings.Contains(sentLines(t, log), `"method":"session/load"`) {
			t.Fatal("not loaded")
		}
		if got := turn(t, c, s, log); got != "prov/big effort=default" {
			t.Errorf("the turn ran with %q", got)
		}
	})
}

// An effort the model doesn't take: the session runs at the model's own
// default, and shows and says so.
func TestACPEffortTheModelLacks(t *testing.T) {
	t.Setenv(fakeEffortsEnv, "opencode")
	for mdl, want := range map[string]string{"prov/big": "prov/big effort=default", "prov/small": "prov/small effort="} {
		s := newRecSink()
		s.sess.Effort = "medium"
		c, s, log := startFakeACPWith(t, Config{Model: mdl, Effort: "medium"}, s)
		if got := turn(t, c, s, log); got != want {
			t.Errorf("the turn ran with %q, want %q", got, want)
		}
		if s.effort() != "" {
			t.Errorf("%s: the session still shows effort %q", mdl, s.effort())
		}
		says := mdl + ` does not take the effort "medium"; the session goes on with the model's own default.`
		if n := s.find(func(it *model.Item) bool { return it.Kind == model.KindNotice }); n == nil || n.Text != says {
			t.Errorf("notice = %+v, want %q", n, says)
		}
	}
}

// Changing the model keeps the session's effort, where the new model
// takes it.
func TestACPSetModelKeepsEffort(t *testing.T) {
	t.Setenv(fakeEffortsEnv, "opencode")
	s := newRecSink()
	s.sess.Effort = "high"
	c, s, log := startFakeACPWith(t, Config{Model: "prov/big", Effort: "high"}, s)
	for _, step := range []struct{ model, want, effort string }{
		{"prov/other", "prov/other effort=high", "high"},
		{"prov/small", "prov/small effort=", ""},
		{"prov/other", "prov/other effort=default", ""}, // (not "none", its first)
		{"prov/big", "prov/big effort=default", ""},
	} {
		if err := c.SetModel(step.model); err != nil {
			t.Fatal(err)
		}
		if got := turn(t, c, s, log); got != step.want || s.effort() != step.effort {
			t.Errorf("after %s: the turn ran with %q and the session shows effort %q, want %q and %q", step.model, got, s.effort(), step.want, step.effort)
		}
	}
	if err := c.SetModel("default"); err != nil {
		t.Fatal(err)
	}
	if got := turn(t, c, s, log); got != "prov/big effort=default" {
		t.Errorf("the turn ran with %q", got)
	}
}

// An agent that stops answering: a change of the model fails and says what
// to do, an effort that couldn't be set is on the timeline (once), and
// neither keeps the session from being stopped.
func TestACPOptionsUnanswered(t *testing.T) {
	was := optionTimeout
	optionTimeout = 200 * time.Millisecond
	t.Cleanup(func() { optionTimeout = was })
	t.Setenv(fakeEffortsEnv, "opencode")

	t.Setenv(fakeStuckEnv, "model")
	c, s, log := startFakeACP(t, Config{})
	if err := c.SetModel("prov/big"); err == nil || !strings.HasPrefix(err.Error(), "OpenCode did not answer, so the model was not changed.") {
		t.Errorf("changing the model: %v", err)
	}
	if got := turn(t, c, s, log); got != "prov/small effort=" {
		t.Errorf("the turn ran with %q", got)
	}

	t.Setenv(fakeStuckEnv, "effort")
	c, s, log = startFakeACP(t, Config{Model: "prov/big", Effort: "high"})
	for range 2 {
		if got := turn(t, c, s, log); got != "prov/big effort=low" {
			t.Errorf("the turn ran with %q", got)
		}
	}
	s.mu.Lock()
	var notices []string
	for _, it := range s.items {
		if it.Kind == model.KindNotice {
			notices = append(notices, it.Text)
		}
	}
	s.mu.Unlock()
	if len(notices) != 1 || !strings.HasPrefix(notices[0], `Could not set OpenCode's effort to "high" (session/set_config_option: timed out), so it may run at another one.`) {
		t.Errorf("notices = %q", notices)
	}

	optionTimeout = time.Minute
	stopped := make(chan error, 1)
	go func() { stopped <- c.SetModel("prov/other") }()
	waitFor(t, "the model to change", func() bool { return slices.Contains(optionsSet(t, log), "model=prov/other") })
	c.Close()
	select {
	case <-stopped:
	case <-time.After(10 * time.Second):
		t.Error("a change of the model outlives its agent")
	}
}

// The driver reports the efforts of the model the agent is set to: empty
// for one that takes none, nil for those it doesn't know yet.
func TestACPModelEfforts(t *testing.T) {
	t.Setenv(fakeEffortsEnv, "opencode")
	_, s, _ := startFakeACP(t, Config{Model: "prov/big"})
	s.mu.Lock()
	defer s.mu.Unlock()
	known := map[string][]string{}
	for _, c := range s.caps {
		for _, m := range c.Models {
			if m.Efforts != nil {
				known[m.ID] = m.Efforts
			}
		}
	}
	if small, ok := known["prov/small"]; !ok || len(small) != 0 {
		t.Errorf("the efforts of a model without any: %q, known: %v", small, ok)
	}
	if got := known["prov/big"]; !slices.Equal(got, []string{"low", "high", "max"}) {
		t.Errorf("efforts of prov/big = %q", got)
	}
	if got, ok := known["prov/other"]; ok {
		t.Errorf("efforts of a model it was never set to: %q", got)
	}
}

// Antigravity's own thinking level stands unless the session has an
// effort, and its models' efforts are Collie's list (Efforts): none of
// what OpenCode's efforts need applies to it.
func TestACPAntigravityEffort(t *testing.T) {
	t.Setenv(fakeEffortsEnv, "antigravity")
	for _, tc := range []struct {
		cfg    Config
		want   string
		sent   []string
		effort string
	}{
		{Config{}, "prov/small effort=medium", nil, ""},
		{Config{Model: "prov/big"}, "prov/big effort=medium", []string{"model=prov/big"}, ""},
		{Config{Model: "prov/big", Effort: "xhigh"}, "prov/big effort=extra", []string{"model=prov/big", "effort=extra"}, "xhigh"},
		{Config{Effort: "minimal"}, "prov/small effort=medium", nil, "minimal"},
		{Config{Ref: "s1", Resume: true}, "prov/small effort=medium", nil, ""},
	} {
		s := newRecSink()
		s.sess.Effort = tc.cfg.Effort
		c, s, log := startFakeACPAs(t, "antigravity", tc.cfg, s)
		if got := turn(t, c, s, log); got != tc.want {
			t.Errorf("%+v: the turn ran with %q, want %q", tc.cfg, got, tc.want)
		}
		if got := optionsSet(t, log); !slices.Equal(got, tc.sent) {
			t.Errorf("%+v: set %q, want %q", tc.cfg, got, tc.sent)
		}
		if s.effort() != tc.effort {
			t.Errorf("%+v: the session shows effort %q", tc.cfg, s.effort())
		}
		// A change of the model is only that.
		n := len(optionsSet(t, log))
		next := map[string]string{"prov/small": "prov/big", "prov/big": "prov/small"}[strings.Fields(tc.want)[0]]
		if err := c.SetModel(next); err != nil {
			t.Fatal(err)
		}
		if got := optionsSet(t, log)[n:]; !slices.Equal(got, []string{"model=" + next}) {
			t.Errorf("%+v: changing the model set %q", tc.cfg, got)
		}
		s.mu.Lock()
		for _, c := range s.caps {
			for _, m := range c.Models {
				if m.Efforts != nil {
					t.Errorf("efforts of %s: %q", m.ID, m.Efforts)
				}
			}
		}
		s.mu.Unlock()
	}
}

// The effort can change while the session runs, alone or with the model:
// the next turn has it, and the change of the model doesn't complain about
// the effort of before.
func TestACPSetEffort(t *testing.T) {
	t.Setenv(fakeEffortsEnv, "opencode")
	s := newRecSink()
	s.sess.Effort = "max"
	c, s, log := startFakeACPWith(t, Config{Model: "prov/big", Effort: "max"}, s)
	for _, step := range []struct{ effort, model, has, want string }{
		{"high", "", "high", "prov/big effort=high"},
		{"", "", "", "prov/big effort=default"},
		{"medium", "prov/other", "medium", "prov/other effort=medium"},
		{"max", "prov/big", "max", "prov/big effort=max"},
	} {
		var mdl *string
		if step.model != "" {
			mdl = &step.model
		}
		got, err := c.SetEffort(step.effort, mdl)
		if err != nil || got != step.has {
			t.Errorf("SetEffort(%q, %q) = %q, %v", step.effort, step.model, got, err)
		}
		if got := turn(t, c, s, log); got != step.want {
			t.Errorf("after SetEffort(%q, %q) the turn ran with %q, want %q", step.effort, step.model, got, step.want)
		}
	}
	notice := func() *model.Item {
		return s.find(func(it *model.Item) bool { return it.Kind == model.KindNotice })
	}
	if n := notice(); n != nil {
		t.Errorf("notice: %s", n.Text)
	}
	// One the model doesn't take.
	if got, err := c.SetEffort("medium", nil); err != nil || got != "" {
		t.Errorf("SetEffort(medium) = %q, %v", got, err)
	}
	if n := notice(); n == nil || !strings.Contains(n.Text, `prov/big does not take the effort "medium"`) {
		t.Errorf("notice = %+v", n)
	}
	if got := turn(t, c, s, log); got != "prov/big effort=default" {
		t.Errorf("then the turn ran with %q", got)
	}

	t.Setenv(fakeEffortsEnv, "antigravity")
	d := NewACP("antigravity", Config{}, newRecSink())
	if _, err := d.SetEffort("high", nil); err == nil {
		t.Error("Antigravity's effort can't change while it runs")
	}
}

// A model the agent doesn't offer: the session runs with the agent's own
// default, and says so, naming both.
func TestACPModelNotOffered(t *testing.T) {
	was := modelWait
	modelWait = 200 * time.Millisecond
	defer func() { modelWait = was }()
	t.Setenv(fakeEffortsEnv, "opencode")
	c, s, log := startFakeACP(t, Config{Model: "gone/model"})
	if got := turn(t, c, s, log); got != "prov/small effort=" {
		t.Errorf("the turn ran with %q", got)
	}
	n := s.find(func(it *model.Item) bool { return it.Kind == model.KindNotice })
	if n == nil || !strings.HasPrefix(n.Text, `OpenCode doesn't offer the model "gone/model" here, so the session runs with prov/small.`) {
		t.Errorf("notice = %+v", n)
	}
}
