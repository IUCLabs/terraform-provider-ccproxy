package provider

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/IUCLabs/ccproxy/adminapi"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestSubscriptionRequest(t *testing.T) {
	req, err := subscriptionRequest(subscriptionResourceModel{
		Alias:          types.StringValue("team-a"),
		Name:           types.StringValue("user@example.com"),
		Enabled:        types.BoolValue(false),
		TokenExpiresAt: types.StringValue("2027-01-31T10:00:00+10:00"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if req.Alias != "" || req.Name != "user@example.com" || req.Enabled == nil || *req.Enabled {
		t.Errorf("request = %+v", req)
	}
	if want := time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC); req.TokenExpiresAt == nil || !req.TokenExpiresAt.Equal(want) {
		t.Errorf("token_expires_at = %v, want %v", req.TokenExpiresAt, want)
	}
}

func TestSubscriptionRequestDefaults(t *testing.T) {
	req, err := subscriptionRequest(subscriptionResourceModel{
		Name:           types.StringValue("n"),
		Enabled:        types.BoolNull(),
		TokenExpiresAt: types.StringNull(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if req.Enabled == nil || !*req.Enabled {
		t.Error("enabled must always be sent, defaulting to true, since PUT is a full replace")
	}
	if req.TokenExpiresAt != nil {
		t.Errorf("token_expires_at = %v, want nil", req.TokenExpiresAt)
	}
}

func TestSubscriptionRequestBadTime(t *testing.T) {
	if _, err := subscriptionRequest(subscriptionResourceModel{TokenExpiresAt: types.StringValue("31/01/2027")}); err == nil {
		t.Error("expected an error for a non-RFC 3339 timestamp")
	}
}

func TestSubscriptionModel(t *testing.T) {
	exp := time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC)
	created := time.Date(2026, 12, 1, 2, 3, 4, 500, time.FixedZone("x", 3600))
	api := adminapi.Subscription{Alias: "team-a", Name: "user@example.com", Enabled: true, TokenExpiresAt: &exp, CreatedAt: created, UpdatedAt: created}

	m := subscriptionModel(subscriptionResourceModel{TokenExpiresAt: types.StringValue("2027-01-31T10:00:00+10:00")}, api)
	if m.TokenExpiresAt.ValueString() != "2027-01-31T10:00:00+10:00" {
		t.Errorf("same instant must keep the configured spelling, got %s", m.TokenExpiresAt)
	}
	m = subscriptionModel(subscriptionResourceModel{TokenExpiresAt: types.StringValue("2027-02-01T00:00:00Z")}, api)
	if m.TokenExpiresAt.ValueString() != "2027-01-31T00:00:00Z" {
		t.Errorf("drifted expiry must show the server value, got %s", m.TokenExpiresAt)
	}
	if m.Alias.ValueString() != "team-a" || m.Name.ValueString() != "user@example.com" || !m.Enabled.ValueBool() {
		t.Errorf("model = %+v", m)
	}
	if m.CreatedAt.ValueString() != "2026-12-01T01:03:04Z" {
		t.Errorf("created_at = %s", m.CreatedAt)
	}

	frac := time.Date(2027, 1, 31, 10, 0, 0, 123456000, time.FixedZone("x", 10*3600))
	api.TokenExpiresAt = &frac
	if m := subscriptionModel(subscriptionResourceModel{TokenExpiresAt: types.StringNull()}, api); m.TokenExpiresAt.ValueString() != "2027-01-31T00:00:00.123456Z" {
		t.Errorf("server value must be shown in UTC with its fraction, got %s", m.TokenExpiresAt)
	}

	api.TokenExpiresAt = nil
	if m := subscriptionModel(subscriptionResourceModel{TokenExpiresAt: types.StringValue("2027-01-31T00:00:00Z")}, api); !m.TokenExpiresAt.IsNull() {
		t.Errorf("cleared expiry must be null, got %s", m.TokenExpiresAt)
	}
}

func TestRFC3339Validator(t *testing.T) {
	for s, ok := range map[string]bool{
		"2027-01-31T00:00:00Z":           true,
		"2027-01-31T10:00:00+10:00":      true,
		"2027-01-31T00:00:00.123456Z":    true,
		"2027-01-31T00:00:00.1234560Z":   true,
		"2027-01-31T00:00:00.1234567Z":   false,
		"2027-01-31T00:00:00.000000001Z": false,
		"31/01/2027":                     false,
		"2027-01-31":                     false,
	} {
		resp := &validator.StringResponse{}
		rfc3339Validator{}.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(s)}, resp)
		if resp.Diagnostics.HasError() == ok {
			t.Errorf("%s: valid = %v, want %v", s, !ok, ok)
		}
	}
}

func TestSameInstant(t *testing.T) {
	for _, tc := range []struct {
		state, config types.String
		want          string
	}{
		{types.StringValue("2027-01-31T00:00:00Z"), types.StringValue("2027-01-31T10:00:00+10:00"), "2027-01-31T00:00:00Z"},
		{types.StringValue("2027-01-31T00:00:00Z"), types.StringValue("2027-01-31T10:00:01+10:00"), "2027-01-31T10:00:01+10:00"},
		{types.StringNull(), types.StringValue("2027-01-31T10:00:00+10:00"), "2027-01-31T10:00:00+10:00"},
	} {
		resp := &planmodifier.StringResponse{PlanValue: tc.config}
		sameInstant{}.PlanModifyString(context.Background(), planmodifier.StringRequest{StateValue: tc.state, ConfigValue: tc.config, PlanValue: tc.config}, resp)
		if resp.PlanValue.ValueString() != tc.want {
			t.Errorf("state %s config %s: plan = %s, want %s", tc.state, tc.config, resp.PlanValue, tc.want)
		}
	}
	resp := &planmodifier.StringResponse{PlanValue: types.StringNull()}
	sameInstant{}.PlanModifyString(context.Background(), planmodifier.StringRequest{StateValue: types.StringValue("2027-01-31T00:00:00Z"), ConfigValue: types.StringNull(), PlanValue: types.StringNull()}, resp)
	if !resp.PlanValue.IsNull() {
		t.Errorf("removing the expiry must plan null, got %s", resp.PlanValue)
	}
}

func TestRoleModelDedupesBindings(t *testing.T) {
	m := roleModel(adminapi.Role{Name: "ci", BoundServiceAccounts: []string{"a/b", "c/d", "a/b"}, BoundGroups: []string{"g", "g"}})
	if len(m.BoundServiceAccounts.Elements()) != 2 || len(m.BoundGroups.Elements()) != 1 || len(m.BoundEntities.Elements()) != 0 {
		t.Errorf("bindings = %s %s %s", m.BoundServiceAccounts, m.BoundGroups, m.BoundEntities)
	}
	if got := strings.Join(dedupe([]string{"b", "a", "b", "c", "a"}), ","); got != "b,a,c" {
		t.Errorf("dedupe must keep first-seen order, got %s", got)
	}
}

func TestRoleRoundTrip(t *testing.T) {
	ctx := context.Background()
	api := adminapi.Role{
		Name:                 "ci",
		Subscriptions:        []string{"b", "a"},
		TTLSeconds:           3600,
		MaxTTLSeconds:        86400,
		MaxKeysPerClient:     5,
		BoundServiceAccounts: []string{"ns/sa"},
		BoundGroups:          []string{"admins"},
		BoundEntities:        []string{},
	}
	m := roleModel(api)
	if m.BoundEntities.IsNull() || len(m.BoundEntities.Elements()) != 0 {
		t.Errorf("empty bindings must be an empty set, got %s", m.BoundEntities)
	}
	var diags diag.Diagnostics
	req := roleRequest(ctx, m, &diags)
	if diags.HasError() {
		t.Fatal(diags)
	}
	if strings.Join(req.Subscriptions, ",") != "b,a" {
		t.Errorf("subscriptions must keep their order, got %v", req.Subscriptions)
	}
	if *req.TTLSeconds != 3600 || *req.MaxTTLSeconds != 86400 || req.MaxKeysPerClient != 5 {
		t.Errorf("request = %+v", req)
	}
	if strings.Join(req.BoundServiceAccounts, ",") != "ns/sa" || strings.Join(req.BoundGroups, ",") != "admins" || len(req.BoundEntities) != 0 {
		t.Errorf("bindings = %+v", req)
	}
	if req.Name != "" {
		t.Error("name is carried by the path, not the body")
	}
}

func TestIdentifierRE(t *testing.T) {
	for s, ok := range map[string]bool{
		"team-a":                true,
		"0_x":                   true,
		strings.Repeat("a", 63): true,
		strings.Repeat("a", 64): false,
		"":                      false,
		"-a":                    false,
		"Team":                  false,
		"a.b":                   false,
		"a/b":                   false,
	} {
		if identifierRE.MatchString(s) != ok {
			t.Errorf("identifierRE(%q) = %v, want %v", s, !ok, ok)
		}
	}
}

func TestNameRE(t *testing.T) {
	for s, ok := range map[string]bool{
		"user@example.com": true,
		"a":                true,
		"with space":       true,
		"x.y":              true,
		"":                 false,
		" lead":            false,
		"trail ":           false,
		"trail\u00a0":      false,
		"a/b":              false,
		"tab\tin":          false,
		"nl\n":             false,
	} {
		if nameRE.MatchString(s) != ok {
			t.Errorf("nameRE(%q) = %v, want %v", s, !ok, ok)
		}
	}
}
