package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Pulsenote/terraform-provider-pulsenote/internal/client"
)

var (
	_ resource.Resource                   = &monitorResource{}
	_ resource.ResourceWithConfigure      = &monitorResource{}
	_ resource.ResourceWithImportState    = &monitorResource{}
	_ resource.ResourceWithValidateConfig = &monitorResource{}
)

// NewMonitorResource returns the pulsenote_monitor resource.
func NewMonitorResource() resource.Resource { return &monitorResource{} }

type monitorResource struct{ client *client.Client }

type monitorModel struct {
	ID                 types.String `tfsdk:"id"`
	Type               types.String `tfsdk:"type"`
	Name               types.String `tfsdk:"name"`
	URL                types.String `tfsdk:"url"`
	IntervalSeconds    types.Int64  `tfsdk:"interval_seconds"`
	TimeoutMs          types.Int64  `tfsdk:"timeout_ms"`
	ExpectedStatus     types.Int64  `tfsdk:"expected_status"`
	SSLCheck           types.Bool   `tfsdk:"ssl_check"`
	GraceSeconds       types.Int64  `tfsdk:"grace_seconds"`
	EscalationPolicyID types.String `tfsdk:"escalation_policy_id"`
	Paused             types.Bool   `tfsdk:"paused"`
	PingURL            types.String `tfsdk:"ping_url"`
	Status             types.String `tfsdk:"status"`
	Region             types.String `tfsdk:"region"`
}

func (r *monitorResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_monitor"
}

func (r *monitorResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A Pulsecheck monitor. `http` monitors are checked from Amsterdam (status code and certificate expiry; three failed checks open an incident). " +
			"`heartbeat` monitors wait for your job to call `ping_url`; a missed ping (interval + grace) or a call to `ping_url/fail` opens an incident.\n\n" +
			"The URL must resolve to a public address on port 80, 443, 8000, 8080, 8443 or 8888. Plan limits apply to the number of monitors.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Monitor id (UUID).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"type": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("http"),
				MarkdownDescription: "`http` (default) or `heartbeat`. Changing it replaces the monitor.",
				Validators:          []validator.String{stringvalidator.OneOf("http", "heartbeat")},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Display name. Defaults to the URL's host for HTTP monitors.",
				Validators:          []validator.String{stringvalidator.LengthBetween(1, 120)},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"url": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "HTTP only, and required there: the `http://` or `https://` URL to check.",
				Validators:          []validator.String{stringvalidator.LengthBetween(1, 2048)},
			},
			"interval_seconds": schema.Int64Attribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Seconds between checks (HTTP) or between expected pings (heartbeat). The floor is 300 on every plan today.",
				Validators:          []validator.Int64{int64validator.Between(30, 86400)},
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"timeout_ms": schema.Int64Attribute{
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(10000),
				MarkdownDescription: "Request timeout in milliseconds (HTTP). Default `10000`.",
				Validators:          []validator.Int64{int64validator.Between(1000, 30000)},
			},
			"expected_status": schema.Int64Attribute{
				Optional:            true,
				MarkdownDescription: "Exact status code to require. Omit for any 2xx.",
				Validators:          []validator.Int64{int64validator.Between(100, 599)},
			},
			"ssl_check": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
				MarkdownDescription: "Warn 14, 7 and 1 days before the certificate expires (https only). Default `true`.",
			},
			"grace_seconds": schema.Int64Attribute{
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(300),
				MarkdownDescription: "Heartbeat only: how late a ping may be before it counts as missed. Default `300`.",
				Validators:          []validator.Int64{int64validator.Between(60, 86400)},
			},
			"escalation_policy_id": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Escalation policy for this monitor's incidents. Omit to use the account's default policy.",
			},
			"paused": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(false),
				MarkdownDescription: "Pause checking. Default `false`. A monitor Pulsenote paused after a plan downgrade reads as paused; " +
					"setting `false` then tries to resume it and fails while the plan is still over its limit.",
			},
			"ping_url": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "Heartbeat only: the URL your job calls at the end of every run (append `/fail` to report a failure). Anyone with it can ping, so it is sensitive.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"status": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "`pending`, `up`, `down` or `paused`, as of the last refresh.",
			},
			"region": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Probe location (`ams3`).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *monitorResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg monitorModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || cfg.Type.IsUnknown() || cfg.URL.IsUnknown() {
		return
	}
	kind := "http"
	if !cfg.Type.IsNull() {
		kind = cfg.Type.ValueString()
	}
	if kind == "http" && cfg.URL.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root("url"), "Missing url", "An http monitor needs the URL to check.")
	}
	if kind == "heartbeat" && !cfg.URL.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root("url"), "url is not used by heartbeats", "A heartbeat monitor has no URL; your job calls ping_url instead. Remove url.")
	}
}

