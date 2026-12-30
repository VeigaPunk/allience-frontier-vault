// Command afv keeps 1Password vaults at hand: one login, then every read is local.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"
	"unicode"

	op "github.com/1password/onepassword-sdk-go"
	"golang.org/x/term"
)

const version = "0.1.1"

const (
	exitFailure   = 1
	exitUsage     = 2
	exitLoggedOut = 3
	exitUpstream  = 4
	exitNotFound  = 6
	exitBusy      = 75
)

type exitError struct {
	code int
	msg  string
}

func (e *exitError) Error() string { return e.msg }

func fail(code int, format string, args ...any) error {
	return &exitError{code, fmt.Sprintf(format, args...)}
}

const usage = `afv — 1Password, one login, no app

  afv login                    store a service account token (hidden prompt or stdin) and pull
  afv pull [--full]            bring the local store up to date
  afv ls [QUERY…] [--json]     list items; every word must match title, vault, tag or website
  afv show ITEM [--json]       fields of an item, secrets hidden
  afv get REF                  print one value; a one-time password prints its current code
  afv run [-e NAME=REF]… [--env-file FILE]… [--no-mask] -- CMD [ARG…]
                               run CMD with secrets in its environment, hidden in its output
  afv set VAULT/ITEM/FIELD [--generate | --rotate] [--length N]
                               write a value (hidden prompt or stdin) to 1Password
  afv status [--json]          what is stored and how old it is
  afv logout                   delete the token, the store and the key

  REF   ITEM · ITEM/FIELD · VAULT/ITEM/FIELD · op://VAULT/ITEM/[SECTION/]FIELD
  ITEM  a title or an ID; also VAULT/ITEM for show
  Exit  0 ok · 1 failure · 2 usage · 3 not logged in · 4 1Password refused · 6 not found · 75 busy
`

type app struct {
	paths          paths
	stdin          *os.File
	stdout, stderr io.Writer
	dial           func(context.Context, string) (remote, error)
	now            func() time.Time
}

func main() {
	a := &app{defaultPaths(), os.Stdin, os.Stdout, os.Stderr, dial, time.Now}
	if len(os.Args) == 2 && os.Args[1] == "bridge" {
		if err := a.bridge(context.Background(), os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "afv:", clean(err.Error()))
			os.Exit(exitFailure)
		}
		return
	}
	os.Exit(a.main(context.Background(), os.Args[1:]))
}

func (a *app) main(ctx context.Context, args []string) int {
	code, err := a.dispatch(ctx, args)
	if err != nil {
		fmt.Fprintln(a.stderr, "afv:", clean(err.Error()))
		var e *exitError
		if errors.As(err, &e) {
			return e.code
		}
		return exitFailure
	}
	return code
}

func (a *app) dispatch(ctx context.Context, args []string) (int, error) {
	if len(args) == 0 {
		fmt.Fprint(a.stderr, usage)
		return exitUsage, nil
	}
	cmd, args := args[0], args[1:]
	switch cmd {
	case "help", "-h", "--help":
		fmt.Fprint(a.stdout, usage)
		return 0, nil
	case "version", "--version":
		fmt.Fprintln(a.stdout, "afv", version)
		return 0, nil
	}
	c, ok := map[string]struct {
		min, max int
		flags    string // space separated; NAME= takes a value, NAME=* may repeat
		run      func(context.Context, *options) (int, error)
	}{
		"login":     {0, 0, "", a.login},
		"pull":      {0, 0, "--full", a.pull},
		"ls":        {0, -1, "--json", a.ls},
		"show":      {1, 1, "--json", a.show},
		"get":       {1, 1, "", a.get},
		"run":       {1, -1, "-e=* --env-file=* --no-mask", a.run},
		"set":       {1, 1, "--generate --rotate --length=", a.set},
		"new-login": {0, 0, "", a.newLogin},
		"status":    {0, 0, "--json", a.status},
		"logout":    {0, 0, "", a.logout},
	}[cmd]
	if !ok {
		return 0, fail(exitUsage, "unknown command %q; see: afv help", cmd)
	}
	o, err := parse(args, strings.Fields(c.flags), cmd == "run")
	if err != nil {
		return 0, err
	}
	if len(o.args) < c.min || c.max >= 0 && len(o.args) > c.max {
		return 0, fail(exitUsage, "wrong number of arguments for %s; see: afv help", cmd)
	}
	return c.run(ctx, o)
}

type options struct {
	flags map[string][]string
	args  []string
}

func (o *options) has(name string) bool { return o.flags[name] != nil }

