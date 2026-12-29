package appcli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"golang.org/x/term"
)

const usage = `Horizon App · remote capability client
  horizon-app init [--endpoint https://host/mcp] [--profile NAME]
                   [--token-env VAR | --store system|file] [--token-stdin]
  horizon-app auth login [--token-stdin --endpoint URL] | auth logout
  horizon-app profile list | profile use NAME
  horizon-app whoami | doctor
  horizon-app application list
  horizon-app capability list [--search TEXT] [--app ID] [--risk LEVEL] [--read-only]
  horizon-app capability get|schema NAME[@VERSION]
  horizon-app call NAME[@VERSION] [--input OBJECT | --file PATH | --stdin] [--key KEY]
  horizon-app invocation list [--limit N] | invocation get ID | invocation wait ID [--timeout 2m]

Global: --config PATH (default ./horizon-app.yaml), --profile NAME, --json, --jsonl
Environment credentials require VAR_ENDPOINT set to the exact trusted /mcp URL.
System store uses Windows DPAPI. File store writes a private user file.
Exit: 0 success, 1 error/failed, 2 usage, 3 requested/executing, 4 awaiting approval.
`

var safeCode = regexp.MustCompile("^[a-zA-Z_][a-zA-Z0-9_]{0,95}$")

type options struct {
	config, profile, endpoint, store, env, search, app, risk, input, file, key string
	tokenStdin, stdin, readonly, json, jsonl                                   bool
	limit                                                                      int
	timeout                                                                    time.Duration
}

func parse(args []string) (options, []string, error) {
	var o options
	fs := flag.NewFlagSet("horizon-app", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&o.config, "config", "horizon-app.yaml", "")
	fs.StringVar(&o.profile, "profile", "", "")
	fs.StringVar(&o.endpoint, "endpoint", "", "")
	fs.StringVar(&o.env, "token-env", "", "")
	fs.StringVar(&o.store, "store", "", "")
	fs.BoolVar(&o.tokenStdin, "token-stdin", false, "")
	fs.BoolVar(&o.json, "json", false, "")
	fs.BoolVar(&o.jsonl, "jsonl", false, "")
	fs.StringVar(&o.search, "search", "", "")
	fs.StringVar(&o.app, "app", "", "")
	fs.StringVar(&o.risk, "risk", "", "")
	fs.BoolVar(&o.readonly, "read-only", false, "")
	fs.StringVar(&o.input, "input", "", "")
	fs.StringVar(&o.file, "file", "", "")
	fs.BoolVar(&o.stdin, "stdin", false, "")
	fs.StringVar(&o.key, "key", "", "")
	fs.IntVar(&o.limit, "limit", 30, "")
	fs.DurationVar(&o.timeout, "timeout", 2*time.Minute, "")
	var words []string
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return o, nil, errors.New("unknown flag or invalid option; run horizon-app --help")
		}
		if fs.NArg() == 0 {
			break
		}
		words = append(words, fs.Arg(0))
		args = fs.Args()[1:]
	}
	if len(words) == 0 || len(words) > 3 {
		return o, nil, errors.New("invalid command")
	}
	cmd := words[0]
	if len(words) >= 2 {
		cmd += " " + words[1]
	}
	if strings.ContainsAny(words[0], " \t\r\n") || (len(words) == 3 && !slices.Contains([]string{"profile use", "capability get", "capability schema", "invocation get", "invocation wait"}, cmd)) {
		return o, nil, errors.New("invalid command")
	}
	var allowed []string
	switch {
	case cmd == "init":
		allowed = []string{"endpoint", "token-env", "store", "token-stdin"}
	case cmd == "auth login":
		allowed = []string{"token-stdin", "endpoint"}
	case cmd == "capability list":
		allowed = []string{"app", "read-only", "search", "risk"}
	case len(words) == 2 && words[0] == "call":
		allowed = []string{"stdin", "key", "input", "file"}
	case len(words) == 3 && words[0] == "invocation" && words[1] == "wait":
		allowed = []string{"timeout"}
	case cmd == "invocation list":
		allowed = []string{"limit"}
	case cmd == "auth logout", cmd == "profile list", cmd == "whoami", cmd == "doctor", cmd == "application list",
		len(words) == 3:
	default:
		return o, nil, errors.New("invalid command; run horizon-app --help")
	}
	var err error
	fs.Visit(func(f *flag.Flag) {
		if !slices.Contains([]string{"config", "profile", "json", "jsonl"}, f.Name) && !slices.Contains(allowed, f.Name) {
			err = fmt.Errorf("unexpected --%s", f.Name)
		}
		if f.Value.String() == "" {
			err = fmt.Errorf("empty --%s", f.Name)
		}
	})
	if o.json && o.jsonl || o.timeout <= 0 || o.tokenStdin && o.env != "" || o.stdin && (o.file != "" || o.input != "") || o.input != "" && o.file != "" {
		err = errors.New("conflicting options or invalid timeout")
	}
	return o, words, err
}

