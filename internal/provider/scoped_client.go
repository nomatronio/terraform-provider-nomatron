package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/nomatronio/nomatron/pkg/api/sdk"
)

type resourceClient struct{ client *sdk.ClientWithResponses }

type dataSourceClient struct{ client *sdk.ClientWithResponses }

func configuredClient(data any, diags *diag.Diagnostics) *sdk.ClientWithResponses {
	client, ok := data.(*sdk.ClientWithResponses)
	if data != nil && !ok {
		diags.AddError("Unexpected provider client", fmt.Sprintf("Expected *sdk.ClientWithResponses, got %T.", data))
	}
	return client
}

func (r *resourceClient) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = configuredClient(req.ProviderData, &resp.Diagnostics)
}

func (d *dataSourceClient) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configuredClient(req.ProviderData, &resp.Diagnostics)
}

func clientReady(client *sdk.ClientWithResponses, diags *diag.Diagnostics) bool {
	if client == nil {
		diags.AddError("Client not configured", "Configure the Nomatron provider before using this resource.")
	}
	return !diags.HasError()
}

func immutableString(description string) schema.StringAttribute {
	return schema.StringAttribute{Required: true, MarkdownDescription: description, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}}
}

func computedID(description string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, MarkdownDescription: description, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}}
}
