package provider

import (
	"context"

	"github.com/IUCLabs/ccproxy/adminapi"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &subscriptionResource{}
	_ resource.ResourceWithConfigure   = &subscriptionResource{}
	_ resource.ResourceWithImportState = &subscriptionResource{}
	_ resource.ResourceWithModifyPlan  = &subscriptionResource{}
)

type subscriptionResource struct {
	client *adminapi.Client
}

type subscriptionResourceModel struct {
	Alias          types.String `tfsdk:"alias"`
	Name           types.String `tfsdk:"name"`
	Enabled        types.Bool   `tfsdk:"enabled"`
	TokenExpiresAt types.String `tfsdk:"token_expires_at"`
	CreatedAt      types.String `tfsdk:"created_at"`
	UpdatedAt      types.String `tfsdk:"updated_at"`
}

func NewSubscriptionResource() resource.Resource { return &subscriptionResource{} }

func (r *subscriptionResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_subscription"
}

func (r *subscriptionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "An upstream Claude subscription ccproxy sends requests through. Its setup-token lives in Vault under `name`, field `oauth_token`; " +
			"this resource manages only the metadata and never reads or writes the token.",
		Attributes: map[string]schema.Attribute{
			"alias": schema.StringAttribute{
				Description: "Immutable identifier that roles list and metrics carry: " + identifierHelp + ". Changing it replaces the subscription. " +
					"With `create_before_destroy`, change `alias` and `name` together, since `name` is unique: Terraform creates the new " +
					"subscription, updates any roles that reference `alias`, then deletes the old one. Changing `alias` alone fails because the new subscription's `name` " +
					"is still taken by the old one. Without `create_before_destroy`, a role that lists the subscription blocks the delete: remove " +
					"the alias from every role's `subscriptions` in one apply, then change it in a separate apply.",
				Required: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(identifierRE, "must be "+identifierHelp),
				},
			},
			"name": schema.StringAttribute{
				Description: "Vault KV key of the subscription's setup-token, often the account email. Unique across subscriptions. " +
					"Renaming points the subscription at a different Vault path: write `oauth_token` at the new path before applying, " +
					"and keep the old secret for at least 30 seconds afterwards, since each ccproxy replica caches the resolved name for up to 30 seconds " +
					"(longer while its database is unavailable).",
				Required: true,
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, 255),
					stringvalidator.NoneOf(".", ".."),
					stringvalidator.RegexMatches(nameRE, "must not contain '/' or control characters, or start or end with whitespace"),
				},
			},
			"enabled": schema.BoolAttribute{
				Description: "Whether ccproxy may pick this subscription for requests. Existing keys follow a change within about 30 seconds. Defaults to `true`.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(true),
			},
			"token_expires_at": schema.StringAttribute{
				Description: "When the setup-token expires, as an RFC 3339 timestamp with at most microsecond precision. Informational only.",
				Optional:    true,
				Validators:  []validator.String{rfc3339Validator{}},
				PlanModifiers: []planmodifier.String{
					sameInstant{},
				},
			},
			"created_at": schema.StringAttribute{
				Description: "When the subscription was created.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"updated_at": schema.StringAttribute{
				Description: "When the subscription was last changed.",
				Computed:    true,
			},
		},
	}
}

func (r *subscriptionResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := configureClient(req, resp); c != nil {
		r.client = c
	}
}

func (r *subscriptionResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var plan, state subscriptionResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !plan.UpdatedAt.IsUnknown() {
		return
	}
	plan.UpdatedAt = state.UpdatedAt
	if plan == state {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("updated_at"), state.UpdatedAt)...)
	}
}

func (r *subscriptionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan subscriptionResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	alias := plan.Alias.ValueString()
	if _, err := r.client.GetSubscription(ctx, alias); err == nil {
		resp.Diagnostics.AddError("Subscription already exists",
			"A subscription with alias "+alias+" already exists; import it with `terraform import` instead of creating it.")
		return
	} else if !adminapi.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to read subscription", err.Error())
		return
	}
	r.put(ctx, plan, &resp.Diagnostics, &resp.State)
}

func (r *subscriptionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan subscriptionResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.put(ctx, plan, &resp.Diagnostics, &resp.State)
}

func (r *subscriptionResource) put(ctx context.Context, plan subscriptionResourceModel, diags *diag.Diagnostics, state *tfsdk.State) {
	body, err := subscriptionRequest(plan)
	if err != nil {
		diags.AddAttributeError(path.Root("token_expires_at"), "Invalid timestamp", err.Error())
		return
	}
	out, err := r.client.PutSubscription(ctx, plan.Alias.ValueString(), body)
	if err != nil {
		if isConflict(err) {
			diags.AddAttributeError(path.Root("name"), "Subscription name already in use",
				"Another subscription already has this name: "+err.Error())
			return
		}
		diags.AddError("Failed to write subscription", err.Error())
		return
	}
	diags.Append(state.Set(ctx, subscriptionModel(plan, out))...)
}

func (r *subscriptionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state subscriptionResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	out, err := r.client.GetSubscription(ctx, state.Alias.ValueString())
	if err != nil {
		if adminapi.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read subscription", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, subscriptionModel(state, out))...)
}

func (r *subscriptionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state subscriptionResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	alias := state.Alias.ValueString()
	err := r.client.DeleteSubscription(ctx, alias)
	switch {
	case err == nil, adminapi.IsNotFound(err):
	case isConflict(err):
		resp.Diagnostics.AddError("Subscription still in use",
			"Subscription "+alias+" is listed by at least one role. Remove it from every role's subscriptions before deleting it. ("+err.Error()+")")
	default:
		resp.Diagnostics.AddError("Failed to delete subscription", err.Error())
	}
}

func (r *subscriptionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("alias"), req, resp)
}

func subscriptionRequest(m subscriptionResourceModel) (adminapi.PutSubscriptionRequest, error) {
	exp, err := parseTime(m.TokenExpiresAt)
	if err != nil {
		return adminapi.PutSubscriptionRequest{}, err
	}
	enabled := true
	if !m.Enabled.IsNull() && !m.Enabled.IsUnknown() {
		enabled = m.Enabled.ValueBool()
	}
	return adminapi.PutSubscriptionRequest{
		Name:           m.Name.ValueString(),
		Enabled:        &enabled,
		TokenExpiresAt: exp,
	}, nil
}

func subscriptionModel(prior subscriptionResourceModel, s adminapi.Subscription) subscriptionResourceModel {
	return subscriptionResourceModel{
		Alias:          types.StringValue(s.Alias),
		Name:           types.StringValue(s.Name),
		Enabled:        types.BoolValue(s.Enabled),
		TokenExpiresAt: timeToString(prior.TokenExpiresAt, s.TokenExpiresAt),
		CreatedAt:      timestamp(s.CreatedAt),
		UpdatedAt:      timestamp(s.UpdatedAt),
	}
}