// Run keeps diagnostics out of the machine-readable result stream.
func Run(ctx context.Context, args []string, in io.Reader, out, diag io.Writer) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Fprint(out, usage)
		return 0
	}
	o, words, err := parse(args)
	if err != nil {
		fmt.Fprintln(diag, err)
		return 2
	}
	code, err := o.run(ctx, words, in, out, diag)
	if err != nil {
		fmt.Fprintln(diag, err)
		return 1
	}
	return code
}

func (o options) write(w io.Writer, v any) error {
	e := json.NewEncoder(w)
	e.SetEscapeHTML(false)
	if !o.json && !o.jsonl {
		e.SetIndent("", "  ")
	}
	return e.Encode(v)
}

func (o options) run(ctx context.Context, args []string, in io.Reader, out, diag io.Writer) (int, error) {
	cfg, err := readConfig(o.config)
	init := args[0] == "init"
	if init && os.IsNotExist(err) {
		cfg = config{Version: 1, Profiles: map[string]profile{}}
	} else if err != nil {
		return 1, err
	}
	name := o.profile
	if name == "" {
		name = cfg.Default
	}
	if args[0] == "profile" {
		if args[1] == "use" {
			if _, ok := cfg.Profiles[args[2]]; !ok {
				return 1, errors.New("profile not found")
			}
			cfg.Default = args[2]
			if err = cfg.save(o.config); err != nil {
				return 1, err
			}
		}
		return 0, o.write(out, map[string]any{"default": cfg.Default, "profiles": cfg.Profiles})
	}
	p, exists := cfg.Profiles[name]
	if init {
		if name == "" {
			name = "default"
		}
		if exists {
			return 1, errors.New("profile already exists; use auth login or another --profile")
		}
		if strings.TrimSpace(name) == "" {
			return 1, errors.New("missing profile name")
		}
		if o.endpoint == "" {
			if o.tokenStdin {
				return 1, errors.New("--endpoint required with --token-stdin")
			}
			fmt.Fprint(diag, "Endpoint (https://host/mcp): ")
			line, err := bufio.NewReader(in).ReadString('\n')
			if err != nil {
				return 1, errors.New("supply --endpoint https://host/mcp")
			}
			o.endpoint = strings.TrimSpace(line)
		}
		p = profile{Endpoint: o.endpoint, TokenEnv: o.env, Store: o.store}
		if p.Store == "" && p.TokenEnv == "" {
			p.Store = nativeStore
		}
		if err = p.validate(); err != nil {
			return 1, err
		}
	} else if !exists {
		return 1, errors.New("profile not found")
	}
	// Local credentials are independent even for two projects which have
	// profiles with identical names, accounts and endpoints.
	absolute, err := filepath.Abs(o.config)
	if err != nil {
		return 1, err
	}
	credential := absolute + "\x00" + name
	if args[0] == "auth" && args[1] == "logout" {
		return 0, p.forget(credential)
	}
	login := init || args[0] == "auth"
	if login && (o.tokenStdin || o.endpoint != "") && o.endpoint != p.Endpoint {
		return 1, errors.New("supply --endpoint matching the trusted profile URL before sending a token")
	}
	var token string
	if login && p.TokenEnv == "" {
		var b []byte
		if o.tokenStdin {
			b, err = io.ReadAll(io.LimitReader(in, 1024))
		} else if f, ok := in.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
			fmt.Fprintf(diag, "Token for %s (hidden): ", p.Endpoint)
			b, err = term.ReadPassword(int(f.Fd()))
			fmt.Fprintln(diag)
		} else {
			return 1, errors.New("use --token-stdin for noninteractive login")
		}
		token = strings.TrimSpace(string(b))
	} else {
		if o.tokenStdin {
			return 1, errors.New("tokenEnv is configured; use the named environment variable")
		}
		token, err = p.token(credential)
	}
	if err != nil {
		return 1, err
	}
	if !tokenPattern.MatchString(token) {
		return 1, errors.New("invalid Horizon token format")
	}
	client, err := connect(ctx, p, token)
	if err != nil {
		return 1, err
	}
	defer client.session.Close()
	if !init && client.who != p.Identity {
		return 1, errors.New("remote tenant, account or identity binding differs from profile; operation stopped")
	}
	if login {
		p.Identity = client.who
		if p.TokenEnv == "" {
			if err = p.remember(credential, token); err != nil {
				return 1, err
			}
		}
		if init {
			cfg.Profiles[name] = p
			if cfg.Default == "" {
				cfg.Default = name
			}
			if err = cfg.save(o.config); err != nil {
				return 1, err
			}
		}
	}
	switch args[0] {
	case "init", "auth", "whoami":
		return 0, o.write(out, client.who)
	case "doctor":
		return 0, o.write(out, map[string]any{"profile": name, "endpoint": p.Endpoint, "identity": client.who, "versions": len(client.catalog)})
	case "application":
		return 0, o.applications(out, client.catalog)
	case "capability":
		if args[1] == "list" {
			return 0, o.list(out, client.catalog)
		}
		d, err := client.resolve(args[2])
		if err != nil {
			return 1, err
		}
		if args[1] == "schema" {
			return 0, o.write(out, d.Input)
		}
		return 0, o.write(out, d)
	case "call":
		d, err := client.resolve(args[1])
		if err != nil {
			return 1, err
		}
		input, err := o.readInput(in)
		if err != nil {
			return 1, err
		}
		raw, r, err := client.invoke(ctx, d, input, o.key)
		if raw != nil {
			if e := o.write(out, raw); e != nil {
				return 1, e
			}
		}
		if err != nil {
			return 1, err
		}
		return statusCode(r.Status), nil
	default:
		return o.history(ctx, client, args, out)
	}
}

