package coscore

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
)

// Format selects the output channel.
type Format int

const (
	FormatJSON Format = iota
	FormatText
)

// VerbClass sets the default format for a verb: machine verbs feed the next
// command and default to JSON; reading verbs are about to be comprehended and
// default to text.
type VerbClass int

const (
	MachineVerb VerbClass = iota
	ReadingVerb
)

// SpillThreshold is the payload size above which output spills to a file and
// the envelope carries meta.output_file (~64 KiB per the contract).
const SpillThreshold = 64 * 1024

// Verb is one action of one resource. Mutating verbs are gated by the
// dispatcher: they refuse to run without --yes or --dry-run. Flags declares
// the verb's own flags; any other --flag on the verb's args is a usage error.
type Verb struct {
	Name     string
	Class    VerbClass
	About    string
	Mutating bool
	Flags    []FlagSpec
	MinArgs  int // dispatcher rejects fewer args (usage error)
	MaxArgs  int // dispatcher rejects more args; 0 means unbounded
	Run      func(rc *RunContext, args []string) error
}

// Resource is one noun of the tool grammar.
type Resource struct {
	Name  string
	About string
	Verbs []*Verb
}

// Tool is one cos CLI. Auth, if set, carries the auth lifecycle verbs
// (status|login|logout); doctor, if set, returns the tool's health checks.
type Tool struct {
	Name  string
	About string
	// MutatingAbout names what mutations touch, for the approval gate's
	// wording ("writes to the vault", "modifies mail or calendar").
	MutatingAbout string
	Auth          *Resource
	Doctor        func(rc *RunContext) ([]Check, error)
	Config        *Config
	// Commands are tool-specific bare subcommands (like `cos-obsidian-vault sync`),
	// dispatched before resources and listed in usage.
	Commands []*Verb
	// GlobalFlags are tool-specific flags (like `--vault <path>`) that may
	// appear anywhere on the command line; the dispatcher collects them so
	// resource names never collide with them.
	GlobalFlags []FlagSpec
	Resources   []*Resource
}

// FlagSpec declares one flag: its name and whether it takes a value.
type FlagSpec struct {
	Name       string
	TakesValue bool
}

// RunIO carries the process streams; nil fields fall back to the real ones.
type RunIO struct {
	Stdout io.Writer
	Stderr io.Writer
	Stdin  io.Reader
}

// RunContext is what a verb sees: streams, resolved format, global flags,
// and the tool's config layer.
type RunContext struct {
	Tool    *Tool
	Config  *Config
	Stdout  io.Writer
	Stderr  io.Writer
	Stdin   io.Reader
	Format  Format
	Command string
	Account string
	Yes     bool
	DryRun  bool
	Args    []string

	toolFlags map[string]string
	verbFlags map[string][]string
}

// ToolFlag returns the value a tool-declared global flag was given, "" when
// absent.
func (rc *RunContext) ToolFlag(name string) string {
	return rc.toolFlags[name]
}

// FlagOnce returns the last value given for a declared verb flag, "" when
// absent.
func (rc *RunContext) FlagOnce(name string) string {
	vs := rc.verbFlags[name]
	if len(vs) == 0 {
		return ""
	}
	return vs[len(vs)-1]
}

// FlagAll returns every value given for a declared verb flag.
func (rc *RunContext) FlagAll(name string) []string {
	return rc.verbFlags[name]
}

// HasFlag reports whether a declared verb flag was given.
func (rc *RunContext) HasFlag(name string) bool {
	return len(rc.verbFlags[name]) > 0
}

