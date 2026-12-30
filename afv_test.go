package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	op "github.com/1password/onepassword-sdk-go"
)

// fake is an in-memory 1Password that counts calls and enforces item versions.
type fake struct {
	vaults    []op.VaultOverview
	items     map[string][]op.Item
	broken    map[string]bool // item IDs that cannot be read
	calls     []string
	err       error
	createErr error
	clock     time.Time
}

func (f *fake) touch(vaultID string) time.Time {
	f.clock = f.clock.Add(time.Second)
	for i := range f.vaults {
		if f.vaults[i].ID == vaultID {
			f.vaults[i].ContentVersion++
		}
	}
	return f.clock
}

func (f *fake) Vaults(context.Context) ([]op.VaultOverview, error) {
	f.calls = append(f.calls, "vaults")
	return slices.Clone(f.vaults), f.err
}

func (f *fake) List(_ context.Context, v string) (out []op.ItemOverview, _ error) {
	f.calls = append(f.calls, "list")
	for _, it := range f.items[v] {
		out = append(out, op.ItemOverview{ID: it.ID, Title: it.Title, VaultID: v, UpdatedAt: it.UpdatedAt})
	}
	return out, nil
}

func (f *fake) GetAll(_ context.Context, v string, ids []string) (out []op.Response[op.Item, op.ItemsGetAllError], _ error) {
	f.calls = append(f.calls, "get")
	for _, id := range ids {
		for _, it := range f.items[v] {
			if it.ID == id && !f.broken[id] {
				out = append(out, op.Response[op.Item, op.ItemsGetAllError]{Content: &it})
			}
		}
	}
	return out, nil
}

func (f *fake) Create(_ context.Context, p op.ItemCreateParams) (op.Item, error) {
	f.calls = append(f.calls, "create")
	if f.createErr != nil {
		return op.Item{}, f.createErr
	}
	it := op.Item{ID: "new-" + p.Title, Title: p.Title, Category: p.Category, VaultID: p.VaultID, Fields: p.Fields, Sections: p.Sections, Version: 1, UpdatedAt: f.touch(p.VaultID)}
	f.items[p.VaultID] = append(f.items[p.VaultID], it)
	return it, nil
}

func (f *fake) Put(_ context.Context, it op.Item) (op.Item, error) {
	f.calls = append(f.calls, "put")
	for i, have := range f.items[it.VaultID] {
		if have.ID == it.ID {
			if have.Version != it.Version {
				return op.Item{}, errors.New("incorrect item version")
			}
			it.Version++
			it.UpdatedAt = f.touch(it.VaultID)
			f.items[it.VaultID][i] = it
			return it, nil
		}
	}
	return op.Item{}, errors.New("no such item")
}

const seed = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ" // RFC 6238: "12345678901234567890"

func newFake() *fake {
	sec := "s1"
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	login := func(id, title, pass string) op.Item {
		return op.Item{ID: id, Title: title, Category: op.ItemCategoryLogin, VaultID: "v1", Version: 1, UpdatedAt: t0, Fields: []op.ItemField{
			{ID: "username", Title: "username", FieldType: op.ItemFieldTypeText, Value: "ken"},
			{ID: "password", Title: "password", FieldType: op.ItemFieldTypeConcealed, Value: pass},
		}}
	}
	gh := login("i1", "GitHub", "hunter2-secret")
	gh.Notes = "recovery: 1111-2222"
	gh.Tags = []string{"dev"}
	gh.Websites = []op.Website{{URL: "https://github.com/login?token=leaky"}}
	gh.Sections = []op.ItemSection{{ID: sec, Title: "Security"}}
	gh.Fields = append(gh.Fields,
		op.ItemField{ID: "otp", Title: "one-time password", SectionID: &sec, FieldType: op.ItemFieldTypeTOTP, Value: "otpauth://totp/x?secret=" + seed},
		op.ItemField{ID: "rc", Title: "recovery code", SectionID: &sec, FieldType: op.ItemFieldTypeText, Value: "rc-plain-text"})
	card := op.Item{ID: "i4", Title: "Passport", Category: op.ItemCategoryPassport, VaultID: "v2", Version: 1, UpdatedAt: t0,
		Fields: []op.ItemField{{ID: "n", Title: "number", FieldType: op.ItemFieldTypeText, Value: "XK123456"}}}
	return &fake{
		vaults: []op.VaultOverview{{ID: "v1", Title: "Dev", ContentVersion: 1}, {ID: "v2", Title: "Home", ContentVersion: 1}},
		items:  map[string][]op.Item{"v1": {gh, login("i2", "Twin", "a"), login("i3", "twin", "b")}, "v2": {card}},
		broken: map[string]bool{},
		clock:  t0,
	}
}

