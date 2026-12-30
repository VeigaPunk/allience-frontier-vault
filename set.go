package main

import (
	"context"
	"crypto/rand"
	"math/big"
	"slices"
	"strings"

	op "github.com/1password/onepassword-sdk-go"
)

type setMode int

const (
	setValue    setMode = iota // store the given value
	setGenerate                // generate a value unless the field already has one
	setRotate                  // always generate a new value
)

// set makes a field hold a value and reports created, updated or unchanged. The store must
// have been pulled just before, so that the item is current.
func set(ctx context.Context, r remote, s *store, target ref, mode setMode, value string) (string, error) {
	v, err := s.findVault(target.vault)
	if err != nil {
		return "", err
	}
	at := slices.IndexFunc(s.Vaults, func(x vault) bool { return x.ID == v.ID })
	it, err := s.findItem(v.ID, target.item)
	if err != nil {
		if !isMissing(v, target.item) {
			return "", err // ambiguous
		}
		it = op.Item{Title: target.item, Category: op.ItemCategoryLogin, VaultID: v.ID}
		if err := putField(&it, target, value); err != nil {
			return "", err
		}
		made, err := r.Create(ctx, op.ItemCreateParams{
			Title: it.Title, Category: it.Category, VaultID: v.ID, Fields: it.Fields, Sections: it.Sections,
		})
		if err != nil {
			return "", upstream(err)
		}
		s.Vaults[at].Items = append(s.Vaults[at].Items, made)
		return "created", nil
	}
	if f, err := findField(it, target.section, target.field); err == nil {
		if mode == setValue && f.Value == value || mode == setGenerate && f.Value != "" {
			return "unchanged", nil
		}
	}
	it.Fields, it.Sections = slices.Clone(it.Fields), slices.Clone(it.Sections)
	if err := putField(&it, target, value); err != nil {
		return "", err
	}
	saved, err := r.Put(ctx, it)
	if err != nil {
		return "", upstream(err)
	}
	items := s.Vaults[at].Items
	items[slices.IndexFunc(items, func(x op.Item) bool { return x.ID == it.ID })] = saved
	return "updated", nil
}

// createLogin makes a login from all its fields in one Create, and never changes an item
// that is already in the vault. The store must have been pulled just before.
func createLogin(ctx context.Context, r remote, s *store, vaultName, title, username, password string) error {
	v, err := s.findVault(vaultName)
	if err != nil {
		return err
	}
	if !isMissing(v, title) {
		return fail(exitFailure, "this vault already has an item called %q", title)
	}
	if password == "" {
		password = generate(32)
	}
	it := op.Item{Title: title, Category: op.ItemCategoryLogin, VaultID: v.ID}
	if username != "" {
		if err := putField(&it, ref{field: "username"}, username); err != nil {
			return err
		}
	}
	if err := putField(&it, ref{field: "password"}, password); err != nil {
		return err
	}
	made, err := r.Create(ctx, op.ItemCreateParams{
		Title: it.Title, Category: it.Category, VaultID: v.ID, Fields: it.Fields, Sections: it.Sections,
	})
	if err != nil {
		return upstream(err)
	}
	at := slices.IndexFunc(s.Vaults, func(x vault) bool { return x.ID == v.ID })
	s.Vaults[at].Items = append(s.Vaults[at].Items, made)
	return nil
}

func isMissing(v vault, name string) bool {
	return !slices.ContainsFunc(v.Items, func(i op.Item) bool { return i.ID == name || strings.EqualFold(i.Title, name) })
}

func putField(it *op.Item, t ref, value string) error {
	f, err := findField(*it, t.section, t.field)
	if err == nil {
		at := slices.IndexFunc(it.Fields, func(x op.ItemField) bool {
			return x.ID == f.ID && sectionTitle(*it, x) == sectionTitle(*it, f)
		})
		it.Fields[at].Value, it.Fields[at].Details = value, nil
		return nil
	}
	if slices.ContainsFunc(it.Fields, func(x op.ItemField) bool { return t.section == "" && strings.EqualFold(x.Title, t.field) }) {
		return err // ambiguous
	}
	name := strings.ToLower(t.field)
	if t.section == "" && it.Category == op.ItemCategoryLogin && (name == "username" || name == "password") {
		kind := op.ItemFieldTypeConcealed
		if name == "username" {
			kind = op.ItemFieldTypeText
		}
		it.Fields = append(it.Fields, op.ItemField{ID: name, Title: name, FieldType: kind, Value: value})
		return nil
	}
	kind := op.ItemFieldTypeConcealed
	if strings.HasPrefix(value, "otpauth://") {
		kind = op.ItemFieldTypeTOTP
	}
	title := t.section
	if title == "" {
		title = "Details"
	}
	at := slices.IndexFunc(it.Sections, func(x op.ItemSection) bool { return x.ID == title || strings.EqualFold(x.Title, title) })
	if at < 0 {
		it.Sections = append(it.Sections, op.ItemSection{ID: randomString(26, lower+digits), Title: title})
		at = len(it.Sections) - 1
	}
	it.Fields = append(it.Fields, op.ItemField{
		ID: randomString(26, lower+digits), Title: t.field, SectionID: &it.Sections[at].ID, FieldType: kind, Value: value,
	})
	return nil
}

const (
	lower   = "abcdefghijklmnopqrstuvwxyz"
	upper   = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	digits  = "0123456789"
	symbols = "-_.!@%+"
)

func randomString(n int, alphabet string) string {
	out := make([]byte, n)
	for i := range out {
		k, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			panic(err)
		}
		out[i] = alphabet[k.Int64()]
	}
	return string(out)
}

// generate returns a password with at least one character of every class.
func generate(n int) string {
	for {
		p := randomString(n, lower+upper+digits+symbols)
		if strings.ContainsAny(p, lower) && strings.ContainsAny(p, upper) && strings.ContainsAny(p, digits) && strings.ContainsAny(p, symbols) {
			return p
		}
	}
}