// parse is strict: unknown, repeated and incomplete options are errors. With command set,
// positional arguments are only accepted after "--".
func parse(args, spec []string, command bool) (*options, error) {
	o := &options{flags: map[string][]string{}}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			o.args = append(o.args, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(arg, "-") {
			if command {
				return nil, fail(exitUsage, "put -- before the command")
			}
			o.args = append(o.args, arg)
			continue
		}
		name, value, inline := strings.Cut(arg, "=")
		switch {
		case slices.Contains(spec, name):
			if inline {
				return nil, fail(exitUsage, "%s takes no value", name)
			}
		case slices.Contains(spec, name+"="), slices.Contains(spec, name+"=*"):
			if !inline {
				if i++; i == len(args) {
					return nil, fail(exitUsage, "%s needs a value", name)
				}
				value = args[i]
			}
		default:
			return nil, fail(exitUsage, "unknown option %s", name)
		}
		if o.has(name) && !slices.Contains(spec, name+"=*") {
			return nil, fail(exitUsage, "repeated option %s", name)
		}
		o.flags[name] = append(o.flags[name], value)
	}
	return o, nil
}

// secretInput reads a value without echo from a terminal, or all of stdin without its last newline.
func (a *app) secretInput(prompt string) (string, error) {
	var raw []byte
	var err error
	if fd := int(a.stdin.Fd()); term.IsTerminal(fd) {
		state, serr := term.GetState(fd)
		if serr != nil {
			return "", serr
		}
		quit := make(chan os.Signal, 1)
		signal.Notify(quit, os.Interrupt, syscall.SIGTERM)
		defer signal.Stop(quit)
		go func() { // give the terminal its echo back before leaving
			<-quit
			term.Restore(fd, state)
			fmt.Fprintln(a.stderr)
			os.Exit(130)
		}()
		fmt.Fprint(a.stderr, prompt)
		raw, err = term.ReadPassword(fd)
		fmt.Fprintln(a.stderr)
	} else {
		raw, err = io.ReadAll(a.stdin)
	}
	value := strings.TrimSuffix(strings.TrimSuffix(string(raw), "\n"), "\r")
	if err == nil && value == "" {
		err = fail(exitUsage, "empty input")
	}
	return value, err
}

func (a *app) login(ctx context.Context, _ *options) (int, error) {
	token, err := a.secretInput("Service account token: ")
	if err != nil {
		return 0, err
	}
	if token = strings.TrimSpace(token); !strings.HasPrefix(token, "ops_") {
		return 0, fail(exitUsage, "a service account token starts with ops_")
	}
	return a.sync(ctx, false, func(s *store) { s.Token = token })
}

func (a *app) pull(ctx context.Context, o *options) (int, error) {
	return a.sync(ctx, o.has("--full"), nil)
}

// sync is login and pull. It writes nothing but the store's time when nothing changed.
func (a *app) sync(ctx context.Context, full bool, edit func(*store)) (int, error) {
	release, err := a.paths.lockStore()
	if err != nil {
		return 0, err
	}
	defer release()
	s, err := a.paths.load()
	var e *exitError
	if edit != nil && errors.As(err, &e) && e.code == exitLoggedOut {
		s, err = new(store), nil
	}
	if err != nil {
		return 0, err
	}
	before := s.Token
	if edit != nil {
		edit(s)
	}
	_, ch, err := a.refresh(ctx, s, full)
	if err != nil {
		return 0, err
	}
	if ch.dirty || s.Token != before {
		err = a.paths.save(s)
	} else {
		err = os.Chtimes(a.paths.store, a.now(), a.now())
	}
	if err != nil {
		return 0, err
	}
	fmt.Fprintf(a.stdout, "%s · %s\n", ch, s.count())
	return 0, nil
}

func (a *app) refresh(ctx context.Context, s *store, full bool) (remote, changes, error) {
	r, err := a.dial(ctx, s.Token)
	if err != nil {
		return nil, changes{}, upstream(err)
	}
	ch, err := pull(ctx, r, s, full)
	return r, ch, err
}

func (s *store) count() string {
	n := 0
	for _, v := range s.Vaults {
		n += len(v.Items)
	}
	return fmt.Sprintf("%d items in %d vaults", n, len(s.Vaults))
}

type listing struct {
	Vault    string   `json:"vault"`
	VaultID  string   `json:"vault_id"`
	Item     string   `json:"item"`
	ID       string   `json:"id"`
	Category string   `json:"category"`
	Websites []string `json:"websites"`
	Tags     []string `json:"tags"`
}