func (r *monitorResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFromResource(req, resp)
}

// body builds the create/update request. Nullable fields are sent as explicit
// nulls so that removing them from the configuration clears them.
func (m *monitorModel) body(create bool) map[string]any {
	b := map[string]any{
		"timeoutMs":          m.TimeoutMs.ValueInt64(),
		"sslCheck":           m.SSLCheck.ValueBool(),
		"graceSeconds":       m.GraceSeconds.ValueInt64(),
		"expectedStatus":     m.ExpectedStatus.ValueInt64Pointer(),
		"escalationPolicyId": m.EscalationPolicyID.ValueStringPointer(),
	}
	if create {
		b["type"] = m.Type.ValueString()
	}
	if !m.Name.IsNull() && !m.Name.IsUnknown() {
		b["name"] = m.Name.ValueString()
	}
	if !m.URL.IsNull() && !m.URL.IsUnknown() {
		b["url"] = m.URL.ValueString()
	}
	if !m.IntervalSeconds.IsNull() && !m.IntervalSeconds.IsUnknown() {
		b["intervalSeconds"] = m.IntervalSeconds.ValueInt64()
	}
	return b
}

func (r *monitorResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan monitorModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var m client.Monitor
	if err := r.client.Post(ctx, "/api/v1/monitors", plan.body(true), &m); err != nil {
		addAPIError(&resp.Diagnostics, "Could not create the monitor", err)
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), m.ID)...)
	if plan.Paused.ValueBool() {
		if err := r.client.Post(ctx, p("/api/v1/monitors/%s/pause", m.ID), nil, &m); err != nil {
			addAPIError(&resp.Diagnostics, "Monitor created, but it could not be paused", err)
			return
		}
	}
	fillMonitor(&plan, &m)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *monitorResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state monitorModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var m client.Monitor
	if err := r.client.Get(ctx, p("/api/v1/monitors/%s", state.ID.ValueString()), &m); err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		addAPIError(&resp.Diagnostics, "Could not read the monitor", err)
		return
	}
	fillMonitor(&state, &m)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *monitorResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state monitorModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()
	var m client.Monitor
	if err := r.client.Patch(ctx, p("/api/v1/monitors/%s", id), plan.body(false), &m); err != nil {
		addAPIError(&resp.Diagnostics, "Could not update the monitor", err)
		return
	}
	wantPaused := plan.Paused.ValueBool()
	if wantPaused != (m.Status == "paused") {
		action := "resume"
		if wantPaused {
			action = "pause"
		}
		if err := r.client.Post(ctx, p("/api/v1/monitors/%s/"+action, id), nil, &m); err != nil {
			addAPIError(&resp.Diagnostics, "Could not "+action+" the monitor", err)
			return
		}
	}
	fillMonitor(&plan, &m)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *monitorResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state monitorModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.Delete(ctx, p("/api/v1/monitors/%s", state.ID.ValueString())); err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "Could not delete the monitor", err)
	}
}

func (r *monitorResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func fillMonitor(m *monitorModel, api *client.Monitor) {
	m.ID = types.StringValue(api.ID)
	m.Type = types.StringValue(api.Type)
	m.Name = types.StringValue(api.Name)
	m.URL = types.StringPointerValue(api.URL)
	m.IntervalSeconds = types.Int64Value(api.IntervalSeconds)
	m.TimeoutMs = types.Int64Value(api.TimeoutMs)
	m.ExpectedStatus = types.Int64PointerValue(api.ExpectedStatus)
	m.SSLCheck = types.BoolValue(api.SSLCheck)
	m.GraceSeconds = types.Int64Value(api.GraceSeconds)
	m.EscalationPolicyID = types.StringPointerValue(api.EscalationPolicyID)
	m.Paused = types.BoolValue(api.Status == "paused")
	m.PingURL = types.StringPointerValue(api.PingURL)
	m.Status = types.StringValue(api.Status)
	m.Region = types.StringValue(api.Region)
}
