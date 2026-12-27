package provider

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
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
	_ resource.Resource                   = &destinationResource{}
	_ resource.ResourceWithConfigure      = &destinationResource{}
	_ resource.ResourceWithImportState    = &destinationResource{}
	_ resource.ResourceWithValidateConfig = &destinationResource{}
)

// NewDestinationResource returns the pulsenote_destination resource.
func NewDestinationResource() resource.Resource { return &destinationResource{} }

type destinationResource struct{ client *client.Client }

type destinationModel struct {
	ID            types.String `tfsdk:"id"`
	Type          types.String `tfsdk:"type"`
	Name          types.String `tfsdk:"name"`
	URL           types.String `tfsdk:"url"`
	Token         types.String `tfsdk:"token"`
	Channel       types.String `tfsdk:"channel"`
	DisplayHint   types.String `tfsdk:"display_hint"`
	SigningSecret types.String `tfsdk:"signing_secret"`
	BrokenAt      types.String `tfsdk:"broken_at"`
	BrokenReason  types.String `tfsdk:"broken_reason"`
	CreatedAt     types.String `tfsdk:"created_at"`
}

var destinationNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)

func (r *destinationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_destination"
}

func (r *destinationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A chat or webhook destination for `POST /api/v1/messages`: Slack, Microsoft Teams (Workflows), Discord, Google Chat or a signed HTTPS webhook. " +
			"You send to it by `name`. Destinations cannot be edited, so a change replaces the destination (a webhook destination then gets a new signing secret).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Destination id.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"type": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "`slack`, `teams`, `discord`, `google_chat` or `webhook`.",
				Validators:          []validator.String{stringvalidator.OneOf("slack", "teams", "discord", "google_chat", "webhook")},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "What you address it by when sending: lower-case letters, digits, `-` and `_`, starting with a letter or digit, at most 63 characters.",
				Validators: []validator.String{stringvalidator.RegexMatches(destinationNameRe,
					"must be lower-case letters, digits, - and _, starting with a letter or digit, at most 63 characters")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"url": schema.StringAttribute{
				Optional:  true,
				Sensitive: true,
				MarkdownDescription: "The webhook URL from Slack, Teams (Workflows), Discord or Google Chat, or your own HTTPS endpoint. Not used for Slack with `token`. " +
					"Stored encrypted by Pulsenote." + writeOnlyNote,
				Validators:    []validator.String{stringvalidator.LengthBetween(1, 2048)},
				PlanModifiers: []planmodifier.String{replaceUnlessStateNull()},
			},
			"token": schema.StringAttribute{
				Optional:  true,
				Sensitive: true,
				MarkdownDescription: "Slack only: the Bot User OAuth Token (`xoxb-…`) of your own Slack app with the `chat:write` scope, used instead of `url`. " +
					"Pulsenote checks it with Slack before saving." + writeOnlyNote,
				Validators:    []validator.String{stringvalidator.LengthBetween(1, 300)},
				PlanModifiers: []planmodifier.String{replaceUnlessStateNull()},
			},
			"channel": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Slack only, with `token`: channel name (`#ops-alerts`) or ID. Invite the app to the channel, or give it `chat:write.public`." + writeOnlyNote,
				Validators:          []validator.String{stringvalidator.LengthBetween(1, 100)},
				PlanModifiers:       []planmodifier.String{replaceUnlessStateNull()},
			},
			"display_hint": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The URL with everything secret left out (for a Slack app: workspace and channel).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"signing_secret": schema.StringAttribute{
				Computed:  true,
				Sensitive: true,
				MarkdownDescription: "Webhook destinations only: the `whsec_…` secret every request is signed with (`X-Pulsenote-Signature: sha256=<hmac of the body>`). " +
					"The API returns it once, at creation; it is null after `terraform import`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"broken_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "When the platform started refusing messages for good (404/410, revoked token), or null. Sends to a broken destination are refused.",
			},
			"broken_reason": schema.StringAttribute{Computed: true, MarkdownDescription: "Why it is broken, or null."},
			"created_at": schema.StringAttribute{
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *destinationResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg destinationModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || cfg.Type.IsUnknown() || cfg.Type.IsNull() {
		return
	}
	hasURL, hasToken, hasChannel := !cfg.URL.IsNull(), !cfg.Token.IsNull(), !cfg.Channel.IsNull()
	if cfg.Type.ValueString() == "slack" {
		switch {
		case hasToken && hasURL:
			resp.Diagnostics.AddAttributeError(path.Root("url"), "Both url and token set", "A Slack destination uses either its app's bot token (with channel) or an incoming-webhook URL, not both.")
		case hasToken && !hasChannel && !cfg.Channel.IsUnknown():
			resp.Diagnostics.AddAttributeError(path.Root("channel"), "Missing channel", "A Slack destination with a bot token needs the channel to post to.")
		case !hasToken && !hasURL && !cfg.Token.IsUnknown() && !cfg.URL.IsUnknown():
			resp.Diagnostics.AddAttributeError(path.Root("token"), "Missing token or url", "Set token and channel (your own Slack app, recommended) or url (an incoming webhook).")
		case hasChannel && !hasToken && !cfg.Token.IsUnknown():
			resp.Diagnostics.AddAttributeError(path.Root("channel"), "channel needs token", "channel is used only with a Slack bot token.")
		}
		return
	}
	if !hasURL && !cfg.URL.IsUnknown() {
		resp.Diagnostics.AddAttributeError(path.Root("url"), "Missing url", fmt.Sprintf("A %s destination needs its webhook URL.", cfg.Type.ValueString()))
	}
	if hasToken || hasChannel {
		resp.Diagnostics.AddAttributeError(path.Root("token"), "token and channel are Slack only", "Remove token and channel from a non-Slack destination.")
	}
}

func (r *destinationResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFromResource(req, resp)
}

func (r *destinationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan destinationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := map[string]any{"type": plan.Type.ValueString(), "name": plan.Name.ValueString()}
	for key, v := range map[string]types.String{"url": plan.URL, "token": plan.Token, "channel": plan.Channel} {
		if !v.IsNull() && !v.IsUnknown() {
			body[key] = v.ValueString()
		}
	}
	var d client.Destination
	if err := r.client.Post(ctx, "/api/v1/destinations", body, &d); err != nil {
		addAPIError(&resp.Diagnostics, "Could not create the destination", err)
		return
	}
	fillDestination(&plan, &d)
	plan.SigningSecret = types.StringPointerValue(d.SigningSecret)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *destinationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state destinationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	d, diags := r.find(ctx, func(d client.Destination) bool { return d.ID == state.ID.ValueString() })
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if d == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	fillDestination(&state, d)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update is reached only to record write-only values in state after an
// import (everything else replaces the destination). It calls no write API.
func (r *destinationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state destinationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	d, diags := r.find(ctx, func(d client.Destination) bool { return d.ID == state.ID.ValueString() })
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if d == nil {
		resp.Diagnostics.AddError("Destination disappeared", "The destination was removed outside Terraform.")
		return
	}
	fillDestination(&plan, d)
	plan.SigningSecret = state.SigningSecret
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *destinationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state destinationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.Delete(ctx, p("/api/v1/destinations/%s", state.ID.ValueString())); err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "Could not delete the destination", err)
	}
}

