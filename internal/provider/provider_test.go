package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/latchkeyid/terraform-provider-latchkey/internal/latchkey"
)

// configure runs the provider's Configure with issuer set in its block (nil
// leaves it unset) and the rest from the environment.
func configure(t *testing.T, issuer *string) (*latchkey.Client, provider.ConfigureResponse) {
	t.Helper()
	ctx := context.Background()
	p := New("test")()
	var schemaResp provider.SchemaResponse
	p.Schema(ctx, provider.SchemaRequest{}, &schemaResp)
	str := func(v *string) tftypes.Value {
		if v == nil {
			return tftypes.NewValue(tftypes.String, nil)
		}
		return tftypes.NewValue(tftypes.String, *v)
	}
	raw := tftypes.NewValue(tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"issuer": tftypes.String, "org": tftypes.String, "client_id": tftypes.String, "client_secret": tftypes.String,
	}}, map[string]tftypes.Value{
		"issuer": str(issuer), "org": str(nil), "client_id": str(nil), "client_secret": str(nil),
	})
	var resp provider.ConfigureResponse
	p.Configure(ctx, provider.ConfigureRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: raw}}, &resp)
	client, _ := resp.ResourceData.(*latchkey.Client)
	return client, resp
}

// The issuer is used as configured: the platform issuer, and the one before
// it (auth.latchkey.id, which still answers while it is retired), are both
// kept as they are and neither is swapped for the other.
func TestProviderIssuer(t *testing.T) {
	t.Setenv("LATCHKEY_ORG", "acme")
	t.Setenv("LATCHKEY_CLIENT_ID", "id")
	t.Setenv("LATCHKEY_CLIENT_SECRET", "secret")
	for _, tc := range []struct {
		name, env string
		block     *string
		want      string
	}{
		{"platform issuer", "", ptr("https://auth.anythink.io"), "https://auth.anythink.io"},
		{"retired platform issuer", "", ptr("https://auth.latchkey.id"), "https://auth.latchkey.id"},
		{"retired platform issuer from the environment", "https://auth.latchkey.id/", nil, "https://auth.latchkey.id"},
		{"block over environment", "https://auth.latchkey.id", ptr("https://auth.anythink.io"), "https://auth.anythink.io"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("LATCHKEY_ISSUER", tc.env)
			client, resp := configure(t, tc.block)
			if resp.Diagnostics.HasError() || client == nil {
				t.Fatalf("diagnostics %v", resp.Diagnostics)
			}
			if client.Issuer != tc.want {
				t.Errorf("issuer %q, want %q", client.Issuer, tc.want)
			}
		})
	}

	t.Run("none", func(t *testing.T) {
		t.Setenv("LATCHKEY_ISSUER", "")
		if _, resp := configure(t, nil); !resp.Diagnostics.HasError() {
			t.Error("no issuer was accepted")
		}
	})
}

func ptr(s string) *string { return &s }
