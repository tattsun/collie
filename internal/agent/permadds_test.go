package agent

import (
	"reflect"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

type askSink struct {
	capsSink
	asks []*model.Item
}

func (s *askSink) Put(it *model.Item) {
	if it.Ask != nil {
		s.asks = append(s.asks, it)
	}
}
func (s *askSink) Meta(func(*model.Session)) {}
func (s *askSink) Usage(model.Usage)         {}

// "Allow for this session" says what it would allow from then on.
func TestAllowForSessionSaysWhatItAdds(t *testing.T) {
	s := &askSink{}
	c := NewClaude(Config{}, s)
	c.onLine([]byte(`{"type":"control_request","request_id":"r1","request":{"subtype":"can_use_tool","tool_name":"Bash",
		"input":{"command":"npm test","description":"Run the tests"},
		"permission_suggestions":[
			{"type":"addRules","rules":[{"toolName":"Bash","ruleContent":"npm test:*"},{"toolName":"WebSearch"}],"behavior":"allow","destination":"localSettings"},
			{"type":"addDirectories","directories":["/srv/data"],"destination":"session"},
			{"type":"setMode","mode":"acceptEdits","destination":"session"},
			{"type":"somethingNew","x":1,"destination":"session"},
			{"type":"addRules","rules":[{"toolName":"Bash"}],"behavior":"ask"},
			{"type":"addRules","rules":[{"kind":"<new>"}],"behavior":"allow"}
		]}}`))
	if len(s.asks) != 1 {
		t.Fatalf("asks: %d", len(s.asks))
	}
	var always *model.Option
	for i, o := range s.asks[0].Ask.Options {
		if o.ID == "always" {
			always = &s.asks[0].Ask.Options[i]
		}
	}
	if always == nil {
		t.Fatalf("no always option: %+v", s.asks[0].Ask.Options)
	}
	want := []model.PermAdd{
		{Kind: "rule", Value: "Bash(npm test:*)"},
		{Kind: "rule", Value: "WebSearch"},
		{Kind: "dir", Value: "/srv/data"},
		{Kind: "mode", Value: "acceptEdits"},
		{Kind: "other", Value: `{"type":"somethingNew","x":1}`},
		{Kind: "other", Value: `{"behavior":"ask","rules":[{"toolName":"Bash"}],"type":"addRules"}`},
		{Kind: "other", Value: `{"behavior":"allow","rules":[{"kind":"<new>"}],"type":"addRules"}`},
	}
	if !reflect.DeepEqual(always.Adds, want) {
		t.Fatalf("adds = %+v, want %+v", always.Adds, want)
	}

	// No suggestions: no such option.
	c.onLine([]byte(`{"type":"control_request","request_id":"r2","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"rm -rf x"}}}`))
	for _, o := range s.asks[1].Ask.Options {
		if o.ID == "always" {
			t.Fatalf("always offered without suggestions: %+v", o)
		}
	}
}
