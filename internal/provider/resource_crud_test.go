package provider

import (
	"context"
	"strings"
	"testing"

	"github.com/IUCLabs/ccproxy/adminapi"
	"github.com/IUCLabs/ccproxy/adminapi/adminapitest"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func configured(t *testing.T, r resource.ResourceWithConfigure, c *adminapi.Client) {
	t.Helper()
	resp := &resource.ConfigureResponse{}
	r.Configure(context.Background(), resource.ConfigureRequest{ProviderData: c}, resp)
	mustOK(t, resp.Diagnostics)
}

func mustOK(t *testing.T, d diag.Diagnostics) {
	t.Helper()
	if d.HasError() {
		t.Fatalf("diagnostics: %v", d)
	}
}

func stateFor(t *testing.T, r resource.Resource, v any) tfsdk.State {
	t.Helper()
	ctx := context.Background()
	sr := &resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, sr)
	s := tfsdk.State{Schema: sr.Schema, Raw: tftypes.NewValue(sr.Schema.Type().TerraformType(ctx), nil)}
	if v != nil {
		mustOK(t, s.Set(ctx, v))
	}
	return s
}

func plan(s tfsdk.State) tfsdk.Plan { return tfsdk.Plan(s) }

func subPlan(alias, name string) subscriptionResourceModel {
	return subscriptionResourceModel{
		Alias:          types.StringValue(alias),
		Name:           types.StringValue(name),
		Enabled:        types.BoolValue(true),
		TokenExpiresAt: types.StringNull(),
		CreatedAt:      types.StringUnknown(),
		UpdatedAt:      types.StringUnknown(),
	}
}

func rolePlan(name string, subs ...string) roleResourceModel {
	return roleResourceModel{
		Name:                 types.StringValue(name),
		Subscriptions:        listOf(subs),
		TTLSeconds:           types.Int64Value(60),
		MaxTTLSeconds:        types.Int64Value(120),
		MaxKeysPerClient:     types.Int64Value(0),
		BoundServiceAccounts: setOf([]string{"ns/sa"}),
		BoundGroups:          setOf(nil),
		BoundEntities:        setOf(nil),
		CreatedAt:            types.StringUnknown(),
		UpdatedAt:            types.StringUnknown(),
	}
}

func createSub(t *testing.T, r *subscriptionResource, m subscriptionResourceModel) *resource.CreateResponse {
	t.Helper()
	resp := &resource.CreateResponse{State: stateFor(t, r, nil)}
	r.Create(context.Background(), resource.CreateRequest{Plan: plan(stateFor(t, r, m))}, resp)
	return resp
}