// ImportState accepts the destination id or its name.
func (r *destinationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	key := strings.TrimSpace(req.ID)
	d, diags := r.find(ctx, func(d client.Destination) bool { return d.ID == key || d.Name == key })
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if d == nil {
		resp.Diagnostics.AddError("Destination not found", fmt.Sprintf("No destination with id or name %q on this account.", key))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), d.ID)...)
}

// find lists the destinations: the public API has no GET /destinations/{id}.
func (r *destinationResource) find(ctx context.Context, match func(client.Destination) bool) (*client.Destination, diag.Diagnostics) {
	var diags diag.Diagnostics
	var all []client.Destination
	if err := r.client.Get(ctx, "/api/v1/destinations", &all); err != nil {
		addAPIError(&diags, "Could not list destinations", err)
		return nil, diags
	}
	for i := range all {
		if match(all[i]) {
			return &all[i], diags
		}
	}
	return nil, diags
}

// fillDestination copies what the API returns. url, token, channel and the
// signing secret are not returned and stay as they are.
func fillDestination(m *destinationModel, d *client.Destination) {
	m.ID = types.StringValue(d.ID)
	m.Type = types.StringValue(d.Type)
	m.Name = types.StringValue(d.Name)
	m.DisplayHint = types.StringValue(d.DisplayHint)
	m.BrokenAt = types.StringPointerValue(d.BrokenAt)
	m.BrokenReason = types.StringPointerValue(d.BrokenReason)
	m.CreatedAt = types.StringValue(d.CreatedAt)
	if m.SigningSecret.IsUnknown() {
		m.SigningSecret = types.StringNull()
	}
}
