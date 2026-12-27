package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Pulsenote/terraform-provider-pulsenote/internal/client"
)

var (
	_ resource.Resource                = &domainResource{}
	_ resource.ResourceWithConfigure   = &domainResource{}
	_ resource.ResourceWithImportState = &domainResource{}
	_ resource.ResourceWithModifyPlan  = &domainResource{}
)

// NewDomainResource returns the pulsenote_domain resource.
func NewDomainResource() resource.Resource { return &domainResource{} }

type domainResource struct{ client *client.Client }

type domainModel struct {
	ID            types.String `tfsdk:"id"`
	Domain        types.String `tfsdk:"domain"`
	Region        types.String `tfsdk:"region"`
	FromEmail     types.String `tfsdk:"from_email"`
	FromName      types.String `tfsdk:"from_name"`
	IsDefault     types.Bool   `tfsdk:"is_default"`
	Status        types.String `tfsdk:"status"`
	SPFVerified   types.Bool   `tfsdk:"spf_verified"`
	DKIMVerified  types.Bool   `tfsdk:"dkim_verified"`
	DMARCVerified types.Bool   `tfsdk:"dmarc_verified"`
	VerifiedAt    types.String `tfsdk:"verified_at"`
	DNSRecords    types.List   `tfsdk:"dns_records"`
	DNSRecordMap  types.Map    `tfsdk:"dns_record_map"`
}

var dnsRecordAttrTypes = map[string]attr.Type{
	"name":     types.StringType,
	"type":     types.StringType,
	"value":    types.StringType,
	"purpose":  types.StringType,
	"priority": types.Int64Type,
}

var dnsRecordObjectType = types.ObjectType{AttrTypes: dnsRecordAttrTypes}

func (r *domainResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_domain"
}

func dnsRecordsSchemaDescription() string {
	return "DNS records to publish for this domain: the ownership TXT at `_pulsenote.<domain>`, the DKIM CNAMEs, the MAIL FROM MX and SPF TXT, and a recommended DMARC TXT. " +
		"Feed them into your DNS provider's resource (`cloudflare_dns_record`, `aws_route53_record`, …) with `for_each`. `name` is the fully qualified record name; `priority` is set for MX records only."
}

func dnsRecordsNestedAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"name":     schema.StringAttribute{Computed: true, MarkdownDescription: "Fully qualified record name."},
		"type":     schema.StringAttribute{Computed: true, MarkdownDescription: "`CNAME`, `MX` or `TXT`."},
		"value":    schema.StringAttribute{Computed: true, MarkdownDescription: "Record value."},
		"purpose":  schema.StringAttribute{Computed: true, MarkdownDescription: "What the record is for (ownership, DKIM, MAIL FROM, SPF, DMARC)."},
		"priority": schema.Int64Attribute{Computed: true, MarkdownDescription: "MX priority; null for other types."},
	}
}

