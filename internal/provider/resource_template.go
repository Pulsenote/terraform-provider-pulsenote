package provider

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Pulsenote/terraform-provider-pulsenote/internal/client"
)

var (
	_ resource.Resource                = &templateResource{}
	_ resource.ResourceWithConfigure   = &templateResource{}
	_ resource.ResourceWithImportState = &templateResource{}
)

// NewTemplateResource returns the pulsenote_template resource.
func NewTemplateResource() resource.Resource { return &templateResource{} }

type templateResource struct{ client *client.Client }

type templateModel struct {
	ID       types.String `tfsdk:"id"`
	Name     types.String `tfsdk:"name"`
	Slug     types.String `tfsdk:"slug"`
	Locale   types.String `tfsdk:"locale"`
	Subject  types.String `tfsdk:"subject"`
	Body     types.String `tfsdk:"body"`
	IsActive types.Bool   `tfsdk:"is_active"`
}

func (r *templateResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_template"
}

func (r *templateResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "One locale variant of an e-mail template. A template is identified by `slug` + `locale`: declare one resource per locale with the same slug, " +
			"and a send that asks for a locale falls back to the account's default locale, then `en`. " +
			"Plan limits count distinct slugs, so locale variants do not use up the allowance.\n\n" +
			"Bodies are Handlebars: variables, `#if`, `#unless`, `#each`, `#with` and `lookup`. Partials, inline partials and decorators are refused.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Template id (UUID) of this locale variant.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Human-readable name.",
				Validators:          []validator.String{stringvalidator.LengthBetween(1, 255)},
			},
			"slug": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "URL-safe identifier you send with (`template: \"welcome\"`). Renaming it in place keeps the id.",
				Validators:          []validator.String{stringvalidator.LengthBetween(1, 255)},
			},
			"locale": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("en"),
				MarkdownDescription: "Locale of this variant, e.g. `en`, `pl`, `de`. Default `en`. Changing it replaces the resource.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"subject": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Subject line; template variables allowed.",
				Validators:          []validator.String{stringvalidator.LengthAtMost(500)},
			},
			"body": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "HTML body (Handlebars), up to 512 KB.",
				Validators:          []validator.String{stringvalidator.LengthBetween(1, 524288)},
			},
			"is_active": schema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Whether the template is active. Read-only: the public API cannot change it.",
			},
		},
	}
}

func (r *templateResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFromResource(req, resp)
}

func (m *templateModel) body() map[string]any {
	b := map[string]any{
		"name":   m.Name.ValueString(),
		"slug":   m.Slug.ValueString(),
		"body":   m.Body.ValueString(),
		"locale": m.Locale.ValueString(),
	}
	if !m.Subject.IsNull() && !m.Subject.IsUnknown() {
		b["subject"] = m.Subject.ValueString()
	} else {
		b["subject"] = ""
	}
	return b
}

func (r *templateResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan templateModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := plan.body()
	if plan.Subject.IsNull() {
		delete(body, "subject")
	}
	var t client.Template
	if err := r.client.Post(ctx, "/api/v1/templates", body, &t); err != nil {
		addAPIError(&resp.Diagnostics, "Could not create the template", err)
		return
	}
	fillTemplate(&plan, &t)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *templateResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state templateModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var t client.Template
	if err := r.client.Get(ctx, p("/api/v1/templates/%s", state.ID.ValueString()), &t); err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		addAPIError(&resp.Diagnostics, "Could not read the template", err)
		return
	}
	fillTemplate(&state, &t)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *templateResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state templateModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var t client.Template
	if err := r.client.Put(ctx, p("/api/v1/templates/%s", state.ID.ValueString()), plan.body(), &t); err != nil {
		addAPIError(&resp.Diagnostics, "Could not update the template", err)
		return
	}
	fillTemplate(&plan, &t)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *templateResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state templateModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.Delete(ctx, p("/api/v1/templates/%s", state.ID.ValueString())); err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "Could not delete the template", err)
	}
}

// ImportState accepts the template id, or `<slug>/<locale>` (the template's
// identity in exports and imports).
func (r *templateResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id := strings.TrimSpace(req.ID)
	if slug, locale, ok := strings.Cut(id, "/"); ok {
		var all []client.Template
		if err := r.client.Get(ctx, "/api/v1/templates?locale="+url.QueryEscape(locale), &all); err != nil {
			addAPIError(&resp.Diagnostics, "Could not list templates", err)
			return
		}
		id = ""
		for _, t := range all {
			if t.Slug == slug && t.Locale == locale {
				id = t.ID
				break
			}
		}
		if id == "" {
			resp.Diagnostics.AddError("Template not found", fmt.Sprintf("No template with slug %q and locale %q on this account.", slug, locale))
			return
		}
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}

func fillTemplate(m *templateModel, t *client.Template) {
	m.ID = types.StringValue(t.ID)
	m.Name = types.StringValue(t.Name)
	m.Slug = types.StringValue(t.Slug)
	m.Locale = types.StringValue(t.Locale)
	m.Body = types.StringValue(t.Body)
	m.IsActive = types.BoolValue(t.IsActive)
	// The API stores a missing subject as an empty string or null; both mean
	// "no subject", so keep the configuration's null rather than show a diff.
	if t.Subject == nil || (*t.Subject == "" && m.Subject.IsNull()) {
		m.Subject = types.StringNull()
	} else {
		m.Subject = types.StringValue(*t.Subject)
	}
}
