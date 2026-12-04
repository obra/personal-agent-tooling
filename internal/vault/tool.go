package vault

import (
	"errors"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/obra/personal-agent-tooling/internal/coscore"
)

// NewTool wires the cos-vault CLI. Mutating verbs are gated by the
// dispatcher (no --yes/--dry-run means approval_required); each verb
// declares its flags so unknown flags are usage errors, not silent drops.
func NewTool() *coscore.Tool {
	tool := &coscore.Tool{
		Name:  "cos-vault",
		About: "Work with an Obsidian vault: sync, search, read, and write notes following the vault's conventions.",
	}
	tool.GlobalFlags = []coscore.FlagSpec{{Name: "--vault", TakesValue: true}}
	tool.Commands = []*coscore.Verb{
		{Name: "sync", Class: coscore.MachineVerb, About: "run the vault sync (ob sync)",
			Run: runSync},
		{Name: "sync-status", Class: coscore.MachineVerb, About: "print the sync configuration (read-only)",
			Run: runSyncStatus},
	}
	note := &coscore.Resource{Name: "note", About: "notes"}
	note.Verbs = []*coscore.Verb{
		{Name: "search", Class: coscore.MachineVerb, About: "search notes (ripgrep)",
			Flags: []coscore.FlagSpec{{Name: "--max", TakesValue: true}},
			Run:   runNoteSearch},
		{Name: "read", Class: coscore.ReadingVerb, About: "read one note by name or path",
			Run: runNoteRead},
		{Name: "create", Class: coscore.MachineVerb, About: "create a note with canonical front matter (--yes or --dry-run)",
			Mutating: true,
			Flags: []coscore.FlagSpec{
				{Name: "--title", TakesValue: true}, {Name: "--type", TakesValue: true},
				{Name: "--status", TakesValue: true}, {Name: "--date", TakesValue: true},
				{Name: "--tags", TakesValue: true}, {Name: "--related", TakesValue: true},
				{Name: "--body", TakesValue: true}, {Name: "--stdin"},
			},
			Run: runNoteCreate},
		{Name: "update", Class: coscore.MachineVerb, About: "update front matter or append under a heading (--yes or --dry-run)",
			Mutating: true,
			Flags: []coscore.FlagSpec{
				{Name: "--set", TakesValue: true}, {Name: "--set-list", TakesValue: true},
				{Name: "--add-related", TakesValue: true}, {Name: "--under", TakesValue: true},
				{Name: "--line", TakesValue: true},
			},
			Run: runNoteUpdate},
	}
	daily := &coscore.Resource{Name: "daily", About: "daily notes"}
	daily.Verbs = []*coscore.Verb{
		{Name: "append", Class: coscore.MachineVerb, About: "append a timestamped line to today's (or --date's) daily note (--yes)",
			Mutating: true,
			Flags:    []coscore.FlagSpec{{Name: "--date", TakesValue: true}, {Name: "--time", TakesValue: true}},
			Run:      runDailyAppend},
	}
	auth := &coscore.Resource{Name: "auth", About: "Obsidian Sync account"}
	auth.Verbs = []*coscore.Verb{
		{Name: "status", Class: coscore.MachineVerb, About: "probe whether vault sync is working",
			Run: runAuthStatus},
		{Name: "login", Class: coscore.MachineVerb, About: "how to log in to Obsidian Sync (interactive)",
			Run: runAuthLogin},
		{Name: "logout", Class: coscore.MachineVerb, About: "how to log out of Obsidian Sync (interactive)",
			Run: runAuthLogout},
	}
	tool.Resources = []*coscore.Resource{note, daily}
	tool.Auth = auth
	tool.Doctor = runDoctor
	return tool
}