type harness struct {
	*app
	t      *testing.T
	remote *fake
}

func newHarness(t *testing.T) *harness {
	dir := t.TempDir()
	f := newFake()
	h := &harness{t: t, remote: f}
	h.app = &app{
		paths: paths{key: filepath.Join(dir, "c/key"), store: filepath.Join(dir, "d/store"), lock: filepath.Join(dir, "d/lock")},
		dial:  func(context.Context, string) (remote, error) { return f, nil },
		now:   func() time.Time { return time.Unix(59, 0) },
	}
	return h
}

func (h *harness) do(stdin string, args ...string) (int, string, string) {
	h.t.Helper()
	in := filepath.Join(h.t.TempDir(), "in")
	os.WriteFile(in, []byte(stdin), 0o600)
	h.stdin, _ = os.Open(in)
	defer h.stdin.Close()
	var out, errOut bytes.Buffer
	h.stdout, h.stderr = &out, &errOut
	h.remote.calls = nil
	return h.main(context.Background(), args), out.String(), errOut.String()
}

func (h *harness) ok(stdin string, args ...string) string {
	h.t.Helper()
	code, out, errOut := h.do(stdin, args...)
	if code != 0 {
		h.t.Fatalf("%v: exit %d: %s", args, code, errOut)
	}
	return out
}

func (h *harness) fails(want int, stdin string, args ...string) string {
	h.t.Helper()
	code, out, errOut := h.do(stdin, args...)
	if code != want {
		h.t.Fatalf("%v: exit %d, want %d: %s%s", args, code, want, out, errOut)
	}
	return errOut
}

func (h *harness) calls(want ...string) {
	h.t.Helper()
	if !slices.Equal(h.remote.calls, want) {
		h.t.Errorf("calls %v, want %v", h.remote.calls, want)
	}
}

func loggedIn(t *testing.T) *harness {
	h := newHarness(t)
	h.ok("ops_token\n", "login")
	return h
}

func TestLoginThenEveryReadIsLocal(t *testing.T) {
	h := newHarness(t)
	h.fails(exitLoggedOut, "", "ls")
	h.fails(exitUsage, "nonsense", "login")
	if out := h.ok("ops_token\n", "login"); out != "4 fetched, 0 removed · 4 items in 2 vaults\n" {
		t.Error(out)
	}
	for _, args := range [][]string{{"ls"}, {"show", "GitHub"}, {"get", "GitHub"}, {"status"}} {
		h.ok("", args...)
		h.calls()
	}
}

func TestStoreIsSealedAndPrivate(t *testing.T) {
	h := loggedIn(t)
	raw, _ := os.ReadFile(h.paths.store)
	for _, secret := range []string{"hunter2", "ops_token", "GitHub"} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Errorf("store contains %q in clear", secret)
		}
	}
	for _, p := range []string{h.paths.store, h.paths.key} {
		if info, _ := os.Stat(p); info.Mode().Perm() != 0o600 {
			t.Errorf("%s has mode %v", p, info.Mode())
		}
	}
	raw[len(raw)-1] ^= 1
	os.WriteFile(h.paths.store, raw, 0o600)
	h.fails(exitFailure, "", "ls")
	os.Chmod(h.paths.key, 0o644)
	if msg := h.fails(exitFailure, "", "ls"); !strings.Contains(msg, "chmod") {
		t.Error(msg)
	}
}

