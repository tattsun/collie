package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tattsun/collie/internal/agent"
	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/fsutil"
	"github.com/tattsun/collie/internal/model"
)

// Questions Home answers for the user. A user may let their Home agent
// answer some kinds of questions their sessions ask (Claude's
// AskUserQuestion, Codex's request_user_input, an ACP agent's form), by
// rules they write: "protocol number assignment: the next free one", in
// all their projects or one. Home answers one with answer_question,
// citing the rule; the answer is marked as Home's on the question, in
// the audit log and, where the agent's protocol has room, to the agent.
// The user can take it back and answer again (RevokeHomeAnswer), which
// tells the agent in a message, as it has moved on by then.
//
// What Collie enforces: only questions, never approvals (of tools,
// plans, permissions); never one that asks for a secret; only in the
// user's own sessions, in a project a rule of theirs covers; not when the
// question (or Home's answer) mentions deleting, publishing, money or
// permissions (riskyWord, a crude screen that errs towards the user); at
// most homeAnswerStreak answers in a row without the user; and not when
// the user's Home runs on the server itself, where it could rewrite its
// rules. The rules are kept in the user's data folder, which no
// container mounts, and only the user changes them, in Collie: adding or
// widening one takes a recent passkey check. Whether a rule covers a
// question is Home's judgment alone.
//
// Notifications: when Home may answer a question in a session it watches
// (one of the user's Home conversations does, see homeFollows), Collie
// holds back the user's notification of it for homeHeadStart
// (Session.HomeMayAnswer); if nobody answers by then, it goes out. When
// Home answers, nothing is pushed: Home's reply tells the user, and the
// session stays unread for them.

const (
	maxAnswerRules    = 20
	maxAnswerRuleText = 300 // characters
	maxAnswerReason   = 500
	maxAnswerText     = 2000
	// homeAnswerStreak is how many questions in a row Home answers in one
	// session with nothing from the user in between; the next goes to them.
	homeAnswerStreak = 3
)

// homeHeadStart is how long the user's notification of a question waits
// for their Home agent to answer it (a variable for the tests). The docs
// and the Home instructions say 3 minutes.
var homeHeadStart = 3 * time.Minute

// AnswerRule is one kind of question the user lets their Home agent
// answer for them.
type AnswerRule struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	// Project is the project it is for, by id ("" = all the user's
	// projects in its paddock).
	Project string `json:"project,omitempty"`
	// Paddock is the paddock whose Home it is for ("" the default one):
	// it covers that paddock's projects only (see paddocks.go).
	Paddock   string `json:"paddock,omitempty"`
	CreatedAt int64  `json:"createdAt"`
	UpdatedAt int64  `json:"updatedAt"`
}

// AnswerRuleIn is a rule as the user saves it (ID "" for a new one).
type AnswerRuleIn struct {
	ID      string `json:"id"`
	Text    string `json:"text"`
	Project string `json:"project"`
}

// AnswerRules is what SetAnswerRules saved, and what to warn of.
type AnswerRules struct {
	Rules []AnswerRule `json:"rules"`
	// Warnings: rules whose words mention what Home never answers about
	// (see riskyWord), by id. They are saved; Home's answers to questions
	// that mention it are refused anyway.
	Warnings []RuleWarning `json:"warnings,omitempty"`
	// What changed, for the audit log.
	Added, Changed, Removed int  `json:"-"`
	Widened                 bool `json:"-"`
	// Paddock is the one whose Home they are for.
	Paddock string `json:"-"`
}

// RuleWarning is a word in a rule that Home's answers are refused on.
type RuleWarning struct {
	Rule string `json:"rule"`
	Word string `json:"word"`
}

// ErrRulesNeedCheck: the change adds or widens a rule, which takes a
// recent passkey check (the server asks for one).
var ErrRulesNeedCheck = errors.New("adding a rule or changing what one covers takes a recent passkey check")

// ErrRuleChanged: the rule isn't any more what the user changed it from.
var ErrRuleChanged = errors.New("this rule was changed on another device meanwhile")

var errHomeAnswersHost = errors.New("Home runs directly on the server here, not in a container, so it can't answer questions for the user (it could change its own rules): leave them to the user")

