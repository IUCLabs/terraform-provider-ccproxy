package provider

import (
	"context"
	"math"
	"time"

	"github.com/IUCLabs/ccproxy/adminapi"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                   = &roleResource{}
	_ resource.ResourceWithConfigure      = &roleResource{}
	_ resource.ResourceWithImportState    = &roleResource{}
	_ resource.ResourceWithValidateConfig = &roleResource{}
)

type roleResource struct {
	client *adminapi.Client
}

type roleResourceModel struct {
	Name                 types.String `tfsdk:"name"`
	Subscriptions        types.List   `tfsdk:"subscriptions"`
	TTLSeconds           types.Int64  `tfsdk:"ttl_seconds"`
	MaxTTLSeconds        types.Int64  `tfsdk:"max_ttl_seconds"`
	MaxKeysPerClient     types.Int64  `tfsdk:"max_keys_per_client"`
	BoundServiceAccounts types.Set    `tfsdk:"bound_service_accounts"`
	BoundGroups          types.Set    `tfsdk:"bound_groups"`
	BoundEntities        types.Set    `tfsdk:"bound_entities"`
	CreatedAt            types.String `tfsdk:"created_at"`
	UpdatedAt            types.String `tfsdk:"updated_at"`
}

const maxTTLSeconds = math.MaxInt64 / int64(time.Second)

func NewRoleResource() resource.Resource { return &roleResource{} }

func (r *roleResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_role"
}

func bindingSet(desc string) schema.SetAttribute {
	return schema.SetAttribute{
		Description: desc,
		ElementType: types.StringType,
		Optional:    true,
		Computed:    true,
		Default:     setdefault.StaticValue(setOf(nil)),
		Validators: []validator.Set{
			setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1)),
		},
	}
}

func (r *roleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A ccproxy role: callers whose Vault identity token matches one of its bindings exchange it for a ccproxy key " +
			"that sends requests through the role's subscriptions. A role with no bindings admits nobody. " +
			"Changes to the bindings, `ttl_seconds`, `max_ttl_seconds` and `max_keys_per_client` apply only to new key exchanges: " +
			"existing keys keep working until they expire or are revoked. Changes to `subscriptions` reach existing keys within about 30 seconds.",
		Attributes: map[string]schema.Attribute{
			"name": schema.StringAttribute{
				Description: "Role name: " + identifierHelp + ". Changing it replaces the role, which deletes every key issued under it.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(identifierRE, "must be "+identifierHelp),
				},
			},
			"subscriptions": schema.ListAttribute{
				Description: "Aliases of the subscriptions the role's keys use, without duplicates. Each must exist; reference " +
					"`ccproxy_subscription.<name>.alias` so Terraform creates subscriptions before the role lists them. " +
					"To delete a subscription and remove it from the role in one apply, set `lifecycle { create_before_destroy = true }` " +
					"on the `ccproxy_subscription`: without it Terraform deletes the subscription before updating the role, and the delete " +
					"fails because the role still lists it. Defaults to none.",
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				Default:     listdefault.StaticValue(listOf(nil)),
				Validators: []validator.List{
					listvalidator.UniqueValues(),
					listvalidator.ValueStringsAre(stringvalidator.RegexMatches(identifierRE, "must be "+identifierHelp)),
				},
			},
			"ttl_seconds": schema.Int64Attribute{
				Description: "Default lifetime of an issued key, in seconds. At least 1 and at most 9223372036 (about 292 years).",
				Required:    true,
				Validators:  []validator.Int64{int64validator.Between(1, maxTTLSeconds)},
			},
			"max_ttl_seconds": schema.Int64Attribute{
				Description: "Longest key lifetime a caller may ask for, in seconds. At least `ttl_seconds` and at most 9223372036.",
				Required:    true,
				Validators:  []validator.Int64{int64validator.Between(1, maxTTLSeconds)},
			},
			"max_keys_per_client": schema.Int64Attribute{
				Description: "Active keys kept per subject; `0` means no cap. Defaults to `0`.",
				Optional:    true,
				Computed:    true,
				Default:     int64default.StaticInt64(0),
				Validators:  []validator.Int64{int64validator.Between(0, math.MaxInt32)},
			},
			"bound_service_accounts": bindingSet("Kubernetes service accounts admitted, as `<namespace>/<serviceaccount>`."),
			"bound_groups":           bindingSet("Vault group names admitted."),
			"bound_entities":         bindingSet("Vault entity IDs admitted (the token's `sub`)."),
			"created_at": schema.StringAttribute{
				Description: "When the role was created.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"updated_at": schema.StringAttribute{
				Description: "When the role was last changed.",
				Computed:    true,
			},
		},
	}
}

