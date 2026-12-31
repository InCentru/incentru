// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package client is the InCentru Client: an optional local dashboard, served on 127.0.0.1 only,
// to set up a node's connections and masking, the MCP configuration for AI tools, and joining an
// organisation. It is not a control plane. It shows real data only to the person at this machine,
// and only what AI tools worked on as placeholders: their sessions, with the values filled in.
// It runs for one user, started by `incentru`, `incentru client` or that user's service manager;
// `incentru up` never starts it.
package client

import (
	"context"
	"fmt"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/doing"
	"github.com/InCentru/incentru/internal/i18n"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/advice"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/chain"
	"github.com/InCentru/incentru/internal/health"
	"github.com/InCentru/incentru/internal/integrations"
	"github.com/InCentru/incentru/internal/locktrial"
	"github.com/InCentru/incentru/internal/sessions"
	"github.com/InCentru/incentru/internal/suggest"
)

// Ops are what the Client can do on the node. Every call reads the node's state afresh.
type Ops interface {
	Doing(ctx context.Context, after string) (doing.View, error)
	StopDoing(ctx context.Context, id string) error

	IndexOps
	CompareOps
	PeopleAccessOps
	ReviewOps
	CheckUpOps
	BesideOps
	UpdateOps
	TaskOps
	ListOps
	TableOps
	ClientOps
	OwnTaskOps
	OfferOps
	OwnActionOps
	OwnDraftOps
	RoutineOps
	TaskListOps
	ReachOps
	EmailOps
	JobOps
	UsageOps
	CopyOps
	FileOps
	ScriptOps
	ClipOps
	Overview(ctx context.Context) (Overview, error)
	Connectors(ctx context.Context) ([]ConnectorInfo, error)
	Connections(ctx context.Context) ([]ConnectionView, error)
	SaveConnection(ctx context.Context, edit ConnectionEdit) (ConnectionView, error)
	RemoveConnection(ctx context.Context, name string) error
	TestConnection(ctx context.Context, name string) (TestResult, error)
	// Connection is one connection in full: its fields, its actions and its last test.
	Connection(ctx context.Context, name string) (ConnectionDetail, error)
	// TestDraft tests a connection that is not saved, and saves nothing.
	TestDraft(ctx context.Context, edit ConnectionEdit) (TestResult, error)
	// SignInSetup is the sign-in of the connector start names, with its placeholders filled
	// from the settings in start and, when editing, the connection's own.
	SignInSetup(ctx context.Context, start SignInStart) (SignInSetup, error)
	// Recognise reads the site at an address the person typed and says which systems are there.
	Recognise(ctx context.Context, address string) (Recognised, error)
	// MaskingPreview masks the edit's record, or ExampleRecord when it gives none, with the
	// edit's settings, and saves nothing.
	MaskingPreview(ctx context.Context, edit MaskingEdit) (Preview, error)
	// Sample reads a few whole records from connection name for the privacy preview: people when
	// the system lists them. Nothing is kept.
	Sample(ctx context.Context, name string) (SampleView, error)
	// Activity is what AI tools asked of this machine: today's counts, and each request of the
	// last days (today only when days is 0 or 1), newest first.
	Activity(ctx context.Context, days int) (ActivityView, error)
	StartNewLog(ctx context.Context, name string) (string, error)
	Masking(ctx context.Context) (MaskingView, error)
	SetMasking(ctx context.Context, edit MaskingEdit) (MaskingView, error)
	// MaskingEachSystem moves the settings that apply to every system onto each connection, as
	// the same choice for each, and removes them: no field is sent more openly afterwards.
	MaskingEachSystem(ctx context.Context) (MaskingView, error)
	// Workflows is how `incentru mcp` reaches the organisation's workflows; never the token.
	Workflows(ctx context.Context) (WorkflowsView, error)
	// SetWorkflows checks the token with the control plane and stores it sealed. The caller
	// wipes nothing: the token arrives as a string.
	SetWorkflows(ctx context.Context, edit WorkflowsEdit) (WorkflowsView, error)
	RemoveWorkflows(ctx context.Context) error
	// LocalModel is the model on this machine that summarises free text; never its API key.
	LocalModel(ctx context.Context) (LocalModelView, error)
	// SetLocalModel tries the model on an invented sample and stores it, or forgets it.
	SetLocalModel(ctx context.Context, edit LocalModelEdit) (LocalModelView, error)
	// LocalModelSetup is what setting up a model on this machine would use: the apps found, the
	// models offered and the setup running or last run.
	LocalModelSetup(ctx context.Context) (LocalModelSetupView, error)
	// StartLocalModelSetup downloads a model with an app, tries it and turns summaries on, in the
	// background.
	StartLocalModelSetup(ctx context.Context, edit LocalModelSetupEdit) (LocalModelSetupView, error)
	// CancelLocalModelSetup stops the setup that is running.
	CancelLocalModelSetup(ctx context.Context) (LocalModelSetupView, error)
	MCPConfig(ctx context.Context) (MCPConfig, error)
	Join(ctx context.Context, setupKey, name string, tellSystems bool) (JoinResult, error)
	// Recover hands the recovery kit to the running node, which restores the org key from it,
	// and returns the key id. The kit is never stored; the caller wipes it.
	Recover(ctx context.Context, kit []byte) (string, error)
	// ChooseImports records the owner's choice, per connection, to bring it into the node's
	// organisation; `up` sends the chosen ones.
	ChooseImports(ctx context.Context, choices []ImportChoice) ([]ConnectionView, error)
	// Sessions lists the AI sessions kept for reading with the real values, and the keep time.
	Sessions(ctx context.Context) (SessionsView, error)
	// Session is one AI session's calls with the real values filled in. Each call is recorded
	// in the activity log as a reveal, with the number of values shown.
	Session(ctx context.Context, id string) (SessionDetail, error)
	// SessionFields is what one AI session got of each field of each system, with the choice in
	// force for it and corrections worth a look.
	SessionFields(ctx context.Context, id string) (SessionFields, error)
	Suggestions(ctx context.Context, connection string) ([]suggest.Entry, error)
	AnswerSuggestion(ctx context.Context, answer SuggestionAnswer) error
	// CorrectField sets what the AI gets of one field, on one system or on every system, as an
	// exception in the masking settings.
	CorrectField(ctx context.Context, c FieldCorrection) (MaskingView, error)
	// RevealText fills a text from the AI tool in with a session's values, and records that in
	// the activity log.
	RevealText(ctx context.Context, id, text string) (RevealedText, error)
	// ClearSessions deletes one kept session, or all of them when id is "". Of a session whose record
	// the organisation collects and doesn't have yet, only the values go.
	ClearSessions(ctx context.Context, id string) (ClearedSessions, error)
	// Oversight is what the organisation collects of the AI sessions of this computer's person, and
	// OversightShown keeps that the app showed them the terms with this digest.
	Oversight(ctx context.Context) (OversightView, error)
	OversightShown(ctx context.Context, terms string) error
	// SetReveal sets how many hours AI sessions are kept; 0 keeps none and deletes what is kept.
	SetReveal(ctx context.Context, keepHours int) (SessionsView, error)
	// SessionChat is one AI session as the chat it was, read from the AI tool's own chat files
	// on this machine when the person allowed that for the tool. Each time is recorded in the
	// activity log.
	SessionChat(ctx context.Context, id string) (SessionChat, error)
	// SetChats sets whether the Client may read the chat files of the AI tool called source.
	SetChats(ctx context.Context, source string, on bool) (SessionsView, error)

	// Approvals lists the changes AI tools asked for that wait for the user's approval, and those
	// decided in the last day, without their values.
	Approvals(ctx context.Context) (ApprovalsView, error)
	// ApprovalsNamed is Approvals with the real values each change names, unless the
	// owner keeps no values. Showing them is recorded in the activity log as a reveal.
	ApprovalsNamed(ctx context.Context) (ApprovalsView, error)
	// Approval is one change with the real values filled in. Opening it is recorded in the
	// activity log as a reveal, with the number of values shown.
	Approval(ctx context.Context, id string) (ApprovalDetail, error)
	// DecideApproval approves or rejects a pending change, and records that in the activity log.
	// A rejection keeps reason, which the AI tool reads.
	DecideApproval(ctx context.Context, id string, approve bool, reason string) (ApprovalDetail, error)
	// TellApproval answers a pending change with words for the AI tool instead of a yes: the change
	// does not run, and the AI tool may ask again for one that follows them.
	TellApproval(ctx context.Context, id, words string) (ApprovalDetail, error)

	// Demo is the sample systems: whether they run, where, and the last requests they received.
	Demo(ctx context.Context) (DemoView, error)
	// StartDemo starts the sample systems and points the demo connections at them; they run
	// while the Client runs, and again each time it starts, until StopDemo.
	StartDemo(ctx context.Context) (DemoView, error)
	// StopDemo stops the sample systems; the demo connections stay.
	StopDemo(ctx context.Context) (DemoView, error)
	// RemoveDemo stops the sample systems and removes the demo connections.
	RemoveDemo(ctx context.Context) (DemoView, error)

	// SetUpTool adds incentru to an AI tool, for every project or for one, and the guide to the
	// tool's rules file when asked; or only the guide.
	SetUpTool(ctx context.Context, setup ToolSetup) (ToolSetupResult, error)

	// OpenAPISummary summarises an OpenAPI or Swagger document (JSON or YAML) as a connection's
	// description, with the fields it describes, and saves nothing.
	OpenAPISummary(ctx context.Context, document []byte) (string, []FieldClass, error)

	// Machine is this machine's incentru: its version, how it runs, its updates and settings.
	Machine(ctx context.Context) (MachineView, error)
	// Recommendations are the next steps to set up on this machine, dismissed ones marked.
	Recommendations(ctx context.Context) (RecommendationsView, error)
	// DismissRecommendation dismisses recommendation id, or shows it again.
	DismissRecommendation(ctx context.Context, id string, dismissed bool) (RecommendationsView, error)
	// SetFirstRun closes the Client's first-run setup, or opens it again.
	SetFirstRun(ctx context.Context, closed bool) (Overview, error)
	// Health says how incentru is doing. It reruns the checks that need the network (each
	// system, the update, the clock) when force is set or they are old, within a few seconds.
	Health(ctx context.Context, local HealthLocal, force bool) (health.View, error)
	// FixHealth carries out a Health fix action on subject and returns Health afterwards.
	FixHealth(ctx context.Context, local HealthLocal, action, subject string) (health.View, error)
	// Diagnostics is a plain text file for a bug report, with no secrets or personal data.
	Diagnostics(ctx context.Context, local HealthLocal) ([]byte, error)
	// SetUpdateCheck turns the automatic check for a new version, and of the clock, on or off.
	SetUpdateCheck(ctx context.Context, on bool) (MachineView, error)
	// CheckUpdate fetches the latest release's signed manifest and compares it with this build.
	// It runs only when asked.
	CheckUpdate(ctx context.Context) (UpdateCheck, error)
	// ApplyUpdate installs the latest release in the state directory, where the Client and AI
	// tools run it from their next start, and restarts the Client into it.
	ApplyUpdate(ctx context.Context) (UpdateResult, error)
	// SetHistory sets how much run history is kept; a nil field stays as it is.
	SetHistory(ctx context.Context, keepDays *int, maxMB *int64) (MachineView, error)
	// SetBackground runs the Client in the background for this user, at every sign-in, or stops
	// doing so. Closing says this Client stops once it has answered.
	SetBackground(ctx context.Context, on bool) (BackgroundResult, error)

	// Preflight checks that this machine can reach a control plane: the one a setup key names,
	// or the address given. It saves nothing.
	Preflight(ctx context.Context, setupKey, address string) (PreflightReport, error)
	// Trust pins the running node to the administrators' keys by their fingerprint, and returns
	// the code to compare with the console's.
	Trust(ctx context.Context, fingerprint string) (string, error)
	// Node is whether `incentru up` runs in the background for this user, to keep the node
	// connected, and why it cannot be switched here when it cannot.
	Node(ctx context.Context) (NodeView, error)
	// SetNode runs `incentru up` in the background for this user, at every sign-in, or stops it.
	SetNode(ctx context.Context, on bool) (NodeView, error)
	// SetNodeSystems chooses whether to tell this organisation about local systems.
	SetNodeSystems(ctx context.Context, on bool) (NodeView, error)
	// Leave takes this machine out of its organisation: it stops the user's node and deletes
	// what joining wrote, keeping the local connections and settings. confirm is the node's name.
	Leave(ctx context.Context, confirm string) (Overview, error)

	// Locks are the locks in force and where each comes from.
	Locks(ctx context.Context) (LocksView, error)
	// SetLocks replaces the locks the user added for themselves. They only add to the others.
	SetLocks(ctx context.Context, mine UserLocks) (LocksView, error)
	// TryLocks replays past AI calls against the user's locks or the flows given, and says which
	// calls they would have refused or let through. It changes nothing.
	TryLocks(ctx context.Context, try TryRequest) (TrialView, error)
	// LockTrial is the running trial: what the locks being tried would have refused since it
	// started. Running is false when there is none.
	LockTrial(ctx context.Context) (TrialView, error)
	// StartLockTrial keeps trying mine from now on, in place of any trial before. Nothing is
	// refused because of it.
	StartLockTrial(ctx context.Context, mine UserLocks) (TrialView, error)
	// EndLockTrial stops the running trial; with turnOn, its locks are added to the user's own.
	EndLockTrial(ctx context.Context, turnOn bool) (LocksView, error)
	// SetClientHost saves the other address the Client listens on, for its next start.
	SetClientHost(ctx context.Context, host string) error
	// Language is the language chosen in Settings, or "" to follow the computer.
	Language(ctx context.Context) string
	// SetLanguage saves the language the Client speaks; "" follows the computer.
	SetLanguage(ctx context.Context, lang string) error
	// Integrations lists the marketplace's integrations and what is installed. Refresh fetches
	// the marketplace index; without it, the index kept on this machine is used when there is
	// one.
	Integrations(ctx context.Context, refresh bool) (IntegrationsView, error)
	// InstallIntegration installs a release of an integration from the marketplace, the latest
	// when version is empty, after verifying its signature and files.
	InstallIntegration(ctx context.Context, key, version string) (IntegrationResult, error)
	// RemoveIntegration removes an installed integration.
	RemoveIntegration(ctx context.Context, key string) (IntegrationResult, error)
	// IntegrationLogo returns the SVG logo the marketplace index kept on this machine lists for
	// an integration, without the network.
	IntegrationLogo(ctx context.Context, key string) ([]byte, error)

	// Data is what incentru keeps on this computer, part by part, and for how long.
	Data(ctx context.Context) (DataView, error)
	// ExportSetup is this computer's setup encrypted with passphrase, to bring to another
	// computer: the connections with their secrets, the person's settings and own locks.
	ExportSetup(ctx context.Context, passphrase string) (SetupFile, error)
	// ImportSetup opens a setup file with passphrase and brings it in; with preview it changes
	// nothing and says what it would do. Its routines come in off, or with routinesOn as they were.
	ImportSetup(ctx context.Context, file, passphrase string, preview, routinesOn bool) (ImportResult, error)
	// DeleteEverything removes what incentru keeps on this computer, the activity record
	// included; confirm must be set. It is refused while the computer is in an organisation.
	DeleteEverything(ctx context.Context, confirm bool) (Overview, error)
	// ActivityCopy is the activity record as it is kept, for the person to save.
	ActivityCopy(ctx context.Context) ([]byte, error)
}

