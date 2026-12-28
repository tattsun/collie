package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/tattsun/collie/internal/agent"
	"github.com/tattsun/collie/internal/model"
)

// What an agent asks (its questions and their choices, what an approval
// would allow from then on) is masked like the rest of what it writes
// (redact.go). The answer still has to reach the agent in the agent's own
// words: Claude Code knows a question by its text and a choice by its name.
// So while a request waits, the run that made it keeps what it said (in
// memory only: sink.asked), and an answer to what the timeline shows is put
// back into those words on its way to the agent (Runtime.inAgentsWords).
// The two are matched by their place in the list.

// questions masks an agent's questions, in a copy.
func (rd *redactor) questions(qs []model.Question) []model.Question {
	if len(qs) == 0 {
		return qs
	}
	qs = slices.Clone(qs)
	ids := make([]string, len(qs))
	for i := range qs {
		q := &qs[i]
		ids[i] = q.ID
		q.Header, q.Question = rd.text(q.Header), rd.text(q.Question)
		q.Options = slices.Clone(q.Options)
		names := make([]string, len(q.Options))
		for j, o := range q.Options {
			names[j] = o.Label
		}
		names = rd.names(names)
		for j := range q.Options {
			o := &q.Options[j]
			o.Label, o.Description = names[j], rd.text(o.Description)
		}
	}
	for i, id := range rd.ids(ids) {
		qs[i].ID = id
	}
	return qs
}

// options masks the choices of an approval, in a copy.
func (rd *redactor) options(opts []model.Option) []model.Option {
	if len(opts) == 0 {
		return opts
	}
	opts = slices.Clone(opts)
	ids, names := make([]string, len(opts)), make([]string, len(opts))
	for i, o := range opts {
		ids[i], names[i] = o.ID, o.Label
	}
	ids, names = rd.ids(ids), rd.names(names)
	for i := range opts {
		o := &opts[i]
		o.ID, o.Label, o.Adds = ids[i], names[i], slices.Clone(o.Adds)
		for j := range o.Adds {
			o.Adds[j].Value = rd.text(o.Adds[j].Value)
		}
	}
	return opts
}

// ids are the ids of the questions or choices of one request as pages get
// them. Agents put their own words in them (Claude Code's id of a question
// is its text): if one holds a secret, numbers stand in for them all.
func (rd *redactor) ids(in []string) []string {
	if !slices.ContainsFunc(in, func(id string) bool { return rd.text(id) != id }) {
		return in
	}
	out := make([]string, len(in))
	for i := range out {
		out[i] = strconv.Itoa(i)
	}
	return out
}

// names masks the names of the choices of one question. An answer says
// which choice by its name, so those that would read the same now get their
// place in the list added ("[redacted] (2)"). Names with nothing to mask
// stay as they are, so masking again changes nothing.
func (rd *redactor) names(in []string) []string {
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = rd.text(s)
	}
	// (Home may give a name in another case: homeReply.)
	same := func(a, b string) bool { return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b)) }
	for again := true; again; {
		again = false
		was := slices.Clone(out)
		for i, a := range was {
			if a == in[i] {
				continue
			}
			for j, b := range was {
				if i != j && same(a, b) {
					out[i], again = fmt.Sprintf("%s (%d)", a, i+1), true
					break
				}
			}
		}
	}
	return out
}

// askedAs is a request that waits for the user, twice: as the agent that
// runs now asked it, and as the timeline shows it. ok is false for any other
// item.
func (r *Runtime) askedAs(id string) (asked, shown model.Ask, ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	i, there := r.idx[id]
	if r.cur == nil || !there || r.items[i].Ask == nil {
		return asked, shown, false
	}
	asked, ok = r.cur.asked[id]
	return asked, *r.items[i].Ask, ok
}

// sameAsk says whether two requests ask for the same in the same words.
func sameAsk(a, b model.Ask) bool {
	var x, y any
	_, _ = json.Unmarshal(a.Input, &x), json.Unmarshal(b.Input, &y)
	a.Input, a.Masked, a.Risks = b.Input, b.Masked, b.Risks
	return reflect.DeepEqual(x, y) && reflect.DeepEqual(a, b)
}

// AskAsWritten is a request that waits for a, as the agent wrote it: with
// what is masked everywhere else. Only for the session's owner, who is to
// answer it, when they ask for it; it goes nowhere but in this answer.
func (m *Manager) AskAsWritten(a Actor, sid, askID string) (model.Ask, error) {
	sess, err := m.ownSession(a.ID, sid)
	if err != nil {
		return model.Ask{}, err
	}
	if !m.sessionDrivable(sess) {
		return model.Ask{}, errOwnerGone
	}
	if err := m.hostCheck(a, sess); err != nil {
		return model.Ask{}, err
	}
	r, err := m.runtime(sid)
	if err != nil {
		return model.Ask{}, err
	}
	asked, shown, ok := r.askedAs(askID)
	if !ok {
		return model.Ask{}, errors.New("this request is no longer pending")
	}
	asked.Masked, asked.Risks = shown.Masked, shown.Risks
	return asked, nil
}

// inAgentsWords is an answer to a request on the timeline as the agent is to
// get it: with its own ids and names for what the timeline shows masked.
func (r *Runtime) inAgentsWords(id string, rep agent.Reply) agent.Reply {
	asked, shown, ok := r.askedAs(id)
	if !ok {
		return rep
	}
	for i, o := range shown.Options {
		if o.ID == rep.Option {
			rep.Option = asked.Options[i].ID
			break
		}
	}
	if rep.Option == "deny" || len(rep.Answers) == 0 {
		return rep
	}
	answers, said := map[string][]string{}, map[string][]string{}
	for i, q := range shown.Questions {
		v, ok := rep.Answers[q.ID]
		if !ok {
			continue
		}
		own := asked.Questions[i]
		words := slices.Clone(v) // what the user typed stays as it is
		for k, x := range v {
			if j := slices.IndexFunc(q.Options, func(o model.QOption) bool { return o.Label == x }); j >= 0 {
				words[k] = own.Options[j].Label
			}
		}
		answers[own.ID], said[own.ID] = words, v
	}
	rep.Answers, rep.Shown = answers, said
	return rep
}
