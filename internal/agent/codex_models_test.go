package agent

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

// model/list: the models Codex's own picker shows, with the efforts each
// takes and the one it uses by default.
func TestCodexModels(t *testing.T) {
	caps, ok := codexModels(json.RawMessage(`{"data":[
		{"id":"gpt-astra","model":"gpt-astra","displayName":"Astra","description":"Deep","hidden":false,"isDefault":true,
		 "defaultReasoningEffort":"low","supportedReasoningEfforts":[{"reasoningEffort":"low","description":"Fast"},{"reasoningEffort":"max","description":"Most"},{"reasoningEffort":"ultra","description":"With helpers"}]},
		{"id":"old","model":"old","displayName":"Old","hidden":true,"supportedReasoningEfforts":[]},
		{"id":"luna-id","model":"","displayName":"Luna","defaultReasoningEffort":"medium","supportedReasoningEfforts":[{"reasoningEffort":"medium"}]}
	]}`))
	want := []model.ModelOpt{
		{ID: "gpt-astra", Label: "Astra", Description: "Deep", Efforts: []string{"low", "max", "ultra"}, DefaultEffort: "low", Default: true},
		{ID: "luna-id", Label: "Luna", Efforts: []string{"medium"}, DefaultEffort: "medium"},
	}
	if !ok || !reflect.DeepEqual(caps.Models, want) {
		t.Errorf("models = %+v, want %+v", caps.Models, want)
	}
	if _, ok := codexModels(json.RawMessage(`[]`)); ok {
		t.Error("an answer of another shape is read")
	}
}
