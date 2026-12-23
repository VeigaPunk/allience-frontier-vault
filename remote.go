package main

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	op "github.com/1password/onepassword-sdk-go"
)

// remote is the part of 1Password afv talks to. Only login, pull and set use it.
type remote interface {
	Vaults(ctx context.Context) ([]op.VaultOverview, error)
	List(ctx context.Context, vaultID string) ([]op.ItemOverview, error)
	GetAll(ctx context.Context, vaultID string, ids []string) ([]op.Response[op.Item, op.ItemsGetAllError], error)
	Create(ctx context.Context, params op.ItemCreateParams) (op.Item, error)
	Put(ctx context.Context, item op.Item) (op.Item, error)
}

type sdk struct{ c *op.Client }

func dial(ctx context.Context, token string) (remote, error) {
	c, err := op.NewClient(ctx, op.WithServiceAccountToken(token), op.WithIntegrationInfo("Allience Frontier Vault", "v"+version))
	if err != nil {
		return nil, err
	}
	return sdk{c}, nil
}

func (s sdk) Vaults(ctx context.Context) ([]op.VaultOverview, error) { return s.c.Vaults().List(ctx) }
func (s sdk) List(ctx context.Context, v string) ([]op.ItemOverview, error) {
	return s.c.Items().List(ctx, v)
}
func (s sdk) GetAll(ctx context.Context, v string, ids []string) ([]op.Response[op.Item, op.ItemsGetAllError], error) {
	r, err := s.c.Items().GetAll(ctx, v, ids)
	return r.IndividualResponses, err
}
func (s sdk) Create(ctx context.Context, p op.ItemCreateParams) (op.Item, error) {
	return s.c.Items().Create(ctx, p)
}
func (s sdk) Put(ctx context.Context, i op.Item) (op.Item, error) { return s.c.Items().Put(ctx, i) }

var tokenPattern = regexp.MustCompile(`ops_[A-Za-z0-9_\-+/=]+`)

func upstream(err error) error {
	// A failed request ends inside the SDK's WebAssembly core, which appends its stack trace.
	text, _, _ := strings.Cut(err.Error(), " (recovered by wazero)")
	return fail(exitUpstream, "1Password: %s", tokenPattern.ReplaceAllString(text, "ops_…"))
}

const batch = 50 // items per GetAll call

type changes struct {
	Fetched int `json:"fetched"`
	Removed int `json:"removed"`
	Skipped int `json:"skipped"`
	dirty   bool
}

// pull brings s to the state of 1Password with as few calls as possible: one call when
// nothing changed, and for a changed vault one listing plus the items that differ.
// s is modified only on success.
func pull(ctx context.Context, r remote, s *store, full bool) (changes, error) {
	var ch changes
	remoteVaults, err := r.Vaults(ctx)
	if err != nil {
		return ch, upstream(err)
	}
	old := map[string]vault{}
	for _, v := range s.Vaults {
		old[v.ID] = v
	}
	next := make([]vault, 0, len(remoteVaults))
	for _, rv := range remoteVaults {
		have, known := old[rv.ID]
		delete(old, rv.ID)
		if known && !full && have.Complete && have.Version == rv.ContentVersion {
			ch.dirty = ch.dirty || have.Title != rv.Title
			have.Title = rv.Title
			next = append(next, have)
			continue
		}
		v, err := pullVault(ctx, r, rv, have.Items, full, &ch)
		if err != nil {
			return ch, err
		}
		ch.dirty = true
		next = append(next, v)
	}
	for _, gone := range old {
		ch.Removed += len(gone.Items)
		ch.dirty = true
	}
	s.Vaults = next
	return ch, nil
}

func pullVault(ctx context.Context, r remote, rv op.VaultOverview, have []op.Item, full bool, ch *changes) (vault, error) {
	v := vault{ID: rv.ID, Title: rv.Title, Version: rv.ContentVersion, Complete: true}
	listed, err := r.List(ctx, rv.ID)
	if err != nil {
		return v, upstream(err)
	}
	local := map[string]op.Item{}
	for _, it := range have {
		local[it.ID] = it
	}
	var want []string
	for _, o := range listed {
		if it, ok := local[o.ID]; full || !ok || !it.UpdatedAt.Equal(o.UpdatedAt) {
			want = append(want, o.ID)
		}
	}
	for start := 0; start < len(want); start += batch {
		ids := want[start:min(start+batch, len(want))]
		got, err := r.GetAll(ctx, rv.ID, ids)
		if err != nil {
			return v, upstream(err)
		}
		fetched := 0
		for _, g := range got {
			if g.Content != nil {
				local[g.Content.ID] = *g.Content
				fetched++
			}
		}
		ch.Fetched += fetched
		if fetched < len(ids) { // keep the previous copy, if any, and retry on the next pull
			ch.Skipped += len(ids) - fetched
			v.Complete = false
		}
	}
	for _, o := range listed {
		if it, ok := local[o.ID]; ok {
			v.Items = append(v.Items, it)
			delete(local, o.ID)
		}
	}
	ch.Removed += len(local)
	return v, nil
}

func (c changes) String() string {
	s := "up to date"
	if c.Fetched+c.Removed > 0 {
		s = fmt.Sprintf("%d fetched, %d removed", c.Fetched, c.Removed)
	}
	if c.Skipped > 0 {
		s += fmt.Sprintf(", %d could not be read", c.Skipped)
	}
	return s
}