func TestPullIsIncrementalAndIdempotent(t *testing.T) {
	h := loggedIn(t)
	before, _ := os.ReadFile(h.paths.store)
	if out := h.ok("", "pull"); !strings.HasPrefix(out, "up to date") {
		t.Error(out)
	}
	h.calls("vaults")
	h.ok("ops_token", "login")
	if after, _ := os.ReadFile(h.paths.store); !bytes.Equal(before, after) {
		t.Error("an unchanged pull rewrote the store")
	}

	h.remote.items["v1"][1].Fields[1].Value = "changed"
	h.remote.items["v1"][1].UpdatedAt = h.remote.touch("v1")
	if out := h.ok("", "pull"); !strings.HasPrefix(out, "1 fetched, 0 removed") {
		t.Error(out)
	}
	h.calls("vaults", "list", "get")
	if got := h.ok("", "get", "i2/password"); got != "changed\n" {
		t.Error(got)
	}

	h.remote.items["v1"] = h.remote.items["v1"][:2]
	h.remote.touch("v1")
	h.remote.vaults = h.remote.vaults[:1]
	if out := h.ok("", "pull"); !strings.HasPrefix(out, "0 fetched, 2 removed · 2 items in 1 vaults") {
		t.Error(out)
	}
	h.ok("", "pull", "--full")
	h.calls("vaults", "list", "get")
}

func TestPullKeepsWhatItCannotRead(t *testing.T) {
	h := loggedIn(t)
	h.remote.items["v1"][0].UpdatedAt = h.remote.touch("v1")
	h.remote.broken["i1"] = true
	if out := h.ok("", "pull"); !strings.Contains(out, "1 could not be read") {
		t.Error(out)
	}
	h.ok("", "get", "GitHub")
	h.remote.broken = nil
	if out := h.ok("", "pull"); !strings.HasPrefix(out, "1 fetched") {
		t.Error("not retried:", out)
	}
	before, _ := os.ReadFile(h.paths.store)
	h.remote.err = errors.New("denied for ops_abc123 (recovered by wazero)\nwasm stack trace:\n\tcore")
	if msg := h.fails(exitUpstream, "", "pull"); strings.Contains(msg, "abc123") || strings.Contains(msg, "stack") {
		t.Error("token or stack trace printed:", msg)
	}
	if after, _ := os.ReadFile(h.paths.store); !bytes.Equal(before, after) {
		t.Error("a failed pull changed the store")
	}
}

func TestPullBatches(t *testing.T) {
	h := newHarness(t)
	for i := range batch + 1 {
		h.remote.items["v2"] = append(h.remote.items["v2"], op.Item{ID: "x" + string(rune(i+1000)), VaultID: "v2"})
	}
	h.ok("ops_token", "login")
	h.calls("vaults", "list", "get", "list", "get", "get")
}

func TestReferences(t *testing.T) {
	h := loggedIn(t)
	for ref, want := range map[string]string{
		"GitHub":                   "hunter2-secret",
		"github/USERNAME":          "ken",
		"Dev/GitHub/password":      "hunter2-secret",
		"op://v1/i1/password":      "hunter2-secret",
		"Dev/GitHub/Security/rc":   "rc-plain-text",
		"GitHub/notes":             "recovery: 1111-2222",
		"GitHub/one-time password": "287082",

		"op://Dev/GitHub/Security/otp?attribute=otp": "287082",
	} {
		if got := h.ok("", "get", ref); got != want+"\n" {
			t.Errorf("%s = %q", ref, got)
		}
	}
	if msg := h.fails(exitNotFound, "", "get", "Twin"); !strings.Contains(msg, "i2, i3") {
		t.Error(msg)
	}
	h.fails(exitNotFound, "", "get", "GitHub/nope")
	h.fails(exitNotFound, "", "get", "Home/GitHub/password")
	for _, bad := range []string{"op://Dev/GitHub", "a//b", "a/b/c/d/e", "op://a/b/c?ssh-format=openssh"} {
		h.fails(exitUsage, "", "get", bad)
	}
}

func TestTOTPVectors(t *testing.T) { // RFC 6238, appendix B
	b32 := map[string]string{
		"SHA1":   seed,
		"SHA256": "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQGEZA",
		"SHA512": "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQGEZDGNA",
	}
	for _, c := range []struct {
		at        int64
		alg, want string
	}{{59, "SHA1", "94287082"}, {59, "SHA256", "46119246"}, {59, "SHA512", "90693936"}, {1111111109, "SHA1", "07081804"}, {20000000000, "SHA512", "47863826"}} {
		got, err := totp("otpauth://totp/x?digits=8&algorithm="+c.alg+"&secret="+b32[c.alg], time.Unix(c.at, 0))
		if err != nil || got != c.want {
			t.Errorf("%s at %d = %s, %v", c.alg, c.at, got, err)
		}
	}
	if _, err := totp("not a seed!", time.Now()); err == nil {
		t.Error("bad seed accepted")
	}
}