func list(v vault, it op.Item) listing {
	l := listing{v.Title, v.ID, it.Title, it.ID, string(it.Category), []string{}, append([]string{}, it.Tags...)}
	for _, w := range it.Websites {
		site, _, _ := strings.Cut(w.URL, "?") // a query can carry a token
		l.Websites = append(l.Websites, site)
	}
	return l
}

func (a *app) ls(_ context.Context, o *options) (int, error) {
	s, err := a.paths.load()
	if err != nil {
		return 0, err
	}
	found := []listing{}
	for _, v := range s.Vaults {
	items:
		for _, it := range v.Items {
			l := list(v, it)
			text := strings.ToLower(strings.Join(append(append([]string{l.Vault, l.Item, l.ID, l.Category}, l.Websites...), l.Tags...), "\n"))
			for _, word := range o.args {
				if !strings.Contains(text, strings.ToLower(word)) {
					continue items
				}
			}
			found = append(found, l)
		}
	}
	slices.SortStableFunc(found, func(x, y listing) int {
		return strings.Compare(strings.ToLower(x.Vault+"\x00"+x.Item), strings.ToLower(y.Vault+"\x00"+y.Item))
	})
	if o.has("--json") {
		return 0, a.json(found)
	}
	w := tabwriter.NewWriter(a.stdout, 0, 4, 2, ' ', 0)
	for _, l := range found {
		fmt.Fprintf(w, "%s\t%s\t%s\n", clean(l.Vault+"/"+l.Item), l.Category, clean(strings.Join(l.Websites, " ")))
	}
	return 0, w.Flush()
}

type shownField struct {
	Section string  `json:"section,omitempty"`
	Field   string  `json:"field"`
	ID      string  `json:"id"`
	Type    string  `json:"type"`
	Value   *string `json:"value"`            // null: hidden
	Period  int     `json:"period,omitempty"` // seconds a one-time password is valid
}

func (a *app) show(_ context.Context, o *options) (int, error) {
	s, err := a.paths.load()
	if err != nil {
		return 0, err
	}
	vaultName, name, ok := strings.Cut(strings.TrimPrefix(o.args[0], "op://"), "/")
	if !ok {
		vaultName, name = "", vaultName
	}
	it, err := s.findItem(vaultName, name)
	if err != nil {
		return 0, err
	}
	v, err := s.findVault(it.VaultID)
	if err != nil {
		return 0, err
	}
	fields := []shownField{}
	for _, f := range it.Fields {
		if f.Value == "" {
			continue
		}
		row := shownField{sectionTitle(it, f), f.Title, f.ID, string(f.FieldType), nil, 0}
		if visible(it, f) {
			row.Value = &f.Value
		}
		if f.FieldType == op.ItemFieldTypeTOTP {
			if t, err := parseTOTP(f.Value); err == nil {
				row.Period = t.period
			}
		}
		fields = append(fields, row)
	}
	if it.Notes != "" {
		fields = append(fields, shownField{Field: "notes", ID: "notes", Type: "Notes"})
	}
	l := list(v, it)
	if o.has("--json") {
		return 0, a.json(struct {
			listing
			Fields []shownField `json:"fields"`
		}{l, fields})
	}
	fmt.Fprintf(a.stdout, "%s  (%s, %s)\n", clean(l.Vault+"/"+l.Item), l.Category, l.ID)
	w := tabwriter.NewWriter(a.stdout, 0, 4, 2, ' ', 0)
	for _, f := range fields {
		label, value := f.Field, "••••••••"
		if f.Section != "" {
			label = f.Section + "/" + f.Field
		}
		if f.Value != nil {
			value = *f.Value
		}
		fmt.Fprintf(w, "  %s\t%s\n", clean(label), clean(value))
	}
	return 0, w.Flush()
}

func (a *app) get(_ context.Context, o *options) (int, error) {
	s, err := a.paths.load()
	if err != nil {
		return 0, err
	}
	value, err := s.resolve(o.args[0], a.now())
	if err != nil {
		return 0, err
	}
	_, err = fmt.Fprintln(a.stdout, value)
	return 0, err
}

func (a *app) run(_ context.Context, o *options) (int, error) {
	s, err := a.paths.load()
	if err != nil {
		return 0, err
	}
	env, secrets, err := buildEnv(s, os.Environ(), o.flags["--env-file"], o.flags["-e"], a.now())
	if err != nil {
		return 0, err
	}
	return execute(o.args, env, secrets, o.has("--no-mask"), a.stdout, a.stderr)
}

