package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/nomatronio/nomatron/pkg/api/sdk"
)

var _ resource.Resource = &EnvironmentResource{}
var _ resource.ResourceWithImportState = &EnvironmentResource{}

type EnvironmentResource struct {
	client *sdk.ClientWithResponses
}

func NewEnvironmentResource() resource.Resource {
	return &EnvironmentResource{}
}

type EnvironmentResourceModel struct {
	environmentPlanModel
	OrgName   types.String `tfsdk:"org_name"`
	AppSlug   types.String `tfsdk:"app_slug"`
	ID        types.String `tfsdk:"id"`
	Slug      types.String `tfsdk:"slug"`
	Name      types.String `tfsdk:"name"`
	ClusterID types.String `tfsdk:"cluster_id"`
	Namespace types.String `tfsdk:"namespace"`
	Priority  types.Int64  `tfsdk:"priority"`
	CreatedAt types.String `tfsdk:"created_at"`
	UpdatedAt types.String `tfsdk:"updated_at"`
}

type environmentPlanModel struct {
	ForkPlansAllowed   types.Bool `tfsdk:"fork_plans_allowed"`
	ForkPlansEffective types.Bool `tfsdk:"fork_plans_effective"`
}

type environmentPlanSettings struct {
	ForksAllowed *bool `json:"fork_plans_allowed,omitempty"`
}

type environmentPlanResponse struct {
	environmentPlanSettings
	ForksEffective *bool `json:"fork_plans_effective"`
}

type environmentResponse struct {
	sdk.Environment
	environmentPlanResponse
}

func (settings environmentPlanResponse) terraformModel() environmentPlanModel {
	return environmentPlanModel{
		ForkPlansAllowed:   types.BoolValue(settings.ForksAllowed != nil && *settings.ForksAllowed),
		ForkPlansEffective: types.BoolPointerValue(settings.ForksEffective),
	}
}

func (r *EnvironmentResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_environment"
}

func (r *EnvironmentResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Nomatron application environment resource.",
		Attributes: map[string]schema.Attribute{
			"org_name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Organization name that owns the application.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"app_slug": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Application slug that owns the environment.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Environment ID.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"slug": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Stable environment slug. If omitted, the server generates one.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Environment display name.",
			},
			"cluster_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Nomad cluster ID used by the environment.",
			},
			"namespace": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Nomad namespace for the environment.",
			},
			"priority": schema.Int64Attribute{
				Required:            true,
				MarkdownDescription: "Relative environment priority used by Nomatron.",
			},
			"fork_plans_allowed": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: "Allow plans from forked pull requests in this environment. Defaults to false. Setting this on creation or changing it later requires organization admin permissions.",
			},
			"fork_plans_effective": schema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Whether fork plans are allowed in this environment under the effective Nomatron policy.",
			},
			"created_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Timestamp when the environment was created.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"updated_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Timestamp when the environment was last updated.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
		},
	}
}

func (r *EnvironmentResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	client, ok := req.ProviderData.(*sdk.ClientWithResponses)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *sdk.ClientWithResponses, got: %T.", req.ProviderData),
		)
		return
	}

	r.client = client
}