func TestListingsNeverShowSecrets(t *testing.T) {
	h := loggedIn(t)
	all := h.ok("", "ls") + h.ok("", "ls", "--json") + h.ok("", "show", "GitHub") + h.ok("", "show", "Dev/GitHub", "--json") +
		h.ok("", "show", "Passport") + h.ok("", "status", "--json")
	for _, secret := range []string{"hunter2", seed, "rc-plain-text", "1111-2222", "XK123456", "leaky", "ops_token"} {
		if strings.Contains(all, secret) {
			t.Errorf("%q was printed", secret)
		}
	}
	if !strings.Contains(all, "ken") {
		t.Error("the username should be visible")
	}
	var found []listing
	json.Unmarshal([]byte(h.ok("", "ls", "--json", "dev", "github.com")), &found)
	if len(found) != 1 || found[0].ID != "i1" {
		t.Error(found)
	}
	if out := h.ok("", "ls", "--json", "nothing-like-this"); out != "[]\n" {
		t.Error(out)
	}
}

func TestSetIsIdempotent(t *testing.T) {
	h := loggedIn(t)
	step := func(want, stdin string, args ...string) {
		t.Helper()
		if got := h.ok(stdin, append([]string{"set"}, args...)...); got != want+"\n" {
			t.Errorf("set %v: %q, want %q", args, got, want)
		}
	}
	step("unchanged", "hunter2-secret\n", "Dev/GitHub/password")
	h.calls("vaults")
	step("updated", "fresh", "Dev/GitHub/password")
	h.calls("vaults", "put")
	if got := h.ok("", "get", "GitHub"); got != "fresh\n" {
		t.Error(got)
	}
	step("unchanged", "fresh", "Dev/GitHub/password")
	if h.remote.items["v1"][0].Notes == "" || len(h.remote.items["v1"][0].Fields) != 4 {
		t.Error("the rest of the item was lost")
	}

	step("created", "", "Dev/New/password", "--generate", "--length", "20")
	first := h.ok("", "get", "New")
	if len(first) != 21 {
		t.Errorf("length %d", len(first)-1)
	}
	step("unchanged", "", "Dev/New/password", "--generate")
	step("updated", "", "Dev/New/password", "--rotate")
	if h.ok("", "get", "New") == first {
		t.Error("not rotated")
	}
	step("updated", "k-123", "Dev/New/API/key")
	step("unchanged", "k-123", "Dev/New/API/key")
	step("updated", "otpauth://totp/x?secret="+seed, "Dev/New/otp")
	if got := h.ok("", "get", "New/otp"); got != "287082\n" {
		t.Error(got)
	}

	h.fails(exitNotFound, "x", "set", "Dev/Twin/password")
	h.fails(exitNotFound, "x", "set", "Nowhere/GitHub/password")
	h.fails(exitUsage, "x", "set", "GitHub/password")
	h.fails(exitUsage, "", "set", "Dev/GitHub/password")
	h.fails(exitUsage, "", "set", "Dev/GitHub/password", "--generate", "--rotate")
}

func TestRun(t *testing.T) {
	h := loggedIn(t)
	file := filepath.Join(t.TempDir(), ".env")
	os.WriteFile(file, []byte("# comment\nexport A=\"op://Dev/GitHub/password\"\nB=plain\n"), 0o600)
	t.Setenv("INHERITED", "op://Dev/GitHub/username")
	out := h.ok("", "run", "--env-file", file, "-e", "C=GitHub/recovery code", "--", "sh", "-c",
		`test "$A" = hunter2-secret && test "$INHERITED" = ken && test "$C" = rc-plain-text && echo "$A|$B|$C"; echo "$A" | cut -c1-5`)
	if out != mask+"|plain|"+mask+"\nhunte\n" {
		t.Errorf("%q", out)
	}
	if code, _, _ := h.do("", "run", "--", "sh", "-c", "exit 7"); code != 7 {
		t.Error(code)
	}
	if code, _, _ := h.do("", "run", "--", "sh", "-c", "kill -TERM $$"); code != 143 {
		t.Error(code)
	}
	h.fails(127, "", "run", "--", "no-such-command-afv")
	h.fails(exitNotFound, "", "run", "-e", "A=missing", "--", "true")
	h.fails(exitUsage, "", "run", "echo", "hi")
}