// DataView is what incentru keeps on this computer. Sizes are in bytes.
type DataView struct {
	// StateDir is the folder it is kept in.
	StateDir string `json:"state_dir"`
	Total    int64  `json:"total"`
	// Systems are the connections, with their secrets, and the settings.
	Systems DataPart `json:"systems"`
	// Sessions are the AI sessions kept to read with the real values.
	Sessions DataSessions `json:"sessions"`
	// Approvals are the changes waiting for approval and those decided in the last day.
	Approvals DataApprovals `json:"approvals"`
	// Activity is the record of what AI tools asked; Refusals the record of what locks refused.
	Activity DataActivity `json:"activity"`
	Refusals DataPart     `json:"refusals"`
	// History is the organisation's run history; Shown is false when there is none to speak of.
	History DataHistory `json:"history"`
	// Downloads are releases and the marketplace's list, kept to save downloading them again.
	Downloads DataPart `json:"downloads"`
	Other     DataPart `json:"other"`
	// Enrolled says the computer is in an InCentru Cloud organisation, which keeps the
	// activity record from being deleted; SystemService that the administrator's service holds
	// the data.
	Enrolled      bool `json:"enrolled"`
	SystemService bool `json:"system_service"`
}

// DataPart is one part of what is kept.
type DataPart struct {
	Size  int64 `json:"size"`
	Count int   `json:"count"`
}

// DataSessions is how much of the AI sessions is kept, and for how many hours.
type DataSessions struct {
	DataPart
	KeepHours    int `json:"keep_hours"`
	MaxKeepHours int `json:"max_keep_hours"`
}

// DataApprovals is the changes kept for approval, and how long one waits.
type DataApprovals struct {
	DataPart
	Pending       int `json:"pending"`
	ExpiryMinutes int `json:"expiry_minutes"`
}

// DataActivity is the activity record: its entries, the oldest one's time, and the most it keeps.
type DataActivity struct {
	DataPart
	Since   *time.Time `json:"since,omitempty"`
	MaxSize int64      `json:"max_size"`
}

// DataHistory is the run history and its limits.
type DataHistory struct {
	DataPart
	Shown    bool  `json:"shown"`
	KeepDays int   `json:"keep_days"`
	MaxMB    int64 `json:"max_mb"`
}

// SetupFile is a setup file to save: its name and its text.
type SetupFile struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// ImportedRoutine is a routine a setup file brought in.
type ImportedRoutine struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// WasOn says it was on where the file was made, On that it is on here.
	WasOn bool `json:"was_on"`
	On    bool `json:"on"`
}

// ImportResult is what bringing a setup file in did, or would do.
type ImportResult struct {
	// Created is when the file was made.
	Created time.Time `json:"created"`
	// SystemsAdded are the connections brought in; SystemsKept those already here by ID or
	// name, left as they are.
	SystemsAdded []string `json:"systems_added"`
	SystemsKept  []string `json:"systems_kept"`
	// Settings says the file's settings were taken (only on a computer with no connections),
	// SafetyRules that its own locks were.
	Settings    bool `json:"settings"`
	SafetyRules bool `json:"safety_rules"`
	// IntegrationsAdded were installed from the marketplace; IntegrationsMissing could not be
	// and are added again from the marketplace by hand.
	IntegrationsAdded   []string `json:"integrations_added"`
	IntegrationsMissing []string `json:"integrations_missing"`
	// ActionsAdded are the titles of the actions added to integrations that were brought in;
	// ActionsKept those already here, left as they are; ActionsLeft those that can't be used here.
	ActionsAdded []string `json:"actions_added"`
	ActionsKept  []string `json:"actions_kept"`
	ActionsLeft  []string `json:"actions_left"`
	// TasksAdded are the names of the tasks the person made that were brought in; TasksKept
	// those already here, left as they are.
	TasksAdded []string `json:"tasks_added"`
	TasksKept  []string `json:"tasks_kept"`
	// RoutinesAdded are the routines brought in; RoutinesKept the names of those already here,
	// left as they are.
	RoutinesAdded []ImportedRoutine `json:"routines_added"`
	RoutinesKept  []string          `json:"routines_kept"`
}

// IntegrationsView is the marketplace as this machine sees it.
type IntegrationsView struct {
	// Serial and Generated identify the marketplace index shown; Cached is set when it is the
	// copy kept on this machine, and Problem says why the marketplace's own was not used.
	Serial    int    `json:"serial,omitempty"`
	Generated string `json:"generated,omitempty"`
	Cached    bool   `json:"cached,omitempty"`
	Problem   string `json:"problem,omitempty"`
	// Entries are the marketplace's integrations, and those installed that it does not list.
	Entries []IntegrationEntry `json:"entries"`
}

// IntegrationEntry is one integration.
type IntegrationEntry struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Category    string `json:"category,omitempty"`
	Description string `json:"description,omitempty"`
	Publisher   string `json:"publisher,omitempty"`
	// Logo is where the Client serves the integration's logo from the marketplace index, when
	// the index lists one.
	Logo string `json:"logo,omitempty"`
	// Page is the integration's page on the marketplace site.
	Page string `json:"page,omitempty"`
	// Latest is the release an install or update would take, when there is one, and LatestNote
	// says when a newer release needs a newer incentru or none can be installed.
	Latest     string `json:"latest,omitempty"`
	LatestNote string `json:"latest_note,omitempty"`
	// NeedsNewer is set when no release can be installed because this incentru is too old.
	NeedsNewer bool `json:"needs_newer,omitempty"`
	// Installed is the version installed on this machine, and Source where it came from:
	// marketplace or dev. Problem says why an installed one is left out.
	Installed string `json:"installed,omitempty"`
	Source    string `json:"source,omitempty"`
	Problem   string `json:"problem,omitempty"`
	// Bundled is the version of the copy that ships with incentru, if any.
	Bundled string `json:"bundled,omitempty"`
	// Current is the version used now: the installed one or the bundled one. Why says in a sentence
	// why it is that one, when there are two or it was chosen by its number, which sets Chosen.
	Current string `json:"current,omitempty"`
	Why     string `json:"why,omitempty"`
	Chosen  bool   `json:"chosen,omitempty"`
	// Update is the release on offer to replace what is used now.
	Update string `json:"update,omitempty"`
	// Withdrawn is why the release used now was withdrawn.
	Withdrawn string               `json:"withdrawn,omitempty"`
	Releases  []IntegrationRelease `json:"releases,omitempty"`
	// System and Tested are the system versions the latest release was tested against.
	System string   `json:"system,omitempty"`
	Tested []string `json:"tested,omitempty"`
}