func (r *roleResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var ttl, maxTTL types.Int64
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("ttl_seconds"), &ttl)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("max_ttl_seconds"), &maxTTL)...)
	if resp.Diagnostics.HasError() || ttl.IsNull() || ttl.IsUnknown() || maxTTL.IsNull() || maxTTL.IsUnknown() {
		return
	}
	if maxTTL.ValueInt64() < ttl.ValueInt64() {
		resp.Diagnostics.AddAttributeError(path.Root("max_ttl_seconds"), "Invalid max_ttl_seconds",
			"max_ttl_seconds must be at least ttl_seconds.")
	}
}

func (r *roleResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := configureClient(req, resp); c != nil {
		r.client = c
	}
}

func (r *roleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan roleResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	name := plan.Name.ValueString()
	if _, err := r.client.GetRole(ctx, name); err == nil {
		resp.Diagnostics.AddError("Role already exists",
			"A role named "+name+" already exists; import it with `terraform import` instead of creating it.")
		return
	} else if !adminapi.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to read role", err.Error())
		return
	}
	r.put(ctx, plan, &resp.Diagnostics, &resp.State)
}

func (r *roleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan roleResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.put(ctx, plan, &resp.Diagnostics, &resp.State)
}

func (r *roleResource) put(ctx context.Context, plan roleResourceModel, diags *diag.Diagnostics, state *tfsdk.State) {
	body := roleRequest(ctx, plan, diags)
	if diags.HasError() {
		return
	}
	out, err := r.client.PutRole(ctx, plan.Name.ValueString(), body)
	if err != nil {
		diags.AddError("Failed to write role", err.Error())
		return
	}
	diags.Append(state.Set(ctx, roleModel(out))...)
}

func (r *roleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state roleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	out, err := r.client.GetRole(ctx, state.Name.ValueString())
	if err != nil {
		if adminapi.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read role", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, roleModel(out))...)
}

func (r *roleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state roleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteRole(ctx, state.Name.ValueString()); err != nil && !adminapi.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to delete role", err.Error())
	}
}

func (r *roleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("name"), req, resp)
}

func roleRequest(ctx context.Context, m roleResourceModel, diags *diag.Diagnostics) adminapi.PutRoleRequest {
	ttl, maxTTL := m.TTLSeconds.ValueInt64(), m.MaxTTLSeconds.ValueInt64()
	return adminapi.PutRoleRequest{
		Subscriptions:        stringsFromList(ctx, m.Subscriptions, diags),
		TTLSeconds:           &ttl,
		MaxTTLSeconds:        &maxTTL,
		MaxKeysPerClient:     int(m.MaxKeysPerClient.ValueInt64()),
		BoundServiceAccounts: stringsFromList(ctx, m.BoundServiceAccounts, diags),
		BoundGroups:          stringsFromList(ctx, m.BoundGroups, diags),
		BoundEntities:        stringsFromList(ctx, m.BoundEntities, diags),
	}
}

func roleModel(r adminapi.Role) roleResourceModel {
	return roleResourceModel{
		Name:                 types.StringValue(r.Name),
		Subscriptions:        listOf(r.Subscriptions),
		TTLSeconds:           types.Int64Value(r.TTLSeconds),
		MaxTTLSeconds:        types.Int64Value(r.MaxTTLSeconds),
		MaxKeysPerClient:     types.Int64Value(int64(r.MaxKeysPerClient)),
		BoundServiceAccounts: setOf(r.BoundServiceAccounts),
		BoundGroups:          setOf(r.BoundGroups),
		BoundEntities:        setOf(r.BoundEntities),
		CreatedAt:            timestamp(r.CreatedAt),
		UpdatedAt:            timestamp(r.UpdatedAt),
	}
}