func TestSubscriptionCRUD(t *testing.T) {
	ctx := context.Background()
	_, c := adminapitest.NewServer(t)
	r := &subscriptionResource{}
	configured(t, r, c)

	cr := createSub(t, r, subPlan("team-a", "a@example.com"))
	mustOK(t, cr.Diagnostics)
	var got subscriptionResourceModel
	mustOK(t, cr.State.Get(ctx, &got))
	if got.CreatedAt.IsUnknown() || got.Name.ValueString() != "a@example.com" || !got.Enabled.ValueBool() {
		t.Fatalf("state = %+v", got)
	}

	if dup := createSub(t, r, subPlan("team-a", "other@example.com")); !dup.Diagnostics.HasError() ||
		dup.Diagnostics.Errors()[0].Summary() != "Subscription already exists" {
		t.Errorf("create over an existing alias: %v", dup.Diagnostics)
	}

	up := subPlan("team-a", "b@example.com")
	up.Enabled = types.BoolValue(false)
	ur := &resource.UpdateResponse{State: cr.State}
	r.Update(ctx, resource.UpdateRequest{Plan: plan(stateFor(t, r, up)), State: cr.State}, ur)
	mustOK(t, ur.Diagnostics)
	s, err := c.GetSubscription(ctx, "team-a")
	if err != nil || s.Name != "b@example.com" || s.Enabled {
		t.Fatalf("after update: %+v, %v", s, err)
	}

	if _, err := c.PutSubscription(ctx, "team-b", adminapi.PutSubscriptionRequest{Name: "c@example.com"}); err != nil {
		t.Fatal(err)
	}
	clash := subPlan("team-a", "c@example.com")
	cl := &resource.UpdateResponse{State: ur.State}
	r.Update(ctx, resource.UpdateRequest{Plan: plan(stateFor(t, r, clash)), State: ur.State}, cl)
	if !cl.Diagnostics.HasError() || cl.Diagnostics.Errors()[0].Summary() != "Subscription name already in use" {
		t.Errorf("name clash: %v", cl.Diagnostics)
	}

	rr := &resource.ReadResponse{State: ur.State}
	r.Read(ctx, resource.ReadRequest{State: ur.State}, rr)
	mustOK(t, rr.Diagnostics)
	if rr.State.Raw.IsNull() {
		t.Fatal("read removed an existing subscription")
	}

	dr := &resource.DeleteResponse{State: ur.State}
	r.Delete(ctx, resource.DeleteRequest{State: ur.State}, dr)
	mustOK(t, dr.Diagnostics)

	rr = &resource.ReadResponse{State: ur.State}
	r.Read(ctx, resource.ReadRequest{State: ur.State}, rr)
	mustOK(t, rr.Diagnostics)
	if !rr.State.Raw.IsNull() {
		t.Error("read of a deleted subscription must remove it from state")
	}

	dr = &resource.DeleteResponse{State: ur.State}
	r.Delete(ctx, resource.DeleteRequest{State: ur.State}, dr)
	mustOK(t, dr.Diagnostics)
}

func TestSubscriptionDeleteInUse(t *testing.T) {
	ctx := context.Background()
	_, c := adminapitest.NewServer(t)
	r := &subscriptionResource{}
	configured(t, r, c)
	cr := createSub(t, r, subPlan("team-a", "a@example.com"))
	mustOK(t, cr.Diagnostics)
	ttl := int64(60)
	if _, err := c.PutRole(ctx, "ci", adminapi.PutRoleRequest{Subscriptions: []string{"team-a"}, TTLSeconds: &ttl, MaxTTLSeconds: &ttl}); err != nil {
		t.Fatal(err)
	}

	dr := &resource.DeleteResponse{State: cr.State}
	r.Delete(ctx, resource.DeleteRequest{State: cr.State}, dr)
	if !dr.Diagnostics.HasError() {
		t.Fatal("deleting a subscription a role lists must fail")
	}
	d := dr.Diagnostics.Errors()[0]
	if d.Summary() != "Subscription still in use" || !strings.Contains(d.Detail(), "team-a") {
		t.Errorf("diagnostic = %s: %s", d.Summary(), d.Detail())
	}
	if _, err := c.GetSubscription(ctx, "team-a"); err != nil {
		t.Errorf("subscription gone after failed delete: %v", err)
	}
}