// IntegrationRelease is one release of an integration.
type IntegrationRelease struct {
	Version   string `json:"version"`
	Released  string `json:"released,omitempty"`
	Withdrawn string `json:"withdrawn,omitempty"`
}

// IntegrationResult says what an install or removal did.
type IntegrationResult struct {
	integrations.Result
	// Message says it in a sentence, with what to restart.
	Message string `json:"message"`
}

// PreflightReport is whether this machine can reach a control plane, line by line.
type PreflightReport struct {
	OK     bool   `json:"ok"`
	Target string `json:"target"`
	Text   string `json:"text"`
}

// NodeView is the node that runs in the background for this user. Problem says why it cannot be
// switched from the Client, and Command what to run instead.
type NodeView struct {
	SystemsTold bool   `json:"systems_told"`
	On          bool   `json:"on"`
	Running     bool   `json:"running"`
	Status      string `json:"status"`
	Problem     string `json:"problem,omitempty"`
	Command     string `json:"command,omitempty"`
}

// LocksView is every lock: what is in force and who set it. Mine are the user's own locks.
type LocksView struct {
	Locks       []LockView `json:"locks"`
	Mine        UserLocks  `json:"mine"`
	MachineFile string     `json:"machine_file"`
	UserFile    string     `json:"user_file"`
	// Connectors are the connector keys this build has, for the connectors lock.
	Connectors []string `json:"connectors"`
}

// LockView is one lock. Value is what is in force, or "" when it is off. Sources say who set
// it; Fixed explains a source the user cannot change. Editable says the user may add it.
type LockView struct {
	Name     string   `json:"name"`
	Title    string   `json:"title"`
	Effect   string   `json:"effect"`
	Value    string   `json:"value"`
	Sources  []string `json:"sources"`
	Fixed    string   `json:"fixed,omitempty"`
	Editable bool     `json:"editable"`
}

// UserLocks are the locks a user may add for themselves. A nil list is no lock; an empty
// connectors list runs no connector.
type UserLocks struct {
	ReadOnly         bool      `json:"read_only"`
	NoSecretExposure bool      `json:"no_secret_exposure"`
	ApproveUpdates   bool      `json:"approve_updates"`
	ApproveChanges   bool      `json:"approve_changes"`
	PublicEgressOnly bool      `json:"public_egress_only"`
	OrgKey           string    `json:"org_key"`
	Connectors       *[]string `json:"connectors"`
	EgressAllow      *[]string `json:"egress_allow"`
	RunData          string    `json:"run_data"`
}

// TryRequest is what to try against past AI calls: the user's locks as they would save them, or
// every flow between connections as Privacy would save them. Days is how far back to look.
type TryRequest struct {
	Locks *UserLocks `json:"locks,omitempty"`
	Flows *[]Flow    `json:"flows,omitempty"`
	Days  int        `json:"days,omitempty"`
}

// TrialView is what a trial found among past AI calls.
type TrialView struct {
	// Running is set for the trial that keeps going from Since on, trying Trying.
	Running bool       `json:"running"`
	Since   time.Time  `json:"since,omitzero"`
	Trying  *UserLocks `json:"trying,omitempty"`
	// Titles names each lock a result refers to.
	Titles map[string]string `json:"titles"`
	locktrial.Result
}

// MachineView is this machine's incentru at a glance.
type MachineView struct {
	Version   string `json:"version"`
	Platform  string `json:"platform"`
	StateDir  string `json:"state_dir"`
	Enrolled  bool   `json:"enrolled"`
	AgentName string `json:"agent_name,omitempty"`
	AgentID   string `json:"agent_id,omitempty"`
	OrgID     string `json:"org_id,omitempty"`
	// ControlPlane, CertificateUntil and Admins are set when the node is enrolled.
	ControlPlane     string     `json:"control_plane,omitempty"`
	CertificateUntil *time.Time `json:"certificate_until,omitempty"`
	Admins           string     `json:"admins,omitempty"`
	// Node says in plain words whether `incentru up` runs here and when it was last heard from.
	Node        string `json:"node"`
	NodeRunning bool   `json:"node_running"`
	Update      string `json:"update"`
	// UpdateCheck says incentru looks for a new version, and checks the clock, by itself.
	UpdateCheck bool `json:"update_check"`
	// Background says the Client runs in the background at sign-in; BackgroundProblem says why
	// that cannot be switched here, or is "".
	Background        bool   `json:"background"`
	BackgroundProblem string `json:"background_problem,omitempty"`
	// Desktop says the incentru app runs this Client: Background then says the app starts when
	// the owner signs in.
	Desktop bool `json:"desktop,omitempty"`
	// SystemService says the system service for `incentru up` is installed; it needs an
	// administrator to change, with ServiceCommand.
	SystemService       bool   `json:"system_service"`
	SystemServiceActive bool   `json:"system_service_active"`
	ServiceCommand      string `json:"service_command"`
	HistoryKeepDays     int    `json:"history_keep_days"`
	HistoryMaxMB        int64  `json:"history_max_mb"`
	RevealKeepHours     int    `json:"reveal_keep_hours"`
	// ClientHost is the other address the Client listens on, saved for its next start too.
	ClientHost string `json:"client_host"`
	// Notify says the Client tells the owner with a desktop notification when a change waits for
	// approval; NotifyAvailable says whether this computer can show one.
	Notify          bool `json:"notify"`
	NotifyAvailable bool `json:"notify_available"`
}

// UpdateCheck is the latest release, and how to install it here.
type UpdateCheck struct {
	Current string `json:"current"`
	Latest  string `json:"latest"`
	Newer   bool   `json:"newer"`
	How     string `json:"how"`
	Command string `json:"command,omitempty"`
	// CanApply is set when the Client can install the release itself (ApplyUpdate).
	CanApply bool `json:"can_apply"`
	// WindowOnly is set when the Client is the latest release and only the app's window is older.
	WindowOnly bool `json:"window_only,omitempty"`
}

// Waiting says that a newer release is there to tell the owner of unasked. A window that only its
// package, or a new download, can update is told of when the owner looks for updates.
func (c UpdateCheck) Waiting() bool { return c.Newer && (c.CanApply || !c.WindowOnly) }

// UpdateResult is a release installed for the Client and AI tools.
type UpdateResult struct {
	// Version is the release that runs from the next start; the running one when none was newer.
	Version string `json:"version"`
	// Restarting is set when the Client restarts into the release.
	Restarting bool   `json:"restarting"`
	Note       string `json:"note,omitempty"`
}

// BackgroundResult is the background Client switched on or off.
type BackgroundResult struct {
	Background bool   `json:"background"`
	Closing    bool   `json:"closing"`
	Message    string `json:"message"`
}

// ToolSetup is what to set up for one AI tool. Project is an absolute path to a project's
// directory, or "" for every project. Rules adds the guide to the tool's rules file too;
// RulesOnly adds only the guide.
type ToolSetup struct {
	ID        string `json:"id"`
	Project   string `json:"project,omitempty"`
	Rules     bool   `json:"rules"`
	RulesOnly bool   `json:"rules_only"`
}

// ToolSetupResult is what setting up an AI tool did: the files written, the command run, and
// what to tell the user.
type ToolSetupResult struct {
	Files    []string `json:"files"`
	Ran      string   `json:"ran,omitempty"`
	Messages []string `json:"messages"`
}

// DemoView is the sample systems of the demo. Lines are the requests they received, oldest
// first: what each system really receives, which the model never sees.
type DemoView struct {
	Running          bool   `json:"running"`
	DirectoryAddress string `json:"directory_address,omitempty"`
	APIAddress       string `json:"api_address,omitempty"`
	SiteAddress      string `json:"site_address,omitempty"`
	DirectoryName    string `json:"directory_name"`
	APIName          string `json:"api_name"`
	Connections      bool   `json:"connections"`
	Problem          string `json:"problem,omitempty"`
	// Notice says, in plain words, what the running demo left out, if anything.
	Notice string     `json:"notice,omitempty"`
	Lines  []DemoLine `json:"lines"`
}

// DemoLine is one request a sample system received.
type DemoLine struct {
	Time time.Time `json:"time"`
	Text string    `json:"text"`
}

// ApprovalsView is the approvals screen. On is set when every change waits for the user's
// approval (the approve_changes lock).
type ApprovalsView struct {
	On      bool              `json:"on"`
	Changes []ApprovalSummary `json:"changes"`
}

// ApprovalSummary is one change an AI tool asked for. State is pending, approved, rejected or
// used; Expires is when a pending change can no longer be decided, or an approved one used.
type ApprovalSummary struct {
	ID         string `json:"id"`
	AITool     string `json:"ai_tool"`
	Tool       string `json:"tool"`
	Connection string `json:"connection,omitempty"`
	Action     string `json:"action,omitempty"`
	// Title is the title of the change's action or task, which names nobody.
	Title     string    `json:"title,omitempty"`
	Requested time.Time `json:"requested"`
	// AIToolName is AITool as people know it.
	AIToolName string `json:"ai_tool_name,omitempty"`
	// Routine is the name of the routine that asks, when a routine does.
	Routine string    `json:"routine,omitempty"`
	Expires time.Time `json:"expires"`
	Decided time.Time `json:"decided,omitzero"`
	State   string    `json:"state"`
	// DecidedBy is the name of the app paired with the server that decided the change, or ""
	// when it was decided on the server.
	DecidedBy string `json:"decided_by,omitempty"`
	// Names are up to three of the real values the change names, in the order it names them,
	// for a change listed by ApprovalsNamed or shown in detail.
	Names []string `json:"names,omitempty"`
	// Summary says what the change does in one sentence, and First is its first field now and
	// after ("Account: locked → unlocked"), both with the real values for a change listed by
	// ApprovalsNamed, and with placeholders otherwise.
	Summary string `json:"summary,omitempty"`
	First   string `json:"first,omitempty"`
	// Undo is "yes", "no" or "" (unknown).
	Undo string `json:"undo,omitempty"`
	// Why is the sentence the AI tool gave for asking, with the real values for a change listed
	// by ApprovalsNamed or shown in detail, and with placeholders otherwise.
	Why string `json:"why,omitempty"`
	// Stopped says the task stopped because it would change more than its rules allow, and how much. It
	// names nobody.
	Stopped string `json:"stopped,omitempty"`
	// For is the name of the person whose change it is, under the rules about who may do what.
	For string `json:"for,omitempty"`
	// NeedsOK names the people and groups whose OK is still missing, and OKBy who gave theirs.
	NeedsOK []string `json:"needs_ok,omitempty"`
	OKBy    []string `json:"ok_by,omitempty"`
	// NotYours is set when a yes of the person who asks for the list would not count. MayRefuse is
	// set next to it when they can still say no, because the change is theirs.
	NotYours  bool `json:"not_yours,omitempty"`
	MayRefuse bool `json:"may_refuse,omitempty"`
	// Own says the change adds or runs an action the user added, which incentru has not checked.
	Own bool `json:"own,omitempty"`
	// Simple is set when First and Summary show everything the change does.
	Simple bool `json:"simple,omitempty"`
	// Kind is the same for changes of the same kind from the same asker, which can be answered
	// together. It is empty for a task that stopped.
	Kind string `json:"kind,omitempty"`
	// Tell is set when the person answered the AI tool with words instead of a yes or a no.
	Tell bool `json:"tell,omitempty"`
}