// Tool.Run is the dispatcher: it parses global flags, routes lifecycle
// subcommands, and runs resource verbs, translating errors into the
// contract's exit codes and output shapes. It returns the exit code.
func (t *Tool) Run(rio *RunIO, argv ...string) int {
	if rio == nil {
		rio = &RunIO{}
	}
	rc := &RunContext{
		Tool:   t,
		Stdout: rio.Stdout,
		Stderr: rio.Stderr,
		Stdin:  rio.Stdin,
		Format: -1, // unset: resolved per verb
	}
	if rc.Stdout == nil {
		rc.Stdout = os.Stdout
	}
	if rc.Stderr == nil {
		rc.Stderr = os.Stderr
	}
	if rc.Stdin == nil {
		rc.Stdin = os.Stdin
	}

	rest, ferr := splitGlobals(rc, argv)
	if ferr != nil {
		return t.fail(rc, ferr)
	}

	cfg, err := LoadConfig(t.Name)
	if err != nil {
		return t.fail(rc, &CLIError{Code: "config_invalid", ExitCode: ExitError, Message: err.Error(), Hint: "fix or remove the config file and rerun"})
	}
	rc.Config = cfg

	if len(rest) == 0 {
		fmt.Fprint(rc.Stderr, t.Usage())
		return ExitUsage
	}
	head := rest[0]
	args := rest[1:]
	if head == "help" {
		fmt.Fprint(rc.Stdout, t.Usage())
		return ExitOK
	}
	if head == "config" {
		return t.runConfig(rc, args)
	}
	if head == "schema" {
		return t.runSchema(rc)
	}
	if head == "doctor" {
		return t.runDoctor(rc)
	}
	if head == "auth" && t.Auth != nil {
		return t.runResource(rc, t.Auth, "auth", args)
	}
	for _, cmd := range t.Commands {
		if cmd.Name == head {
			return t.runVerb(rc, cmd, t.Name+" "+head, args)
		}
	}
	for _, res := range t.Resources {
		if res.Name == head {
			return t.runResource(rc, res, head, args)
		}
	}
	fmt.Fprintf(rc.Stderr, "unknown resource %q for %s\n\n%s", head, t.Name, t.Usage())
	return ExitUsage
}

// splitGlobals pulls the contract's global flags and the tool's declared
// globals out of argv wherever they appear, and returns the remaining args.
// Unknown tokens pass through to the verb layer, which rejects unknown flags.
// TTY detection never switches format.
func splitGlobals(rc *RunContext, argv []string) ([]string, *CLIError) {
	specs := append([]FlagSpec{
		{Name: "--json"}, {Name: "--yes"}, {Name: "--dry-run"},
		{Name: "--format", TakesValue: true}, {Name: "--account", TakesValue: true},
	}, rc.Tool.GlobalFlags...)
	if rc.toolFlags == nil {
		rc.toolFlags = map[string]string{}
	}
	// Unknown tokens stay in rest, in their original positions: they are
	// verb flags or names the later layers own.
	rest, flags, _, uerr := splitArgs(argv, specs)
	if uerr != nil {
		return nil, uerr
	}
	for name, vs := range flags {
		switch name {
		case "--json":
			rc.Format = FormatJSON
		case "--yes":
			rc.Yes = true
		case "--dry-run":
			rc.DryRun = true
		case "--format":
			switch vs[0] {
			case "json":
				rc.Format = FormatJSON
			case "text":
				rc.Format = FormatText
			default:
				return nil, &CLIError{Code: "usage", ExitCode: ExitUsage,
					Message: fmt.Sprintf("unknown --format %q", vs[0]), Hint: "--format json|text"}
			}
		case "--account":
			rc.Account = vs[0]
		default:
			rc.toolFlags[name] = vs[0]
		}
	}
	return rest, nil
}

// splitArgs walks args once, consuming declared flags (inline --name=value,
// value flags eating the next token, boolean flags) and leaving every other
// token in rest in its original order. Tokens that look like undeclared
// --flags are also listed in unknown so verb dispatch can reject them.
func splitArgs(args []string, specs []FlagSpec) (rest []string, flags map[string][]string, unknown []string, uerr *CLIError) {
	takesValue := map[string]bool{}
	declared := map[string]bool{}
	for _, f := range specs {
		declared[f.Name] = true
		takesValue[f.Name] = f.TakesValue
	}
	flags = map[string][]string{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "--") {
			rest = append(rest, a)
			continue
		}
		name, inline, hasInline := strings.Cut(a, "=")
		if !declared[name] {
			rest = append(rest, a)
			unknown = append(unknown, a)
			continue
		}
		if hasInline {
			flags[name] = append(flags[name], inline)
			continue
		}
		if takesValue[name] {
			if i+1 >= len(args) {
				return nil, nil, nil, &CLIError{Code: "usage", ExitCode: ExitUsage, Message: name + " needs a value"}
			}
			i++
			flags[name] = append(flags[name], args[i])
			continue
		}
		flags[name] = append(flags[name], "true")
	}
	return rest, flags, unknown, nil
}

func (t *Tool) runResource(rc *RunContext, res *Resource, resName string, args []string) int {
	if len(args) == 0 {
		fmt.Fprintf(rc.Stderr, "missing verb for %s %s\n\n%s", t.Name, resName, t.Usage())
		return ExitUsage
	}
	verbName := args[0]
	for _, v := range res.Verbs {
		if v.Name == verbName {
			return t.runVerb(rc, v, fmt.Sprintf("%s %s %s", t.Name, resName, verbName), args[1:])
		}
	}
	fmt.Fprintf(rc.Stderr, "unknown verb %q for resource %q\n\n%s", verbName, resName, t.Usage())
	return ExitUsage
}