var tokenPattern = regexp.MustCompile("^[ab]mcp_[0-9a-f]{64}$")

func (o options) readInput(in io.Reader) (json.RawMessage, error) {
	var b []byte
	if o.file != "" || o.stdin {
		if o.file != "" {
			f, err := os.Open(o.file)
			if err != nil {
				return nil, err
			}
			defer f.Close()
			in = f
		}
		var err error
		b, err = io.ReadAll(io.LimitReader(in, (1<<20)+1))
		if err != nil {
			return nil, err
		}
	} else if o.input != "" {
		b = []byte(o.input)
	} else {
		b = []byte("{}")
	}
	if len(b) > 1<<20 {
		return nil, errors.New("input exceeds the 1 MiB MCP request limit")
	}
	b = bytes.TrimSpace(bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf}))
	if len(b) == 0 || b[0] != '{' || !json.Valid(b) {
		return nil, errors.New("input must be one JSON object within the MCP request limit (1 MiB)")
	}
	return b, nil
}

func statusCode(status string) int {
	switch status {
	case "succeeded":
		return 0
	case "executing", "requested":
		return 3
	case "awaiting_approval":
		return 4
	default:
		return 1
	}
}

func (o options) history(ctx context.Context, c *remote, args []string, out io.Writer) (int, error) {
	list := args[1] == "list"
	method := "get"
	input := map[string]any{}
	if list {
		method = "list"
		input["limit"] = o.limit
	} else {
		input["invocationId"] = args[2]
	}
	d, err := c.resolve("mcp.invocation." + method)
	if err != nil {
		return 1, err
	}
	b, err := json.Marshal(input)
	if err != nil {
		return 1, err
	}
	if args[1] == "wait" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, o.timeout)
		defer cancel()
	}
	var last json.RawMessage
	for {
		raw, r, err := c.invoke(ctx, d, b, "")
		// A polling deadline may expire during the request or between polls.
		if last != nil && errors.Is(err, context.DeadlineExceeded) && ctx.Err() == context.DeadlineExceeded {
			return 3, o.write(out, last)
		}
		if err != nil || r.Status != "succeeded" {
			if raw != nil {
				if e := o.write(out, raw); e != nil {
					return 1, e
				}
			}
			return 1, err
		}
		if list {
			var data struct{ Items []json.RawMessage }
			if json.Unmarshal(r.Data, &data) != nil || data.Items == nil {
				return 1, errors.New("invalid history")
			}
			return 0, writeRows(o, out, data.Items)
		}
		var record receipt
		if json.Unmarshal(r.Data, &record) != nil || record.ID != args[2] {
			return 1, errors.New("invalid invocation status")
		}
		code := statusCode(record.Status)
		if args[1] != "wait" || code != 3 {
			return code, o.write(out, r.Data)
		}
		last = r.Data
		select {
		case <-ctx.Done():
			return 3, o.write(out, r.Data)
		case <-time.After(time.Second):
		}
	}
}

