package provider

import (
	"context"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"

	"github.com/latchkeyid/terraform-provider-latchkey/internal/latchkey"
)

// latchkey_cors_origins — the org's browser-origin list (ADR 044): the
// exact https origins a product's own UI calls /org/{slug}/… from with a
// bearer. A singleton like latchkey_branding: its id is the org slug, the
// PUT is the whole list, and destroy clears it. latchkey_org is the
// estate-level resource that creates orgs, so org-scoped settings of the
// provider's own org live in singletons instead.
type corsOriginsResource struct {
	api *latchkey.Client
}

func newCorsOriginsResource() resource.Resource { return &corsOriginsResource{} }

type corsOriginsModel struct {
	ID      types.String `tfsdk:"id"`
	Origins types.List   `tfsdk:"origins"`
}

// maxCorsOrigins is the API's ceiling (aggregates.MaxCorsOrigins).
const maxCorsOrigins = 20

// The API lower-cases an origin and drops a trailing slash before it
// stores it; the provider asks for the stored form up front so the
// read-back never diffs against the config.
var corsOriginRe = regexp.MustCompile(`^https://[a-z0-9]([a-z0-9.-]*[a-z0-9])?(:[0-9]{1,5})?$`)

func (r *corsOriginsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cors_origins"
}

func (r *corsOriginsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "The org's browser origins: the exact https origins a product's own UI calls the org API " +
			"from with a bearer (CORS). Singleton — one per org; the list is replaced whole, and destroy clears it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "The org slug.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"origins": schema.ListAttribute{
				ElementType: types.StringType,
				Required:    true,
				Description: "Exact https origins (scheme, lower-case host, optional port — no path or trailing " +
					"slash), at most 20, no duplicates. An empty list clears it.",
				Validators: []validator.List{
					listvalidator.SizeAtMost(maxCorsOrigins),
					listvalidator.UniqueValues(),
					listvalidator.ValueStringsAre(stringvalidator.RegexMatches(corsOriginRe,
						"must be an exact lower-case https origin such as https://app.example.com (no path, no trailing slash)")),
				},
			},
		},
	}
}

func (r *corsOriginsResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if req.ProviderData != nil {
		r.api = clientFrom(req.ProviderData)
	}
}

func (r *corsOriginsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan corsOriginsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.api.SetCorsOrigins(ctx, stringList(ctx, plan.Origins)); err != nil {
		resp.Diagnostics.AddError("setting cors origins", err.Error())
		return
	}
	plan.ID = types.StringValue(r.api.Org)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *corsOriginsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state corsOriginsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	origins, err := r.api.CorsOrigins(ctx)
	if err != nil {
		resp.Diagnostics.AddError("reading cors origins", err.Error())
		return
	}
	if origins == nil {
		origins = []string{}
	}
	list, diags := types.ListValueFrom(ctx, types.StringType, origins)
	resp.Diagnostics.Append(diags...)
	state.ID = types.StringValue(r.api.Org)
	state.Origins = list
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *corsOriginsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan corsOriginsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.api.SetCorsOrigins(ctx, stringList(ctx, plan.Origins)); err != nil {
		resp.Diagnostics.AddError("updating cors origins", err.Error())
		return
	}
	plan.ID = types.StringValue(r.api.Org)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *corsOriginsResource) Delete(ctx context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	if err := r.api.SetCorsOrigins(ctx, []string{}); err != nil && !latchkey.IsNotFound(err) {
		resp.Diagnostics.AddError("clearing cors origins", err.Error())
	}
}

// ImportState takes the org slug (any id reads the provider's own org).
func (r *corsOriginsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, pathRoot("id"), req.ID)...)
}
