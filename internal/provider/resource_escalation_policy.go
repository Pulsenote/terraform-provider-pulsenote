package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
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
	_ resource.Resource                = &escalationPolicyResource{}
	_ resource.ResourceWithConfigure   = &escalationPolicyResource{}
	_ resource.ResourceWithImportState = &escalationPolicyResource{}
)

// NewEscalationPolicyResource returns the pulsenote_escalation_policy resource.
func NewEscalationPolicyResource() resource.Resource { return &escalationPolicyResource{} }

type escalationPolicyResource struct{ client *client.Client }

type escalationPolicyModel struct {
	ID                    types.String `tfsdk:"id"`
	Name                  types.String `tfsdk:"name"`
	IsDefault             types.Bool   `tfsdk:"is_default"`
	Steps                 types.List   `tfsdk:"steps"`
	RepeatLastStepMinutes types.Int64  `tfsdk:"repeat_last_step_minutes"`
	MonitorCount          types.Int64  `tfsdk:"monitor_count"`
}

type escalationStepModel struct {
	AfterMinutes          types.Int64 `tfsdk:"after_minutes"`
	AlertChannelIDs       types.List  `tfsdk:"alert_channel_ids"`
	NotifyOwnersAndAdmins types.Bool  `tfsdk:"notify_owners_and_admins"`
}

var escalationStepAttrTypes = map[string]attr.Type{
	"after_minutes":            types.Int64Type,
	"alert_channel_ids":        types.ListType{ElemType: types.StringType},
	"notify_owners_and_admins": types.BoolType,
}

func (r *escalationPolicyResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_escalation_policy"
}

func (r *escalationPolicyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Who a Pulsecheck incident is escalated to, and when, until somebody acknowledges it. " +
			"Step 0 is the first alert; each later step goes out `after_minutes` after the first alert while the incident is open and unacknowledged. " +
			"An incident keeps the policy it started with: editing a policy changes nothing for incidents already under way.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Escalation policy id (UUID).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:   true,
				Validators: []validator.String{stringvalidator.LengthBetween(1, 120)},
			},
			"is_default": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(false),
				MarkdownDescription: "Use this policy for every monitor without its own. The account has at most one default: setting it here takes the flag off the previous one, " +
					"so set it on at most one `pulsenote_escalation_policy`.",
			},
			"steps": schema.ListNestedAttribute{
				Required:            true,
				MarkdownDescription: "Ordered steps. The first must be at `after_minutes = 0` and delays must increase. The plan caps the number of steps (3 on every plan today).",
				Validators:          []validator.List{listvalidator.SizeBetween(1, 10)},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"after_minutes": schema.Int64Attribute{
							Required:            true,
							MarkdownDescription: "Minutes after the first alert.",
							Validators:          []validator.Int64{int64validator.Between(0, 1440)},
						},
						"alert_channel_ids": schema.ListAttribute{
							Optional:            true,
							Computed:            true,
							ElementType:         types.StringType,
							Default:             listdefault.StaticValue(types.ListValueMust(types.StringType, []attr.Value{})),
							MarkdownDescription: "`pulsenote_alert_channel` ids this step goes to.",
							Validators:          []validator.List{listvalidator.SizeAtMost(10)},
						},
						"notify_owners_and_admins": schema.BoolAttribute{
							Optional:            true,
							Computed:            true,
							Default:             booldefault.StaticBool(false),
							MarkdownDescription: "Also e-mail the account's active owners and admins. Default `false`. A step whose channels are all gone falls back to them anyway.",
						},
					},
				},
			},
			"repeat_last_step_minutes": schema.Int64Attribute{
				Optional:            true,
				MarkdownDescription: "Repeat the last step this often until somebody acknowledges, at most 12 times. Omit to send the last step once.",
				Validators:          []validator.Int64{int64validator.Between(5, 1440)},
			},
			"monitor_count": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Monitors that use this policy as their own.",
			},
		},
	}
}

func (r *escalationPolicyResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFromResource(req, resp)
}