func TestMaskerAcrossWrites(t *testing.T) {
	text := "a secret-value, secret-valuable, secret-va"
	for size := 1; size <= len(text); size++ {
		var out bytes.Buffer
		m := newMasker(&out, []string{"secret-value", "secret-valuable", "abc"})
		for i := 0; i < len(text); i += size {
			m.Write([]byte(text[i:min(i+size, len(text))]))
		}
		m.flush()
		if want := "a " + mask + ", " + mask + ", secret-va"; out.String() != want {
			t.Fatalf("size %d: %q", size, out.String())
		}
	}
}

func TestStrictUsageAndLocking(t *testing.T) {
	h := loggedIn(t)
	for _, args := range [][]string{{}, {"nope"}, {"ls", "--jso"}, {"ls", "--json", "--json"}, {"get"}, {"get", "a", "b"}, {"ls", "--json=1"}, {"set", "a/b/c", "--length"}} {
		h.fails(exitUsage, "", args...)
	}
	release, err := h.paths.lockStore()
	if err != nil {
		t.Fatal(err)
	}
	h.fails(exitBusy, "", "pull")
	h.ok("", "get", "GitHub")
	release()
	h.ok("", "logout")
	h.ok("", "logout")
	h.fails(exitLoggedOut, "", "status")
}

func TestCleanStripsTerminalControl(t *testing.T) {
	if got := clean("a\x1b[2J\nb\u202e"); strings.ContainsAny(got, "\x1b\n\u202e") {
		t.Errorf("%q", got)
	}
}

func TestBridge(t *testing.T) {
	h := newHarness(t)
	key := strings.Repeat("ab", 32)
	talk := func(key string, requests ...request) map[int]response {
		t.Helper()
		in, w := io.Pipe()
		r, out := io.Pipe()
		done := make(chan error, 1)
		go func() { done <- h.bridge(context.Background(), in, out) }()
		enc, dec := json.NewEncoder(w), json.NewDecoder(r)
		enc.Encode(hello{key})
		got := map[int]response{}
		for i, q := range requests { // one at a time: login has to finish first
			q.ID = i
			enc.Encode(q)
			var a response
			if err := dec.Decode(&a); err != nil {
				t.Fatal(err)
			}
			got[a.ID] = a
		}
		w.Close()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		return got
	}
	got := talk(key,
		request{Args: []string{"login"}, Stdin: "ops_token"},
		request{Args: []string{"get", "v1/i1/password"}},
		request{Args: []string{"set", "v1/i1/password"}, Stdin: strings.Repeat("x", 100_000)},
		request{Args: []string{"show", "v1/i1", "--json"}},
		request{Args: []string{"get", "nope"}},
		request{Args: []string{"run", "--", "true"}})
	if got[1].Out != "hunter2-secret\n" || got[2].Out != "updated\n" || !strings.Contains(got[3].Out, `"period":30`) {
		t.Error(got[1], got[2], got[3])
	}
	if got[4].Code != exitNotFound || got[4].Err == "" || got[5].Code != exitUsage {
		t.Error(got[4], got[5])
	}
	if _, err := os.Stat(h.paths.key); !errors.Is(err, os.ErrNotExist) {
		t.Error("the bridge wrote a key file")
	}
	if got := talk(strings.Repeat("cd", 32), request{Args: []string{"ls"}}); got[0].Code != exitFailure {
		t.Error("another key opened the store")
	}
	if err := h.bridge(context.Background(), strings.NewReader(`{"key":"short"}`), io.Discard); err == nil {
		t.Error("a short key was accepted")
	}
}

func loginPayload(vault, title, user, pass string) string {
	b, _ := json.Marshal(map[string]string{"vault": vault, "title": title, "username": user, "password": pass})
	return string(b)
}