// resolveVaultRoot resolves the vault root: --vault flag > COS_VAULT_PATH
// env > config vault_path. One resolver, one precedence, for verbs and
// doctor alike.
func resolveVaultRoot(rc *coscore.RunContext) (string, *coscore.CLIError) {
	root := rc.ToolFlag("--vault")
	if root == "" {
		root = os.Getenv("COS_VAULT_PATH")
	}
	if root == "" {
		if v, ok := rc.Config.Get("vault_path"); ok {
			if s, ok := v.(string); ok {
				root = s
			}
		}
	}
	if root == "" {
		return "", &coscore.CLIError{
			Code:     "config_missing",
			ExitCode: coscore.ExitError,
			Message:  "vault path is not configured",
			Hint:     "cos-vault config set vault_path <path>, or pass --vault, or set COS_VAULT_PATH",
		}
	}
	return root, nil
}

// vaultFromRC applies the config layer on top of the resolved root.
func vaultFromRC(rc *coscore.RunContext) (*Vault, *coscore.CLIError) {
	root, cerr := resolveVaultRoot(rc)
	if cerr != nil {
		return nil, cerr
	}
	return &Vault{
		Root:        root,
		DailyFolder: rc.Config.GetString("daily_folder"),
		ObBin:       rc.Config.GetString("ob_bin"),
		RgBin:       rc.Config.GetString("rg_bin"),
	}, nil
}

// translateError maps domain errors to contract errors.
func translateError(err error) error {
	if err == nil {
		return nil
	}
	var amb *AmbiguityError
	if errors.As(err, &amb) {
		return &coscore.CLIError{Code: "ambiguous_note", ExitCode: coscore.ExitError,
			Message: err.Error(), Hint: "use the full path or a more specific name"}
	}
	if errors.Is(err, ErrNoteNotFound) {
		return &coscore.CLIError{Code: "not_found", ExitCode: coscore.ExitError,
			Message: err.Error(), Hint: "find the right note with: cos-vault note search <query>"}
	}
	if errors.Is(err, ErrNoteExists) {
		return &coscore.CLIError{Code: "already_exists", ExitCode: coscore.ExitError,
			Message: err.Error(), Hint: "choose a different path, or use note update"}
	}
	if errors.Is(err, ErrHeadingNotFound) {
		return &coscore.CLIError{Code: "heading_not_found", ExitCode: coscore.ExitError,
			Message: err.Error(), Hint: "create the heading first (note update), or pick an existing section"}
	}
	return err
}

func usageErr(msg string) *coscore.CLIError {
	return &coscore.CLIError{Code: "usage", ExitCode: coscore.ExitUsage, Message: msg}
}

func runNoteSearch(rc *coscore.RunContext, _ []string) error {
	v, cerr := vaultFromRC(rc)
	if cerr != nil {
		return cerr
	}
	if len(rc.Args) == 0 || strings.TrimSpace(rc.Args[0]) == "" {
		return usageErr("note search needs a query")
	}
	query := rc.Args[0]
	// extra positionals are joined into the query (shell splitting repair)
	if len(rc.Args) > 1 {
		query = strings.Join(rc.Args, " ")
	}
	max := 0
	if rc.HasFlag("--max") {
		n, err := strconv.Atoi(rc.FlagOnce("--max"))
		if err != nil || n < 1 {
			return usageErr("--max must be a positive number")
		}
		max = n
	}
	matches, truncated, err := v.Search(query, max)
	if err != nil {
		return &coscore.CLIError{Code: "search_failed", ExitCode: coscore.ExitError, Message: err.Error()}
	}
	if matches == nil {
		matches = []Match{} // zero results is an empty array, never null
	}
	return rc.EmitEnvelope(matches, &coscore.Meta{Count: len(matches), Truncated: truncated})
}

func runNoteRead(rc *coscore.RunContext, _ []string) error {
	v, cerr := vaultFromRC(rc)
	if cerr != nil {
		return cerr
	}
	if len(rc.Args) == 0 {
		return usageErr("note read needs a note name or path")
	}
	rel, err := v.ResolveNote(rc.Args[0])
	if err != nil {
		return translateError(err)
	}
	note, err := v.ReadNote(rel)
	if err != nil {
		return translateError(err)
	}
	if rc.Format == coscore.FormatJSON {
		return rc.EmitEnvelope(note.EnvelopeData(), nil)
	}
	return rc.EmitText(note.RenderText())
}

