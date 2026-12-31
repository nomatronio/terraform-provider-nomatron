package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
)

type EnvironmentFreezeWindowDataSource struct{ dataSourceClient }

func NewEnvironmentFreezeWindowDataSource() datasource.DataSource {
	return &EnvironmentFreezeWindowDataSource{}
}

func (d *EnvironmentFreezeWindowDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_environment_freeze_window"
}

func (d *EnvironmentFreezeWindowDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Look up an environment freeze window by UUID.",
		Attributes: map[string]schema.Attribute{
			"id":                            schema.StringAttribute{Required: true, MarkdownDescription: "Freeze window UUID."},
			"org_name":                      schema.StringAttribute{Required: true, MarkdownDescription: "Organization name."},
			"app_slug":                      schema.StringAttribute{Required: true, MarkdownDescription: "Application slug."},
			"environment_slug":              schema.StringAttribute{Required: true, MarkdownDescription: "Environment slug."},
			"environment_id":                schema.StringAttribute{Computed: true, MarkdownDescription: "Environment UUID."},
			"starts_at":                     schema.StringAttribute{Computed: true, MarkdownDescription: "RFC3339 start time."},
			"ends_at":                       schema.StringAttribute{Computed: true, MarkdownDescription: "RFC3339 end time."},
			"description":                   schema.StringAttribute{Computed: true, MarkdownDescription: "Window description."},
			"created_by_type":               schema.StringAttribute{Computed: true, MarkdownDescription: "Creator type."},
			"created_by_name":               schema.StringAttribute{Computed: true, MarkdownDescription: "Creator name."},
			"created_by_username":           schema.StringAttribute{Computed: true, MarkdownDescription: "Creator username."},
			"created_by_user_id":            schema.StringAttribute{Computed: true, MarkdownDescription: "Creator user UUID."},
			"created_by_service_account_id": schema.StringAttribute{Computed: true, MarkdownDescription: "Creator service account UUID."},
			"name":                          schema.StringAttribute{Computed: true, MarkdownDescription: "Name."},
			"created_at":                    schema.StringAttribute{Computed: true, MarkdownDescription: "Creation time."},
			"updated_at":                    schema.StringAttribute{Computed: true, MarkdownDescription: "Last update time."},
		},
	}
}

func (d *EnvironmentFreezeWindowDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data freezeWindowModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if !clientReady(d.client, &resp.Diagnostics) {
		return
	}
	if err := data.read(ctx, d.client); err != nil {
		resp.Diagnostics.AddError("Could not read environment freeze window", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