func TestNewLoginCreatesOnceAndRefusesExisting(t *testing.T) {
	h := loggedIn(t)
	if out := h.ok(loginPayload("v1", "New Site", "sam@example.com", "s3cret-pass-123"), "new-login"); out != "created\n" {
		t.Fatal(out)
	}
	h.calls("vaults", "create") // one Create with both fields, never Put
	if got := h.ok("", "get", "v1/New Site/username"); got != "sam@example.com\n" {
		t.Error(got)
	}
	if got := h.ok("", "get", "v1/New Site/password"); got != "s3cret-pass-123\n" {
		t.Error(got)
	}

	// Someone adds "shared title" to 1Password after this phone's last pull; local store is stale.
	before, err := os.ReadFile(h.paths.store)
	if err != nil {
		t.Fatal(err)
	}
	s, err := h.paths.load()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.findItem("v1", "shared title"); err == nil {
		t.Fatal("local store is not stale for this test")
	}
	other := op.Item{ID: "remote9", Title: "shared title", Category: op.ItemCategoryLogin, VaultID: "v1", Version: 1,
		UpdatedAt: h.remote.touch("v1"), Fields: []op.ItemField{
			{ID: "username", Title: "username", FieldType: op.ItemFieldTypeText, Value: "owner"},
			{ID: "password", Title: "password", FieldType: op.ItemFieldTypeConcealed, Value: "original-pass"},
		}}
	h.remote.items["v1"] = append(h.remote.items["v1"], other)
	countBefore := len(h.remote.items["v1"])
	msg := h.fails(exitFailure, loginPayload("v1", "Shared Title", "intruder", "brand-new-secret-pw"), "new-login")
	h.calls("vaults", "list", "get") // refreshed first, then refused with no Create or Put
	if strings.Contains(msg, "brand-new-secret-pw") || strings.Contains(msg, "intruder") {
		t.Error("secret or username in error:", msg)
	}
	if len(h.remote.items["v1"]) != countBefore || !slices.Equal(h.remote.items["v1"][countBefore-1].Fields, other.Fields) {
		t.Error("the existing item was changed:", h.remote.items["v1"][countBefore-1])
	}
	if after, _ := os.ReadFile(h.paths.store); !bytes.Equal(before, after) {
		t.Error("a refused create rewrote the local store")
	}

	// Empty password generates one; a vault title works; an empty username is left out.
	h.ok(loginPayload("Dev", "Generated", "", ""), "new-login")
	if got := h.ok("", "get", "v1/Generated/password"); len(got) != 33 {
		t.Errorf("generated password length %d, want 32", len(got)-1)
	}

	// A failed Create leaves no partial item behind, so retrying the same form succeeds.
	h.remote.createErr = errors.New("network down")
	beforeFail, _ := os.ReadFile(h.paths.store)
	h.fails(exitUpstream, loginPayload("v1", "Retried", "retry-user", "retry-pass-99"), "new-login")
	if afterFail, _ := os.ReadFile(h.paths.store); !bytes.Equal(beforeFail, afterFail) {
		t.Error("a failed Create changed the local store")
	}
	if got := h.fails(exitNotFound, "", "get", "v1/Retried"); !strings.Contains(got, "no item") {
		t.Error(got)
	}
	h.remote.createErr = nil
	h.ok(loginPayload("v1", "Retried", "retry-user", "retry-pass-99"), "new-login")
	if got := h.ok("", "get", "v1/Retried/password"); got != "retry-pass-99\n" {
		t.Error(got)
	}

	for _, bad := range []string{
		`{"vault":"v1","title":"x","password":"topsecretpw"`,
		loginPayload("v1", "  ", "u", "topsecretpw"),
		loginPayload("", "title", "u", "topsecretpw"),
	} {
		if msg := h.fails(exitUsage, bad, "new-login"); strings.Contains(msg, "topsecretpw") {
			t.Error("password leaked in usage error:", msg)
		}
	}
	if msg := h.fails(exitNotFound, loginPayload("no-such-vault", "title", "u", "topsecretpw"), "new-login"); strings.Contains(msg, "topsecretpw") {
		t.Error("password leaked:", msg)
	}
}

func TestWriteCommand(t *testing.T) {
	for _, args := range [][]string{{"login"}, {"pull", "--full"}, {"set", "v/x/password"}, {"new-login"}, {"logout"}} {
		if !writeCommand(args) {
			t.Errorf("%v should queue as a write", args)
		}
	}
	for _, args := range [][]string{nil, {"ls", "--json"}, {"show", "x"}, {"get", "x"}, {"status"}, {"run", "--", "true"}} {
		if writeCommand(args) {
			t.Errorf("%v is a read and must not take writeMu", args)
		}
	}
}

