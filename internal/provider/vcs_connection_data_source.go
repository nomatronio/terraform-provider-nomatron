package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
)

type VCSConnectionDataSource struct{ dataSourceClient }

func NewVCSConnectionDataSource() datasource.DataSource { return &VCSConnectionDataSource{} }

func (d *VCSConnectionDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_vcs_connection"
}

func (d *VCSConnectionDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Look up a GitHub, GitLab or generic Git connection by UUID. Omit org_name for a global connection.",
		Attributes: map[string]schema.Attribute{
			"id":           schema.StringAttribute{Required: true, MarkdownDescription: "Connection UUID."},
			"org_name":     schema.StringAttribute{Optional: true, MarkdownDescription: "Organization name."},
			"git_provider": schema.StringAttribute{Computed: true, MarkdownDescription: "Git provider."},
			"auth_type":    schema.StringAttribute{Computed: true, MarkdownDescription: "Authentication method."},
			"base_url":     schema.StringAttribute{Computed: true, MarkdownDescription: "Instance URL."},
			"scope":        schema.StringAttribute{Computed: true, MarkdownDescription: "Connection scope."},
			"org_id":       schema.StringAttribute{Computed: true, MarkdownDescription: "Organization UUID."},
			"status":       schema.StringAttribute{Computed: true, MarkdownDescription: "Connection status."},
			"paused":       schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the connection is paused."},
			"name":         schema.StringAttribute{Computed: true, MarkdownDescription: "Name."},
			"created_at":   schema.StringAttribute{Computed: true, MarkdownDescription: "Creation time."},
			"updated_at":   schema.StringAttribute{Computed: true, MarkdownDescription: "Last update time."},
		},
	}
}

func (d *VCSConnectionDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data vcsConnectionModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if !clientReady(d.client, &resp.Diagnostics) {
		return
	}
	if err := data.read(ctx, d.client); err != nil {
		resp.Diagnostics.AddError("Could not read VCS connection", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
