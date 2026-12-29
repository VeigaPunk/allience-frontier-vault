//go:build afvdemo

package main

import (
	"context"
	"errors"
	"slices"
	"time"

	op "github.com/1password/onepassword-sdk-go"
)

// The simulator tests build afv with the tag afvdemo: the token ops_demo then opens these made-up
// vaults instead of 1Password. No released app contains this file.

func init() {
	made := newDemo()
	dialing = func(ctx context.Context, token string) (remote, error) {
		if token == "ops_demo" {
			return made, nil
		}
		return dial(ctx, token)
	}
}

type demo struct {
	vaults []op.VaultOverview
	items  []op.Item
}

func newDemo() *demo {
	at, section := time.Now(), "s1"
	login := func(id, vault, title, site, user, pass string) op.Item {
		return op.Item{ID: id, Title: title, Category: op.ItemCategoryLogin, VaultID: vault, Version: 1, UpdatedAt: at,
			Websites: []op.Website{{URL: site}},
			Fields: []op.ItemField{
				{ID: "username", Title: "username", FieldType: op.ItemFieldTypeText, Value: user},
				{ID: "password", Title: "password", FieldType: op.ItemFieldTypeConcealed, Value: pass},
			}}
	}
	harbour := login("i1", "v1", "Harbour Post", "https://post.example.com/login", "sam@example.com", "correct-horse-battery")
	harbour.Sections = []op.ItemSection{{ID: section, Title: "Security"}}
	harbour.Fields = append(harbour.Fields, op.ItemField{ID: "otp", Title: "one-time password", SectionID: &section,
		FieldType: op.ItemFieldTypeTOTP, Value: "otpauth://totp/x?secret=GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"})
	harbour.Notes = "The side door is on the left."
	return &demo{
		[]op.VaultOverview{{ID: "v1", Title: "Phone", ContentVersion: 1}, {ID: "v2", Title: "House", ContentVersion: 1}},
		[]op.Item{
			harbour,
			login("i2", "v1", "Bakery", "https://www.bakery.example", "sam", "rye-and-salt"),
			login("i3", "v2", "Router", "http://192.168.0.1", "admin", "no-more-admin"),
		},
	}
}

func (d *demo) touch(vaultID string) time.Time {
	for i := range d.vaults {
		if d.vaults[i].ID == vaultID {
			d.vaults[i].ContentVersion++
		}
	}
	return time.Now()
}

func (d *demo) Vaults(context.Context) ([]op.VaultOverview, error) {
	return slices.Clone(d.vaults), nil
}

func (d *demo) List(_ context.Context, v string) (out []op.ItemOverview, _ error) {
	for _, it := range d.items {
		if it.VaultID == v {
			out = append(out, op.ItemOverview{ID: it.ID, Title: it.Title, VaultID: v, UpdatedAt: it.UpdatedAt})
		}
	}
	return out, nil
}

func (d *demo) GetAll(_ context.Context, v string, ids []string) (out []op.Response[op.Item, op.ItemsGetAllError], _ error) {
	for _, it := range d.items {
		if it.VaultID == v && slices.Contains(ids, it.ID) {
			out = append(out, op.Response[op.Item, op.ItemsGetAllError]{Content: &it})
		}
	}
	return out, nil
}

func (d *demo) Create(_ context.Context, p op.ItemCreateParams) (op.Item, error) {
	it := op.Item{ID: "new-" + p.Title, Title: p.Title, Category: p.Category, VaultID: p.VaultID, Fields: p.Fields, Sections: p.Sections, Version: 1, UpdatedAt: d.touch(p.VaultID)}
	d.items = append(d.items, it)
	return it, nil
}

func (d *demo) Put(_ context.Context, it op.Item) (op.Item, error) {
	for i, have := range d.items {
		if have.ID == it.ID {
			it.Version++
			it.UpdatedAt = d.touch(it.VaultID)
			d.items[i] = it
			return it, nil
		}
	}
	return op.Item{}, errors.New("no such item")
}