func (m *Manager) answerRulesPath(uid string) string {
	if uid == "" || uid == "." || uid == ".." || strings.ContainsAny(uid, `/\`) {
		return ""
	}
	return filepath.Join(m.st.Dir(), "users", uid, "home-answers.json")
}

// AnswerRules are the user's rules for their Home agent.
func (m *Manager) AnswerRules(uid string) []AnswerRule {
	if m.HomeAnswerRules != nil {
		return m.HomeAnswerRules(uid)
	}
	return m.ownAnswerRules(uid)
}

func (m *Manager) ownAnswerRules(uid string) []AnswerRule {
	var f struct {
		Rules []AnswerRule `json:"rules"`
	}
	if path := m.answerRulesPath(uid); path != "" {
		b, err := os.ReadFile(path)
		if err == nil {
			err = json.Unmarshal(b, &f)
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Printf("home answer rules of %s: %v", uid, err)
		}
	}
	if f.Rules == nil {
		f.Rules = []AnswerRule{}
	}
	return f.Rules
}

// ruleText is a rule's words as they are kept.
func ruleText(s string) string {
	return strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
}

// SetAnswerRules replaces the user's rules for their Home in paddock ("" the
// default one) with list (in its order); those of their other paddocks
// stay as they are. The API doesn't offer it: a page would take away again
// what another device added meanwhile. It is what the three below come to.
// Adding a rule, changing its words, or moving it to another project or
// to all projects widens what Home may answer: then checked must say the
// user passed a recent passkey check, or it fails with ErrRulesNeedCheck.
// Deleting a rule, or narrowing it from all projects to one, needs none.
func (m *Manager) SetAnswerRules(uid, paddock string, list []AnswerRuleIn, checked bool) (AnswerRules, error) {
	return m.changeAnswerRules(uid, checked, func([]AnswerRule) (string, []AnswerRuleIn, error) { return paddock, list, nil })
}

// AddAnswerRule adds one rule for the user's Home in paddock, after those
// there are. Like each of these three it leaves every other rule as it is,
// whatever the page it was typed in knew of them, and takes a passkey check
// where SetAnswerRules does.
func (m *Manager) AddAnswerRule(uid, paddock string, in AnswerRuleIn, checked bool) (AnswerRules, error) {
	in.ID = ""
	return m.changeAnswerRules(uid, checked, func(now []AnswerRule) (string, []AnswerRuleIn, error) {
		return paddock, append(rulesIn(now, paddock), in), nil
	})
}

// ChangeAnswerRule changes the words or the project of one of the user's
// rules, which was as was says when they began to (else ErrRuleChanged).
func (m *Manager) ChangeAnswerRule(uid string, in, was AnswerRuleIn, checked bool) (AnswerRules, error) {
	return m.changeAnswerRules(uid, checked, func(now []AnswerRule) (string, []AnswerRuleIn, error) {
		i := slices.IndexFunc(now, func(r AnswerRule) bool { return r.ID == in.ID })
		if i < 0 {
			return "", nil, ErrNotFound
		}
		if now[i].Text != ruleText(was.Text) || now[i].Project != strings.TrimSpace(was.Project) {
			return "", nil, ErrRuleChanged
		}
		pd := now[i].Paddock
		list := rulesIn(now, pd)
		list[slices.IndexFunc(list, func(r AnswerRuleIn) bool { return r.ID == in.ID })] = in
		return pd, list, nil
	})
}

// DeleteAnswerRule deletes one of the user's rules.
func (m *Manager) DeleteAnswerRule(uid, id string) (AnswerRules, error) {
	return m.changeAnswerRules(uid, false, func(now []AnswerRule) (string, []AnswerRuleIn, error) {
		i := slices.IndexFunc(now, func(r AnswerRule) bool { return r.ID == id })
		if i < 0 {
			return "", nil, ErrNotFound
		}
		pd := now[i].Paddock
		return pd, slices.DeleteFunc(rulesIn(now, pd), func(r AnswerRuleIn) bool { return r.ID == id }), nil
	})
}

// rulesIn are the rules of one paddock, as they would be saved again.
func rulesIn(rules []AnswerRule, paddock string) []AnswerRuleIn {
	list := []AnswerRuleIn{}
	for _, r := range rules {
		if r.Paddock == paddock {
			list = append(list, AnswerRuleIn{ID: r.ID, Text: r.Text, Project: r.Project})
		}
	}
	return list
}

// changeAnswerRules saves the rules of one paddock as change says, given all
// of the user's as they are now.
func (m *Manager) changeAnswerRules(uid string, checked bool, change func(now []AnswerRule) (paddock string, list []AnswerRuleIn, err error)) (AnswerRules, error) {
	path := m.answerRulesPath(uid)
	if path == "" {
		return AnswerRules{}, ErrNotFound
	}
	prefsMu.Lock()
	defer prefsMu.Unlock()
	now := m.ownAnswerRules(uid)
	paddock, list, err := change(now)
	if err != nil {
		return AnswerRules{}, err
	}
	if !m.paddockSeen(uid, paddock) {
		return AnswerRules{}, ErrNotFound
	}
	if len(list) > maxAnswerRules {
		return AnswerRules{}, fmt.Errorf("at most %d rules", maxAnswerRules)
	}
	old := map[string]AnswerRule{}
	var others []AnswerRule // of the user's other paddocks
	for _, r := range now {
		if r.Paddock == paddock {
			old[r.ID] = r
		} else {
			others = append(others, r)
		}
	}
	projects := map[string]bool{}
	for _, p := range m.ClientProjects(uid) {
		if !p.Home && m.PaddockOf(p) == paddock {
			projects[p.ID] = true
		}
	}
	out := AnswerRules{Rules: []AnswerRule{}, Paddock: paddock}
	seen := map[string]bool{}
	at := model.NowMs()
	for _, in := range list {
		text := ruleText(in.Text)
		switch {
		case text == "":
			return AnswerRules{}, errors.New("a rule is empty")
		case utf8.RuneCountInString(text) > maxAnswerRuleText:
			return AnswerRules{}, fmt.Errorf("a rule is too long (at most %d characters)", maxAnswerRuleText)
		case strings.ContainsRune(text, 0):
			return AnswerRules{}, errors.New("a rule contains a NUL character")
		}
		project := strings.TrimSpace(in.Project)
		r, was := old[in.ID]
		switch {
		case in.ID == "":
			r = AnswerRule{ID: model.NewID(), Paddock: paddock, CreatedAt: at, UpdatedAt: at}
			out.Added++
			out.Widened = true
		case !was:
			return AnswerRules{}, fmt.Errorf("no rule %q (it may have been deleted on another device): reload", in.ID)
		case seen[in.ID]:
			return AnswerRules{}, fmt.Errorf("rule %q is in the list twice", in.ID)
		default:
			if r.Text != text || r.Project != project {
				out.Changed++
				r.UpdatedAt = at
			}
			// Narrowing from all projects to one is the only change
			// that needs no check.
			if r.Text != text || (r.Project != project && project == "") || (r.Project != "" && project != r.Project) {
				out.Widened = true
			}
		}
		if project != "" && project != r.Project && !projects[project] {
			return AnswerRules{}, fmt.Errorf("no project %q", project)
		}
		seen[r.ID] = true
		r.Text, r.Project = text, project
		if w := riskyWord(text); w != "" {
			out.Warnings = append(out.Warnings, RuleWarning{Rule: r.ID, Word: w})
		}
		out.Rules = append(out.Rules, r)
	}
	for id := range old {
		if !seen[id] {
			out.Removed++
		}
	}
	if out.Widened && !checked {
		return AnswerRules{}, ErrRulesNeedCheck
	}
	if len(others)+len(out.Rules) > maxAnswerRules*(1+maxPaddocks) {
		return AnswerRules{}, errors.New("too many rules")
	}
	b, err := json.Marshal(map[string]any{"rules": append(others, out.Rules...)})
	if err != nil {
		return AnswerRules{}, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return AnswerRules{}, err
	}
	if err := fsutil.WriteFile(path, b, 0o600); err != nil {
		return AnswerRules{}, err
	}
	m.hub.BroadcastWhere(map[string]any{"t": "homeAnswers", "rules": append(others, out.Rules...)}, func(id string) bool { return id == uid })
	return out, nil
}

// dropProjectRules deletes the user's rules for a project in a paddock (it
// moved out of it): a narrowing, which takes no passkey check.
func (m *Manager) dropProjectRules(uid, projectID, paddock string) error {
	_, err := m.changeAnswerRules(uid, false, func(now []AnswerRule) (string, []AnswerRuleIn, error) {
		return paddock, slices.DeleteFunc(rulesIn(now, paddock), func(r AnswerRuleIn) bool { return r.Project == projectID }), nil
	})
	return err
}

// rulesFor are the user's rules that cover a project: those of the
// paddock it is in, for all its projects or this one.
func (m *Manager) rulesFor(uid, projectID string) []AnswerRule {
	p, ok := m.st.Project(projectID)
	if !ok || p.Home {
		return nil
	}
	var out []AnswerRule
	for _, r := range m.AnswerRules(uid) {
		if r.Paddock == m.PaddockOf(p) && (r.Project == "" || r.Project == projectID) {
			out = append(out, r)
		}
	}
	return out
}

// ---- what Home never answers ----

// riskyEN and riskyJA are words of questions that may delete something,
// publish or release it, spend money, or widen permissions: Home's
// answers to questions that use them are refused, and rules that do get a
// warning. It is a crude screen, which a question in other words gets
// through and which also stops harmless ones ("remove the unused
// import?"): those go to the user, as all questions did before.
var riskyEN = regexp.MustCompile(`(?i)\b(` +
	// deleting
	`delet(e|es|ed|ing|ion)|remov(e|es|ed|ing|al)|rm|eras(e|es|ed|ing)|wip(e|es|ed|ing)|purg(e|es|ed|ing)|destroy(s|ed|ing)?|drop(s|ped|ping)?|truncat(e|es|ed|ing)|discard(s|ed|ing)?|overwrit(e|es|ing|ten)|force[- ]?push(es|ed|ing)?|` +
	// publishing
	`publish(es|ed|ing)?|releas(e|es|ed|ing)|deploy(s|ed|ing|ment|ments)?|ship(s|ped|ping)?|push(es|ed|ing)?|merg(e|es|ed|ing)|announc(e|es|ed|ing)|upload(s|ed|ing)?|production|prod|public|` +
	// money
	`pay(s|ing|ment|ments)?|paid|purchas(e|es|ed|ing)|buy(s|ing)?|bought|billing|bill(s|ed)?|invoic(e|es|ed|ing)|charg(e|es|ed|ing)|subscri(be|bes|bed|bing|ption|ptions)|pric(e|es|ing)|costs?|spend(s|ing)?|spent|refund(s|ed|ing)?|credit card|budget|` +
	// permissions
	`permissions?|sudo|admin|chmod|chown|grant(s|ed|ing)?|tokens?|secrets?|passwords?|credentials?|api[- ]?keys?|ssh[- ]?keys?|allowlist|firewall|bypass` +
	`)\b`)

var riskyJA = []string{
	"削除", "消す", "消し", "消去", "破棄", "上書き", "取り消せない",
	"公開", "リリース", "デプロイ", "プッシュ", "マージ", "本番", "公表", "投稿", "アップロード",
	"課金", "支払", "購入", "料金", "請求", "有料", "契約", "費用", "金額", "返金", "予算",
	"権限", "許可", "管理者", "トークン", "パスワード", "秘密", "認証情報", "シークレット",
}

// riskyWord is the first word of texts that Home's answers are refused
// on, or "".
func riskyWord(texts ...string) string {
	for _, t := range texts {
		if w := riskyEN.FindString(t); w != "" {
			return strings.ToLower(w)
		}
		for _, w := range riskyJA {
			if strings.Contains(t, w) {
				return w
			}
		}
	}
	return ""
}

// questionTexts are what a question shows: its title, questions and
// choices.
func questionTexts(ask *model.Ask) []string {
	out := []string{ask.Title, ask.Body}
	for _, q := range ask.Questions {
		out = append(out, q.Header, q.Question)
		for _, o := range q.Options {
			out = append(out, o.Label, o.Description)
		}
	}
	return out
}

// HomeAnswersOff says why the user's Home agent can't answer questions
// for them at all, or "".
func (m *Manager) HomeAnswersOff(uid string) string {
	if err := m.homeAnswersOn(uid); err != nil {
		return err.Error()
	}
	return ""
}

// homeAnswersOn says why the user's Home can't answer questions at all,
// if it can't: when it runs on the server itself (no container), it could
// rewrite its own rules. (On a server without the user's Home, a build
// that runs their sessions for another server's Home, it is that one's.)
func (m *Manager) homeAnswersOn(uid string) error {
	if h, ok := m.homeOf(uid, ""); ok && !h.Isolated() {
		return errHomeAnswersHost
	}
	return nil
}

// homeCannotAnswer says why the owner's Home agent may not answer the
// pending request it (with entry number n among items, askEntry's copies)
// in s, if it may not, whatever the rule. r.mu must not be held.
func (m *Manager) homeCannotAnswer(r *Runtime, s model.Session, p model.Project, items []*model.Item, n int) error {
	it := items[n-1]
	if err := m.homeAnswersOn(s.Owner); err != nil {
		return err
	}
	if !p.Isolated() && !m.toolActor(s.Owner, m.PaddockOf(p)).Admin {
		return errHomeHostRun
	}
	if it.Kind != model.KindQuestion || it.Ask == nil {
		return errors.New("that is an approval (permission to use a tool, a plan, more permissions), not a question: only the user answers approvals, in the session")
	}
	if it.Ask.State != "pending" {
		return fmt.Errorf("entry #%d is no longer waiting for an answer (%s)", n, it.Ask.State)
	}
	for _, q := range it.Ask.Questions {
		if q.Secret {
			return errors.New("it asks for a secret (a password field): only the user types those, in the session")
		}
	}
	if w := riskyWord(questionTexts(it.Ask)...); w != "" {
		return riskyRefusal(w)
	}
	// Also in what Collie masked: the word itself isn't Home's to know then.
	if asked, _, ok := r.askedAs(it.ID); ok && riskyWord(questionTexts(&asked)...) != "" {
		return errors.New("something Collie masked in it reads like deleting, publishing or releasing something, spending money or changing permissions, and Collie leaves such questions to the user, whatever the rules say: tell them what it asks")
	}
	if homeStreak(items[:n-1]) >= homeAnswerStreak {
		return fmt.Errorf("you have answered %d questions in a row in this session without the user: leave this one to them", homeAnswerStreak)
	}
	return nil
}

func riskyRefusal(word string) error {
	return fmt.Errorf("it mentions %q, and Collie leaves questions that may delete something, publish or release it, spend money or change permissions to the user, whatever the rules say: tell them what it asks", word)
}

// homeStreak counts the questions Home answered in a row at the end of
// items, since the user last stepped in (wrote to the agent, or answered
// a request themselves).
func homeStreak(items []*model.Item) int {
	n := 0
	for i := len(items) - 1; i >= 0; i-- {
		it := items[i]
		switch {
		case it.Kind == model.KindUser && it.Via == "":
			return n
		case it.HomeAnswer != nil:
			n++
		case it.Ask != nil && it.Ask.State == "answered" && it.By != "":
			return n
		}
	}
	return n
}

// ---- the tools ----

var homeAnswerToolDefs = []map[string]any{
	{
		"name": "list_answer_rules",
		"description": "The user's rules for which questions you may answer for them in their sessions (with answer_question), each for all their projects or one, " +
			"and what you never answer about. Only the user sets them, in Collie.",
		"inputSchema": obj(map[string]any{
			"project": prop("string", "Only the rules that cover this project (id or name)"),
		}),
	},
	{
		"name": "answer_question",
		"description": "Answer a question a session of the user's is waiting on, for the user, when one of their rules (list_answer_rules) clearly covers it. Read it first (read_session, `entry`). " +
			"Only questions: approvals (a tool, a plan, more permissions) are always the user's, and so are questions about deleting, publishing or releasing, money or permissions, " +
			"ones asking for a secret, and ones no rule covers. Collie refuses those, and answers after 3 in a row without the user. " +
			"Collie marks the answer as yours, with the rule, for the user and in the session; tell the user in your reply what you answered and under which rule (they can revoke it).",
		"inputSchema": obj(map[string]any{
			"session": prop("string", "Session id"),
			"entry":   prop("integer", "The question's entry number (read_session); default: the one it waits on"),
			"answers": map[string]any{"type": "array", "description": "One answer per question it asks, in order", "items": obj(map[string]any{
				"question": prop("integer", "Which question (1 for the first; default: in order)"),
				"choose":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "The options you pick, by their label (one, unless the question takes several)"},
				"text":     prop("string", "Your own answer, for a question that takes one (in place of an option, or besides options it takes several of)"),
			})},
			"rule":   prop("string", "The id of the rule that covers it"),
			"reason": prop("string", "In a sentence, why that rule covers this question; the user sees it"),
		}, "session", "answers", "rule", "reason"),
	},
}

func homeAnswerTool(name string) bool {
	return name == "list_answer_rules" || name == "answer_question"
}

func (m *Manager) callAnswerTool(tc *toolConn, name string, raw json.RawMessage) (string, error) {
	a := m.scopeActor(tc.scope)
	if name == "list_answer_rules" {
		var p struct {
			Project string `json:"project"`
		}
		if err := json.Unmarshal(orEmpty(raw), &p); err != nil {
			return "", err
		}
		return m.toolListAnswerRules(a, p.Project)
	}
	var req answerReq
	if err := json.Unmarshal(orEmpty(raw), &req); err != nil {
		return "", err
	}
	return m.toolAnswerQuestion(a, tc.session, req)
}

// neverAnswered is what Home never answers, whatever the rules.
var neverAnswered = []string{
	"approvals of any kind: using a tool, a plan, more permissions",
	"questions about deleting anything, publishing or releasing, money, or permissions and secrets",
	"questions that ask for a password or another secret",
	"more than 3 questions in a row in one session without the user",
}

func (m *Manager) toolListAnswerRules(a Actor, project string) (string, error) {
	only := ""
	if strings.TrimSpace(project) != "" {
		p, err := m.workProject(a, project)
		if err != nil {
			return "", err
		}
		only = p.ID
	}
	names := map[string]string{}
	for _, p := range m.homeProjects(a) {
		names[p.ID] = p.Name
	}
	type out struct {
		ID      string `json:"id"`
		Rule    string `json:"rule"`
		Project string `json:"project"`
	}
	list := []out{}
	for _, r := range m.AnswerRules(a.ID) {
		if r.Paddock != a.Paddock || only != "" && r.Project != "" && r.Project != only {
			continue // another paddock's, or another project's
		}
		o := out{ID: r.ID, Rule: r.Text, Project: "all projects"}
		if r.Project != "" {
			o.Project = names[r.Project]
			if o.Project == "" {
				continue // a project the user no longer sees
			}
		}
		list = append(list, o)
	}
	res := map[string]any{"rules": list, "neverAnswer": neverAnswered}
	if err := m.homeAnswersOn(a.ID); err != nil {
		res["off"] = err.Error()
	} else if len(list) == 0 {
		res["note"] = "No rules: leave every question to the user. They add rules in Collie (Settings → How agents work, or a project's Settings)."
	}
	return pretty(res), nil
}

type answerReq struct {
	Session string     `json:"session"`
	Entry   int        `json:"entry"`
	Answers []answerIn `json:"answers"`
	Rule    string     `json:"rule"`
	Reason  string     `json:"reason"`
}

// answerIn is Home's answer to one question.
type answerIn struct {
	Question int        `json:"question"`
	Choose   stringList `json:"choose"`
	Text     string     `json:"text"`
}

// askEntry finds a request on the timeline: entry n (from 1), or with n
// 0 the latest one still pending. It returns copies of the items up to it
// and its entry number.
func (r *Runtime) askEntry(n int) ([]*model.Item, int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ensureLoaded()
	if n == 0 {
		for i := len(r.items) - 1; i >= 0; i-- {
			if it := r.items[i]; it.Ask != nil && it.Ask.State == "pending" {
				n = i + 1
				break
			}
		}
		if n == 0 {
			return nil, 0, errors.New("the session isn't waiting on a question")
		}
	}
	if n < 1 || n > len(r.items) || r.items[n-1].Ask == nil {
		return nil, 0, fmt.Errorf("entry #%d isn't a question (see read_session)", n)
	}
	items := make([]*model.Item, n)
	for i := range n {
		items[i] = r.items[i].Clone()
	}
	return items, n, nil
}

func (m *Manager) toolAnswerQuestion(a Actor, conv string, req answerReq) (string, error) {
	if err := m.homeAnswersOn(a.ID); err != nil {
		return "", err
	}
	s, p, err := m.workSession(a, req.Session)
	if err != nil {
		return "", err
	}
	if err := usersOwn(a, s); err != nil {
		return "", err
	}
	if !m.sessionDrivable(s) {
		return "", errOwnerGone
	}
	r, err := m.runtime(s.ID)
	if err != nil {
		return "", err
	}
	items, n, err := r.askEntry(req.Entry)
	if err != nil {
		return "", err
	}
	if err := m.homeCannotAnswer(r, s, p, items, n); err != nil {
		return "", err
	}
	it := items[n-1]
	var rule AnswerRule
	rules := m.rulesFor(a.ID, p.ID)
	for _, x := range rules {
		if x.ID == strings.TrimSpace(req.Rule) {
			rule = x
		}
	}
	if rule.ID == "" {
		if len(rules) == 0 {
			return "", fmt.Errorf("the user has no rule for %s: leave the question to them", p.Name)
		}
		return "", fmt.Errorf("no rule %q covers %s (see list_answer_rules)", req.Rule, p.Name)
	}
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		return "", errors.New("say in reason why the rule covers this question")
	}
	// Whoever sees the session reads it: without Home's own secrets, or
	// the session's.
	home, _ := m.st.Session(conv)
	reason = clip(m.redactorFor(home).text(m.redactorFor(s).text(reason)), maxAnswerReason)
	rep, texts, err := homeReply(it.Ask.Questions, req)
	if err != nil {
		return "", err
	}
	if w := riskyWord(texts...); w != "" {
		return "", riskyRefusal(w)
	}
	rep.Note = fmt.Sprintf("answered for the user by their Home agent, under their rule %q, not by the user themselves", rule.Text)
	d := r.driver()
	if d == nil {
		return "", errors.New("the session's agent is not running anymore, so the question is gone")
	}
	id, ok := r.agentAskID(it.ID)
	if !ok {
		return "", errors.New("that question is no longer pending")
	}
	if err := d.Reply(id, r.inAgentsWords(it.ID, rep)); err != nil {
		return "", err
	}
	r.answeredByHome(it.ID, s.Owner, model.HomeAnswer{Conv: conv, Rule: rule.ID, RuleText: rule.Text, Reason: reason})
	// News for the user, who hears it from Home's reply: no push.
	m.updateSession(s.ID, func(x *model.Session) {
		x.HomeMayAnswer = 0
		markUnreadFor(x, s.Owner)
		// (Not when it waits for another answer, or when its turn has
		// ended already: that is the latest news then.)
		if x.Status == model.StatusRunning {
			x.HomeTells = true
		}
	})
	kind := "option"
	if len(texts) > 0 {
		kind = "text"
	}
	m.record(a, m.sessionEntry(s, audit.Entry{Action: audit.QuestionHome,
		Detail: map[string]any{"rule": rule.ID, "home": conv, "answer": kind}}))
	return fmt.Sprintf("Answered %q in %s (entry #%d) for the user, under the rule %q. Collie marked it as your answer for them and in the session. "+
		"Tell the user in your reply what you answered and under which rule: they can revoke it in the session and answer again.", s.Title, p.Name, n, rule.Text), nil
}

// homeReply checks Home's answers against the questions and makes the
// agent's reply of them, with the texts Home gave (for riskyWord).
func homeReply(qs []model.Question, req answerReq) (agent.Reply, []string, error) {
	if len(qs) == 0 {
		return agent.Reply{}, nil, errors.New("the question has nothing to answer")
	}
	if len(req.Answers) != len(qs) {
		return agent.Reply{}, nil, fmt.Errorf("it asks %d question(s): give one answer for each", len(qs))
	}
	out := agent.Reply{Option: "answer", Answers: map[string][]string{}}
	var texts []string
	for i, a := range req.Answers {
		k := a.Question
		if k == 0 {
			k = i + 1
		}
		if k < 1 || k > len(qs) {
			return agent.Reply{}, nil, fmt.Errorf("there is no question %d", k)
		}
		q := qs[k-1]
		if _, dup := out.Answers[q.ID]; dup {
			return agent.Reply{}, nil, fmt.Errorf("question %d is answered twice", k)
		}
		var v []string
		for _, c := range a.Choose {
			c = strings.TrimSpace(c)
			j := slices.IndexFunc(q.Options, func(o model.QOption) bool { return strings.EqualFold(o.Label, c) })
			if j < 0 {
				return agent.Reply{}, nil, fmt.Errorf("question %d has no option %q (its options: %s)", k, c, optionLabels(q))
			}
			if !slices.Contains(v, q.Options[j].Label) {
				v = append(v, q.Options[j].Label)
			}
		}
		text := strings.TrimSpace(a.Text)
		if text != "" {
			if !q.Other && len(q.Options) > 0 {
				return agent.Reply{}, nil, fmt.Errorf("question %d takes only its options: %s", k, optionLabels(q))
			}
			if utf8.RuneCountInString(text) > maxAnswerText {
				return agent.Reply{}, nil, fmt.Errorf("the answer to question %d is too long", k)
			}
			v = append(v, text)
			texts = append(texts, text)
		}
		switch {
		case len(v) == 0:
			return agent.Reply{}, nil, fmt.Errorf("question %d has no answer", k)
		case len(v) > 1 && !q.Multi:
			return agent.Reply{}, nil, fmt.Errorf("question %d takes one answer", k)
		}
		out.Answers[q.ID] = v
	}
	return out, texts, nil
}

func optionLabels(q model.Question) string {
	if len(q.Options) == 0 {
		return "none, it takes text"
	}
	var l []string
	for _, o := range q.Options {
		l = append(l, fmt.Sprintf("%q", o.Label))
	}
	return strings.Join(l, ", ")
}

// answeredByHome marks a question the owner's Home agent answered: by
// the owner, via Home, under a rule.
func (r *Runtime) answeredByHome(id, owner string, h model.HomeAnswer) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ensureLoaded()
	i, ok := r.idx[id]
	if !ok {
		return
	}
	c := r.items[i].Clone()
	c.By, c.Via, c.HomeAnswer = owner, "home", &h
	r.put(c)
}

// markUnreadFor makes the session unread for uid alone: the others who
// had seen it all keep it read.
func markUnreadFor(s *model.Session, uid string) {
	old := s.UnreadAt
	now := max(model.NowMs(), s.UnreadAt+1)
	var seen map[string]int64
	for u, t := range s.SeenBy {
		if u == uid {
			continue
		}
		if seen == nil {
			seen = map[string]int64{}
		}
		if t >= old {
			t = now
		}
		seen[u] = t
	}
	s.UnreadAt, s.SeenBy = now, seen
}

// ---- holding back the user's notification ----

// homeMayAnswerUntil is, for a session that is starting to wait, until
// when the owner's notification of its question waits for their Home
// agent (unix ms), or 0 when it doesn't: when one of the owner's Home
// conversations watches the session, a rule covers its project, and Home
// may answer the question (see homeCannotAnswer).
func (m *Manager) homeMayAnswerUntil(s model.Session) int64 {
	if s.Owner == "" || !m.homeFollows(s) {
		return 0
	}
	p, ok := m.st.Project(s.ProjectID)
	if !ok || p.Home || len(m.rulesFor(s.Owner, p.ID)) == 0 {
		return 0
	}
	m.mu.Lock()
	r := m.rts[s.ID]
	m.mu.Unlock()
	if r == nil {
		return 0
	}
	items, n, err := r.askEntry(0)
	if err != nil || m.homeCannotAnswer(r, s, p, items, n) != nil {
		return 0
	}
	return model.NowMs() + homeHeadStart.Milliseconds()
}

// holdQuestion tells the owner of a session about its question once the
// time their Home agent had to answer it is up, if it is still waiting
// for it then.
func (m *Manager) holdQuestion(sid string, until int64) {
	time.AfterFunc(time.Until(time.UnixMilli(until)), func() {
		m.runBg(func() {
			still := false
			s, ok := m.updateSession(sid, func(x *model.Session) {
				if x.HomeMayAnswer == until {
					x.HomeMayAnswer = 0
					still = x.Status == model.StatusWaiting
				}
			})
			if ok && still && m.Notify != nil {
				m.notifyStatus(s, "waiting")
			}
		})
	})
}

// noteRules are the rules under which a watched session's question may
// be answered by Home, for the notification telling Home of it, and until
// when the user's notification waits.
func (m *Manager) noteRules(s model.Session) ([]model.NoteRule, int64) {
	p, ok := m.st.Project(s.ProjectID)
	if !ok {
		return nil, 0
	}
	m.mu.Lock()
	r := m.rts[s.ID]
	m.mu.Unlock()
	if r == nil {
		return nil, 0
	}
	items, n, err := r.askEntry(0)
	if err != nil || m.homeCannotAnswer(r, s, p, items, n) != nil {
		return nil, 0
	}
	var out []model.NoteRule
	for _, x := range m.rulesFor(s.Owner, p.ID) {
		out = append(out, model.NoteRule{ID: x.ID, Text: x.Text})
	}
	return out, s.HomeMayAnswer
}

// noteRulesText says, in the notification, that Home may answer a
// question.
func noteRulesText(n model.Note) string {
	if len(n.Rules) == 0 {
		return ""
	}
	var rules []string
	for _, r := range n.Rules {
		rules = append(rules, fmt.Sprintf("%s %q", r.ID, r.Text))
	}
	s := " The user lets you answer questions for them under these rules: " + strings.Join(rules, "; ") +
		". If one clearly covers it, answer it with answer_question and tell the user what you answered; if not, leave it to them."
	if left := time.Until(time.UnixMilli(n.Until)); n.Until > 0 && left > 0 {
		s += fmt.Sprintf(" Collie holds back the user's notification of it for about %d more minute(s).", max(1, int(left.Round(time.Minute).Minutes())))
	}
	return s
}

// ---- taking an answer back ----

// RevokeReq is the owner's own answer to a question their Home agent
// answered: answers by question id, as for Reply. Stop stops the agent's
// turn first.
type RevokeReq struct {
	Answers map[string][]string `json:"answers"`
	Stop    bool                `json:"stop"`
}

// RevokeHomeAnswer takes back the answer the owner's Home agent gave to a
// question, and answers it again with the owner's own. The agent has had
// Home's answer and gone on, so it is told in a message from the owner
// (marked as correcting the question); as any message, it waits for the
// agent's turn to end, and declines an approval the agent waits on.
func (m *Manager) RevokeHomeAnswer(a Actor, sid, askID string, req RevokeReq) error {
	s, err := m.ownSession(a.ID, sid)
	if err != nil {
		return err
	}
	if !m.sessionDrivable(s) {
		return errOwnerGone
	}
	if err := m.hostCheck(a, s); err != nil {
		return err
	}
	r, err := m.runtime(sid)
	if err != nil {
		return err
	}
	r.mu.Lock()
	r.ensureLoaded()
	var it *model.Item
	if i, ok := r.idx[askID]; ok {
		it = r.items[i].Clone()
	}
	r.mu.Unlock()
	switch {
	case it == nil || it.Ask == nil:
		return ErrNotFound
	case it.HomeAnswer == nil:
		return errors.New("Home didn't answer this question")
	case it.HomeAnswer.RevokedAt != 0:
		return errors.New("Home's answer to it was revoked already")
	}
	var lines, parts []string
	for _, q := range it.Ask.Questions {
		var v, told []string
		for _, x := range req.Answers[q.ID] {
			if x = strings.TrimSpace(x); x == "" {
				continue
			}
			v = append(v, x)
			// A name Collie masked says nothing to the agent, which may
			// have been started again since: say which choice it was.
			if j := slices.IndexFunc(q.Options, func(o model.QOption) bool { return strings.TrimSpace(o.Label) == x }); j >= 0 && strings.Contains(x, redacted) {
				x = fmt.Sprintf("%s (option %d of your question)", x, j+1)
			}
			told = append(told, x)
		}
		if len(v) == 0 {
			return errors.New("answer every question")
		}
		ans := strings.Join(v, ", ")
		line := strings.Join(told, ", ")
		if q.Secret {
			ans = "(a secret, not shown)" // (Home never answers those)
			line = ans
		}
		parts = append(parts, ans)
		lines = append(lines, fmt.Sprintf("- %q: %s", q.Question, line))
	}
	text := fmt.Sprintf("Correction: my Home agent answered your question earlier for me, under my rule %q, with: %s. I take that answer back. My own answer:\n%s\n"+
		"If you already acted on the earlier answer, change what depended on it to follow mine.",
		it.HomeAnswer.RuleText, it.Ask.Answer, strings.Join(lines, "\n"))
	if req.Stop {
		if d := r.driver(); d != nil {
			_ = d.Interrupt()
		}
	}
	msg := &model.Item{ID: "u-" + model.NewID(), Kind: model.KindUser, Text: text, Done: true, By: a.ID, Corrects: askID}
	m.postUser(r, sid, msg, agent.Input{ItemID: msg.ID, Text: text}, nil)
	r.mu.Lock()
	if i, ok := r.idx[askID]; ok {
		c := r.items[i].Clone()
		if c.HomeAnswer != nil {
			c.HomeAnswer.RevokedAt, c.HomeAnswer.Answer, c.HomeAnswer.Message = model.NowMs(), strings.Join(parts, " / "), msg.ID
			r.put(c)
		}
	}
	r.mu.Unlock()
	m.record(a, m.sessionEntry(s, audit.Entry{Action: audit.QuestionRevoke, Detail: map[string]any{"rule": it.HomeAnswer.Rule}}))
	return nil
}
