package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"

	"github.com/latchkeyid/terraform-provider-latchkey/internal/latchkey"
)

// latchkey_self_serve_tenants — whether any signed-in person may claim a
// tenant in the org, and what its founder is granted (ADR 045). A
// singleton like latchkey_branding: its id is the org slug, the PUT is
// the whole setting, and destroy switches self-serve off
// ({"enabled": false}).
type selfServeTenantsResource struct {
	api *latchkey.Client
}

func newSelfServeTenantsResource() resource.Resource { return &selfServeTenantsResource{} }

type selfServeTenantsModel struct {
	ID                   types.String `tfsdk:"id"`
	Enabled              types.Bool   `tfsdk:"enabled"`
	FounderLevel         types.String `tfsdk:"founder_level"`
	FounderRoles         types.List   `tfsdk:"founder_roles"`
	MaxPerIdentityPerDay types.Int64  `tfsdk:"max_per_identity_per_day"`
}

func (r *selfServeTenantsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_self_serve_tenants"
}

func (r *selfServeTenantsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Self-serve tenants: whether any signed-in person may claim a tenant in the org, and the " +
			"grant its founder gets on it. Singleton — one per org; the setting is replaced whole, and destroy " +
			"switches self-serve tenants off.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "The org slug.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"enabled": schema.BoolAttribute{
				Required:    true,
				Description: "Whether a signed-in person may claim a new tenant through the org's tenants API.",
			},
			"founder_level": schema.StringAttribute{
				Optional: true,
				Description: "Access level the founder is granted on the tenant they claim: admin, member or " +
					"viewer. Required while `enabled` is true.",
				Validators: []validator.String{stringvalidator.OneOf("admin", "member", "viewer")},
			},
			"founder_roles": schema.ListAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Description: "Registry roles the founder is granted too; each must be a live `latchkey_role` " +
					"(a `sole_holder` role is allowed — the founder is its first holder).",
				Validators: []validator.List{
					listvalidator.UniqueValues(),
					listvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1)),
				},
			},
			"max_per_identity_per_day": schema.Int64Attribute{
				Optional: true, Computed: true,
				Default:     int64default.StaticInt64(latchkey.DefaultSelfServePerDay),
				Description: "How many tenants one person may claim per UTC day, 1–1000. Defaults to 10, the server default.",
				Validators:  []validator.Int64{int64validator.Between(1, 1000)},
			},
		},
	}
}

func (r *selfServeTenantsResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg selfServeTenantsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if cfg.Enabled.IsUnknown() || cfg.FounderLevel.IsUnknown() {
		return
	}
	if cfg.Enabled.ValueBool() && cfg.FounderLevel.IsNull() {
		resp.Diagnostics.AddAttributeError(pathRoot("founder_level"), "founder_level is required",
			"founder_level is required while self-serve tenants are enabled: admin, member or viewer.")
	}
}

func (r *selfServeTenantsResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if req.ProviderData != nil {
		r.api = clientFrom(req.ProviderData)
	}
}

func (r *selfServeTenantsResource) put(ctx context.Context, plan selfServeTenantsModel) error {
	return r.api.SetSelfServeTenants(ctx, latchkey.SelfServeTenants{
		Enabled:              plan.Enabled.ValueBool(),
		FounderLevel:         plan.FounderLevel.ValueString(),
		FounderRoles:         stringList(ctx, plan.FounderRoles),
		MaxPerIdentityPerDay: plan.MaxPerIdentityPerDay.ValueInt64(),
	})
}

func (r *selfServeTenantsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan selfServeTenantsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.put(ctx, plan); err != nil {
		resp.Diagnostics.AddError("setting self-serve tenants", err.Error())
		return
	}
	plan.ID = types.StringValue(r.api.Org)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *selfServeTenantsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state selfServeTenantsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	s, err := r.api.GetSelfServeTenants(ctx)
	if err != nil {
		resp.Diagnostics.AddError("reading self-serve tenants", err.Error())
		return
	}
	state.ID = types.StringValue(r.api.Org)
	state.Enabled = types.BoolValue(s.Enabled)
	state.FounderLevel = stringOrNull(s.FounderLevel, state.FounderLevel)
	state.FounderRoles = stringListValue(ctx, s.FounderRoles, state.FounderRoles)
	// the API answers the cap as it applies: 10 when unset
	perDay := s.MaxPerIdentityPerDay
	if perDay == 0 {
		perDay = latchkey.DefaultSelfServePerDay
	}
	state.MaxPerIdentityPerDay = types.Int64Value(perDay)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *selfServeTenantsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan selfServeTenantsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.put(ctx, plan); err != nil {
		resp.Diagnostics.AddError("updating self-serve tenants", err.Error())
		return
	}
	plan.ID = types.StringValue(r.api.Org)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *selfServeTenantsResource) Delete(ctx context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	if err := r.api.SetSelfServeTenants(ctx, latchkey.SelfServeTenants{Enabled: false}); err != nil && !latchkey.IsNotFound(err) {
		resp.Diagnostics.AddError("switching self-serve tenants off", err.Error())
	}
}

// ImportState takes the org slug (any id reads the provider's own org).
func (r *selfServeTenantsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, pathRoot("id"), req.ID)...)
}
