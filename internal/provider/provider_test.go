package provider

import (
	"context"
	"strings"
	"testing"

	"github.com/IUCLabs/ccproxy/adminapi"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func providerSchema(t *testing.T) provider.SchemaResponse {
	t.Helper()
	resp := provider.SchemaResponse{}
	New("test")().Schema(context.Background(), provider.SchemaRequest{}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("schema diagnostics: %v", resp.Diagnostics)
	}
	return resp
}

func strVal(v *string) tftypes.Value {
	if v == nil {
		return tftypes.NewValue(tftypes.String, nil)
	}
	return tftypes.NewValue(tftypes.String, *v)
}

func configure(t *testing.T, endpoint, token tftypes.Value) *provider.ConfigureResponse {
	t.Helper()
	ctx := context.Background()
	s := providerSchema(t).Schema
	raw := tftypes.NewValue(s.Type().TerraformType(ctx), map[string]tftypes.Value{
		"endpoint": endpoint,
		"token":    token,
	})
	resp := &provider.ConfigureResponse{}
	New("test")().Configure(ctx, provider.ConfigureRequest{Config: tfsdk.Config{Schema: s, Raw: raw}}, resp)
	return resp
}

func ptr(s string) *string { return &s }

func clearEnv(t *testing.T) {
	t.Setenv(envEndpoint, "")
	t.Setenv(envToken, "")
}

func TestProviderMetadata(t *testing.T) {
	resp := &provider.MetadataResponse{}
	New("1.2.3")().Metadata(context.Background(), provider.MetadataRequest{}, resp)
	if resp.TypeName != "ccproxy" || resp.Version != "1.2.3" {
		t.Errorf("metadata = %+v", resp)
	}
}

func TestProviderSchema(t *testing.T) {
	s := providerSchema(t).Schema
	ep, ok := s.Attributes["endpoint"]
	if !ok || ep.IsRequired() {
		t.Error("endpoint must exist and be optional (env fallback)")
	}
	tok, ok := s.Attributes["token"]
	if !ok || !tok.IsSensitive() || tok.IsRequired() {
		t.Error("token must exist, be optional and sensitive")
	}
}

func TestConfigureFromAttributes(t *testing.T) {
	clearEnv(t)
	resp := configure(t, strVal(ptr("https://ccproxy.example.com")), strVal(ptr(" tok \n")))
	if resp.Diagnostics.HasError() {
		t.Fatalf("diagnostics: %v", resp.Diagnostics)
	}
	c, ok := resp.ResourceData.(*adminapi.Client)
	if !ok {
		t.Fatalf("ResourceData = %T, want *adminapi.Client", resp.ResourceData)
	}
	if c.Endpoint != "https://ccproxy.example.com" || c.Token != "tok" || c.HTTPClient == nil {
		t.Errorf("client = %+v", c)
	}
	if resp.DataSourceData != resp.ResourceData {
		t.Error("DataSourceData and ResourceData differ")
	}
}

func TestConfigureEnvFallback(t *testing.T) {
	t.Setenv(envEndpoint, "https://env.example.com")
	t.Setenv(envToken, "envtok")
	resp := configure(t, strVal(nil), strVal(nil))
	if resp.Diagnostics.HasError() {
		t.Fatalf("diagnostics: %v", resp.Diagnostics)
	}
	c := resp.ResourceData.(*adminapi.Client)
	if c.Endpoint != "https://env.example.com" || c.Token != "envtok" {
		t.Errorf("client = %+v", c)
	}
}

func TestConfigureAttributesOverrideEnv(t *testing.T) {
	t.Setenv(envEndpoint, "https://env.example.com")
	t.Setenv(envToken, "envtok")
	resp := configure(t, strVal(ptr("https://cfg.example.com")), strVal(ptr("cfgtok")))
	if resp.Diagnostics.HasError() {
		t.Fatalf("diagnostics: %v", resp.Diagnostics)
	}
	c := resp.ResourceData.(*adminapi.Client)
	if c.Endpoint != "https://cfg.example.com" || c.Token != "cfgtok" {
		t.Errorf("client = %+v", c)
	}
}

func TestConfigureMissing(t *testing.T) {
	cases := []struct {
		name            string
		endpoint, token *string
		want            []string
	}{
		{"endpoint", nil, ptr("tok"), []string{"Missing ccproxy endpoint"}},
		{"token", ptr("https://ccproxy.example.com"), nil, []string{"Missing ccproxy token"}},
		{"blank token", ptr("https://ccproxy.example.com"), ptr("  "), []string{"Missing ccproxy token"}},
		{"both", nil, nil, []string{"Missing ccproxy endpoint", "Missing ccproxy token"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearEnv(t)
			resp := configure(t, strVal(tc.endpoint), strVal(tc.token))
			if resp.ResourceData != nil {
				t.Error("client configured despite errors")
			}
			var got []string
			for _, d := range resp.Diagnostics.Errors() {
				got = append(got, d.Summary())
			}
			if strings.Join(got, "|") != strings.Join(tc.want, "|") {
				t.Errorf("errors = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestConfigureUnknownSkips(t *testing.T) {
	clearEnv(t)
	resp := configure(t, tftypes.NewValue(tftypes.String, tftypes.UnknownValue), strVal(ptr("tok")))
	if resp.Diagnostics.HasError() {
		t.Fatalf("diagnostics: %v", resp.Diagnostics)
	}
	if resp.ResourceData != nil {
		t.Error("client configured with unknown endpoint")
	}
}

func TestConfigureInvalidEndpoint(t *testing.T) {
	clearEnv(t)
	resp := configure(t, strVal(ptr("http://ccproxy.example.com")), strVal(ptr("tok")))
	if !resp.Diagnostics.HasError() || resp.Diagnostics.Errors()[0].Summary() != "Invalid ccproxy endpoint" {
		t.Fatalf("diagnostics = %v", resp.Diagnostics)
	}
}

func TestValidateEndpoint(t *testing.T) {
	for ep, ok := range map[string]bool{
		"https://ccproxy.example.com":       true,
		"https://ccproxy.example.com/":      true,
		"https://ccproxy.example.com/base":  true,
		"http://localhost:8080":             true,
		"http://127.0.0.1:8080":             true,
		"http://[::1]:8080":                 true,
		"http://ccproxy.example.com":        false,
		"ftp://ccproxy.example.com":         false,
		"ccproxy.example.com":               false,
		"https://":                          false,
		"https://ccproxy.example.com/?a=b":  false,
		"https://ccproxy.example.com?":      false,
		"https://ccproxy.example.com/#frag": false,
		"https://u:p@ccproxy.example.com":   false,
		"://bad":                            false,
	} {
		if err := validateEndpoint(ep); (err == nil) != ok {
			t.Errorf("validateEndpoint(%q) = %v, want ok=%v", ep, err, ok)
		}
	}
}

func TestNoResourcesYet(t *testing.T) {
	p := New("test")()
	if len(p.Resources(context.Background())) != 0 || len(p.DataSources(context.Background())) != 0 {
		t.Error("scaffold registers no resources or data sources")
	}
}