// ApprovalDetail is one change with the real values filled in. ValuesKept is false when the
// owner keeps no values (no_reveal): Input then shows the placeholders.
type ApprovalDetail struct {
	ApprovalSummary
	Input string `json:"input"`
	// InputAI is the input as the AI tool sent it, with placeholders; Values maps them to the real
	// values, and is empty when no values are kept.
	InputAI    string         `json:"input_ai"`
	Values     map[string]any `json:"values,omitempty"`
	Filled     int            `json:"filled"`
	ValuesKept bool           `json:"values_kept"`
	// Session and N are the kept AI session and its call that asked for the change, when the
	// session is still kept, so the Client can show the change in its chat.
	Session string `json:"session,omitempty"`
	N       int    `json:"n,omitempty"`
	// Read lists what the AI session read from connections holding outside content, when that
	// is why the change waits; ReadMore counts the earlier reads left out.
	Read     []ApprovalRead `json:"read,omitempty"`
	ReadMore int            `json:"read_more,omitempty"`
	// Preview is what the change does, with the real values filled in like Input; nil for a
	// change kept without one.
	Preview *approval.Preview `json:"preview,omitempty"`
	// Task is the title of the task the change runs, and Steps each change it makes, filled in
	// like Preview.
	Task  string             `json:"task,omitempty"`
	Steps []approval.Preview `json:"steps,omitempty"`
	// Comparisons show how many rows matched, with the rows when real values may be shown.
	Comparisons []TaskShown `json:"comparisons,omitempty"`
	// Lists are the lists the task goes through. Their things are at
	// /api/approvals/{id}/things/{list}, when the values are kept.
	Lists []ApprovalList `json:"lists,omitempty"`
	// Written is the task it runs when an AI tool wrote that task, with all its steps in words.
	Written *ApprovalWritten `json:"written,omitempty"`
	// Reason is what the person wrote when they rejected the change.
	Reason string `json:"reason,omitempty"`
	// RoutineID is the routine that asks and StoppedTask the id of its task, for a task that stopped.
	// Runs are how much this run and the ones before it were to change, the newest first.
	RoutineID   string     `json:"routine_id,omitempty"`
	StoppedTask string     `json:"stopped_task,omitempty"`
	Runs        []BrakeRun `json:"runs,omitempty"`
	// PreviewAI and StepsAI are Preview and Steps as far as the AI tool knows them, step by step and
	// row by row in the same order.
	PreviewAI *ApprovalSeen  `json:"preview_ai,omitempty"`
	StepsAI   []ApprovalSeen `json:"steps_ai,omitempty"`
	// SummaryParts, StepParts and WhyParts are Summary, what each step does (without its system) and
	// Why, cut into words and values, and NameParts are Names. SummaryParts and WhyParts are empty
	// for a sentence without a value, and all of them when no values are kept.
	SummaryParts []ApprovalPart   `json:"summary_parts,omitempty"`
	StepParts    [][]ApprovalPart `json:"step_parts,omitempty"`
	WhyParts     []ApprovalPart   `json:"why_parts,omitempty"`
	NameParts    []ApprovalPart   `json:"name_parts,omitempty"`
	// Story is what the AI session did before it asked, when the session is kept.
	Story *ApprovalStory `json:"story,omitempty"`
	// Result is what came of the change once it was used.
	Result *ApprovalResult `json:"result,omitempty"`
	// Field is the hidden field the AI session needed most lately on the change's system.
	Field *suggest.Entry `json:"field,omitempty"`
}

// ApprovalPart is a piece of a sentence as the person reads it. Seen is what the AI tool has in its
// place, when that differs, and Hidden marks a value it does not know.
type ApprovalPart struct {
	Text   string `json:"text"`
	Seen   string `json:"seen,omitempty"`
	Hidden bool   `json:"hidden,omitempty"`
}

// ApprovalSeen is what the AI tool knows of one change: Target and Rows hold placeholders and
// what it sent itself. TargetHidden, BeforeHidden and AfterHidden mark what it does not know.
type ApprovalSeen struct {
	Target       string            `json:"target,omitempty"`
	TargetHidden bool              `json:"target_hidden,omitempty"`
	Rows         []ApprovalSeenRow `json:"rows,omitempty"`
}

// ApprovalSeenRow is a row of ApprovalSeen.
type ApprovalSeenRow struct {
	Before       string `json:"before,omitempty"`
	BeforeHidden bool   `json:"before_hidden,omitempty"`
	After        string `json:"after,omitempty"`
	AfterHidden  bool   `json:"after_hidden,omitempty"`
}

// ApprovalStory is what an AI session did before it asked for a change: how often it read and
// changed something, and its last steps, oldest first. Earlier counts the steps left out.
type ApprovalStory struct {
	Started time.Time           `json:"started"`
	Reads   int                 `json:"reads"`
	Changes int                 `json:"changes"`
	Earlier int                 `json:"earlier,omitempty"`
	Steps   []ApprovalStoryStep `json:"steps"`
}

// ApprovalStoryStep is one or more calls in a row that did the same. Kind is read, change, failed,
// refused or asked.
type ApprovalStoryStep struct {
	At         time.Time `json:"at"`
	Kind       string    `json:"kind"`
	Title      string    `json:"title,omitempty"`
	Connection string    `json:"connection,omitempty"`
	Times      int       `json:"times"`
	// Found counts the records it read, when its answers were lists.
	Found int `json:"found,omitempty"`
}

// ApprovalResult is what came of a change that was used. OK is absent while that is not known.
type ApprovalResult struct {
	OK *bool `json:"ok,omitempty"`
	// Run is the task run that made the change, and UndoUntil is until when it can be taken back.
	Run       string    `json:"run,omitempty"`
	UndoUntil time.Time `json:"undo_until,omitzero"`
}

// ApprovalList is a list the task of a change goes through.
type ApprovalList struct {
	Title string `json:"title"`
	ThingsSum
}

// ApprovalDecision is what deciding one change of several came to: its state, or Error in words.
type ApprovalDecision struct {
	ID    string `json:"id"`
	State string `json:"state,omitempty"`
	Error string `json:"error,omitempty"`
	// Routine is the name of the routine that asked, when one did.
	Routine string `json:"routine,omitempty"`
}

// ApprovalRead is one call that read text people outside the AI session can write.
type ApprovalRead struct {
	Connection string    `json:"connection"`
	Tool       string    `json:"tool"`
	Input      string    `json:"input,omitempty"`
	Texts      int       `json:"texts,omitempty"`
	Summaries  int       `json:"summaries,omitempty"`
	Time       time.Time `json:"time"`
	// N is the call's line in the session, 0 when it was not kept.
	N int `json:"n,omitempty"`
}

// SessionsView is the Sessions screen: what is kept and for how long. Locked is set when the
// owner of the machine switched reveals off, and then nothing else is.
type SessionsView struct {
	Locked    bool             `json:"locked"`
	KeepHours int              `json:"keep_hours"`
	Sessions  []SessionSummary `json:"sessions"`
	// Chats are the AI tools whose chat files the Client can read, and whether it may.
	Chats []ChatSource `json:"chats"`
}

// ChatSource is an AI tool that keeps its chats in files on this machine.
type ChatSource struct {
	// Key names the tool in the API and the settings, such as "claude-code".
	Key string `json:"key"`
	// Name is the tool's name as people know it.
	Name string `json:"name"`
	// On is set when the person allowed the Client to read the tool's chat files.
	On bool `json:"on"`
	// Where is the folder the files are read from.
	Where string `json:"where,omitempty"`
}

// SessionChat is an AI session as the chat it was. Status says what was found: "unsupported"
// (the AI tool's chats cannot be read), "off" (the person has not allowed reading them; no file
// was read), "none" (no chat holds the session's calls), "ambiguous" (more than one chat or
// session fits, so none is shown) or "matched".
type SessionChat struct {
	Source ChatSource `json:"source"`
	Status string     `json:"status"`
	// Files are the chat files the messages come from, in order.
	Files []string `json:"files"`
	// Messages are the chat's entries, when matched.
	Messages []ChatMessage `json:"messages"`
	// Values is how many distinct values the messages show.
	Values int `json:"values"`
}

// ChatMessage is one entry of a chat: a message the person wrote ("user"), a reply of the AI
// ("assistant"), a call to incentru ("call") or the AI using another tool ("tool").
type ChatMessage struct {
	Kind string    `json:"kind"`
	Time time.Time `json:"time"`
	// Text is the message as the AI tool has it, with placeholders.
	Text string `json:"text,omitempty"`
	// Values maps the placeholders in Text that this session gave out to their real values.
	Values map[string]any `json:"values,omitempty"`
	// N is the session's call this entry shows; 0 for a call that is not in the session.
	N int `json:"n,omitempty"`
	// Name is the tool, for "tool" and for a call that is not in the session.
	Name string `json:"name,omitempty"`
	// Failed is set on a call that is not in the session and got an error.
	Failed bool `json:"failed,omitempty"`
	// Outside is set on a call of the session that is in none of the chat files.
	Outside bool `json:"outside,omitempty"`
	// File indexes Files; -1 for an Outside call.
	File int `json:"file"`
}