func TestRoleCRUD(t *testing.T) {
	ctx := context.Background()
	_, c := adminapitest.NewServer(t)
	for _, a := range []string{"a", "b"} {
		if _, err := c.PutSubscription(ctx, a, adminapi.PutSubscriptionRequest{Name: a + "@example.com"}); err != nil {
			t.Fatal(err)
		}
	}
	r := &roleResource{}
	configured(t, r, c)

	cr := &resource.CreateResponse{State: stateFor(t, r, nil)}
	r.Create(ctx, resource.CreateRequest{Plan: plan(stateFor(t, r, rolePlan("ci", "b", "a")))}, cr)
	mustOK(t, cr.Diagnostics)
	got, err := c.GetRole(ctx, "ci")
	if err != nil || strings.Join(got.Subscriptions, ",") != "b,a" || strings.Join(got.BoundServiceAccounts, ",") != "ns/sa" {
		t.Fatalf("role = %+v, %v", got, err)
	}

	bad := &resource.UpdateResponse{State: cr.State}
	r.Update(ctx, resource.UpdateRequest{Plan: plan(stateFor(t, r, rolePlan("ci", "missing"))), State: cr.State}, bad)
	if !bad.Diagnostics.HasError() {
		t.Error("listing an unknown subscription must fail")
	}

	up := rolePlan("ci", "a")
	up.MaxKeysPerClient = types.Int64Value(3)
	ur := &resource.UpdateResponse{State: cr.State}
	r.Update(ctx, resource.UpdateRequest{Plan: plan(stateFor(t, r, up)), State: cr.State}, ur)
	mustOK(t, ur.Diagnostics)
	if got, _ := c.GetRole(ctx, "ci"); strings.Join(got.Subscriptions, ",") != "a" || got.MaxKeysPerClient != 3 {
		t.Errorf("after update: %+v", got)
	}

	if err := c.DeleteRole(ctx, "ci"); err != nil {
		t.Fatal(err)
	}
	rr := &resource.ReadResponse{State: ur.State}
	r.Read(ctx, resource.ReadRequest{State: ur.State}, rr)
	mustOK(t, rr.Diagnostics)
	if !rr.State.Raw.IsNull() {
		t.Error("read of a deleted role must remove it from state")
	}
	dr := &resource.DeleteResponse{State: ur.State}
	r.Delete(ctx, resource.DeleteRequest{State: ur.State}, dr)
	mustOK(t, dr.Diagnostics)
}

func TestRoleValidateConfig(t *testing.T) {
	ctx := context.Background()
	r := &roleResource{}
	for _, tc := range []struct {
		ttl, max int64
		ok       bool
	}{{60, 60, true}, {60, 120, true}, {120, 60, false}} {
		m := rolePlan("ci")
		m.TTLSeconds, m.MaxTTLSeconds = types.Int64Value(tc.ttl), types.Int64Value(tc.max)
		s := stateFor(t, r, m)
		resp := &resource.ValidateConfigResponse{}
		r.ValidateConfig(ctx, resource.ValidateConfigRequest{Config: tfsdk.Config(s)}, resp)
		if resp.Diagnostics.HasError() == tc.ok {
			t.Errorf("ttl=%d max=%d: %v", tc.ttl, tc.max, resp.Diagnostics)
		}
	}
}

func TestRoleReadDuplicateBindings(t *testing.T) {
	ctx := context.Background()
	_, c := adminapitest.NewServer(t)
	ttl := int64(60)
	if _, err := c.PutRole(ctx, "ci", adminapi.PutRoleRequest{
		TTLSeconds: &ttl, MaxTTLSeconds: &ttl,
		BoundServiceAccounts: []string{"ns/sa", "ns/sa"},
		BoundGroups:          []string{"g", "h", "g"},
		BoundEntities:        []string{"e", "e"},
	}); err != nil {
		t.Fatal(err)
	}
	if got, err := c.GetRole(ctx, "ci"); err != nil || len(got.BoundGroups) != 3 {
		t.Fatalf("server must keep the duplicates for this test to mean anything: %+v, %v", got, err)
	}
	r := &roleResource{}
	configured(t, r, c)
	prior := stateFor(t, r, rolePlan("ci"))
	rr := &resource.ReadResponse{State: prior}
	r.Read(ctx, resource.ReadRequest{State: prior}, rr)
	mustOK(t, rr.Diagnostics)
	var got roleResourceModel
	mustOK(t, rr.State.Get(ctx, &got))
	if len(got.BoundServiceAccounts.Elements()) != 1 || len(got.BoundGroups.Elements()) != 2 || len(got.BoundEntities.Elements()) != 1 {
		t.Errorf("bindings = %s %s %s", got.BoundServiceAccounts, got.BoundGroups, got.BoundEntities)
	}
}
