package main

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"hash"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	op "github.com/1password/onepassword-sdk-go"
)

// ref names one field: [op://][VAULT/]ITEM[/[SECTION/]FIELD]. Without a scheme two parts are
// ITEM/FIELD, one is ITEM and its password; op:// always starts with the vault.
type ref struct{ vault, item, section, field string }

func parseRef(s string) (ref, error) {
	bad := func(why string) (ref, error) { return ref{}, fail(exitUsage, "bad reference %q: %s", s, why) }
	path, isURI := strings.CutPrefix(s, "op://")
	if p, query, ok := strings.Cut(path, "?"); ok && isURI {
		if query != "attribute=otp" && query != "attribute=totp" {
			return bad("only ?attribute=otp is supported")
		}
		path = p
	}
	parts := strings.Split(path, "/")
	if slices.Contains(parts, "") {
		return bad("empty part")
	}
	switch n := len(parts); {
	case n == 1 && !isURI:
		return ref{item: parts[0], field: "password"}, nil
	case n == 2 && !isURI:
		return ref{item: parts[0], field: parts[1]}, nil
	case n == 3:
		return ref{vault: parts[0], item: parts[1], field: parts[2]}, nil
	case n == 4:
		return ref{vault: parts[0], item: parts[1], section: parts[2], field: parts[3]}, nil
	}
	return bad("expected [VAULT/]ITEM/FIELD or op://VAULT/ITEM/[SECTION/]FIELD")
}

// one returns the only match. An ID match beats a title match; titles ignore case.
func one[T any](kind, name string, all []T, id func(T) string, title func(T) string) (T, error) {
	var hits []T
	for _, x := range all {
		if id(x) == name {
			return x, nil
		}
		if strings.EqualFold(title(x), name) {
			hits = append(hits, x)
		}
	}
	var zero T
	switch len(hits) {
	case 1:
		return hits[0], nil
	case 0:
		return zero, fail(exitNotFound, "no %s %q; if it is new, run: afv pull", kind, name)
	}
	ids := make([]string, len(hits))
	for i, h := range hits {
		ids[i] = id(h)
	}
	return zero, fail(exitNotFound, "%d %ss are called %q; use an ID: %s", len(hits), kind, name, strings.Join(ids, ", "))
}

func (s *store) findVault(name string) (vault, error) {
	return one("vault", name, s.Vaults, func(v vault) string { return v.ID }, func(v vault) string { return v.Title })
}

func (s *store) findItem(vaultName, name string) (op.Item, error) {
	vaults := s.Vaults
	if vaultName != "" {
		v, err := s.findVault(vaultName)
		if err != nil {
			return op.Item{}, err
		}
		vaults = []vault{v}
	}
	var items []op.Item
	for _, v := range vaults {
		items = append(items, v.Items...)
	}
	return one("item", name, items, func(i op.Item) string { return i.ID }, func(i op.Item) string { return i.Title })
}

func sectionTitle(it op.Item, f op.ItemField) string {
	if f.SectionID != nil {
		for _, s := range it.Sections {
			if s.ID == *f.SectionID {
				return s.Title
			}
		}
	}
	return ""
}

func findField(it op.Item, section, name string) (op.ItemField, error) {
	fields := it.Fields
	if section != "" {
		fields = nil
		for _, f := range it.Fields {
			if f.SectionID != nil && (*f.SectionID == section || strings.EqualFold(sectionTitle(it, f), section)) {
				fields = append(fields, f)
			}
		}
	}
	return one("field", name, fields, func(f op.ItemField) string { return f.ID }, func(f op.ItemField) string { return f.Title })
}

// resolve returns the value a reference stands for; for a one-time password, the current code.
func (s *store) resolve(text string, now time.Time) (string, error) {
	r, err := parseRef(text)
	if err != nil {
		return "", err
	}
	it, err := s.findItem(r.vault, r.item)
	if err != nil {
		return "", err
	}
	f, err := findField(it, r.section, r.field)
	if err != nil {
		if r.section == "" && it.Notes != "" && strings.EqualFold(r.field, "notes") {
			return it.Notes, nil
		}
		return "", err
	}
	if f.FieldType == op.ItemFieldTypeTOTP {
		return totp(f.Value, now)
	}
	return f.Value, nil
}

type totpSpec struct {
	key            []byte
	digits, period int
	algorithm      func() hash.Hash
}

// parseTOTP reads an otpauth:// URI or a bare base32 seed.
func parseTOTP(seed string) (totpSpec, error) {
	t := totpSpec{digits: 6, period: 30, algorithm: sha1.New}
	if u, err := url.Parse(seed); err == nil && u.Scheme == "otpauth" {
		q := u.Query()
		seed = q.Get("secret")
		if n, err := strconv.Atoi(q.Get("digits")); err == nil {
			t.digits = n
		}
		if n, err := strconv.Atoi(q.Get("period")); err == nil {
			t.period = n
		}
		switch strings.ToUpper(q.Get("algorithm")) {
		case "", "SHA1":
		case "SHA256":
			t.algorithm = sha256.New
		case "SHA512":
			t.algorithm = sha512.New
		default:
			return t, fail(exitFailure, "unsupported one-time password algorithm")
		}
	}
	clean := strings.ToUpper(strings.NewReplacer(" ", "", "-", "", "=", "").Replace(seed))
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(clean)
	if err != nil || len(key) == 0 || t.digits < 6 || t.digits > 9 || t.period < 1 {
		return t, fail(exitFailure, "the one-time password field holds no usable seed")
	}
	t.key = key
	return t, nil
}

// totp computes an RFC 6238 code.
func totp(seed string, now time.Time) (string, error) {
	t, err := parseTOTP(seed)
	if err != nil {
		return "", err
	}
	return hotp(t.algorithm, t.key, uint64(now.Unix())/uint64(t.period), t.digits), nil
}

func hotp(algorithm func() hash.Hash, key []byte, counter uint64, digits int) string {
	mac := hmac.New(algorithm, key)
	binary.Write(mac, binary.BigEndian, counter)
	sum := mac.Sum(nil)
	code := binary.BigEndian.Uint32(sum[sum[len(sum)-1]&0xf:]) & 0x7fffffff
	mod := uint32(1)
	for range digits {
		mod *= 10
	}
	return fmt.Sprintf("%0*d", digits, code%mod)
}

var secretName = regexp.MustCompile(`(?i)pass|secret|token|key|\bpin\b|cvv|cvc|code|recovery|backup|seed|answer|credential|ssn`)

// visible reports whether a field may be printed by `show`. Everything not known to be
// harmless is hidden: by type, by the kind of item, and by a name that sounds secret.
func visible(it op.Item, f op.ItemField) bool {
	switch it.Category {
	case op.ItemCategoryLogin, op.ItemCategoryPassword, op.ItemCategoryAPICredentials, op.ItemCategoryServer, op.ItemCategoryDatabase:
	default:
		return false
	}
	switch f.FieldType {
	case op.ItemFieldTypeText, op.ItemFieldTypeEmail, op.ItemFieldTypeMenu, op.ItemFieldTypeDate, op.ItemFieldTypeMonthYear:
		return !secretName.MatchString(f.Title)
	}
	return false
}