func (r *domainResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A sending domain. Adding it creates the SES identity and returns the DNS records to publish; " +
			"the domain becomes `VERIFIED` once Pulsenote sees the ownership TXT record and SES confirms DKIM. " +
			"Pulsenote re-checks pending domains every few minutes, so `status` updates on the next refresh after the records are live.\n\n" +
			"Until a domain is verified, sends from it are accepted in sandbox (stored, never delivered).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Domain id (UUID).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"domain": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Domain to send from, e.g. `mail.example.com`. Changing it replaces the resource.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"region": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "AWS SES region that hosts the identity (data residency). Only `eu-west-1` today; omitted means the platform default. Changing it replaces the resource.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplaceIfConfigured(),
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"from_email": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Default From address for this domain; must be on the domain. Defaults to `noreply@<domain>`.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"from_name": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Display name recipients see. An empty string clears it, so the account name is used. Removing the argument leaves the current value in place.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"is_default": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Make this the domain used when a send omits `from`. The account has one default: setting it here takes the flag off the previous default, " +
					"so set it on at most one `pulsenote_domain`.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"status": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Verification status: `PENDING`, `VERIFYING`, `VERIFIED` or `FAILED`.",
			},
			"spf_verified":   schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the SPF (MAIL FROM) record is verified."},
			"dkim_verified":  schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether DKIM signing is verified."},
			"dmarc_verified": schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether a DMARC policy is present."},
			"verified_at":    schema.StringAttribute{Computed: true, MarkdownDescription: "When the domain was verified (RFC 3339), or null."},
			"dns_records": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: dnsRecordsSchemaDescription(),
				NestedObject:        schema.NestedAttributeObject{Attributes: dnsRecordsNestedAttributes()},
				PlanModifiers:       []planmodifier.List{listplanmodifier.UseStateForUnknown()},
			},
			"dns_record_map": schema.MapNestedAttribute{
				Computed:            true,
				MarkdownDescription: dnsRecordMapDescription,
				NestedObject:        schema.NestedAttributeObject{Attributes: dnsRecordsNestedAttributes()},
				PlanModifiers:       []planmodifier.Map{mapplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

// ModifyPlan gives dns_record_map its keys before the domain exists. The
// values (DKIM tokens, the ownership token) are only known after apply, but
// `for_each` needs known keys at plan time, and the set of records Pulsenote
// asks for is fixed.
func (r *domainResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() || !req.State.Raw.IsNull() {
		return
	}
	unknown := make(map[string]attr.Value, len(dnsRecordKeys))
	for _, k := range dnsRecordKeys {
		unknown[k] = types.ObjectUnknown(dnsRecordAttrTypes)
	}
	m, diags := types.MapValue(dnsRecordObjectType, unknown)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("dns_record_map"), m)...)
}

func (r *domainResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFromResource(req, resp)
}

