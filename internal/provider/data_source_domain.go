package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"

	"github.com/Pulsenote/terraform-provider-pulsenote/internal/client"
)

var (
	_ datasource.DataSource                     = &domainDataSource{}
	_ datasource.DataSourceWithConfigure        = &domainDataSource{}
	_ datasource.DataSourceWithConfigValidators = &domainDataSource{}
)

// NewDomainDataSource returns the pulsenote_domain data source.
func NewDomainDataSource() datasource.DataSource { return &domainDataSource{} }

type domainDataSource struct{ client *client.Client }

func (d *domainDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_domain"
}

func (d *domainDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	records := map[string]schema.Attribute{
		"name":     schema.StringAttribute{Computed: true, MarkdownDescription: "Fully qualified record name."},
		"type":     schema.StringAttribute{Computed: true, MarkdownDescription: "`CNAME`, `MX` or `TXT`."},
		"value":    schema.StringAttribute{Computed: true, MarkdownDescription: "Record value."},
		"purpose":  schema.StringAttribute{Computed: true, MarkdownDescription: "What the record is for."},
		"priority": schema.Int64Attribute{Computed: true, MarkdownDescription: "MX priority; null for other types."},
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Look up a sending domain that is managed elsewhere (for example in the dashboard), by `id` or by `domain`, and read its DNS records and verification status.",
		Attributes: map[string]schema.Attribute{
			"id":             schema.StringAttribute{Optional: true, Computed: true, MarkdownDescription: "Domain id. Set this or `domain`."},
			"domain":         schema.StringAttribute{Optional: true, Computed: true, MarkdownDescription: "Domain name. Set this or `id`."},
			"region":         schema.StringAttribute{Computed: true},
			"from_email":     schema.StringAttribute{Computed: true},
			"from_name":      schema.StringAttribute{Computed: true},
			"is_default":     schema.BoolAttribute{Computed: true},
			"status":         schema.StringAttribute{Computed: true, MarkdownDescription: "`PENDING`, `VERIFYING`, `VERIFIED` or `FAILED`."},
			"spf_verified":   schema.BoolAttribute{Computed: true},
			"dkim_verified":  schema.BoolAttribute{Computed: true},
			"dmarc_verified": schema.BoolAttribute{Computed: true},
			"verified_at":    schema.StringAttribute{Computed: true},
			"dns_records": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: dnsRecordsSchemaDescription(),
				NestedObject:        schema.NestedAttributeObject{Attributes: records},
			},
			"dns_record_map": schema.MapNestedAttribute{
				Computed:            true,
				MarkdownDescription: dnsRecordMapDescription,
				NestedObject:        schema.NestedAttributeObject{Attributes: records},
			},
		},
	}
}

func (d *domainDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("domain")),
	}
}

func (d *domainDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clientFromDataSource(req, resp)
}

func (d *domainDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg domainModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, name := cfg.ID.ValueString(), cfg.Domain.ValueString()
	dom, err := findDomain(ctx, d.client, func(x client.Domain) bool {
		if id != "" {
			return x.ID == id
		}
		return strings.EqualFold(x.Domain, name)
	})
	if err != nil {
		addAPIError(&resp.Diagnostics, "Could not list domains", err)
		return
	}
	if dom == nil {
		resp.Diagnostics.AddError("Domain not found", fmt.Sprintf("No domain matching id %q / domain %q on this account.", id, name))
		return
	}
	var recs client.DomainDNSRecords
	if err := d.client.Get(ctx, p("/api/v1/domains/%s/dns-records", dom.ID), &recs); err != nil {
		addAPIError(&resp.Diagnostics, "Could not read the domain's DNS records", err)
		return
	}
	var m domainModel
	resp.Diagnostics.Append(fillDomain(&m, dom, recs.Records)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
