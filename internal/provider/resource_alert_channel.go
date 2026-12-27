package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Pulsenote/terraform-provider-pulsenote/internal/client"
)

var (
	_ resource.Resource                   = &alertChannelResource{}
	_ resource.ResourceWithConfigure      = &alertChannelResource{}
	_ resource.ResourceWithImportState    = &alertChannelResource{}
	_ resource.ResourceWithValidateConfig = &alertChannelResource{}
)

// NewAlertChannelResource returns the pulsenote_alert_channel resource.
func NewAlertChannelResource() resource.Resource { return &alertChannelResource{} }

type alertChannelResource struct{ client *client.Client }

type alertChannelModel struct {
	ID          types.String `tfsdk:"id"`
	Type        types.String `tfsdk:"type"`
	Name        types.String `tfsdk:"name"`
	WebhookURL  types.String `tfsdk:"webhook_url"`
	Emails      types.List   `tfsdk:"emails"`
	DisplayHint types.String `tfsdk:"display_hint"`
	BrokenAt    types.String `tfsdk:"broken_at"`
	CreatedAt   types.String `tfsdk:"created_at"`
}

func (r *alertChannelResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_alert_channel"
}

func (r *alertChannelResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Where Pulsecheck alerts go besides the account's owners and admins: a Slack incoming webhook or a list of extra e-mail addresses. " +
			"Alert channels cannot be edited, so every change replaces the channel (and its id, which escalation policies reference).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Alert channel id (UUID).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"type": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "`email` or `slack`.",
				Validators:          []validator.String{stringvalidator.OneOf("email", "slack")},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Display name, e.g. `#ops-alerts`.",
				Validators:          []validator.String{stringvalidator.LengthBetween(1, 120)},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplaceIfConfigured(),
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"webhook_url": schema.StringAttribute{
				Optional:            true,
				Sensitive:           true,
				MarkdownDescription: "Slack only: the incoming-webhook URL, `https://hooks.slack.com/services/…`. Stored encrypted by Pulsenote." + writeOnlyNote,
				PlanModifiers:       []planmodifier.String{replaceUnlessStateNull()},
			},
			"emails": schema.ListAttribute{
				Optional:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "E-mail only: 1–10 recipients in addition to the owners and admins." + writeOnlyNote,
				Validators:          []validator.List{listvalidator.SizeBetween(1, 10)},
				PlanModifiers:       []planmodifier.List{replaceListUnlessStateNull()},
			},
			"display_hint": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Masked destination as the API shows it (`hooks.slack.com/…/AbCd`, `ops@example.com +1`).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"broken_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "When Slack stopped accepting alerts on this webhook, or null.",
			},
			"created_at": schema.StringAttribute{
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *alertChannelResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg alertChannelModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || cfg.Type.IsUnknown() || cfg.Type.IsNull() {
		return
	}
	switch cfg.Type.ValueString() {
	case "slack":
		if cfg.WebhookURL.IsNull() {
			resp.Diagnostics.AddAttributeError(path.Root("webhook_url"), "Missing webhook_url", "A slack alert channel needs its incoming-webhook URL.")
		}
		if !cfg.Emails.IsNull() {
			resp.Diagnostics.AddAttributeError(path.Root("emails"), "emails is for e-mail channels", "Remove emails from a slack alert channel.")
		}
	case "email":
		if cfg.Emails.IsNull() {
			resp.Diagnostics.AddAttributeError(path.Root("emails"), "Missing emails", "An email alert channel needs at least one address.")
		}
		if !cfg.WebhookURL.IsNull() {
			resp.Diagnostics.AddAttributeError(path.Root("webhook_url"), "webhook_url is for slack channels", "Remove webhook_url from an email alert channel.")
		}
	}
}

func (r *alertChannelResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFromResource(req, resp)
}

func (r *alertChannelResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan alertChannelModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := map[string]any{"type": plan.Type.ValueString()}
	if !plan.Name.IsNull() && !plan.Name.IsUnknown() {
		body["name"] = plan.Name.ValueString()
	}
	if !plan.WebhookURL.IsNull() {
		body["webhookUrl"] = plan.WebhookURL.ValueString()
	}
	if !plan.Emails.IsNull() {
		var emails []string
		resp.Diagnostics.Append(plan.Emails.ElementsAs(ctx, &emails, false)...)
		body["emails"] = emails
	}
	if resp.Diagnostics.HasError() {
		return
	}
	var ch client.AlertChannel
	if err := r.client.Post(ctx, "/api/v1/alert-channels", body, &ch); err != nil {
		addAPIError(&resp.Diagnostics, "Could not create the alert channel", err)
		return
	}
	fillAlertChannel(&plan, &ch)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *alertChannelResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state alertChannelModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var ch client.AlertChannel
	if err := r.client.Get(ctx, p("/api/v1/alert-channels/%s", state.ID.ValueString()), &ch); err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		addAPIError(&resp.Diagnostics, "Could not read the alert channel", err)
		return
	}
	fillAlertChannel(&state, &ch)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update is reached only to record write-only values in state after an
// import (everything else replaces the channel). It calls no API.
func (r *alertChannelResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan alertChannelModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var ch client.AlertChannel
	if err := r.client.Get(ctx, p("/api/v1/alert-channels/%s", plan.ID.ValueString()), &ch); err != nil {
		addAPIError(&resp.Diagnostics, "Could not read the alert channel", err)
		return
	}
	fillAlertChannel(&plan, &ch)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *alertChannelResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state alertChannelModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.Delete(ctx, p("/api/v1/alert-channels/%s", state.ID.ValueString())); err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "Could not delete the alert channel", err)
	}
}

func (r *alertChannelResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// fillAlertChannel copies what the API returns. webhook_url and emails are
// left as they are: the API does not return them.
func fillAlertChannel(m *alertChannelModel, ch *client.AlertChannel) {
	m.ID = types.StringValue(ch.ID)
	m.Type = types.StringValue(ch.Type)
	m.Name = types.StringValue(ch.Name)
	m.DisplayHint = types.StringValue(ch.DisplayHint)
	m.BrokenAt = types.StringPointerValue(ch.BrokenAt)
	m.CreatedAt = types.StringValue(ch.CreatedAt)
	if m.Emails.IsUnknown() {
		m.Emails = types.ListNull(types.StringType)
	}
	if m.WebhookURL.IsUnknown() {
		m.WebhookURL = types.StringNull()
	}
}