func runNoteCreate(rc *coscore.RunContext, _ []string) error {
	v, cerr := vaultFromRC(rc)
	if cerr != nil {
		return cerr
	}
	if len(rc.Args) == 0 {
		return usageErr("note create needs a path, e.g. Concepts/New Note.md")
	}
	body := rc.FlagOnce("--body")
	if rc.HasFlag("--stdin") {
		raw, err := io.ReadAll(rc.Stdin)
		if err != nil {
			return err
		}
		if body != "" {
			body += "\n"
		}
		body += string(raw)
	}
	p := CreateParams{
		RelPath: rc.Args[0],
		Title:   rc.FlagOnce("--title"),
		Date:    rc.FlagOnce("--date"),
		Type:    rc.FlagOnce("--type"),
		Status:  rc.FlagOnce("--status"),
		Related: rc.FlagAll("--related"),
		Body:    body,
	}
	if p.Date == "" {
		p.Date = time.Now().Format("2006-01-02")
	}
	if t := rc.FlagOnce("--tags"); t != "" {
		p.Tags = strings.Split(t, ",")
	}
	if rc.DryRun {
		content, err := v.DryRunCreate(p)
		if err != nil {
			return translateError(err)
		}
		return rc.EmitEnvelope(map[string]any{
			"dry_run": true, "rel_path": rc.Args[0], "content": string(content),
		}, nil)
	}
	if _, err := v.CreateNote(p); err != nil {
		return translateError(err)
	}
	return rc.EmitEnvelope(map[string]any{"rel_path": rc.Args[0], "created": true}, nil)
}

func runNoteUpdate(rc *coscore.RunContext, _ []string) error {
	v, cerr := vaultFromRC(rc)
	if cerr != nil {
		return cerr
	}
	if len(rc.Args) == 0 {
		return usageErr("note update needs a note name or path")
	}
	if !rc.HasFlag("--set") && !rc.HasFlag("--set-list") && !rc.HasFlag("--add-related") && !rc.HasFlag("--line") {
		return usageErr("note update needs at least one of --set, --set-list, --add-related, or --line (with --under)")
	}
	rel, err := v.ResolveNote(rc.Args[0])
	if err != nil {
		return translateError(err)
	}
	p := UpdateParams{Sets: map[string]string{}, SetLists: map[string][]string{}}
	for _, kv := range rc.FlagAll("--set") {
		k, val, ok := strings.Cut(kv, "=")
		if !ok || k == "" {
			return usageErr("--set takes key=value, got " + kv)
		}
		p.Sets[k] = val
	}
	for _, kv := range rc.FlagAll("--set-list") {
		k, val, ok := strings.Cut(kv, "=")
		if !ok || k == "" {
			return usageErr("--set-list takes key=v1,v2, got " + kv)
		}
		p.SetLists[k] = strings.Split(val, ",")
	}
	if adds := rc.FlagAll("--add-related"); len(adds) > 0 {
		p.AddToList = map[string][]string{"related": adds}
	}
	if rc.HasFlag("--line") {
		p.AppendHeading = rc.FlagOnce("--under")
		p.AppendLine = rc.FlagOnce("--line")
		if p.AppendLine != "" && p.AppendHeading == "" {
			return usageErr("--line also needs --under <heading>")
		}
	}
	if rc.DryRun {
		content, err := v.DryRunUpdate(rel, p)
		if err != nil {
			return translateError(err)
		}
		return rc.EmitEnvelope(map[string]any{"dry_run": true, "rel_path": rel, "content": string(content)}, nil)
	}
	if _, err := v.UpdateNote(rel, p); err != nil {
		return translateError(err)
	}
	return rc.EmitEnvelope(map[string]any{"rel_path": rel, "updated": true}, nil)
}