// runVerb dispatches one verb end to end: parse its declared flags (unknown
// --flags are usage errors, never silently absorbed), enforce the approval
// gate on mutating verbs, resolve the default format, and run.
func (t *Tool) runVerb(rc *RunContext, v *Verb, command string, args []string) int {
	rc.Command = command
	positional, flags, unknown, uerr := splitArgs(args, v.Flags)
	if uerr != nil {
		return t.fail(rc, uerr)
	}
	if len(unknown) > 0 {
		return t.fail(rc, &CLIError{Code: "usage", ExitCode: ExitUsage,
			Message: fmt.Sprintf("unknown flag %s", strings.Join(unknown, " ")),
			Hint:    "check " + t.Name + " schema for this verb's flags"})
	}
	if len(positional) < v.MinArgs {
		return t.fail(rc, &CLIError{Code: "usage", ExitCode: ExitUsage,
			Message: fmt.Sprintf("%s needs %d argument(s), got %d", command, v.MinArgs, len(positional)),
			Hint:    "see " + t.Name + " schema"})
	}
	if v.MaxArgs > 0 && len(positional) > v.MaxArgs {
		return t.fail(rc, &CLIError{Code: "usage", ExitCode: ExitUsage,
			Message: fmt.Sprintf("%s takes %d argument(s), got %d", command, v.MaxArgs, len(positional)),
			Hint:    "quote multi-word values"})
	}
	rc.verbFlags = flags
	rc.Args = positional
	if rc.Format < 0 {
		if v.Class == ReadingVerb {
			rc.Format = FormatText
		} else {
			rc.Format = FormatJSON
		}
	}
	if v.Mutating && !rc.Yes && !rc.DryRun {
		noun := t.MutatingAbout
		if noun == "" {
			noun = "modifies state"
		}
		return t.fail(rc, &CLIError{Code: "approval_required", ExitCode: ExitError,
			Message: command + " " + noun + "; review first",
			Hint:    "run with --dry-run to preview, then --yes to write"})
	}
	if err := v.Run(rc, positional); err != nil {
		return t.fail(rc, err)
	}
	return ExitOK
}

// fail translates a verb error into the contract's output and exit code.
// Usage errors follow the argparse convention: prose on stderr, exit 2, even
// in JSON mode — the exit code is the machine signal for a bad invocation.
func (t *Tool) fail(rc *RunContext, err error) int {
	cliErr, ok := err.(*CLIError)
	if !ok {
		cliErr = &CLIError{Code: "internal_error", ExitCode: ExitError, Message: err.Error()}
	}
	if rc.Format == FormatText || cliErr.ExitCode == ExitUsage {
		fmt.Fprintf(rc.Stderr, "error (%s): %s\n", cliErr.Code, cliErr.Message)
		if cliErr.Hint != "" {
			fmt.Fprintf(rc.Stderr, "hint: %s\n", cliErr.Hint)
		}
		if cliErr.ActionURL != "" {
			fmt.Fprintf(rc.Stderr, "next step: %s\n", cliErr.ActionURL)
		}
		return cliErr.ExitCode
	}
	writeJSON(rc.Stdout, NewErrorEnvelope(rc.Command, cliErr))
	return cliErr.ExitCode
}

func writeJSON(w io.Writer, v any) {
	raw, err := json.Marshal(v)
	if err != nil {
		return
	}
	fmt.Fprintln(w, string(raw))
}

// EmitEnvelope writes a machine payload: JSON envelope in json mode, generic
// labeled lines in text mode. Spills oversized payloads to a file.
func (rc *RunContext) EmitEnvelope(data any, meta *Meta) error {
	if rc.Format == FormatJSON {
		env := NewEnvelope(rc.Command, data, meta)
		if env.Account == "" {
			env.Account = rc.Account
		}
		raw, err := json.Marshal(env)
		if err != nil {
			return err
		}
		if len(raw) > SpillThreshold {
			// Spill the payload itself, not the envelope: the envelope stays
			// on stdout as the machine summary, meta.output_file points at the
			// big content. String payloads spill as their raw text — the file
			// is the content channel, never JSON-quoted prose.
			var payload []byte
			ext := "json"
			if s, isString := data.(string); isString {
				payload = []byte(s)
				ext = "txt"
			} else {
				payload, err = json.Marshal(data)
				if err != nil {
					return err
				}
			}
			file, err := rc.spill(payload, ext)
			if err != nil {
				return err
			}
			if meta == nil {
				meta = &Meta{}
			}
			meta.OutputFile = file
			env.Meta = meta
			env.Data = nil
			raw, _ = json.Marshal(env)
		}
		fmt.Fprintln(rc.Stdout, string(raw))
		return nil
	}
	return rc.emitTextData(data, meta)
}

