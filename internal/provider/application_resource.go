package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/nomatronio/nomatron/pkg/api/sdk"
	openapi_types "github.com/oapi-codegen/runtime/types"
)

var _ resource.Resource = &ApplicationResource{}
var _ resource.ResourceWithImportState = &ApplicationResource{}

type ApplicationResource struct {
	client *sdk.ClientWithResponses
}

func NewApplicationResource() resource.Resource {
	return &ApplicationResource{}
}

type ApplicationResourceModel struct {
	applicationPlanModel
	OrgName                  types.String `tfsdk:"org_name"`
	ID                       types.String `tfsdk:"id"`
	Slug                     types.String `tfsdk:"slug"`
	Name                     types.String `tfsdk:"name"`
	Description              types.String `tfsdk:"description"`
	ClusterID                types.String `tfsdk:"cluster_id"`
	RepoURL                  types.String `tfsdk:"repo_url"`
	GitProvider              types.String `tfsdk:"git_provider"`
	Ref                      types.String `tfsdk:"ref"`
	TriggerMode              types.String `tfsdk:"trigger_mode"`
	TagPatternType           types.String `tfsdk:"tag_pattern_type"`
	TagPattern               types.String `tfsdk:"tag_pattern"`
	VcsGitHubID              types.String `tfsdk:"vcs_github_id"`
	SkipRepoAccessValidation types.Bool   `tfsdk:"skip_repo_access_validation"`
	CreatedAt                types.String `tfsdk:"created_at"`
	UpdatedAt                types.String `tfsdk:"updated_at"`
	UpdatedBy                types.String `tfsdk:"updated_by"`
}

type applicationPlanModel struct {
	CommentPlansEnabled              types.Bool `tfsdk:"comment_plans_enabled"`
	CommentPlanEnvironments          types.Set  `tfsdk:"comment_plan_environments"`
	CommentPlanForksEnabled          types.Bool `tfsdk:"comment_plan_forks_enabled"`
	CommentPlansEffective            types.Bool `tfsdk:"comment_plans_effective"`
	CommentPlanEnvironmentsEffective types.Bool `tfsdk:"comment_plan_environments_effective"`
	CommentPlanForksEffective        types.Bool `tfsdk:"comment_plan_forks_effective"`
}

// These fields extend the request and response types of the Nomatron SDK.
type applicationPlanSettings struct {
	Enabled      *bool     `json:"comment_plans_enabled,omitempty"`
	Environments *[]string `json:"comment_plan_environments,omitempty"`
	ForksEnabled *bool     `json:"comment_plan_forks_enabled,omitempty"`
}

type applicationPlanResponse struct {
	applicationPlanSettings
	Effective *struct {
		Enabled      *bool `json:"enabled"`
		Environments *bool `json:"environments"`
		ForksEnabled *bool `json:"forks_enabled"`
	} `json:"comment_plan_effective"`
}

type applicationResponse struct {
	sdk.App
	applicationPlanResponse
}

func (settings applicationPlanResponse) terraformModel() applicationPlanModel {
	var environments []attr.Value
	if settings.Environments != nil {
		environments = make([]attr.Value, 0, len(*settings.Environments))
		for _, slug := range *settings.Environments {
			environments = append(environments, types.StringValue(slug))
		}
	}
	result := applicationPlanModel{
		CommentPlansEnabled:     types.BoolValue(settings.Enabled != nil && *settings.Enabled),
		CommentPlanEnvironments: types.SetValueMust(types.StringType, environments),
		CommentPlanForksEnabled: types.BoolValue(settings.ForksEnabled != nil && *settings.ForksEnabled),
	}
	if settings.Effective != nil {
		result.CommentPlansEffective = types.BoolPointerValue(settings.Effective.Enabled)
		result.CommentPlanEnvironmentsEffective = types.BoolPointerValue(settings.Effective.Environments)
		result.CommentPlanForksEffective = types.BoolPointerValue(settings.Effective.ForksEnabled)
	}
	return result
}

