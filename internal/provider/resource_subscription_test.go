package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func modifySubPlan(t *testing.T, state, planned *subscriptionResourceModel) *resource.ModifyPlanResponse {
	t.Helper()
	r := &subscriptionResource{}
	var st, pl any
	if state != nil {
		st = *state
	}
	if planned != nil {
		pl = *planned
	}
	p := plan(stateFor(t, r, pl))
	resp := &resource.ModifyPlanResponse{Plan: p}
	r.ModifyPlan(context.Background(), resource.ModifyPlanRequest{State: stateFor(t, r, st), Plan: p}, resp)
	mustOK(t, resp.Diagnostics)
	return resp
}

func plannedUpdatedAt(t *testing.T, resp *resource.ModifyPlanResponse) types.String {
	t.Helper()
	var v types.String
	mustOK(t, resp.Plan.GetAttribute(context.Background(), path.Root("updated_at"), &v))
	return v
}

func storedSub() subscriptionResourceModel {
	m := subPlan("team-a", "a@example.com")
	m.CreatedAt = types.StringValue("2026-01-01T00:00:00Z")
	m.UpdatedAt = types.StringValue("2026-01-02T00:00:00Z")
	return m
}

func TestSubscriptionModifyPlan(t *testing.T) {
	state := storedSub()

	t.Run("unchanged keeps updated_at", func(t *testing.T) {
		p := storedSub()
		p.UpdatedAt = types.StringUnknown()
		got := plannedUpdatedAt(t, modifySubPlan(t, &state, &p))
		if got != state.UpdatedAt {
			t.Fatalf("updated_at = %v, want %v", got, state.UpdatedAt)
		}
	})

	changes := map[string]func(*subscriptionResourceModel){
		"name":             func(m *subscriptionResourceModel) { m.Name = types.StringValue("b@example.com") },
		"enabled":          func(m *subscriptionResourceModel) { m.Enabled = types.BoolValue(false) },
		"token_expires_at": func(m *subscriptionResourceModel) { m.TokenExpiresAt = types.StringValue("2027-01-31T00:00:00Z") },
		"alias":            func(m *subscriptionResourceModel) { m.Alias = types.StringValue("team-b") },
	}
	for attr, change := range changes {
		t.Run(attr+" change leaves updated_at unknown", func(t *testing.T) {
			p := storedSub()
			p.UpdatedAt = types.StringUnknown()
			change(&p)
			if got := plannedUpdatedAt(t, modifySubPlan(t, &state, &p)); !got.IsUnknown() {
				t.Fatalf("updated_at = %v, want unknown", got)
			}
		})
	}

	t.Run("create untouched", func(t *testing.T) {
		p := subPlan("team-a", "a@example.com")
		if got := plannedUpdatedAt(t, modifySubPlan(t, nil, &p)); !got.IsUnknown() {
			t.Fatalf("updated_at = %v, want unknown", got)
		}
	})

	t.Run("destroy untouched", func(t *testing.T) {
		if resp := modifySubPlan(t, &state, nil); !resp.Plan.Raw.IsNull() {
			t.Fatalf("plan = %v, want null", resp.Plan.Raw)
		}
	})
}
