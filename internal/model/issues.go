package model

// Issue statuses, in the order a board shows them. Triage holds what
// agents propose until a person accepts it.
const (
	IssueTriage     = "triage"
	IssueBacklog    = "backlog"
	IssueTodo       = "todo"
	IssueInProgress = "in_progress"
	IssueInReview   = "in_review"
	IssueDone       = "done"
	IssueCanceled   = "canceled"
)

// IssueStatuses lists the statuses in board order.
var IssueStatuses = []string{IssueTriage, IssueBacklog, IssueTodo, IssueInProgress, IssueInReview, IssueDone, IssueCanceled}

// Issue is a piece of work in one project. Its work happens there: a
// session started from it runs in that project, on a branch of its own.
// Work across projects is grouped by an Epic.
type Issue struct {
	ID        string `json:"id"`
	ProjectID string `json:"projectId"`
	// Number counts the project's issues from 1; with the project's key
	// it makes the issue's key (API-41), filled in as the issue is sent.
	Number int    `json:"number"`
	Key    string `json:"key,omitempty"`
	Title  string `json:"title"`
	// Description is Markdown.
	Description string `json:"description,omitempty"`
	Status      string `json:"status"`
	// Priority: 0 none, 1 urgent, 2 high, 3 medium, 4 low.
	Priority int `json:"priority,omitempty"`
	// Assignee is a person, never an agent: agents work for the people
	// who start them.
	Assignee string   `json:"assignee,omitempty"`
	Labels   []string `json:"labels,omitempty"`
	Epic     string   `json:"epic,omitempty"`
	// BlockedBy are the issues that must be done first.
	BlockedBy []string    `json:"blockedBy,omitempty"`
	Checklist []CheckItem `json:"checklist,omitempty"`
	// Sessions started from the issue, oldest first.
	Sessions []string `json:"sessions,omitempty"`
	// ProposedBy is the session whose agent proposed the issue (it starts
	// in Triage).
	ProposedBy string `json:"proposedBy,omitempty"`
	// Suggested is, while the issue waits in Triage, the status its agent
	// suggests accepting it into (backlog, todo, in_progress, in_review;
	// todo if empty).
	Suggested string `json:"suggested,omitempty"`
	// ExternalKey and ExternalURL are the issue it came from in another
	// tracker (one moved in from Linear, say): its key there and its
	// address. A project has at most one issue for an external key.
	ExternalKey string `json:"externalKey,omitempty"`
	ExternalURL string `json:"externalUrl,omitempty"`
	CreatedBy   string `json:"createdBy,omitempty"`
	CreatedAt   int64  `json:"createdAt"`
	UpdatedAt   int64  `json:"updatedAt"`
	DoneAt      int64  `json:"doneAt,omitempty"`
	// Events is what happened to it, oldest first (the latest few hundred).
	Events []IssueEvent `json:"events,omitempty"`
}

// CheckItem is one line of an issue's checklist. By is who ticked it: a
// user's id, or "agent".
type CheckItem struct {
	Text string `json:"text"`
	Done bool   `json:"done,omitempty"`
	By   string `json:"by,omitempty"`
}

// IssueEvent is one thing that happened to an issue.
type IssueEvent struct {
	At int64 `json:"at"`
	// By is the person it was done by or for: an agent acts for its
	// session's owner, Home for its user. Empty for Collie itself.
	By string `json:"by,omitempty"`
	// Via: "agent" (Session's agent), "home", or "collie" (Collie did it:
	// a session started, a merge seen, a blocker done).
	Via     string `json:"via,omitempty"`
	Session string `json:"session,omitempty"`
	// Kind: created, proposed, accepted, status, comment, summary (an
	// agent's note on its progress), assignee, priority, epic, title,
	// description, labels, blocked, check, session (one started from it),
	// unblocked (Text: the key of the issue that was done), external (To:
	// the external key, Text: its address).
	//
	// A status event's Text says why, when Collie knows: "merged" (Via
	// collie: its sessions' branches were merged), "commit" (Via collie: a
	// commit on the default branch says it closes the issue, see Commit),
	// "home" (a person, By, confirmed their Home agent's proposal to mark
	// it done; Session is that Home conversation).
	Kind string `json:"kind"`
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
	Text string `json:"text,omitempty"`
	// Commit is the commit that closed it (Text "commit").
	Commit *IssueCommit `json:"commit,omitempty"`
}

