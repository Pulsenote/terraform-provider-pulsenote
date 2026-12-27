package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"

	"github.com/Pulsenote/terraform-provider-pulsenote/internal/client"
)

var (
	_ datasource.DataSource                     = &monitorDataSource{}
	_ datasource.DataSourceWithConfigure        = &monitorDataSource{}
	_ datasource.DataSourceWithConfigValidators = &monitorDataSource{}
)

// NewMonitorDataSource returns the pulsenote_monitor data source.
func NewMonitorDataSource() datasource.DataSource { return &monitorDataSource{} }

type monitorDataSource struct{ client *client.Client }

func (d *monitorDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_monitor"
}

func (d *monitorDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Look up a Pulsecheck monitor by `id` or by `name`, for example to put a monitor created in the dashboard on a `pulsenote_status_page`. " +
			"A name must match exactly one monitor.",
		Attributes: map[string]schema.Attribute{
			"id":                   schema.StringAttribute{Optional: true, Computed: true, MarkdownDescription: "Monitor id. Set this or `name`."},
			"name":                 schema.StringAttribute{Optional: true, Computed: true, MarkdownDescription: "Monitor name. Set this or `id`."},
			"type":                 schema.StringAttribute{Computed: true, MarkdownDescription: "`http` or `heartbeat`."},
			"url":                  schema.StringAttribute{Computed: true},
			"interval_seconds":     schema.Int64Attribute{Computed: true},
			"timeout_ms":           schema.Int64Attribute{Computed: true},
			"expected_status":      schema.Int64Attribute{Computed: true},
			"ssl_check":            schema.BoolAttribute{Computed: true},
			"grace_seconds":        schema.Int64Attribute{Computed: true},
			"escalation_policy_id": schema.StringAttribute{Computed: true},
			"paused":               schema.BoolAttribute{Computed: true},
			"ping_url":             schema.StringAttribute{Computed: true, Sensitive: true},
			"status":               schema.StringAttribute{Computed: true},
			"region":               schema.StringAttribute{Computed: true},
		},
	}
}

func (d *monitorDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name")),
	}
}

func (d *monitorDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clientFromDataSource(req, resp)
}

func (d *monitorDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg monitorModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var m client.Monitor
	if id := cfg.ID.ValueString(); id != "" {
		if err := d.client.Get(ctx, p("/api/v1/monitors/%s", id), &m); err != nil {
			addAPIError(&resp.Diagnostics, "Could not read the monitor", err)
			return
		}
	} else {
		var all []client.Monitor
		if err := d.client.Get(ctx, "/api/v1/monitors", &all); err != nil {
			addAPIError(&resp.Diagnostics, "Could not list monitors", err)
			return
		}
		name := cfg.Name.ValueString()
		var matches []client.Monitor
		for _, x := range all {
			if x.Name == name {
				matches = append(matches, x)
			}
		}
		switch len(matches) {
		case 0:
			resp.Diagnostics.AddError("Monitor not found", fmt.Sprintf("No monitor named %q on this account.", name))
			return
		case 1:
			m = matches[0]
		default:
			resp.Diagnostics.AddError("Monitor name is ambiguous", fmt.Sprintf("%d monitors are named %q; look it up by id instead.", len(matches), name))
			return
		}
	}
	var out monitorModel
	fillMonitor(&out, &m)
	resp.Diagnostics.Append(resp.State.Set(ctx, &out)...)
}