// EmitText writes a reading-verb payload: rendered text in text mode, the
// text carried in the envelope's data field in json mode. Spills oversized
// payloads to a file.
func (rc *RunContext) EmitText(s string) error {
	if rc.Format == FormatText {
		if len(s) > SpillThreshold {
			file, err := rc.spill([]byte(s), "txt")
			if err != nil {
				return err
			}
			fmt.Fprintf(rc.Stdout, "output_file: %s\n", file)
			return nil
		}
		fmt.Fprint(rc.Stdout, ensureTrailingNewline(s))
		return nil
	}
	return rc.EmitEnvelope(s, nil)
}

// emitTextData renders machine data as stable labeled lines for text mode.
func (rc *RunContext) emitTextData(data any, meta *Meta) error {
	// Typed slices and structs (e.g. []vault.Match) would fall to the default
	// branch and print raw JSON — the one thing text mode must never do.
	// Round-trip through any so the shaped cases handle them.
	switch data.(type) {
	case nil, string, []any, []map[string]any, map[string]any:
	default:
		if raw, err := json.Marshal(data); err == nil {
			var reshaped any
			if json.Unmarshal(raw, &reshaped) == nil {
				data = reshaped
			}
		}
	}
	switch v := data.(type) {
	case nil:
		// no payload; doctor/config render their own text
	case []any:
		for _, item := range v {
			fmt.Fprintln(rc.Stdout, renderTextValue(item))
		}
	case []map[string]any:
		for _, item := range v {
			fmt.Fprintln(rc.Stdout, renderTextValue(item))
		}
	case map[string]any:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(rc.Stdout, "%s: %s\n", k, renderTextValue(v[k]))
		}
	default:
		fmt.Fprintln(rc.Stdout, renderTextValue(data))
	}
	if meta != nil && meta.Count > 0 {
		fmt.Fprintf(rc.Stdout, "count: %d\n", meta.Count)
	}
	return nil
}

func renderTextValue(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case map[string]any:
		parts := make([]string, 0, len(x))
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			parts = append(parts, k+"="+renderTextValue(x[k]))
		}
		return strings.Join(parts, " ")
	default:
		raw, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprint(v)
		}
		return string(raw)
	}
}

// spill writes an oversized payload to the tool's outputs directory and
// returns the file path.
func (rc *RunContext) spill(raw []byte, ext string) (string, error) {
	dir := OutputDir(rc.Tool.Name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", &CLIError{Code: "output_spill_failed", ExitCode: ExitError,
			Message: err.Error(), Hint: "check permissions on the cos config directory"}
	}
	path := fmt.Sprintf("%s/%d.%s", dir, timeNowNanos(), ext)
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		return "", &CLIError{Code: "output_spill_failed", ExitCode: ExitError, Message: err.Error()}
	}
	return path, nil
}

// Usage renders the tool's grammar for humans.
func (t *Tool) Usage() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Usage: %s <resource> <verb> [flags]\n\n%s\n\nCommands:\n", t.Name, t.About)
	for _, cmd := range t.Commands {
		fmt.Fprintf(&b, "  %-24s %s\n", cmd.Name, cmd.About)
	}
	for _, res := range t.Resources {
		for _, v := range res.Verbs {
			about := v.About
			if v.Class == ReadingVerb {
				about += " (text by default)"
			}
			fmt.Fprintf(&b, "  %s %s %-20s %s\n", res.Name, v.Name, "", about)
		}
	}
	if t.Auth != nil {
		fmt.Fprintf(&b, "\nLifecycle: auth")
		for _, v := range t.Auth.Verbs {
			fmt.Fprintf(&b, " %s", v.Name)
		}
		fmt.Fprintf(&b, " · config show|get|set · doctor · schema\n")
	}
	fmt.Fprintf(&b, "\nGlobal flags: --format json|text · --json · --account NAME · --yes · --dry-run")
	for _, f := range t.GlobalFlags {
		if f.TakesValue {
			fmt.Fprintf(&b, " · %s VALUE", f.Name)
		} else {
			fmt.Fprintf(&b, " · %s", f.Name)
		}
	}
	fmt.Fprintln(&b)
	return b.String()
}

// ensureTrailingNewline keeps the text channel clean: exactly one newline at
// the end of a payload, never zero.
func ensureTrailingNewline(s string) string {
	if strings.HasSuffix(s, "\n") {
		return s
	}
	return s + "\n"
}