type hookRemote struct {
	remote
	vaults func(ctx context.Context) ([]op.VaultOverview, error)
}

func (h hookRemote) Vaults(ctx context.Context) ([]op.VaultOverview, error) {
	return h.vaults(ctx)
}

type bridgeClient struct {
	t   *testing.T
	inW *io.PipeWriter
	enc *json.Encoder

	mu  sync.Mutex
	got map[int]response
	rev chan struct{}
}

func newBridgeClient(t *testing.T, h *harness, key string) (*bridgeClient, func()) {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	c := &bridgeClient{t: t, inW: inW, enc: json.NewEncoder(inW), got: map[int]response{}, rev: make(chan struct{})}
	done := make(chan error, 1)
	go func() { done <- h.bridge(context.Background(), inR, outW) }()
	go func() {
		dec := json.NewDecoder(outR)
		for {
			var r response
			if err := dec.Decode(&r); err != nil {
				return
			}
			c.mu.Lock()
			c.got[r.ID] = r
			close(c.rev)
			c.rev = make(chan struct{})
			c.mu.Unlock()
		}
	}()
	if err := c.enc.Encode(hello{key}); err != nil {
		t.Fatal(err)
	}
	var once sync.Once
	stop := func() {
		once.Do(func() {
			inW.Close()
			select {
			case err := <-done:
				if err != nil {
					t.Errorf("bridge: %v", err)
				}
			case <-time.After(5 * time.Second):
				buf := make([]byte, 1<<20)
				n := runtime.Stack(buf, true)
				t.Errorf("bridge did not end; stacks:\n%s", buf[:n])
			}
			outW.Close()
			inR.Close()
			outR.Close()
		})
	}
	return c, stop
}

func (c *bridgeClient) send(id int, args []string, stdin string) {
	c.t.Helper()
	if err := c.enc.Encode(request{ID: id, Args: args, Stdin: stdin}); err != nil {
		c.t.Fatal(err)
	}
}

func (c *bridgeClient) peek(id int) (response, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	r, ok := c.got[id]
	return r, ok
}

func (c *bridgeClient) wait(id int, timeout time.Duration) response {
	c.t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		c.mu.Lock()
		r, ok := c.got[id]
		rev := c.rev
		c.mu.Unlock()
		if ok {
			return r
		}
		left := time.Until(deadline)
		if left <= 0 {
			c.t.Fatalf("no reply to request %d within %v", id, timeout)
		}
		timer := time.NewTimer(left)
		select {
		case <-rev:
		case <-timer.C:
		}
		timer.Stop()
	}
}

func TestBridgeQueuesWritesButNotReads(t *testing.T) {
	h := newHarness(t)
	entered := make(chan struct{}, 4)
	release := make(chan struct{})
	var hold atomic.Bool
	h.dial = func(context.Context, string) (remote, error) {
		return hookRemote{remote: h.remote, vaults: func(ctx context.Context) ([]op.VaultOverview, error) {
			if hold.Load() {
				entered <- struct{}{}
				select {
				case <-release:
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}
			return h.remote.Vaults(ctx)
		}}, nil
	}
	c, stop := newBridgeClient(t, h, strings.Repeat("ab", 32))
	defer stop()

	c.send(1, []string{"login"}, "ops_token")
	if r := c.wait(1, 10*time.Second); r.Code != 0 {
		t.Fatalf("login: %+v", r)
	}
	hold.Store(true)
	c.send(2, []string{"pull"}, "") // write 1: holds writeMu and lockStore, stalls in Vaults
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("pull did not reach Vaults")
	}

	// Reads must finish while a write is mid-flight.
	c.send(3, []string{"ls", "--json"}, "")
	if r := c.wait(3, 5*time.Second); r.Code != 0 {
		t.Errorf("ls during write: %+v", r)
	}
	c.send(4, []string{"status", "--json"}, "")
	if r := c.wait(4, 5*time.Second); r.Code != 0 {
		t.Errorf("status during write: %+v", r)
	}

	// More writes queue instead of failing on lockStore with exit 75.
	c.send(5, []string{"new-login"}, loginPayload("v1", "Queued Login", "quser", "qpass"))
	c.send(6, []string{"set", "v1/i1/password"}, "written-later")
	time.Sleep(150 * time.Millisecond)
	for _, id := range []int{5, 6} {
		if r, ok := c.peek(id); ok {
			t.Fatalf("write %d did not wait its turn: %+v", id, r)
		}
	}

	hold.Store(false)
	close(release)
	for _, id := range []int{2, 5, 6} {
		if r := c.wait(id, 10*time.Second); r.Code != 0 {
			t.Errorf("request %d failed: %+v", id, r)
		}
	}
	for i, want := range map[int]string{7: "written-later\n", 8: "quser\n", 9: "qpass\n"} {
		ref := map[int]string{7: "v1/i1/password", 8: "v1/Queued Login/username", 9: "v1/Queued Login/password"}[i]
		c.send(i, []string{"get", ref}, "")
		if r := c.wait(i, 5*time.Second); r.Code != 0 || r.Out != want {
			t.Errorf("get %s = %+v, want %q", ref, r, want)
		}
	}
	stop() // all bridge goroutines have finished; safe to inspect remote items

	n := 0
	for _, it := range h.remote.items["v1"] {
		if it.Title == "Queued Login" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("Queued Login exists %d times", n)
	}
}