// SessionSummary is one kept AI session.
type SessionSummary struct {
	ID      string    `json:"id"`
	AITool  string    `json:"ai_tool"`
	Started time.Time `json:"started"`
	Last    time.Time `json:"last"`
	Calls   int       `json:"calls"`
	// Connections are the connections the session used, in the order it first used them.
	Connections []string `json:"connections"`
	// Ended is when the AI tool closed the session, when it did.
	Ended time.Time `json:"ended,omitzero"`
	// Purposes are what the AI tool said the session is for, in its own words, oldest first.
	Purposes []SessionPurpose `json:"purposes,omitempty"`
	// Recorded says there is a record of the session: its steps, in names and counts. The counts and
	// Days come from it. Values says its calls are still kept with the real values.
	Recorded bool `json:"recorded"`
	Values   bool `json:"values"`
	SessionCounts
	// Days are the days it did something, oldest first.
	Days []SessionDay `json:"days,omitempty"`
	// More is how many steps came after those the record tells one by one.
	More int `json:"more,omitempty"`
}

// SessionPurpose is what an AI tool said it was doing, in its own words, and since when.
type SessionPurpose struct {
	Text string    `json:"text"`
	At   time.Time `json:"at"`
}

// SessionCounts is what came of a session.
type SessionCounts struct {
	// Reads are the lookups and reads, and Found how many things they found together.
	Reads   int `json:"reads"`
	Found   int `json:"found"`
	Changes int `json:"changes"`
	Undone  int `json:"undone"`
	Refused int `json:"refused"`
	Failed  int `json:"failed"`
	// Waiting are the changes that wait for somebody's yes now.
	Waiting int `json:"waiting"`
}

// Add adds what d counts.
func (c *SessionCounts) Add(d SessionCounts) {
	c.Reads += d.Reads
	c.Found += d.Found
	c.Changes += d.Changes
	c.Undone += d.Undone
	c.Refused += d.Refused
	c.Failed += d.Failed
	c.Waiting += d.Waiting
}

// SessionDay is what a session did on one day of this computer's clock, such as 2026-07-01.
type SessionDay struct {
	Day     string    `json:"day"`
	First   time.Time `json:"first"`
	Last    time.Time `json:"last"`
	Systems []string  `json:"systems,omitempty"`
	SessionCounts
}

// SessionStep is one step of a session's record.
type SessionStep struct {
	sessions.Step
	// Title is the step's action or task in the request's language.
	Title string `json:"title,omitempty"`
	// About are the placeholders the AI tool gave, with their values while those are kept.
	About []SessionValue `json:"about"`
	// Expired says the change was not decided in time.
	Expired bool `json:"expired,omitempty"`
	// Untold says, in what was sent, that the organisation wasn't told about the step's system.
	Untold bool `json:"untold,omitempty"`
}

// ClearedSessions is what became of the sessions somebody deleted.
type ClearedSessions struct {
	Cleared bool `json:"cleared"`
	// Stay is how many records stay until the organisation Org has them; their values are gone.
	Stay int    `json:"stay,omitempty"`
	Org  string `json:"org,omitempty"`
}

// OversightView says that an organisation collects the records of this person's AI sessions.
type OversightView struct {
	On     bool      `json:"on"`
	Org    string    `json:"org,omitempty"`
	Since  time.Time `json:"since,omitzero"`
	Reason string    `json:"reason,omitempty"`
	// Look names who may look at the records.
	Look          []string `json:"look,omitempty"`
	KeepDays      int      `json:"keep_days,omitempty"`
	LongerBecause string   `json:"longer_because,omitempty"`
	// Terms identifies the terms, and Shown is when the app first showed them.
	Terms string    `json:"terms,omitempty"`
	Shown time.Time `json:"shown,omitzero"`
}

// What an organisation has of a session (SessionOrg.State).
const (
	OrgHas   = "has"   // the record as it was sent
	OrgWaits = "waits" // nothing yet: the record goes there soon
	OrgNot   = "not"   // nothing, and it stays so: the AI tool did not get the notice of the terms in force
)

// SessionOrg is what an organisation that collects records has of a session.
type SessionOrg struct {
	Name  string `json:"name"`
	State string `json:"state"`
	// Sent is when it was last sent. Purposes, Steps, More and Cut are what was sent, exactly.
	Sent     time.Time        `json:"sent,omitzero"`
	Purposes []SessionPurpose `json:"purposes,omitempty"`
	Steps    []SessionStep    `json:"steps,omitempty"`
	More     int              `json:"more,omitempty"`
	Cut      int              `json:"cut,omitempty"`
	// Looks are the times somebody opened the names of the session, oldest first.
	Looks []SessionLook `json:"looks"`
}

// SessionLook is somebody of the organisation who opened the names of a session.
type SessionLook struct {
	Name   string    `json:"name"`
	Why    string    `json:"why"`
	At     time.Time `json:"at"`
	Values int       `json:"values"`
}

// SessionValue is a placeholder and what it stands for, when that is still kept.
type SessionValue struct {
	Token string `json:"token"`
	Value string `json:"value,omitempty"`
}

// SessionFields is what one AI session got of the fields it read, by system.
type SessionFields struct {
	Shown       int               `json:"shown"`
	Hidden      int               `json:"hidden"`
	LeftOut     int               `json:"left_out"`
	Systems     []SystemFields    `json:"systems"`
	Suggestions []FieldSuggestion `json:"suggestions"`
}

// SystemFields is what a session got of one system's fields.
type SystemFields struct {
	Connection string         `json:"connection"`
	Name       string         `json:"name"`
	Fields     []SessionField `json:"fields"`
}

// SessionField is what a session got of one field, what the AI gets of it now, and the
// corrections open for it.
type SessionField struct {
	Field       string `json:"field"`
	Description string `json:"description,omitempty"`
	Class       string `json:"class,omitempty"`
	Shown       int    `json:"shown"`
	Hidden      int    `json:"hidden"`
	LeftOut     int    `json:"left_out"`
	NamesHidden int    `json:"names_hidden"`
	Summarised  int    `json:"summarised"`
	// Now is what the AI gets of the field now: shared, hidden, names-hidden, summary or never.
	Now             string `json:"now"`
	Hide            Choice `json:"hide"`
	Share           Choice `json:"share"`
	HideEverywhere  Choice `json:"hide_everywhere"`
	ShareEverywhere Choice `json:"share_everywhere"`
}

// Choice says whether a correction can be made, and why not in plain words when it cannot.
type Choice struct {
	OK  bool   `json:"ok"`
	Why string `json:"why,omitempty"`
}

// FieldSuggestion is a correction worth a look: Do is hide or share.
type FieldSuggestion struct {
	Connection string `json:"connection"`
	System     string `json:"system"`
	Field      string `json:"field"`
	Do         string `json:"do"`
	Why        string `json:"why"`
}

// FieldCorrection sets what the AI gets of a field: Do is hide or share. Everywhere sets it for
// every system and replaces the field's choices for each system; otherwise it is for Connection.
type FieldCorrection struct {
	Connection string `json:"connection"`
	Field      string `json:"field"`
	Do         string `json:"do"`
	Everywhere bool   `json:"everywhere"`
}

// SessionDetail is one AI session with the real values filled in.
type SessionDetail struct {
	SessionSummary
	// Steps are the steps of the session's record, oldest first.
	Steps []SessionStep `json:"steps,omitempty"`
	// Org is what an organisation that collects records has of the session; nil without one.
	Org *SessionOrg `json:"org,omitempty"`
	// Shown is how many distinct values the calls show.
	Shown int `json:"shown"`
	// Lines are the calls with the real values, empty once those are no longer kept.
	Lines []RevealedCall `json:"lines"`
	// Text is set when less text reached the AI tool than its calls read from the systems.
	Text *SessionText `json:"text,omitempty"`
}

// SessionText is how much text a session read and sent, in characters, each text counted once. Read
// is rounded down, Sent and Start up.
type SessionText struct {
	Read int `json:"read"`
	// Sent is all that reached the AI tool, with Start: incentru's instructions and tool list.
	Sent  int `json:"sent"`
	Start int `json:"start"`
}

// RevealedCall is a call, or a text the AI tool asked to show, with the real values filled in.
type RevealedCall struct {
	N          int       `json:"n"`
	Time       time.Time `json:"time"`
	Kind       string    `json:"kind"`
	Tool       string    `json:"tool"`
	Connection string    `json:"connection,omitempty"`
	Action     string    `json:"action,omitempty"`
	Change     bool      `json:"change"`
	DryRun     bool      `json:"dry_run"`
	OK         bool      `json:"ok"`
	Title      string    `json:"title,omitempty"`
	// Input, Output and Detail have the real values filled in. Detail is the target system's own
	// text about a failure, which the AI tool did not get.
	Input  string `json:"input,omitempty"`
	Output string `json:"output,omitempty"`
	Detail string `json:"detail,omitempty"`
	// InputAI, OutputAI and DetailAI are the same as the AI tool saw them, with placeholders.
	InputAI  string `json:"input_ai,omitempty"`
	OutputAI string `json:"output_ai,omitempty"`
	DetailAI string `json:"detail_ai,omitempty"`
	// Values maps each placeholder in this call to its real value.
	Values map[string]any `json:"values,omitempty"`
	// Refused is set when incentru refused the call.
	Refused bool `json:"refused,omitempty"`
	// Approval is requested when the call was held for a person's approval, approved when it ran
	// under one. Decision is where that approval stands now: pending, approved, rejected, used or
	// expired, with DecidedAt when a person decided.
	Approval   string    `json:"approval,omitempty"`
	ApprovalID string    `json:"approval_id,omitempty"`
	Decision   string    `json:"decision,omitempty"`
	DecidedAt  time.Time `json:"decided_at,omitzero"`
	// Summaries are the free texts in the answer that went with a local model's summary: the
	// text with its values filled in, and the summary as the AI got it.
	Summaries []SummaryPair `json:"summaries,omitempty"`
}

// SummaryPair is a free text and the summary of it the AI got.
type SummaryPair struct {
	Original string         `json:"original"`
	Summary  map[string]any `json:"summary"`
}

// RevealedText is a text from the AI tool with a session's values filled in.
type RevealedText struct {
	Text    string   `json:"text"`
	Filled  int      `json:"filled"`
	Unknown []string `json:"unknown"`
}

// HealthLocal is what the Client's server knows for Health: its port and other address.
type HealthLocal struct {
	Port int
	// PhoneSet says an other address is saved, and PhoneOn that the Client listens there.
	PhoneSet, PhoneOn bool
}

