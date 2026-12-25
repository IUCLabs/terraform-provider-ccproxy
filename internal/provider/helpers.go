package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"time"

	"github.com/IUCLabs/ccproxy/adminapi"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var identifierRE = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)

var nameRE = regexp.MustCompile(`^[^\s\p{Z}/\p{Cc}](?:[^/\p{Cc}]*[^\s\p{Z}/\p{Cc}])?$`)

const identifierHelp = "1-63 characters of a-z, 0-9, _ or -, starting with a letter or digit"

func configureClient(req resource.ConfigureRequest, resp *resource.ConfigureResponse) *adminapi.Client {
	if req.ProviderData == nil {
		return nil
	}
	client, ok := req.ProviderData.(*adminapi.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type", fmt.Sprintf("got %T", req.ProviderData))
		return nil
	}
	return client
}

func isConflict(err error) bool {
	var e *adminapi.APIError
	return errors.As(err, &e) && e.Status == http.StatusConflict
}

func timeToString(prior types.String, t *time.Time) types.String {
	if t == nil {
		return types.StringNull()
	}
	if p, err := parseTime(prior); err == nil && p != nil && p.Equal(*t) {
		return prior
	}
	return types.StringValue(t.Format(time.RFC3339))
}

func parseTime(s types.String) (*time.Time, error) {
	if s.IsNull() || s.IsUnknown() {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, s.ValueString())
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func stringsFromList(ctx context.Context, v interface {
	IsNull() bool
	IsUnknown() bool
	ElementsAs(context.Context, any, bool) diag.Diagnostics
}, diags *diag.Diagnostics) []string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	var out []string
	diags.Append(v.ElementsAs(ctx, &out, false)...)
	return out
}

func stringElems(in []string) []attr.Value {
	out := make([]attr.Value, 0, len(in))
	for _, s := range in {
		out = append(out, types.StringValue(s))
	}
	return out
}

func listOf(in []string) types.List {
	return types.ListValueMust(types.StringType, stringElems(in))
}

func setOf(in []string) types.Set {
	return types.SetValueMust(types.StringType, stringElems(in))
}

type rfc3339Validator struct{}

func (rfc3339Validator) Description(context.Context) string {
	return "must be an RFC 3339 timestamp, e.g. 2027-01-31T00:00:00Z"
}

func (v rfc3339Validator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v rfc3339Validator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if _, err := parseTime(req.ConfigValue); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid timestamp", v.Description(ctx))
	}
}

func timestamp(t time.Time) types.String {
	return types.StringValue(t.UTC().Format(time.RFC3339))
}