func (r *EnvironmentResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan, config EnvironmentResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if r.client == nil {
		resp.Diagnostics.AddError(
			"Client Not Configured",
			"The provider client was not configured for the environment resource.",
		)
		return
	}

	body, diags := buildCreateEnvironmentBody(plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	payload, err := json.Marshal(struct {
		sdk.CreateEnvironmentJSONRequestBody
		environmentPlanSettings
	}{body, environmentPlanSettings{ForksAllowed: configuredPlanBool(config.ForkPlansAllowed)}})
	if err != nil {
		resp.Diagnostics.AddError("Failed To Encode Environment", err.Error())
		return
	}
	rsp, err := r.client.CreateEnvironmentWithBodyWithResponse(ctx, plan.OrgName.ValueString(), plan.AppSlug.ValueString(), "application/json", bytes.NewReader(payload))
	if err != nil {
		resp.Diagnostics.AddError("Failed To Create Environment", err.Error())
		return
	}

	if rsp.JSON400 != nil {
		resp.Diagnostics.AddError("Failed To Create Environment", formatAPIError(rsp.JSON400))
		return
	}
	if rsp.JSON401 != nil {
		resp.Diagnostics.AddError("Unauthorized", formatAPIError(rsp.JSON401))
		return
	}
	if rsp.JSON403 != nil {
		resp.Diagnostics.AddError("Forbidden", formatAPIError(rsp.JSON403))
		return
	}
	if rsp.JSON404 != nil {
		resp.Diagnostics.AddError("Application Or Cluster Not Found", formatAPIError(rsp.JSON404))
		return
	}
	if rsp.JSON409 != nil {
		resp.Diagnostics.AddError("Environment Already Exists", formatAPIError(rsp.JSON409))
		return
	}
	if rsp.JSON500 != nil {
		resp.Diagnostics.AddError("Failed To Create Environment", formatAPIError(rsp.JSON500))
		return
	}
	if rsp.JSON201 == nil {
		resp.Diagnostics.AddError(
			"Unexpected API Response",
			fmt.Sprintf("Expected 201 response when creating environment, got %s.", rsp.Status()),
		)
		return
	}

	settings := decodePlanSettings[environmentPlanResponse](rsp.Body, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	environment := environmentResponse{Environment: rsp.JSON201.Data, environmentPlanResponse: settings}
	if priorityUpdateRequired(plan, environment.Environment) {
		updated, err := updateEnvironmentPriority(ctx, r.client, plan, environment.Environment)
		if err != nil {
			resp.Diagnostics.AddError("Failed To Set Environment Priority", err.Error())
			return
		}
		environment = updated
	}

	state := stateFromEnvironment(plan, environment)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *EnvironmentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state EnvironmentResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if r.client == nil {
		resp.Diagnostics.AddError(
			"Client Not Configured",
			"The provider client was not configured for the environment resource.",
		)
		return
	}

	env, err := readEnvironment(ctx, r.client, state.OrgName.ValueString(), state.AppSlug.ValueString(), state.Slug.ValueString())
	if err != nil {
		if isAPINotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed To Read Environment", err.Error())
		return
	}

	newState := stateFromEnvironment(state, env)
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
}

func (r *EnvironmentResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan EnvironmentResourceModel
	var state EnvironmentResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if r.client == nil {
		resp.Diagnostics.AddError(
			"Client Not Configured",
			"The provider client was not configured for the environment resource.",
		)
		return
	}

	body, diags := buildUpdateEnvironmentBody(plan, state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	payload, err := json.Marshal(struct {
		sdk.UpdateEnvironmentJSONRequestBody
		environmentPlanSettings
	}{body, environmentPlanSettings{ForksAllowed: changedPlanBool(plan.ForkPlansAllowed, state.ForkPlansAllowed)}})
	if err != nil {
		resp.Diagnostics.AddError("Failed To Encode Environment", err.Error())
		return
	}
	rsp, err := r.client.UpdateEnvironmentWithBodyWithResponse(ctx, state.OrgName.ValueString(), state.AppSlug.ValueString(), state.Slug.ValueString(), "application/json", bytes.NewReader(payload))
	if err != nil {
		resp.Diagnostics.AddError("Failed To Update Environment", err.Error())
		return
	}

	if rsp.JSON400 != nil {
		resp.Diagnostics.AddError("Failed To Update Environment", formatAPIError(rsp.JSON400))
		return
	}
	if rsp.JSON401 != nil {
		resp.Diagnostics.AddError("Unauthorized", formatAPIError(rsp.JSON401))
		return
	}
	if rsp.JSON403 != nil {
		resp.Diagnostics.AddError("Forbidden", formatAPIError(rsp.JSON403))
		return
	}
	if rsp.StatusCode() == http.StatusNotFound {
		target := fmt.Sprintf("environment %q in application %q in organization %q", state.Slug.ValueString(), state.AppSlug.ValueString(), state.OrgName.ValueString())
		err := checkAPIResponse(target, rsp.HTTPResponse, rsp.Body)
		if isAPINotFound(err) {
			resp.State.RemoveResource(ctx)
		} else {
			resp.Diagnostics.AddError("Failed To Update Environment", err.Error())
		}
		return
	}
	if rsp.JSON500 != nil {
		resp.Diagnostics.AddError("Failed To Update Environment", formatAPIError(rsp.JSON500))
		return
	}
	if rsp.JSON200 == nil {
		resp.Diagnostics.AddError(
			"Unexpected API Response",
			fmt.Sprintf("Expected 200 response when updating environment %q in app %q in org %q, got %s.", state.Slug.ValueString(), state.AppSlug.ValueString(), state.OrgName.ValueString(), rsp.Status()),
		)
		return
	}

	settings := decodePlanSettings[environmentPlanResponse](rsp.Body, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	newState := stateFromEnvironment(plan, environmentResponse{Environment: rsp.JSON200.Data, environmentPlanResponse: settings})
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
}

func (r *EnvironmentResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state EnvironmentResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if r.client == nil {
		resp.Diagnostics.AddError(
			"Client Not Configured",
			"The provider client was not configured for the environment resource.",
		)
		return
	}

	rsp, err := r.client.DeleteEnvironment(ctx, state.OrgName.ValueString(), state.AppSlug.ValueString(), state.Slug.ValueString())
	if err := deleteAPIResource(fmt.Sprintf("environment %q in application %q in organization %q", state.Slug.ValueString(), state.AppSlug.ValueString(), state.OrgName.ValueString()), rsp, err, http.StatusOK, http.StatusNoContent); err != nil {
		resp.Diagnostics.AddError("Failed To Delete Environment", err.Error())
	}
}

func (r *EnvironmentResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	orgName, appSlug, environmentSlug, err := parseEnvironmentImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid Import ID", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("org_name"), orgName)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("app_slug"), appSlug)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("slug"), environmentSlug)...)
}

func parseEnvironmentImportID(raw string) (orgName, appSlug, environmentSlug string, err error) {
	parts := strings.Split(raw, "/")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return "", "", "", fmt.Errorf("expected import identifier in the format `org_name/app_slug/environment_slug`")
	}
	return parts[0], parts[1], parts[2], nil
}

func readEnvironment(ctx context.Context, client *sdk.ClientWithResponses, orgName, appSlug, environmentSlug string) (environmentResponse, error) {
	rsp, err := client.GetEnvironment(ctx, orgName, appSlug, environmentSlug)
	return readAPIData[environmentResponse](fmt.Sprintf("environment %q in application %q in organization %q", environmentSlug, appSlug, orgName), rsp, err)
}

func buildCreateEnvironmentBody(plan EnvironmentResourceModel) (sdk.CreateEnvironmentJSONRequestBody, diag.Diagnostics) {
	var diags diag.Diagnostics

	clusterID, err := parseApplicationID(plan.ClusterID.ValueString())
	if err != nil {
		diags.AddError("Invalid Cluster ID", err.Error())
		return sdk.CreateEnvironmentJSONRequestBody{}, diags
	}

	body := sdk.CreateEnvironmentJSONRequestBody{
		ClusterId: clusterID,
		Name:      plan.Name.ValueString(),
		Namespace: plan.Namespace.ValueString(),
		Priority:  int(plan.Priority.ValueInt64()),
		Slug:      plan.Slug.ValueString(),
	}

	return body, diags
}

func buildUpdateEnvironmentBody(plan, state EnvironmentResourceModel) (sdk.UpdateEnvironmentJSONRequestBody, diag.Diagnostics) {
	var diags diag.Diagnostics

	body := sdk.UpdateEnvironmentJSONRequestBody{}

	if stringValueChanged(plan.Name, state.Name) {
		name := plan.Name.ValueString()
		body.Name = &name
	}
	if stringValueChanged(plan.ClusterID, state.ClusterID) {
		clusterID, err := parseApplicationID(plan.ClusterID.ValueString())
		if err != nil {
			diags.AddError("Invalid Cluster ID", err.Error())
			return body, diags
		}
		body.ClusterId = &clusterID
	}
	if stringValueChanged(plan.Namespace, state.Namespace) {
		namespace := plan.Namespace.ValueString()
		body.Namespace = &namespace
	}
	if int64ValueChanged(plan.Priority, state.Priority) {
		priority := int(plan.Priority.ValueInt64())
		body.Priority = &priority
	}

	return body, diags
}

func priorityUpdateRequired(plan EnvironmentResourceModel, env sdk.Environment) bool {
	if plan.Priority.IsNull() || plan.Priority.IsUnknown() {
		return false
	}
	return env.Priority != int(plan.Priority.ValueInt64())
}

func updateEnvironmentPriority(ctx context.Context, client *sdk.ClientWithResponses, plan EnvironmentResourceModel, env sdk.Environment) (environmentResponse, error) {
	priority := int(plan.Priority.ValueInt64())
	body := sdk.UpdateEnvironmentJSONRequestBody{
		Priority: &priority,
	}

	rsp, err := client.UpdateEnvironmentWithResponse(
		ctx,
		plan.OrgName.ValueString(),
		plan.AppSlug.ValueString(),
		env.Slug,
		body,
	)
	if err != nil {
		return environmentResponse{}, err
	}

	if rsp.JSON400 != nil {
		return environmentResponse{}, fmt.Errorf("failed to update environment priority: %s", formatAPIError(rsp.JSON400))
	}
	if rsp.JSON401 != nil {
		return environmentResponse{}, fmt.Errorf("unauthorized updating environment priority: %s", formatAPIError(rsp.JSON401))
	}
	if rsp.JSON403 != nil {
		return environmentResponse{}, fmt.Errorf("forbidden updating environment priority: %s", formatAPIError(rsp.JSON403))
	}
	if rsp.JSON404 != nil {
		return environmentResponse{}, fmt.Errorf("environment %q in app %q in org %q not found after create", env.Slug, plan.AppSlug.ValueString(), plan.OrgName.ValueString())
	}
	if rsp.JSON500 != nil {
		return environmentResponse{}, fmt.Errorf("failed to update environment priority: %s", formatAPIError(rsp.JSON500))
	}
	if rsp.JSON200 == nil {
		return environmentResponse{}, fmt.Errorf("expected 200 response when updating environment priority, got %s", rsp.Status())
	}

	var diags diag.Diagnostics
	settings := decodePlanSettings[environmentPlanResponse](rsp.Body, &diags)
	if diags.HasError() {
		return environmentResponse{}, fmt.Errorf("the Nomatron API returned invalid plan settings")
	}
	return environmentResponse{Environment: rsp.JSON200.Data, environmentPlanResponse: settings}, nil
}

func stateFromEnvironment(base EnvironmentResourceModel, env environmentResponse) EnvironmentResourceModel {
	createdAt := types.StringNull()
	if !env.CreatedAt.IsZero() {
		createdAt = types.StringValue(env.CreatedAt.Format(time.RFC3339))
	}

	updatedAt := types.StringNull()
	if !env.UpdatedAt.IsZero() {
		updatedAt = types.StringValue(env.UpdatedAt.Format(time.RFC3339))
	}

	return EnvironmentResourceModel{
		environmentPlanModel: env.terraformModel(),
		OrgName:              base.OrgName,
		AppSlug:              base.AppSlug,
		ID:                   types.StringValue(env.Id.String()),
		Slug:                 types.StringValue(env.Slug),
		Name:                 types.StringValue(env.Name),
		ClusterID:            types.StringValue(env.ClusterId.String()),
		Namespace:            types.StringValue(env.Namespace),
		Priority:             types.Int64Value(int64(env.Priority)),
		CreatedAt:            createdAt,
		UpdatedAt:            updatedAt,
	}
}

func int64ValueChanged(plan, state types.Int64) bool {
	if plan.IsNull() != state.IsNull() {
		return true
	}
	if plan.IsUnknown() || state.IsUnknown() {
		return false
	}
	if plan.IsNull() && state.IsNull() {
		return false
	}
	return plan.ValueInt64() != state.ValueInt64()
}