func writeRows[T any](o options, out io.Writer, rows []T) error {
	if o.jsonl {
		for _, row := range rows {
			if err := o.write(out, row); err != nil {
				return err
			}
		}
		return nil
	}
	return o.write(out, rows)
}

func (o options) list(out io.Writer, defs []capability) error {
	rows := []capability{}
	for _, d := range defs {
		if o.app != "" && o.app != d.Application || o.risk != "" && o.risk != d.Risk || o.readonly && !d.ReadOnly || !strings.Contains(strings.ToLower(d.ref()+" "+d.Tool+" "+d.Title+" "+d.Description), strings.ToLower(o.search)) {
			continue
		}
		d.Input, d.Output = nil, nil
		rows = append(rows, d)
	}
	slices.SortFunc(rows, func(a, b capability) int { return strings.Compare(a.ref(), b.ref()) })
	if o.json || o.jsonl {
		return writeRows(o, out, rows)
	}
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "CAPABILITY\tDEFAULT\tAPPLICATION\tACCESS\tRISK\tTITLE")
	for _, d := range rows {
		access := "WRITE"
		if d.ReadOnly {
			access = "READ"
		}
		fmt.Fprintf(w, "%s\t%t\t%s\t%s\t%s\t%s\n", d.ref(), d.Default, d.Application, access, d.Risk, d.Title)
	}
	return w.Flush()
}

func (o options) applications(out io.Writer, defs []capability) error {
	counts := map[string]int{}
	var names []string
	for _, d := range defs {
		if d.Application == "" {
			continue
		}
		if counts[d.Application] == 0 {
			names = append(names, d.Application)
		}
		counts[d.Application]++
	}
	slices.Sort(names)
	rows := []map[string]any{}
	for _, name := range names {
		rows = append(rows, map[string]any{"application": name, "versions": counts[name]})
	}
	return writeRows(o, out, rows)
}