func TestBridgeEOFStopsInFlight(t *testing.T) {
	h := newHarness(t)
	entered := make(chan struct{}, 1)
	cancelled := make(chan struct{}, 1)
	var hold atomic.Bool
	var vaultsCalls atomic.Int32
	h.dial = func(context.Context, string) (remote, error) {
		return hookRemote{remote: h.remote, vaults: func(ctx context.Context) ([]op.VaultOverview, error) {
			vaultsCalls.Add(1)
			if hold.Load() {
				entered <- struct{}{}
				select {
				case <-ctx.Done():
					cancelled <- struct{}{}
					return nil, ctx.Err()
				}
			}
			return h.remote.Vaults(ctx)
		}}, nil
	}
	c, stop := newBridgeClient(t, h, strings.Repeat("ab", 32))
	defer stop() // also releases inR and outR once EOF cleanup has run

	c.send(1, []string{"login"}, "ops_token")
	if r := c.wait(1, 10*time.Second); r.Code != 0 {
		t.Fatalf("login: %+v", r)
	}
	hold.Store(true)
	c.send(2, []string{"pull"}, "")
	c.send(3, []string{"set", "v1/i1/password"}, "never-written") // queued behind pull on writeMu
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("pull did not reach Vaults")
	}

	// Close only the bridge's input, as when the app process dies. cancel must run before
	// running.Wait so both the in-flight pull and the write queued behind it stop.
	c.inW.Close()
	stop() // fails on its own after 5s if the bridge hangs

	select {
	case <-cancelled:
	default:
		t.Error("the in-flight pull's context was not cancelled")
	}
	if n := vaultsCalls.Load(); n != 2 { // login and pull; the queued set never dialed
		t.Errorf("Vaults called %d times, want 2", n)
	}
	for _, call := range h.remote.calls {
		if call == "put" || call == "create" {
			t.Errorf("a write reached 1Password after EOF: %v", h.remote.calls)
		}
	}
}

func TestBridgeEOFFinishesAChange(t *testing.T) {
	h := newHarness(t)
	entered, release := make(chan struct{}, 1), make(chan struct{})
	var hold atomic.Bool
	h.dial = func(context.Context, string) (remote, error) {
		return hookRemote{remote: h.remote, vaults: func(ctx context.Context) ([]op.VaultOverview, error) {
			if hold.Load() {
				entered <- struct{}{}
				select {
				case <-release:
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}
			return h.remote.Vaults(ctx)
		}}, nil
	}
	c, stop := newBridgeClient(t, h, strings.Repeat("ab", 32))
	defer stop()

	c.send(1, []string{"login"}, "ops_token")
	if r := c.wait(1, 10*time.Second); r.Code != 0 {
		t.Fatalf("login: %+v", r)
	}
	hold.Store(true)
	c.send(2, []string{"set", "v1/i1/password"}, "typed-before-locking")
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("set did not reach Vaults")
	}

	// The app locks: its end of the pipe closes while the change is on its way.
	c.inW.Close()
	time.Sleep(50 * time.Millisecond)
	close(release)
	stop()
	if !slices.Contains(h.remote.calls, "put") {
		t.Errorf("the change was dropped: %v", h.remote.calls)
	}
}