func (r *domainResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan domainModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := map[string]any{"domain": plan.Domain.ValueString()}
	if v := plan.FromEmail; !v.IsNull() && !v.IsUnknown() {
		body["fromEmail"] = v.ValueString()
	}
	if v := plan.FromName; !v.IsNull() && !v.IsUnknown() {
		body["fromName"] = v.ValueString()
	}
	if v := plan.Region; !v.IsNull() && !v.IsUnknown() {
		body["region"] = v.ValueString()
	}
	var created client.Domain
	if err := r.client.Post(ctx, "/api/v1/domains", body, &created); err != nil {
		addAPIError(&resp.Diagnostics, "Could not add the domain", err)
		return
	}
	// Save the id first, so a failure below leaves a tracked resource rather
	// than an orphaned SES identity.
	plan.ID = types.StringValue(created.ID)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), created.ID)...)

	if v := plan.IsDefault; !v.IsNull() && !v.IsUnknown() && v.ValueBool() && !created.IsDefault {
		if err := r.client.Patch(ctx, p("/api/v1/domains/%s", created.ID), map[string]any{"isDefault": true}, nil); err != nil {
			addAPIError(&resp.Diagnostics, "Domain added, but it could not be made the default", err)
			return
		}
	}

	found, diags := r.read(ctx, created.ID, &plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !found {
		resp.Diagnostics.AddError("Domain disappeared", "The domain was added but is not listed by GET /api/v1/domains.")
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *domainResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state domainModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	found, diags := r.read(ctx, state.ID.ValueString(), &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *domainResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state domainModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := map[string]any{}
	if !plan.FromEmail.IsUnknown() && !plan.FromEmail.IsNull() && !plan.FromEmail.Equal(state.FromEmail) {
		body["fromEmail"] = plan.FromEmail.ValueString()
	}
	if !plan.FromName.IsUnknown() && !plan.FromName.IsNull() && !plan.FromName.Equal(state.FromName) {
		body["fromName"] = plan.FromName.ValueString()
	}
	if !plan.IsDefault.IsUnknown() && !plan.IsDefault.IsNull() && !plan.IsDefault.Equal(state.IsDefault) {
		body["isDefault"] = plan.IsDefault.ValueBool()
	}
	id := state.ID.ValueString()
	if len(body) > 0 {
		if err := r.client.Patch(ctx, p("/api/v1/domains/%s", id), body, nil); err != nil {
			addAPIError(&resp.Diagnostics, "Could not update the domain", err)
			return
		}
	}
	plan.ID = state.ID
	found, diags := r.read(ctx, id, &plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !found {
		resp.Diagnostics.AddError("Domain disappeared", "The domain was removed while it was being updated.")
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *domainResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state domainModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.Delete(ctx, p("/api/v1/domains/%s", state.ID.ValueString())); err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "Could not delete the domain", err)
	}
}

// ImportState accepts the domain id or the domain name.
func (r *domainResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id := strings.TrimSpace(req.ID)
	if !isUUID(id) {
		d, err := findDomain(ctx, r.client, func(d client.Domain) bool { return strings.EqualFold(d.Domain, id) })
		if err != nil {
			addAPIError(&resp.Diagnostics, "Could not list domains", err)
			return
		}
		if d == nil {
			resp.Diagnostics.AddError("Domain not found", fmt.Sprintf("No domain %q on this account. Import by id or by the exact domain name.", id))
			return
		}
		id = d.ID
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}

// read fills m from the API. found=false means the domain is gone.
func (r *domainResource) read(ctx context.Context, id string, m *domainModel) (bool, diag.Diagnostics) {
	var diags diag.Diagnostics
	d, err := findDomain(ctx, r.client, func(d client.Domain) bool { return d.ID == id })
	if err != nil {
		addAPIError(&diags, "Could not read the domain", err)
		return false, diags
	}
	if d == nil {
		return false, diags
	}
	var recs client.DomainDNSRecords
	if err := r.client.Get(ctx, p("/api/v1/domains/%s/dns-records", id), &recs); err != nil {
		if client.IsNotFound(err) {
			return false, diags
		}
		addAPIError(&diags, "Could not read the domain's DNS records", err)
		return false, diags
	}
	diags.Append(fillDomain(m, d, recs.Records)...)
	return true, diags
}

func fillDomain(m *domainModel, d *client.Domain, records []client.DNSRecord) diag.Diagnostics {
	m.ID = types.StringValue(d.ID)
	m.Domain = types.StringValue(d.Domain)
	m.Region = types.StringPointerValue(d.Region)
	m.FromEmail = types.StringPointerValue(d.FromEmail)
	m.FromName = types.StringPointerValue(d.FromName)
	m.IsDefault = types.BoolValue(d.IsDefault)
	m.Status = types.StringValue(d.Status)
	m.SPFVerified = types.BoolValue(d.SPFVerified)
	m.DKIMVerified = types.BoolValue(d.DKIMVerified)
	m.DMARCVerified = types.BoolValue(d.DMARCVerified)
	m.VerifiedAt = types.StringPointerValue(d.VerifiedAt)
	list, diags := dnsRecordsValue(records)
	m.DNSRecords = list
	byKey, mapDiags := dnsRecordMapValue(records)
	diags.Append(mapDiags...)
	m.DNSRecordMap = byKey
	return diags
}

func dnsRecordsValue(records []client.DNSRecord) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	elems := make([]attr.Value, 0, len(records))
	for _, rec := range records {
		prio := types.Int64Null()
		if rec.Priority != nil {
			prio = types.Int64Value(int64(*rec.Priority))
		}
		obj, d := types.ObjectValue(dnsRecordAttrTypes, map[string]attr.Value{
			"name":     types.StringValue(rec.Name),
			"type":     types.StringValue(rec.Type),
			"value":    types.StringValue(rec.Value),
			"purpose":  types.StringValue(rec.Purpose),
			"priority": prio,
		})
		diags.Append(d...)
		elems = append(elems, obj)
	}
	list, d := types.ListValue(dnsRecordObjectType, elems)
	diags.Append(d...)
	return list, diags
}

// findDomain lists the account's domains and returns the first match. There
// is no GET /domains/{id} in the public API.
func findDomain(ctx context.Context, c *client.Client, match func(client.Domain) bool) (*client.Domain, error) {
	var all []client.Domain
	if err := c.Get(ctx, "/api/v1/domains", &all); err != nil {
		return nil, err
	}
	for i := range all {
		if match(all[i]) {
			return &all[i], nil
		}
	}
	return nil, nil
}