// Overview is the node at a glance.
type Overview struct {
	Version      string `json:"version"`
	StateDir     string `json:"state_dir"`
	Enrolled     bool   `json:"enrolled"`
	OrgID        string `json:"org_id,omitempty"`
	AgentID      string `json:"agent_id,omitempty"`
	AgentName    string `json:"agent_name,omitempty"`
	ControlPlane string `json:"control_plane,omitempty"`
	Connections  int    `json:"connections"`
	Masking      string `json:"masking"`
	// HidesAll says the AI gets no values of any system but where a system's own settings say so.
	HidesAll     bool   `json:"hides_all"`
	MaskingFloor string `json:"masking_floor,omitempty"`
	Locks        string `json:"locks"`
	// ApproveChanges is set when every change an AI tool asks for waits for the user's approval
	// in the Client.
	ApproveChanges bool `json:"approve_changes"`
	// ImportDefault is whether the import prompt preselects connections, from the setup key.
	ImportDefault bool `json:"import_default"`
	// ImportsUndecided counts the local connections the owner has not chosen about yet.
	ImportsUndecided int `json:"imports_undecided"`
	// ImportBlocked says why this node cannot import, or is "".
	ImportBlocked string `json:"import_blocked,omitempty"`
	// MaskingChosen says the masking was saved here, rather than left at its default.
	MaskingChosen bool `json:"masking_chosen"`
	// ApprovalsPending counts the changes waiting for the user's decision in Approvals.
	ApprovalsPending int `json:"approvals_pending"`
	// Waiting counts everything that waits for the user, as the app's menu by the clock does: those
	// changes, the ones on paired servers, what routines found, and the problems they can fix.
	Waiting int `json:"waiting"`
	// AISees says in short what an AI tool gets to see now.
	AISees AISees `json:"ai_sees"`
	// AIUsed says an AI tool has made a request through this machine: the activity log holds
	// something.
	AIUsed bool `json:"ai_used"`
	// AIConnected says an AI tool has done that, or is set up to use incentru.
	AIConnected bool `json:"ai_connected"`
	// AITool is the name of the AI tool that made the most recent request, as people know it.
	AITool string `json:"ai_tool,omitempty"`
	// FirstRunClosed says the owner finished or skipped the first-run setup.
	FirstRunClosed bool `json:"first_run_closed"`
	// Paused says the owner paused AI access: AI tools can call no action until it is resumed.
	Paused bool `json:"paused"`
	// CloudPage and Waitlist are the public pages about InCentru Cloud, which a machine that has
	// not joined an organisation links to.
	CloudPage string `json:"cloud_page"`
	Waitlist  string `json:"waitlist"`
}

// AISees is what an AI tool gets to see of the systems' values. With None false and no Fields, it
// sees more than a few fields.
type AISees struct {
	// None says every value of every system goes as a placeholder.
	None bool `json:"none"`
	// Fields are the only fields whose values it sees.
	Fields []string `json:"fields,omitempty"`
}

// Field is a connection field a connector reads, as its module describes it for the form.
type Field struct {
	Name     string `json:"name"`
	Label    string `json:"label,omitempty"`
	Type     string `json:"type"`
	Required bool   `json:"required"`
	// Group is "simple" or "advanced".
	Group       string `json:"group"`
	Help        string `json:"help,omitempty"`
	Placeholder string `json:"placeholder,omitempty"`
	// Where says where in the system to find the value, and Link points at the system's page
	// for it; the link's URL may hold {key} placeholders of other fields.
	Where string              `json:"where,omitempty"`
	Link  *contract.FieldLink `json:"link,omitempty"`
	// Secret fields go to the secret store; a field whose name says it holds a secret is one.
	Secret  bool              `json:"secret"`
	Default any               `json:"default,omitempty"`
	Options []contract.Option `json:"options,omitempty"`
	Pattern string            `json:"pattern,omitempty"`
	Min     *float64          `json:"min,omitempty"`
	Max     *float64          `json:"max,omitempty"`
}

// ConnectorAction is one action of a connector.
type ConnectorAction struct {
	Key           string `json:"key"`
	Title         string `json:"title,omitempty"`
	ReadOnly      bool   `json:"read_only"`
	AlwaysApprove bool   `json:"always_approve,omitempty"`
	// Own says the user added the action: incentru has not checked it.
	Own bool `json:"own,omitempty"`
}

