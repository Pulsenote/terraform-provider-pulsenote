package provider

import (
	"context"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Pulsenote/terraform-provider-pulsenote/internal/client"
)

var (
	_ resource.Resource                = &statusPageResource{}
	_ resource.ResourceWithConfigure   = &statusPageResource{}
	_ resource.ResourceWithImportState = &statusPageResource{}
)

// NewStatusPageResource returns the pulsenote_status_page resource.
func NewStatusPageResource() resource.Resource { return &statusPageResource{} }

type statusPageResource struct{ client *client.Client }

type statusPageModel struct {
	ID          types.String `tfsdk:"id"`
	Title       types.String `tfsdk:"title"`
	Slug        types.String `tfsdk:"slug"`
	Description types.String `tfsdk:"description"`
	IsPublished types.Bool   `tfsdk:"is_published"`
	Monitors    types.List   `tfsdk:"monitors"`
	PublicURL   types.String `tfsdk:"public_url"`
}

type statusPageMonitorModel struct {
	MonitorID   types.String `tfsdk:"monitor_id"`
	DisplayName types.String `tfsdk:"display_name"`
}

var statusPageMonitorAttrTypes = map[string]attr.Type{
	"monitor_id":   types.StringType,
	"display_name": types.StringType,
}

var statusPageMonitorObjectType = types.ObjectType{AttrTypes: statusPageMonitorAttrTypes}

func (r *statusPageResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_status_page"
}

func (r *statusPageResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A public status page at `https://pulsenote.eu/status/<slug>`, built from Pulsecheck monitors. " +
			"The page shows each monitor's display name, state, uptime and incidents, never its URL. Plan limits apply to the number of pages.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Status page id (UUID).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"title": schema.StringAttribute{
				Required:   true,
				Validators: []validator.String{stringvalidator.LengthBetween(1, 120)},
			},
			"slug": schema.StringAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "The address: `pulsenote.eu/status/<slug>`, 3–48 lowercase letters, digits and hyphens. Derived from the title when omitted. " +
					"Some names (Pulsenote's own, well-known brands) are reserved. Changing it retires the old address; only this account can take it back for 30 days.",
				Validators:    []validator.String{stringvalidator.LengthBetween(3, 48)},
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"description": schema.StringAttribute{
				Optional:   true,
				Validators: []validator.String{stringvalidator.LengthAtMost(500)},
			},
			"is_published": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: "Whether the page is public. Default `false`: an unpublished page answers 404 like one that does not exist.",
			},
			"monitors": schema.ListNestedAttribute{
				Optional:            true,
				Computed:            true,
				Default:             listdefault.StaticValue(types.ListValueMust(statusPageMonitorObjectType, []attr.Value{})),
				MarkdownDescription: "Monitors to show, in display order. The list replaces what the page had.",
				Validators:          []validator.List{listvalidator.SizeAtMost(50)},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"monitor_id": schema.StringAttribute{
							Required:            true,
							MarkdownDescription: "A `pulsenote_monitor` id on the same account.",
						},
						"display_name": schema.StringAttribute{
							Optional:            true,
							Computed:            true,
							MarkdownDescription: "The name the public sees. Defaults to the monitor's own name.",
							Validators:          []validator.String{stringvalidator.LengthBetween(1, 120)},
						},
					},
				},
			},
			"public_url": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The page's public address.",
			},
		},
	}
}

func (r *statusPageResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFromResource(req, resp)
}

func (m *statusPageModel) body(ctx context.Context) (map[string]any, diag.Diagnostics) {
	var diags diag.Diagnostics
	var mons []statusPageMonitorModel
	if !m.Monitors.IsNull() && !m.Monitors.IsUnknown() {
		diags.Append(m.Monitors.ElementsAs(ctx, &mons, false)...)
	}
	inputs := make([]client.StatusPageMonitorInput, 0, len(mons))
	for _, mon := range mons {
		in := client.StatusPageMonitorInput{MonitorID: mon.MonitorID.ValueString()}
		if !mon.DisplayName.IsNull() && !mon.DisplayName.IsUnknown() {
			in.DisplayName = mon.DisplayName.ValueStringPointer()
		}
		inputs = append(inputs, in)
	}
	b := map[string]any{
		"title":       m.Title.ValueString(),
		"description": m.Description.ValueStringPointer(),
		"isPublished": m.IsPublished.ValueBool(),
		"monitors":    inputs,
	}
	if !m.Slug.IsNull() && !m.Slug.IsUnknown() {
		b["slug"] = m.Slug.ValueString()
	}
	return b, diags
}

func (r *statusPageResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan statusPageModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	body, diags := plan.body(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	var page client.StatusPage
	if err := r.client.Post(ctx, "/api/v1/status-pages", body, &page); err != nil {
		addAPIError(&resp.Diagnostics, "Could not create the status page", err)
		return
	}
	resp.Diagnostics.Append(fillStatusPage(&plan, &page)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *statusPageResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state statusPageModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var page client.StatusPage
	if err := r.client.Get(ctx, p("/api/v1/status-pages/%s", state.ID.ValueString()), &page); err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		addAPIError(&resp.Diagnostics, "Could not read the status page", err)
		return
	}
	resp.Diagnostics.Append(fillStatusPage(&state, &page)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *statusPageResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state statusPageModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	body, diags := plan.body(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	// One PATCH: the API applies the fields and the monitor list in a single
	// transaction.
	var page client.StatusPage
	if err := r.client.Patch(ctx, p("/api/v1/status-pages/%s", state.ID.ValueString()), body, &page); err != nil {
		addAPIError(&resp.Diagnostics, "Could not update the status page", err)
		return
	}
	resp.Diagnostics.Append(fillStatusPage(&plan, &page)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *statusPageResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state statusPageModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.Delete(ctx, p("/api/v1/status-pages/%s", state.ID.ValueString())); err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "Could not delete the status page", err)
	}
}

func (r *statusPageResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func fillStatusPage(m *statusPageModel, page *client.StatusPage) diag.Diagnostics {
	var diags diag.Diagnostics
	m.ID = types.StringValue(page.ID)
	m.Title = types.StringValue(page.Title)
	m.Slug = types.StringValue(page.Slug)
	m.Description = types.StringPointerValue(page.Description)
	m.IsPublished = types.BoolValue(page.IsPublished)
	m.PublicURL = types.StringValue(page.PublicURL)

	mons := append([]client.StatusPageMonitor(nil), page.Monitors...)
	sort.SliceStable(mons, func(i, j int) bool { return mons[i].Position < mons[j].Position })
	elems := make([]attr.Value, 0, len(mons))
	for _, mon := range mons {
		obj, d := types.ObjectValue(statusPageMonitorAttrTypes, map[string]attr.Value{
			"monitor_id":   types.StringValue(mon.MonitorID),
			"display_name": types.StringValue(mon.DisplayName),
		})
		diags.Append(d...)
		elems = append(elems, obj)
	}
	list, d := types.ListValue(statusPageMonitorObjectType, elems)
	diags.Append(d...)
	m.Monitors = list
	return diags
}