func runDailyAppend(rc *coscore.RunContext, _ []string) error {
	v, cerr := vaultFromRC(rc)
	if cerr != nil {
		return cerr
	}
	if len(rc.Args) == 0 {
		return usageErr("daily append needs the line text")
	}
	date := rc.FlagOnce("--date")
	if date == "" {
		date = time.Now().Format("2006-01-02")
	}
	clock := rc.FlagOnce("--time")
	if clock == "" {
		clock = time.Now().Format("15:04")
	}
	text := strings.Join(rc.Args, " ")
	rel := v.DailyNotePath(date)
	if rc.DryRun {
		return rc.EmitEnvelope(map[string]any{
			"dry_run": true, "rel_path": rel, "line": dailyLine(clock, text),
		}, nil)
	}
	if _, err := v.DailyAppend(date, clock, text); err != nil {
		return translateError(err)
	}
	return rc.EmitEnvelope(map[string]any{"rel_path": rel, "appended": dailyLine(clock, text)}, nil)
}

func runSync(rc *coscore.RunContext, _ []string) error {
	v, cerr := vaultFromRC(rc)
	if cerr != nil {
		return cerr
	}
	res, err := v.Sync()
	if err != nil {
		return translateSyncError(err)
	}
	return rc.EmitEnvelope(res, nil)
}

func runSyncStatus(rc *coscore.RunContext, _ []string) error {
	v, cerr := vaultFromRC(rc)
	if cerr != nil {
		return cerr
	}
	out, err := v.SyncStatus()
	if err != nil {
		return translateSyncError(err)
	}
	return rc.EmitEnvelope(map[string]string{"status": out}, nil)
}

// translateSyncError maps SyncFailure to the contract: known permanent
// causes exit 1 with their own codes; anything else is a transient upstream
// failure (exit 4, retryable, not idempotent-safe).
func translateSyncError(err error) error {
	sf, ok := err.(*SyncFailure)
	if !ok {
		return err
	}
	if sf.Kind == SyncLocked {
		return &coscore.CLIError{Code: "sync_locked", ExitCode: coscore.ExitError,
			Message: "vault sync is locked: " + sf.Output, Hint: sf.Hint}
	}
	if sf.Kind == SyncObMissing {
		return &coscore.CLIError{Code: "ob_missing", ExitCode: coscore.ExitError,
			Message: sf.Output, Hint: sf.Hint}
	}
	return &coscore.CLIError{Code: "transient_upstream", ExitCode: coscore.ExitTransient,
		Message: "vault sync failed: " + sf.Output, Hint: sf.Hint,
		Retryable: true, Idempotent: false}
}

func runAuthStatus(rc *coscore.RunContext, _ []string) error {
	v, cerr := vaultFromRC(rc)
	if cerr != nil {
		return cerr
	}
	out, err := v.SyncStatus()
	if err != nil {
		// Report the true failure, never a blanket auth claim: a locked
		// vault is not an auth problem.
		if _, ok := err.(*SyncFailure); ok {
			return translateSyncError(err)
		}
		return err
	}
	return rc.EmitEnvelope(map[string]any{"sync_working": true, "detail": out}, nil)
}

func runAuthLogin(rc *coscore.RunContext, _ []string) error {
	return &coscore.CLIError{Code: "auth_login_interactive", ExitCode: coscore.ExitAuth,
		Message: "Obsidian Sync login is interactive",
		Hint:    "run `ob login` in a terminal, then `cos-vault auth status`"}
}

func runAuthLogout(rc *coscore.RunContext, _ []string) error {
	return &coscore.CLIError{Code: "auth_logout_interactive", ExitCode: coscore.ExitAuth,
		Message: "Obsidian Sync logout is interactive",
		Hint:    "run `ob logout` in a terminal"}
}