func (plan applicationPlanModel) requestSettings(ctx context.Context, diags *diag.Diagnostics) applicationPlanSettings {
	settings := applicationPlanSettings{
		Enabled:      configuredPlanBool(plan.CommentPlansEnabled),
		ForksEnabled: configuredPlanBool(plan.CommentPlanForksEnabled),
	}
	if !plan.CommentPlanEnvironments.IsNull() && !plan.CommentPlanEnvironments.IsUnknown() {
		environments := make([]string, 0, len(plan.CommentPlanEnvironments.Elements()))
		diags.Append(plan.CommentPlanEnvironments.ElementsAs(ctx, &environments, false)...)
		settings.Environments = &environments
	}
	return settings
}

func configuredPlanBool(value types.Bool) *bool {
	if value.IsNull() || value.IsUnknown() {
		return nil
	}
	return value.ValueBoolPointer()
}

func changedPlanBool(plan, state types.Bool) *bool {
	if plan.ValueBool() == state.ValueBool() {
		return nil
	}
	return configuredPlanBool(plan)
}

func decodePlanSettings[T any](body []byte, diags *diag.Diagnostics) T {
	var envelope struct {
		Data T `json:"data"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		diags.AddError("Invalid Plan Settings", "The Nomatron API returned invalid plan settings.")
	}
	return envelope.Data
}

func (r *ApplicationResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_application"
}

func (r *ApplicationResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Nomatron application resource.",
		Attributes: map[string]schema.Attribute{
			"org_name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Organization name that owns the application.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Application ID.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"slug": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Stable application slug. If omitted, the server generates one.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Application display name.",
			},
			"description": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Application description.",
			},
			"cluster_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Nomad cluster ID backing the application.",
			},
			"repo_url": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Source repository URL.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"git_provider": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Git provider for the repository, such as `github`.",
				PlanModifiers: []planmodifier.String{
					lowerCaseString(),
					stringplanmodifier.RequiresReplace(),
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"ref": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Branch ref tracked when `trigger_mode` is `branch_commit`. Defaults to `main` when omitted.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"trigger_mode": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Deployment trigger mode. Use `branch_commit` to deploy from branch pushes, or `tag` to deploy from matching Git tags. Defaults to `branch_commit`.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"tag_pattern_type": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Tag matching style for tag-based triggers: `semver`, `prefix`, `suffix`, or `custom_regex`.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"tag_pattern": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Prefix, suffix, or regular expression used when `trigger_mode` is `tag`. Leave unset for `semver`.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"vcs_github_id": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional GitHub App integration ID for repository sync.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"skip_repo_access_validation": schema.BoolAttribute{
				Optional:            true,
				MarkdownDescription: "Skip GitHub repository/install access validation when creating the application. Use only for bootstrap or automation flows where the integration may be installed after Terraform creates the app.",
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.RequiresReplace(),
				},
			},
			"comment_plans_enabled": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: "Enable plans triggered by pull request comments. Defaults to false. Setting this on creation or changing it later requires organization admin permissions.",
			},
			"comment_plan_environments": schema.SetAttribute{
				Optional:            true,
				Computed:            true,
				ElementType:         types.StringType,
				Default:             setdefault.StaticValue(types.SetValueMust(types.StringType, nil)),
				MarkdownDescription: "Environment slugs allowed for comment-triggered plans. Defaults to an empty set, which clears the configured allowlist. Setting this on creation or changing it later requires organization admin permissions.",
			},
			"comment_plan_forks_enabled": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: "Allow comment-triggered plans for pull requests from forks. Defaults to false. Setting this on creation or changing it later requires organization admin permissions.",
			},
			"comment_plans_effective": schema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Whether comment-triggered plans are in effect, as reported by Nomatron.",
			},
			"comment_plan_environments_effective": schema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Whether the comment plan environment allowlist is in effect, as reported by Nomatron.",
			},
			"comment_plan_forks_effective": schema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Whether comment-triggered plans from forks are in effect, as reported by Nomatron.",
			},
			"created_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Timestamp when the application was created.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"updated_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Timestamp when the application was last updated.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"updated_by": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Actor ID that last updated the application, when available.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
		},
	}
}

func (r *ApplicationResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *ApplicationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan, config ApplicationResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if r.client == nil {
		resp.Diagnostics.AddError(
			"Client Not Configured",
			"The provider client was not configured for the application resource.",
		)
		return
	}

	clusterID, err := parseAgentID(plan.ClusterID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid Cluster ID", err.Error())
		return
	}

	body := sdk.CreateAppJSONRequestBody{
		ClusterId: clusterID,
		Name:      plan.Name.ValueString(),
		RepoUrl:   plan.RepoURL.ValueString(),
	}

	if !plan.Description.IsNull() && !plan.Description.IsUnknown() {
		description := plan.Description.ValueString()
		body.Description = &description
	}
	if !plan.GitProvider.IsNull() && !plan.GitProvider.IsUnknown() && plan.GitProvider.ValueString() != "" {
		gitProvider := sdk.GitProvider(normalizeProviderString(plan.GitProvider.ValueString()))
		body.GitProvider = &gitProvider
	}
	if !plan.Ref.IsNull() && !plan.Ref.IsUnknown() && plan.Ref.ValueString() != "" {
		ref := plan.Ref.ValueString()
		body.Ref = &ref
	}
	if diags := applyApplicationTriggerCreate(plan, &body); diags != nil {
		resp.Diagnostics.Append(diags...)
		return
	}
	if !plan.Slug.IsNull() && !plan.Slug.IsUnknown() && plan.Slug.ValueString() != "" {
		slug := plan.Slug.ValueString()
		body.Slug = &slug
	}
	if !plan.VcsGitHubID.IsNull() && !plan.VcsGitHubID.IsUnknown() && plan.VcsGitHubID.ValueString() != "" {
		vcsGitHubID, parseErr := parseAgentID(plan.VcsGitHubID.ValueString())
		if parseErr != nil {
			resp.Diagnostics.AddError("Invalid GitHub Integration ID", parseErr.Error())
			return
		}
		body.VcsGithubId = &vcsGitHubID
	}

	// Use configuration presence so server defaults do not require admin permissions.
	settings := config.requestSettings(ctx, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	payload, err := json.Marshal(struct {
		sdk.CreateAppJSONRequestBody
		applicationPlanSettings
	}{body, settings})
	if err != nil {
		resp.Diagnostics.AddError("Failed To Encode Application", err.Error())
		return
	}
	params := createApplicationParams(plan)
	rsp, err := r.client.CreateAppWithBodyWithResponse(ctx, plan.OrgName.ValueString(), params, "application/json", bytes.NewReader(payload))
	if err != nil {
		resp.Diagnostics.AddError("Failed To Create Application", err.Error())
		return
	}

	if rsp.JSON400 != nil {
		resp.Diagnostics.AddError("Failed To Create Application", formatAPIError(rsp.JSON400))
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
		resp.Diagnostics.AddError("Organization Or Cluster Not Found", formatAPIError(rsp.JSON404))
		return
	}
	if rsp.JSON409 != nil {
		resp.Diagnostics.AddError("Application Already Exists", formatAPIError(rsp.JSON409))
		return
	}
	if rsp.JSON500 != nil {
		resp.Diagnostics.AddError("Failed To Create Application", formatAPIError(rsp.JSON500))
		return
	}
	if rsp.JSON201 == nil {
		resp.Diagnostics.AddError(
			"Unexpected API Response",
			fmt.Sprintf("Expected 201 response when creating application, got %s.", rsp.Status()),
		)
		return
	}

	settingsResponse := decodePlanSettings[applicationPlanResponse](rsp.Body, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	state := stateFromApplication(plan, applicationResponse{App: rsp.JSON201.Data, applicationPlanResponse: settingsResponse})
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ApplicationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ApplicationResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if r.client == nil {
		resp.Diagnostics.AddError(
			"Client Not Configured",
			"The provider client was not configured for the application resource.",
		)
		return
	}

	app, err := readApplication(ctx, r.client, state.OrgName.ValueString(), state.Slug.ValueString())
	if err != nil {
		if isAPINotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed To Read Application", err.Error())
		return
	}

	newState := stateFromApplication(state, app)
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
}

func (r *ApplicationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan ApplicationResourceModel
	var state ApplicationResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if r.client == nil {
		resp.Diagnostics.AddError(
			"Client Not Configured",
			"The provider client was not configured for the application resource.",
		)
		return
	}

	body := sdk.UpdateAppJSONRequestBody{}

	if stringValueChanged(plan.Name, state.Name) {
		name := plan.Name.ValueString()
		body.Name = &name
	}
	if stringValueChanged(plan.Description, state.Description) && !plan.Description.IsNull() && !plan.Description.IsUnknown() {
		description := plan.Description.ValueString()
		body.Description = &description
	}
	if stringValueChanged(plan.Ref, state.Ref) && !plan.Ref.IsNull() && !plan.Ref.IsUnknown() {
		ref := plan.Ref.ValueString()
		body.Ref = &ref
	}
	if diags := applyApplicationTriggerUpdate(plan, state, &body); diags != nil {
		resp.Diagnostics.Append(diags...)
		return
	}
	if stringValueChanged(plan.ClusterID, state.ClusterID) && !plan.ClusterID.IsNull() && !plan.ClusterID.IsUnknown() {
		clusterID, err := parseAgentID(plan.ClusterID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Invalid Cluster ID", err.Error())
			return
		}
		body.ClusterId = &clusterID
	}

	settings := applicationPlanSettings{
		Enabled:      changedPlanBool(plan.CommentPlansEnabled, state.CommentPlansEnabled),
		ForksEnabled: changedPlanBool(plan.CommentPlanForksEnabled, state.CommentPlanForksEnabled),
	}
	environments := plan.CommentPlanEnvironments
	priorEnvironments := state.CommentPlanEnvironments
	if priorEnvironments.IsNull() {
		priorEnvironments = types.SetValueMust(types.StringType, nil)
	}
	if !environments.IsNull() && !environments.IsUnknown() && !environments.Equal(priorEnvironments) {
		slugs := make([]string, 0, len(environments.Elements()))
		resp.Diagnostics.Append(environments.ElementsAs(ctx, &slugs, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		settings.Environments = &slugs
	}
	payload, err := json.Marshal(struct {
		sdk.UpdateAppJSONRequestBody
		applicationPlanSettings
	}{body, settings})
	if err != nil {
		resp.Diagnostics.AddError("Failed To Encode Application", err.Error())
		return
	}
	rsp, err := r.client.UpdateAppWithBodyWithResponse(ctx, state.OrgName.ValueString(), state.Slug.ValueString(), "application/json", bytes.NewReader(payload))
	if err != nil {
		resp.Diagnostics.AddError("Failed To Update Application", err.Error())
		return
	}

	if rsp.JSON400 != nil {
		resp.Diagnostics.AddError("Failed To Update Application", formatAPIError(rsp.JSON400))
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
		target := fmt.Sprintf("application %q in organization %q", state.Slug.ValueString(), state.OrgName.ValueString())
		err := checkAPIResponse(target, rsp.HTTPResponse, rsp.Body)
		if isAPINotFound(err) {
			resp.State.RemoveResource(ctx)
		} else {
			resp.Diagnostics.AddError("Failed To Update Application", err.Error())
		}
		return
	}
	if rsp.JSON500 != nil {
		resp.Diagnostics.AddError("Failed To Update Application", formatAPIError(rsp.JSON500))
		return
	}
	if rsp.JSON200 == nil {
		resp.Diagnostics.AddError(
			"Unexpected API Response",
			fmt.Sprintf("Expected 200 response when updating application %q in org %q, got %s.", state.Slug.ValueString(), state.OrgName.ValueString(), rsp.Status()),
		)
		return
	}

	settingsResponse := decodePlanSettings[applicationPlanResponse](rsp.Body, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	newState := stateFromApplication(plan, applicationResponse{App: rsp.JSON200.Data, applicationPlanResponse: settingsResponse})
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
}

func (r *ApplicationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ApplicationResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if r.client == nil {
		resp.Diagnostics.AddError(
			"Client Not Configured",
			"The provider client was not configured for the application resource.",
		)
		return
	}

	rsp, err := r.client.DeleteApp(ctx, state.OrgName.ValueString(), state.Slug.ValueString(), nil)
	if err := deleteAPIResource(fmt.Sprintf("application %q in organization %q", state.Slug.ValueString(), state.OrgName.ValueString()), rsp, err, http.StatusOK, http.StatusNoContent); err != nil {
		resp.Diagnostics.AddError("Failed To Delete Application", err.Error())
	}
}

func (r *ApplicationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	orgName, slug, err := parseApplicationImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid Import ID", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("org_name"), orgName)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("slug"), slug)...)
}

func parseApplicationImportID(raw string) (orgName, slug string, err error) {
	parts := strings.SplitN(raw, "/", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("expected import identifier in the format `org_name/app_slug`")
	}
	return parts[0], parts[1], nil
}

func readApplication(ctx context.Context, client *sdk.ClientWithResponses, orgName, slug string) (applicationResponse, error) {
	rsp, err := client.GetApp(ctx, orgName, slug)
	return readAPIData[applicationResponse](fmt.Sprintf("application %q in organization %q", slug, orgName), rsp, err)
}

func stateFromApplication(base ApplicationResourceModel, app applicationResponse) ApplicationResourceModel {
	description := base.Description
	if description.IsUnknown() {
		description = types.StringNull()
	}
	if app.Description != nil {
		description = types.StringValue(*app.Description)
	}

	ref := base.Ref
	if ref.IsUnknown() {
		ref = types.StringNull()
	}
	if app.Ref != nil {
		ref = types.StringValue(*app.Ref)
	}
	triggerMode := base.TriggerMode
	if triggerMode.IsUnknown() {
		triggerMode = types.StringNull()
	}
	if app.TriggerMode != nil {
		triggerMode = types.StringValue(string(*app.TriggerMode))
	}
	tagPatternType := base.TagPatternType
	if tagPatternType.IsUnknown() {
		tagPatternType = types.StringNull()
	}
	if app.TagPatternType != nil {
		tagPatternType = types.StringValue(string(*app.TagPatternType))
	}
	tagPattern := base.TagPattern
	if tagPattern.IsUnknown() {
		tagPattern = types.StringNull()
	}
	if app.TagPattern != nil {
		tagPattern = types.StringValue(*app.TagPattern)
	}

	vcsGitHubID := base.VcsGitHubID
	if vcsGitHubID.IsUnknown() {
		vcsGitHubID = types.StringNull()
	}
	if app.VcsGithubId != nil {
		vcsGitHubID = types.StringValue(app.VcsGithubId.String())
	}

	createdAt := types.StringNull()
	if !app.CreatedAt.IsZero() {
		createdAt = types.StringValue(app.CreatedAt.Format(time.RFC3339))
	}

	updatedAt := types.StringNull()
	if !app.UpdatedAt.IsZero() {
		updatedAt = types.StringValue(app.UpdatedAt.Format(time.RFC3339))
	}

	updatedBy := types.StringNull()
	if app.UpdatedBy != nil {
		updatedBy = types.StringValue(app.UpdatedBy.String())
	}

	clusterID := base.ClusterID
	if clusterID.IsUnknown() {
		clusterID = types.StringNull()
	}
	if app.ClusterId != uuid.Nil {
		clusterID = types.StringValue(app.ClusterId.String())
	}

	repoURL := base.RepoURL
	if repoURL.IsUnknown() {
		repoURL = types.StringNull()
	}
	if app.RepoUrl != "" {
		repoURL = types.StringValue(app.RepoUrl)
	}

	gitProvider := base.GitProvider
	if gitProvider.IsUnknown() {
		gitProvider = types.StringNull()
	} else if !gitProvider.IsNull() {
		gitProvider = types.StringValue(normalizeProviderString(gitProvider.ValueString()))
	}
	if app.GitProvider != "" {
		gitProvider = types.StringValue(normalizeProviderString(string(app.GitProvider)))
	}

	return ApplicationResourceModel{
		applicationPlanModel:     app.terraformModel(),
		OrgName:                  base.OrgName,
		ID:                       types.StringValue(app.Id.String()),
		Slug:                     types.StringValue(app.Slug),
		Name:                     types.StringValue(app.Name),
		Description:              description,
		ClusterID:                clusterID,
		RepoURL:                  repoURL,
		GitProvider:              gitProvider,
		Ref:                      ref,
		TriggerMode:              triggerMode,
		TagPatternType:           tagPatternType,
		TagPattern:               tagPattern,
		VcsGitHubID:              vcsGitHubID,
		SkipRepoAccessValidation: base.SkipRepoAccessValidation,
		CreatedAt:                createdAt,
		UpdatedAt:                updatedAt,
		UpdatedBy:                updatedBy,
	}
}

func createApplicationParams(plan ApplicationResourceModel) *sdk.CreateAppParams {
	if plan.SkipRepoAccessValidation.IsNull() || plan.SkipRepoAccessValidation.IsUnknown() || !plan.SkipRepoAccessValidation.ValueBool() {
		return nil
	}
	validate := false
	return &sdk.CreateAppParams{Validate: &validate}
}

func applyApplicationTriggerCreate(plan ApplicationResourceModel, body *sdk.CreateAppJSONRequestBody) diag.Diagnostics {
	var diags diag.Diagnostics
	mode := strings.TrimSpace(plan.TriggerMode.ValueString())
	if !plan.TriggerMode.IsNull() && !plan.TriggerMode.IsUnknown() && mode != "" {
		triggerMode := sdk.DeploymentTriggerMode(mode)
		body.TriggerMode = &triggerMode
	}
	if !plan.TagPatternType.IsNull() && !plan.TagPatternType.IsUnknown() && strings.TrimSpace(plan.TagPatternType.ValueString()) != "" {
		patternType := sdk.TagPatternType(strings.TrimSpace(plan.TagPatternType.ValueString()))
		body.TagPatternType = &patternType
	}
	if !plan.TagPattern.IsNull() && !plan.TagPattern.IsUnknown() && strings.TrimSpace(plan.TagPattern.ValueString()) != "" {
		pattern := strings.TrimSpace(plan.TagPattern.ValueString())
		body.TagPattern = &pattern
	}
	if mode == string(sdk.Tag) && !plan.Ref.IsNull() && strings.TrimSpace(plan.Ref.ValueString()) != "" && strings.TrimSpace(plan.Ref.ValueString()) != "main" {
		diags.AddError("Invalid Application Trigger Configuration", "`ref` is only used for branch_commit triggers. Remove `ref` or set `trigger_mode` to `branch_commit`.")
	}
	return diags
}

func applyApplicationTriggerUpdate(plan, state ApplicationResourceModel, body *sdk.UpdateAppJSONRequestBody) diag.Diagnostics {
	var diags diag.Diagnostics
	if stringValueChanged(plan.TriggerMode, state.TriggerMode) && !plan.TriggerMode.IsNull() && !plan.TriggerMode.IsUnknown() {
		triggerMode := sdk.DeploymentTriggerMode(strings.TrimSpace(plan.TriggerMode.ValueString()))
		body.TriggerMode = &triggerMode
	}
	if stringValueChanged(plan.TagPatternType, state.TagPatternType) && !plan.TagPatternType.IsNull() && !plan.TagPatternType.IsUnknown() {
		patternType := sdk.TagPatternType(strings.TrimSpace(plan.TagPatternType.ValueString()))
		body.TagPatternType = &patternType
	}
	if stringValueChanged(plan.TagPattern, state.TagPattern) && !plan.TagPattern.IsNull() && !plan.TagPattern.IsUnknown() {
		pattern := strings.TrimSpace(plan.TagPattern.ValueString())
		body.TagPattern = &pattern
	}
	mode := strings.TrimSpace(plan.TriggerMode.ValueString())
	if mode == string(sdk.Tag) && !plan.Ref.IsNull() && strings.TrimSpace(plan.Ref.ValueString()) != "" && strings.TrimSpace(plan.Ref.ValueString()) != "main" {
		diags.AddError("Invalid Application Trigger Configuration", "`ref` is only used for branch_commit triggers. Remove `ref` or set `trigger_mode` to `branch_commit`.")
	}
	return diags
}

func parseApplicationID(raw string) (openapi_types.UUID, error) {
	return parseAgentID(raw)
}