// IssueCommit is a commit on a project's default branch that says it
// closes an issue (Closes API-41), as git reported it.
type IssueCommit struct {
	Hash    string `json:"hash"`
	Author  string `json:"author,omitempty"`
	Subject string `json:"subject,omitempty"`
}

// DoneAsk is a Home agent's request to mark issues Done (session
// done_asks.go). Collie shows it to the user as a card in that Home
// conversation (an item of KindDoneAsk), and changes nothing until they
// confirm it there: Home can't.
type DoneAsk struct {
	// Issues are those Home asked about, as they were then.
	Issues []DoneAskIssue `json:"issues"`
	// Reason is why Home asks, in its words.
	Reason string `json:"reason,omitempty"`
	// State: pending, confirmed or declined.
	State string `json:"state"`
	// Done (confirmed) are the issues Collie marked Done, by id; Skipped
	// those it didn't, as they were done, canceled or out of reach by
	// then. The others the user unticked.
	Done    []string `json:"done,omitempty"`
	Skipped []string `json:"skipped,omitempty"`
	// At is when the user answered.
	At int64 `json:"at,omitempty"`
}

// DoneAskIssue is one issue of a DoneAsk.
type DoneAskIssue struct {
	ID      string `json:"id"`
	Key     string `json:"key"`
	Title   string `json:"title"`
	Project string `json:"project,omitempty"` // its name
	Status  string `json:"status"`
}

// DoneAsk states.
const (
	DoneAskPending   = "pending"
	DoneAskConfirmed = "confirmed"
	DoneAskDeclined  = "declined"
)

// Epic groups issues, in one project or across several, with what their
// work shares: a contract (an API's shape, say) every issue's agent
// receives, and notes handed from one issue's work to the next. Like a
// project, it belongs to a user or to a group, and holds issues of that
// owner's projects only.
type Epic struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	OwnerUser   string `json:"ownerUser,omitempty"`
	OwnerGroup  string `json:"ownerGroup,omitempty"`
	// Projects are linked to it by hand (ids), projects of its owner, even
	// before they have issues in it. The epic's projects are these and
	// those of its issues.
	Projects []string `json:"projects,omitempty"`
	// Paddock is the paddock it is in ("" the default one): all of its
	// projects are, and only that paddock's Home agents see it.
	Paddock string `json:"paddock,omitempty"`
	Lead    string `json:"lead,omitempty"`
	// Target is a date, YYYY-MM-DD.
	Target string `json:"target,omitempty"`
	// Contract is Markdown; Version counts its changes from 1.
	Contract   string `json:"contract,omitempty"`
	Version    int    `json:"version,omitempty"`
	ContractAt int64  `json:"contractAt,omitempty"`
	ContractBy string `json:"contractBy,omitempty"`
	// Notes are handed from one issue's work to the next, oldest first.
	Notes     []EpicNote `json:"notes,omitempty"`
	Closed    bool       `json:"closed,omitempty"`
	CreatedBy string     `json:"createdBy,omitempty"`
	CreatedAt int64      `json:"createdAt"`
	UpdatedAt int64      `json:"updatedAt"`
}

// EpicNote is one note on an epic. Via and Session as in IssueEvent.
type EpicNote struct {
	ID      string `json:"id"`
	At      int64  `json:"at"`
	By      string `json:"by,omitempty"`
	Via     string `json:"via,omitempty"`
	Session string `json:"session,omitempty"`
	Issue   string `json:"issue,omitempty"`
	Text    string `json:"text"`
}