// ConnectorInfo is a connector this node may use, from its module.
type ConnectorInfo struct {
	Key         string `json:"key"`
	Version     string `json:"version"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	Category    string `json:"category,omitempty"`
	Publisher   string `json:"publisher,omitempty"`
	// Kind is "builtin", "declarative" or "wasm".
	Kind string `json:"kind,omitempty"`
	// Verified is false for a connector installed from a folder, which incentru has not
	// verified, and Source says where it comes from: bundled, marketplace or dev.
	Verified bool   `json:"verified"`
	Source   string `json:"source,omitempty"`
	// System and Tested are the system versions the connector's release was tested against,
	// when it is known.
	System string   `json:"system,omitempty"`
	Tested []string `json:"tested,omitempty"`
	Docs   string   `json:"docs,omitempty"`
	// Logo is the address of the connector's logo on the Client, or "" when it has none.
	Logo string `json:"logo,omitempty"`
	// Capabilities are the optional operations the connector has: test, discover, classify,
	// search, poll.
	Capabilities []string `json:"capabilities"`
	Setup        []string `json:"setup,omitempty"`
	// SignIn, when set, is the text of the button that signs in through the system's own page
	// instead of pasting a token, and SignInFields the fields the sign-in fills.
	SignIn       string   `json:"sign_in,omitempty"`
	SignInFields []string `json:"sign_in_fields,omitempty"`
	// SignInType is how the button signs in: one of contract.SignInTypes. SignInNote is one
	// sentence to show by it, and SignInAnywhere says it also works where the browser cannot
	// come back to this computer.
	SignInType     string            `json:"sign_in_type,omitempty"`
	SignInNote     string            `json:"sign_in_note,omitempty"`
	SignInAnywhere bool              `json:"sign_in_anywhere,omitempty"`
	Fields         []Field           `json:"fields"`
	Actions        []ConnectorAction `json:"actions"`
	// Tasks are the ready requests the connector offers, for the person to paste into their AI
	// tool.
	Tasks []Task `json:"tasks,omitempty"`
	// LogoSVG is the logo itself, served at Logo.
	LogoSVG []byte `json:"-"`
}

// Task is a ready request. {system} in Request stands for the connection's name. Changes is
// true when the request uses an action that changes something in the system.
type Task struct {
	Key     string `json:"key"`
	Title   string `json:"title"`
	Request string `json:"request"`
	Changes bool   `json:"changes,omitempty"`
}

// ConnectionView is a local connection; a secret field's value is "(secret)".
type ConnectionView struct {
	Demo      bool           `json:"demo,omitempty"`
	Name      string         `json:"name"`
	Connector string         `json:"connector"`
	ID        string         `json:"id"`
	Config    map[string]any `json:"config"`
	Created   time.Time      `json:"created"`
	Updated   time.Time      `json:"updated"`
	// Import is where the connection stands with the organisation (local.ImportStatus), or ""
	// when the node is not enrolled.
	Import        string `json:"import,omitempty"`
	ImportedAs    string `json:"imported_as,omitempty"`
	ImportProblem string `json:"import_problem,omitempty"`
	Personal      bool   `json:"personal,omitempty"`
	// Logo is where the connector's logo is served, or "" when it has none.
	Logo string `json:"logo,omitempty"`
	// Host is the host of a website connection's first address, or "" for other connectors.
	Host string `json:"host,omitempty"`
	// Client is the id of the client the system is under, or "".
	Client string `json:"client,omitempty"`
}

// ImportChoice is the owner's choice for one connection.
type ImportChoice struct {
	Name     string `json:"name"`
	Import   bool   `json:"import"`
	Personal bool   `json:"personal"`
}

// ConnectionEdit adds a connection (New) or changes one. A plain value is a string or a JSON
// value; secrets are sealed on the node; Unset removes fields.
type ConnectionEdit struct {
	Name      string            `json:"name"`
	Connector string            `json:"connector,omitempty"`
	New       bool              `json:"new,omitempty"`
	Set       map[string]any    `json:"set,omitempty"`
	Secrets   map[string]string `json:"secrets,omitempty"`
	Unset     []string          `json:"unset,omitempty"`
	// Description, when given, replaces what the connection's system offers, as AI tools get
	// it; "" removes it.
	Description *string `json:"description,omitempty"`
	// Classes, when given, replace what the system's own schema says the connection's fields
	// hold, such as the credentials an API document names.
	Classes *[]FieldClass `json:"classes,omitempty"`
	// TellDown is set for a system added in the app: when it is a website, the person is told when
	// it goes down, unless they turned that off before.
	TellDown bool `json:"-"`
	// OutsideContent, when given, says whether the system holds text people outside an AI
	// session can write.
	OutsideContent *bool `json:"outside_content,omitempty"`
	// SignIn is the handle of a sign-in finished in the Client, whose tokens go into the
	// connection's fields.
	SignIn string `json:"sign_in,omitempty"`
	// Client, when given, is the id of the client the system goes under; "" takes it out.
	Client *string `json:"client,omitempty"`
}

// TestResult is the outcome of a connection's test. It carries counts from the target's
// description, never records or values.
type TestResult struct {
	Works bool `json:"works"`
	// Title says in plain words what went wrong, and Hint how to fix it. Message is the
	// failure as the connector reported it, for whoever wants the detail.
	Title   string `json:"title,omitempty"`
	Message string `json:"message,omitempty"`
	// Problem names what kind of failure it was: one of contract.ProblemKinds.
	Problem string   `json:"problem,omitempty"`
	Hint    string   `json:"hint,omitempty"`
	Counts  []Count  `json:"counts"`
	Found   []Entity `json:"found,omitempty"`
	// Checks are what the test found, in plain words, when the connector reports them.
	Checks []TestCheck `json:"checks,omitempty"`
	Tested time.Time   `json:"tested"`
	// SystemVersion is the version of the system the test reached, when the connector reports
	// it, and Compatibility how it compares with the versions the connector's release was
	// tested against.
	SystemVersion string              `json:"system_version,omitempty"`
	Compatibility *integrations.Match `json:"compatibility,omitempty"`
}

// TestCheck is one thing a test checked: its title in plain words, a detail line, and whether it
// is fine (nil when it could not be told).
type TestCheck struct {
	Title  string `json:"title"`
	Detail string `json:"detail,omitempty"`
	OK     *bool  `json:"ok"`
	// Fix says what to do about a check that failed.
	Fix string `json:"fix,omitempty"`
}

// Entity is a kind of record the target describes, with the names of its fields: names from
// the target's schema, never values.
type Entity struct {
	Name   string   `json:"name"`
	Fields []string `json:"fields"`
}

// Count is a number of things a test found, such as "entities 3".
type Count struct {
	Label string `json:"label"`
	N     int    `json:"n"`
	// More says that the count stopped early: there are more than N.
	More bool `json:"more,omitempty"`
}

// FieldState is a connection field and whether it holds a value. A secret's value never leaves
// the node.
type FieldState struct {
	Name   string `json:"name"`
	Secret bool   `json:"secret"`
	Set    bool   `json:"set"`
}

// ActionView is an action a connection offers: a read, or a change that asks first. Locked says
// the owner's read-only lock keeps a change out. AlwaysApprove says the integration makes every
// such change wait for the user's approval, whatever the locks say.
type ActionView struct {
	Key           string `json:"key"`
	Kind          string `json:"kind"`
	Locked        bool   `json:"locked,omitempty"`
	AlwaysApprove bool   `json:"always_approve,omitempty"`
	// Own says the user added the action: incentru has not checked it.
	Own bool `json:"own,omitempty"`
}

// ConnectionDetail is one connection in full.
type ConnectionDetail struct {
	ConnectionView
	Fields   []FieldState `json:"fields"`
	Actions  []ActionView `json:"actions"`
	LastTest *TestResult  `json:"last_test,omitempty"`
	// Description is what the connection's system offers, sent to AI tools as written.
	Description string `json:"description"`
	// Privacy says in a few words what the AI may see from the connection's system.
	Privacy string `json:"privacy"`
	// OutsideContent says whether the system holds text people outside an AI session can write
	// (tickets, comments, articles, mail): once a session reads such text, every change it asks
	// for waits for approval. OutsideContentDefault is the connector's default.
	OutsideContent        bool `json:"outside_content"`
	OutsideContentDefault bool `json:"outside_content_default"`
}

// Preview is ExampleRecord and what the model would see of it.
type Preview struct {
	Example map[string]any `json:"example"`
	Masked  map[string]any `json:"masked"`
	// Texts are the example's free-text fields, each with what the model would see under each
	// rule a free text can have.
	Texts []TextChoice `json:"texts"`
	// Fields are what the edit's settings make each connection's classed fields hold.
	Fields []FieldClass `json:"fields"`
}

// TextChoice is one free-text field of the preview: the rule in force on it and what the model
// would see under standin, record and real. A choice the floor forbids is nil.
type TextChoice struct {
	Field   string         `json:"field"`
	InForce string         `json:"in_force"`
	Choices map[string]any `json:"choices"`
}

// ExampleText is the free-text field of ExampleRecord.
const ExampleText = "notes"

// ExampleRecord is an invented record the masking preview runs on, so that no real value is
// ever shown. Its free text is in language lang.
func ExampleRecord(lang string) map[string]any {
	return map[string]any{
		"name":        "Ada Example",
		"email":       "ada@example.org",
		"phone":       "+1 555 0100",
		"department":  "Finance",
		"title":       "Analyst",
		"employee_id": "E-1042",
		"company":     "Example Org",
		"password":    "example-password",
		ExampleText:   i18n.T(lang, "Ada Example asked for access to the Finance reports. Call Ada on +1 555 0100. Sam Doe approved it."),
	}
}

// ActivityView is today's activity, the requests and refusals of the last days, newest first,
// and where the log is. The log holds no values, so neither does this.
type ActivityView struct {
	Today   activity.Summary `json:"today"`
	LogPath string           `json:"log_path"`
	Days    int              `json:"days"`
	Entries []activity.Entry `json:"entries"`
	// Entries leaves out the checks of routines that worked and changed nothing; More says there
	// were more requests than it holds.
	More     bool          `json:"more"`
	Refusals []LockRefusal `json:"refusals"`
	// Records says whether each linked record still holds together.
	Records []RecordCheck `json:"records"`
	// Routines are, by routine run id, what came of each routine run among the entries.
	Routines map[string]string `json:"routines,omitempty"`
}

// RecordCheck is the result of checking one linked record: the activity log or the lock
// refusal record.
type RecordCheck struct {
	Name    string       `json:"name"`
	Intact  bool         `json:"intact"`
	Entries int          `json:"entries"`
	Last    uint64       `json:"last"`
	Problem string       `json:"problem,omitempty"`
	Break   *RecordBreak `json:"break,omitempty"`
	Cut     []RecordCut  `json:"cut,omitempty"`
}

// RecordBreak describes the first mismatch without exposing raw log lines.
type RecordBreak struct {
	Kind      string    `json:"kind"`
	File      string    `json:"file"`
	Line      int       `json:"line"`
	Before    string    `json:"before,omitempty"`
	Entry     string    `json:"entry,omitempty"`
	Until     time.Time `json:"until,omitzero"`
	Time      time.Time `json:"time,omitzero"`
	Tool      string    `json:"tool,omitempty"`
	Following int       `json:"following"`
	Archive   string    `json:"archive"`
}

type RecordCut struct {
	File   string    `json:"file"`
	Line   int       `json:"line"`
	Around time.Time `json:"around,omitzero"`
}

// MaxActivity is the most requests an ActivityView lists.
const MaxActivity = 500

// LockRefusal is an attempt a lock refused.
type LockRefusal struct {
	Restart *chain.Restart `json:"restart,omitempty"`
	Time    time.Time      `json:"time"`
	Lock    string         `json:"lock"`
	What    string         `json:"what"`
}

// Exception is a masking rule for one field, on one connection or (Connection empty) on all.
type Exception struct {
	Field      string `json:"field"`
	Rule       string `json:"rule"`
	Connection string `json:"connection,omitempty"`
}

// MaskingView is the node's own masking settings and the owner's floor.
type MaskingView struct {
	// Preset is the key of the preset the settings for every system follow, "" when they follow
	// none exactly; Presets lists the presets, strictest first.
	Preset  string       `json:"preset"`
	Presets []PresetView `json:"presets"`
	// ClassRules decide for every field of a class; ClassInfo describes the classes for the
	// owner, strictest first.
	ClassRules []ClassRule `json:"class_rules"`
	ClassInfo  []ClassInfo `json:"class_info"`
	Level      string      `json:"level"`
	Plain      []string    `json:"plain"`
	Exceptions []Exception `json:"exceptions"`
	Floor      string      `json:"floor,omitempty"`
	// Enrolled says the control plane's masking takes the place of these while the node runs.
	Enrolled bool `json:"enrolled"`
	// Flows are the flows between connections, every kind listed; Kinds are the kinds a flow may
	// name.
	Flows []Flow   `json:"flows"`
	Kinds []string `json:"kinds"`
	// Text are the names of the fields that hold text a person wrote, which can carry
	// instructions for the AI when they reach it as written.
	Text []string `json:"text"`
	// Classes are the owner's choices of what fields hold; ClassNames the classes, strictest
	// first.
	Classes    []ClassChoice `json:"classes"`
	ClassNames []string      `json:"class_names"`
	// Fields are, for each local connection, the fields some source classes, with the class
	// that wins and where it came from.
	Fields []FieldClass `json:"fields"`
	// Connections are the local connections, in order, with what their connector module adds to
	// the privacy settings.
	Connections []PrivacyConnection `json:"connections"`
}

// PrivacyConnection is a local connection as the privacy settings show it.
type PrivacyConnection struct {
	Name string `json:"name"`
	// Connector is the connector's key and ConnectorName its name; Logo the address of its logo
	// on the Client, "" when it has none.
	Connector     string `json:"connector"`
	ConnectorName string `json:"connector_name,omitempty"`
	Logo          string `json:"logo,omitempty"`
	// Controls are the choices the connector module offers for groups of its fields.
	Controls []PrivacyControl `json:"controls"`
	// Category is the connector's kind of system, such as directory or website.
	Category string `json:"category,omitempty"`
	// Preset is the preset the connection's settings follow, or the nearest one when Exact is
	// false; Changed lists the classes that differ from it. Own says the connection has class
	// rules of its own instead of following the settings for every system.
	Preset  string   `json:"preset"`
	Exact   bool     `json:"exact"`
	Changed []string `json:"changed"`
	Own     bool     `json:"own"`
	// Recommended is what the connector recommends for this kind of system, or nil.
	Recommended *Recommended `json:"recommended,omitempty"`
	// People says that the system lists people, so its sample is one of them.
	People bool `json:"people,omitempty"`
}

// Recommended is what a connector recommends for its connections: a preset, the class rules
// and control exceptions that give it on this connection, and why, by class.
type Recommended struct {
	Preset     string            `json:"preset"`
	Rules      map[string]string `json:"rules"`
	ClassRules []ClassRule       `json:"class_rules"`
	Exceptions []Exception       `json:"exceptions"`
	Why        map[string]string `json:"why"`
	// InForce says the connection has these settings now.
	InForce bool `json:"in_force"`
}

// PresetView is a privacy preset: what the AI may see, by class. Allowed is false when the
// owner's floor forbids it.
type PresetView struct {
	Key     string            `json:"key"`
	Title   string            `json:"title"`
	Help    string            `json:"help"`
	Rules   map[string]string `json:"rules"`
	Allowed bool              `json:"allowed"`
}

// ClassRule is a rule for every field of a class, on one connection or (Connection empty) on
// all.
type ClassRule struct {
	Class      string `json:"class"`
	Rule       string `json:"rule"`
	Connection string `json:"connection,omitempty"`
}

// ClassInfo is a class of fields in plain words, with the rules a class rule may give it.
type ClassInfo struct {
	Class string   `json:"class"`
	Title string   `json:"title"`
	Why   string   `json:"why"`
	Rules []string `json:"rules"`
}

// SampleView is a few whole records read from a connection for the privacy preview, the one that
// shows the most first. When none could be read, Problem says why in plain words, Advice the one
// thing to do about it and Details what the system or the reading of it said.
type SampleView struct {
	Records []map[string]any `json:"records"`
	// People says that the records are people.
	People bool `json:"people"`
	// TookMS is how long the system took to give them.
	TookMS  int64  `json:"took_ms"`
	Problem string `json:"problem,omitempty"`
	Advice  string `json:"advice,omitempty"`
	Details string `json:"details,omitempty"`
}

// NotTextKey is the only key of the object that stands in a sample's record for a value that is
// not text. It says what the value is and its size, such as "a photo, 6 KB".
const NotTextKey = "not_text"

// PrivacyControl is a choice of rule for a group of a connection's fields at once, which sets
// an exception for each of them on that connection.
type PrivacyControl struct {
	Key    string   `json:"key"`
	Title  string   `json:"title"`
	Help   string   `json:"help,omitempty"`
	Fields []string `json:"fields"`
	Rules  []string `json:"rules"`
	// Default is the rule the connector recommends, "" for none.
	Default string `json:"default,omitempty"`
}

// ClassChoice is the owner's class for a field, on one connection or (Connection empty) on all.
type ClassChoice struct {
	Field      string `json:"field"`
	Class      string `json:"class"`
	Connection string `json:"connection,omitempty"`
}

// FieldClass is what a field holds on a connection, the source that decided it (schema,
// connector, you, values, model or built-in; empty when no source classes it) and why.
type FieldClass struct {
	Connection string `json:"connection,omitempty"`
	Field      string `json:"field"`
	Class      string `json:"class"`
	Source     string `json:"source,omitempty"`
	Why        string `json:"why,omitempty"`
	// Kind is the kind of placeholder the field's value gets; Type and Description are what the
	// system's schema says of the field.
	Kind        string `json:"kind,omitempty"`
	Type        string `json:"type,omitempty"`
	Description string `json:"description,omitempty"`
	// New is set for a field first seen after the connection's first inventory, hidden until
	// the owner reviews it. Suggest is a looser class its values suggest, never applied.
	New        bool   `json:"new,omitempty"`
	Suggest    string `json:"suggest,omitempty"`
	SuggestWhy string `json:"suggest_why,omitempty"`
	// Rule is what the model gets of the field on the connection: never, standin, summary,
	// record or real. RuleBy says what decides it: level, class, connection, every-system, floor,
	// credential or structure (the field says what kind of thing an entry is). Rules are the rules a choice for this connection alone can give it.
	Rule   string   `json:"rule,omitempty"`
	RuleBy string   `json:"rule_by,omitempty"`
	Rules  []string `json:"rules,omitempty"`
	// Evidence is what each source says the field holds, strongest source first.
	Evidence []Signal `json:"evidence,omitempty"`
}

// Signal is what one source says a field holds, and why.
type Signal struct {
	Source string `json:"source"`
	Class  string `json:"class"`
	Why    string `json:"why,omitempty"`
}

// MaskingEdit replaces the node's masking settings.
type MaskingEdit struct {
	Level      string      `json:"level"`
	Plain      []string    `json:"plain"`
	Exceptions []Exception `json:"exceptions"`
	// Classes replace the owner's choices of what fields hold.
	Classes []ClassChoice `json:"classes"`
	// ClassRules replace the rules for classes of fields.
	ClassRules []ClassRule `json:"class_rules"`
	// Record, in a preview, is the record to mask instead of ExampleRecord.
	Record map[string]any `json:"record,omitempty"`
	// Flows, when given, replace every flow between connections.
	Flows *[]Flow `json:"flows,omitempty"`
	// Connection, in a preview, is the name of the connection the example is masked as coming
	// from; "" is none.
	Connection string `json:"connection,omitempty"`
}

// Flow lets values of Kinds read from the connection called From be filled in on the one called
// To. No kinds means every kind.
type Flow struct {
	From  string   `json:"from"`
	To    string   `json:"to"`
	Kinds []string `json:"kinds"`
}

// MCPConfig is how to add this node to each AI tool, side by side, and the guide for a tool's
// rules file.
type MCPConfig struct {
	Tools        []AITool `json:"tools"`
	Instructions string   `json:"instructions"`
}

// AITool is one AI tool: what to do, the file it reads, what to paste there, and the command
// that adds it, when the tool has one.
type AITool struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	How     string `json:"how"`
	File    string `json:"file,omitempty"`
	Snippet string `json:"snippet"`
	Command string `json:"command,omitempty"`
	// CanWrite says the Client can add incentru for every project, by writing File or running
	// Command.
	CanWrite bool `json:"can_write"`
	// ProjectFile is the file in a project's directory that gives that project incentru, or "".
	ProjectFile string `json:"project_file,omitempty"`
	// RulesFile is the rules file the tool reads in every project, or ""; ProjectRules is the
	// one it reads in a project's directory.
	RulesFile    string `json:"rules_file,omitempty"`
	ProjectRules string `json:"project_rules"`
	// Installed says the tool looks installed on this computer; Configured says it already
	// starts incentru.
	Installed  bool `json:"installed"`
	Configured bool `json:"configured"`
	// Restart says in plain words how to make the tool see incentru after it is added.
	Restart string `json:"restart,omitempty"`
}

// JoinResult is a node enrolled in an organisation.
type JoinResult struct {
	AgentID      string `json:"agent_id"`
	OrgID        string `json:"org_id"`
	ControlPlane string `json:"control_plane"`
	AdminsCode   string `json:"admins_code,omitempty"`
	Next         string `json:"next"`
}

// Problem is a failure to show the user as it is, with its HTTP status: 400 for bad input, 403
// for what the owner's locks forbid, 404 for no such connection, 409 for a conflict.
type Problem struct {
	Status int
	// Message is the problem in English.
	Message string
	// Detail is the technical cause behind Message, for a "Show details" view, or "".
	Detail string
	// ByHand says one-button sign-in cannot work with this system, so the form asks for the
	// sign-in details instead.
	ByHand bool
	// format and args make Message, kept to write it in another language.
	format string
	args   []any
}

func (p *Problem) Error() string { return p.Message }

// In is the problem's message in lang.
func (p *Problem) In(lang string) string {
	if p.format == "" {
		return i18n.T(lang, p.Message)
	}
	return i18n.T(lang, p.format, p.args...)
}

// Recognised is what answers at an address, and the systems to add from it.
type Recognised struct {
	// Address is the site's address as it answers. Moved says it is on another host than the one
	// typed.
	Address string `json:"address"`
	Moved   bool   `json:"moved,omitempty"`
	// Says is one sentence, such as "This is a WordPress site with a shop."
	Says    string             `json:"says"`
	Systems []RecognisedSystem `json:"systems"`
}

// RecognisedSystem is one system to add from an address.
type RecognisedSystem struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	Logo string `json:"logo,omitempty"`
	// Here says its integration is on this computer; otherwise it is brought from the
	// marketplace first.
	Here bool `json:"here,omitempty"`
	// Set are the settings the address fills in.
	Set map[string]any `json:"set"`
	// SignIn is the type of its sign-in when one approval on the site's own page is all that is
	// left to do (contract.SignInWordPress or SignInNextcloud). Systems of the same Group are
	// served by the same approval.
	SignIn string `json:"sign_in,omitempty"`
	Group  string `json:"group,omitempty"`
	// SignInNote is one sentence by that button: what the sign-in can and can't do.
	SignInNote string `json:"sign_in_note,omitempty"`
	// Problem is why its button can't work at this site, in a sentence.
	Problem string `json:"problem,omitempty"`
	// Have is the name of the system already added for this address, or "".
	Have string `json:"have,omitempty"`
}

// Problemf makes a Problem.
func Problemf(status int, format string, a ...any) *Problem {
	return &Problem{Status: status, Message: fmt.Sprintf(format, a...), format: format, args: a}
}

// WorkflowsView is the control plane and person the MCP workflow tools act as.
type WorkflowsView struct {
	Set        bool   `json:"set"`
	URL        string `json:"url,omitempty"`
	DefaultURL string `json:"default_url,omitempty"`
	Username   string `json:"username,omitempty"`
	// Problem says why runs cannot start with the stored token, or is "".
	Problem string `json:"problem,omitempty"`
}

// LocalModelView is the model that summarises free text, never its API key.
type LocalModelView struct {
	Set      bool   `json:"set"`
	URL      string `json:"url,omitempty"`
	Model    string `json:"model,omitempty"`
	HasKey   bool   `json:"has_key,omitempty"`
	TimeoutS int    `json:"timeout_s,omitempty"`
	// Sample and Tried are the invented text the model was just tried with and what the AI
	// would get from it; TookMS is how long that took. Empty unless the model was just saved.
	Sample string `json:"sample,omitempty"`
	Tried  any    `json:"tried,omitempty"`
	TookMS int64  `json:"took_ms,omitempty"`
}

// LocalModelEdit sets the local model; an empty Key keeps the stored one for the same URL. Off
// forgets the model.
type LocalModelEdit struct {
	URL      string `json:"url"`
	Model    string `json:"model"`
	Key      string `json:"key"`
	TimeoutS int    `json:"timeout_s"`
	Off      bool   `json:"off"`
}

// LocalModelSetupView is what setting up a model on this machine would use, and how the setup
// goes.
type LocalModelSetupView struct {
	// MemoryGB is the machine's memory, 0 when unknown.
	MemoryGB float64 `json:"memory_gb"`
	// Apps are the programs that run models, and whether each is running.
	Apps []LocalModelApp `json:"apps"`
	// Choices are the models offered, smallest first.
	Choices []LocalModelChoice `json:"choices"`
	// Job is the setup running or last run while the Client runs; nil when there was none.
	Job *LocalModelJob `json:"job,omitempty"`
	// Model is the local model setting.
	Model LocalModelView `json:"model"`
	// Summaries is whether free text is summarised by default.
	Summaries bool `json:"summaries"`
}

// LocalModelApp is a program that runs models on this machine.
type LocalModelApp struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Running bool     `json:"running"`
	Models  []string `json:"models,omitempty"`
	// Download is the page the app is downloaded from.
	Download string `json:"download,omitempty"`
}

// LocalModelChoice is a model offered for summaries.
type LocalModelChoice struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	SizeGB      float64 `json:"size_gb"`
	Recommended bool    `json:"recommended,omitempty"`
	// Installed lists the ids of the running apps that already have the model.
	Installed []string `json:"installed,omitempty"`
}

// LocalModelJob is one setup: its phase is download, test, done, failed or cancelled.
type LocalModelJob struct {
	App     string `json:"app"`
	AppName string `json:"app_name"`
	Choice  string `json:"choice"`
	Name    string `json:"name"`
	Phase   string `json:"phase"`
	Done    int64  `json:"done"`
	Total   int64  `json:"total"`
	// Problem says why the setup failed, and Detail is the technical text behind it, or "". Note is
	// what the person should know once it is done.
	Problem string `json:"problem,omitempty"`
	Detail  string `json:"detail,omitempty"`
	Note    string `json:"note,omitempty"`
	// Sample and Tried are the invented text the model was tried with and what the AI would get.
	Sample string `json:"sample,omitempty"`
	Tried  any    `json:"tried,omitempty"`
}

// LocalModelSetupEdit starts a setup: the app's id and the choice's id.
type LocalModelSetupEdit struct {
	App    string `json:"app"`
	Choice string `json:"choice"`
}

// WorkflowsEdit sets the control plane and token; an empty Token keeps the stored one.
type WorkflowsEdit struct {
	URL   string `json:"url"`
	Token string `json:"token"`
}

// Recommendation is a next step the Client suggests: a message and one button to the fix.
type Recommendation = advice.Item

// RecommendationsView lists the recommendations, the most important first.
type RecommendationsView struct {
	Items []Recommendation `json:"items"`
}

// PauseState says whether AI access is paused on this machine.
type PauseState struct {
	Paused bool `json:"paused"`
}

type SuggestionAnswer struct {
	Connection string `json:"connection"`
	Field      string `json:"field"`
	Answer     string `json:"answer"`
}