func (a *app) set(ctx context.Context, o *options) (int, error) {
	target, err := parseRef(o.args[0])
	if err != nil {
		return 0, err
	}
	if target.vault == "" {
		return 0, fail(exitUsage, "set needs VAULT/ITEM/FIELD")
	}
	mode, length := setValue, 32
	switch {
	case o.has("--generate") && o.has("--rotate"):
		return 0, fail(exitUsage, "--generate and --rotate exclude each other")
	case o.has("--generate"):
		mode = setGenerate
	case o.has("--rotate"):
		mode = setRotate
	}
	if o.has("--length") {
		if length, err = strconv.Atoi(o.flags["--length"][0]); err != nil || length < 8 || length > 128 || mode == setValue {
			return 0, fail(exitUsage, "--length takes 8 to 128 and needs --generate or --rotate")
		}
	}
	release, err := a.paths.lockStore()
	if err != nil {
		return 0, err
	}
	defer release()
	s, err := a.paths.load()
	if err != nil {
		return 0, err
	}
	var value string
	if mode == setValue {
		if value, err = a.secretInput("Value: "); err != nil {
			return 0, err
		}
	} else {
		value = generate(length)
	}
	r, ch, err := a.refresh(ctx, s, false)
	if err != nil {
		return 0, err
	}
	result, err := set(ctx, r, s, target, mode, value)
	if err != nil {
		return 0, err
	}
	if ch.dirty || result != "unchanged" {
		if err := a.paths.save(s); err != nil {
			return 0, fmt.Errorf("1Password has the change, the local store does not (run: afv pull): %w", err)
		}
	}
	fmt.Fprintln(a.stdout, result)
	return 0, nil
}

// newLogin is the create-only login for the apps: JSON {vault,title,username,password} on
// stdin, so no secret is an argument. An empty password generates one. Not listed in usage.
func (a *app) newLogin(ctx context.Context, _ *options) (int, error) {
	raw, err := io.ReadAll(a.stdin)
	if err != nil {
		return 0, err
	}
	var in struct {
		Vault    string `json:"vault"`
		Title    string `json:"title"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return 0, fail(exitUsage, "expected JSON login fields on stdin")
	}
	vaultName, title := strings.TrimSpace(in.Vault), strings.TrimSpace(in.Title)
	if vaultName == "" || title == "" {
		return 0, fail(exitUsage, "a vault and a title are needed")
	}
	release, err := a.paths.lockStore()
	if err != nil {
		return 0, err
	}
	defer release()
	s, err := a.paths.load()
	if err != nil {
		return 0, err
	}
	r, _, err := a.refresh(ctx, s, false)
	if err != nil {
		return 0, err
	}
	if err := createLogin(ctx, r, s, vaultName, title, in.Username, in.Password); err != nil {
		return 0, err
	}
	if err := a.paths.save(s); err != nil {
		return 0, fmt.Errorf("1Password has the change, the local store does not (run: afv pull): %w", err)
	}
	fmt.Fprintln(a.stdout, "created")
	return 0, nil
}

func (a *app) status(_ context.Context, o *options) (int, error) {
	s, err := a.paths.load()
	if err != nil {
		return 0, err
	}
	info, err := os.Stat(a.paths.store)
	if err != nil {
		return 0, err
	}
	if o.has("--json") {
		type row struct {
			Vault    string `json:"vault"`
			ID       string `json:"id"`
			Items    int    `json:"items"`
			Complete bool   `json:"complete"`
		}
		rows := []row{}
		for _, v := range s.Vaults {
			rows = append(rows, row{v.Title, v.ID, len(v.Items), v.Complete})
		}
		return 0, a.json(map[string]any{"pulled": info.ModTime().UTC().Format(time.RFC3339), "vaults": rows})
	}
	fmt.Fprintf(a.stdout, "%s · pulled %s ago\n", s.count(), a.now().Sub(info.ModTime()).Round(time.Second))
	return 0, nil
}

func (a *app) logout(context.Context, *options) (int, error) {
	release, err := a.paths.lockStore()
	if err != nil {
		return 0, err
	}
	defer release()
	for _, path := range []string{a.paths.store, a.paths.key} {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return 0, err
		}
	}
	fmt.Fprintln(a.stdout, "logged out; revoke the service account at 1password.com to end its access")
	return 0, nil
}

func (a *app) json(v any) error {
	enc := json.NewEncoder(a.stdout)
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

// clean keeps text from a vault from moving the cursor or forging lines on a terminal.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return '\uFFFD'
		}
		return r
	}, s)
}