func (m *escalationPolicyModel) body(ctx context.Context) (map[string]any, diag.Diagnostics) {
	var diags diag.Diagnostics
	var steps []escalationStepModel
	diags.Append(m.Steps.ElementsAs(ctx, &steps, false)...)
	out := make([]client.EscalationStep, 0, len(steps))
	for _, s := range steps {
		ids := []string{}
		if !s.AlertChannelIDs.IsNull() && !s.AlertChannelIDs.IsUnknown() {
			diags.Append(s.AlertChannelIDs.ElementsAs(ctx, &ids, false)...)
		}
		out = append(out, client.EscalationStep{
			AfterMinutes:          s.AfterMinutes.ValueInt64(),
			AlertChannelIDs:       ids,
			NotifyOwnersAndAdmins: s.NotifyOwnersAndAdmins.ValueBool(),
		})
	}
	return map[string]any{
		"name":                  m.Name.ValueString(),
		"isDefault":             m.IsDefault.ValueBool(),
		"steps":                 out,
		"repeatLastStepMinutes": m.RepeatLastStepMinutes.ValueInt64Pointer(),
	}, diags
}

func (r *escalationPolicyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan escalationPolicyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	body, diags := plan.body(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	var pol client.EscalationPolicy
	if err := r.client.Post(ctx, "/api/v1/escalation-policies", body, &pol); err != nil {
		addAPIError(&resp.Diagnostics, "Could not create the escalation policy", err)
		return
	}
	resp.Diagnostics.Append(fillEscalationPolicy(&plan, &pol)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *escalationPolicyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state escalationPolicyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var pol client.EscalationPolicy
	if err := r.client.Get(ctx, p("/api/v1/escalation-policies/%s", state.ID.ValueString()), &pol); err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		addAPIError(&resp.Diagnostics, "Could not read the escalation policy", err)
		return
	}
	resp.Diagnostics.Append(fillEscalationPolicy(&state, &pol)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *escalationPolicyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state escalationPolicyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	body, diags := plan.body(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	var pol client.EscalationPolicy
	if err := r.client.Patch(ctx, p("/api/v1/escalation-policies/%s", state.ID.ValueString()), body, &pol); err != nil {
		addAPIError(&resp.Diagnostics, "Could not update the escalation policy", err)
		return
	}
	resp.Diagnostics.Append(fillEscalationPolicy(&plan, &pol)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *escalationPolicyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state escalationPolicyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.Delete(ctx, p("/api/v1/escalation-policies/%s", state.ID.ValueString())); err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "Could not delete the escalation policy", err)
	}
}

func (r *escalationPolicyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func fillEscalationPolicy(m *escalationPolicyModel, pol *client.EscalationPolicy) diag.Diagnostics {
	var diags diag.Diagnostics
	m.ID = types.StringValue(pol.ID)
	m.Name = types.StringValue(pol.Name)
	m.IsDefault = types.BoolValue(pol.IsDefault)
	m.RepeatLastStepMinutes = types.Int64PointerValue(pol.RepeatLastStepMinutes)
	m.MonitorCount = types.Int64Value(pol.MonitorCount)
	steps := make([]attr.Value, 0, len(pol.Steps))
	for _, s := range pol.Steps {
		ids := make([]attr.Value, 0, len(s.AlertChannelIDs))
		for _, id := range s.AlertChannelIDs {
			ids = append(ids, types.StringValue(id))
		}
		idList, d := types.ListValue(types.StringType, ids)
		diags.Append(d...)
		obj, d := types.ObjectValue(escalationStepAttrTypes, map[string]attr.Value{
			"after_minutes":            types.Int64Value(s.AfterMinutes),
			"alert_channel_ids":        idList,
			"notify_owners_and_admins": types.BoolValue(s.NotifyOwnersAndAdmins),
		})
		diags.Append(d...)
		steps = append(steps, obj)
	}
	list, d := types.ListValue(types.ObjectType{AttrTypes: escalationStepAttrTypes}, steps)
	diags.Append(d...)
	m.Steps = list
	return diags
}
