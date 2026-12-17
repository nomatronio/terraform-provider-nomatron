package provider

import (
	"context"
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
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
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

func applicationPlanFromApp(app sdk.App) applicationPlanModel {
	var environments []attr.Value
	if app.CommentPlanEnvironments != nil {
		environments = make([]attr.Value, 0, len(*app.CommentPlanEnvironments))
		for _, slug := range *app.CommentPlanEnvironments {
			environments = append(environments, types.StringValue(slug))
		}
	}
	result := applicationPlanModel{
		CommentPlansEnabled:     types.BoolValue(app.CommentPlansEnabled != nil && *app.CommentPlansEnabled),
		CommentPlanEnvironments: types.SetValueMust(types.StringType, environments),
		CommentPlanForksEnabled: types.BoolValue(app.CommentPlanForksEnabled != nil && *app.CommentPlanForksEnabled),
	}
	if app.CommentPlanEffective != nil {
		result.CommentPlansEffective = types.BoolValue(app.CommentPlanEffective.Enabled)
		result.CommentPlanEnvironmentsEffective = types.BoolValue(app.CommentPlanEffective.Environments)
		result.CommentPlanForksEffective = types.BoolValue(app.CommentPlanEffective.ForksEnabled)
	}
	return result
}

func applyApplicationPlanCreate(ctx context.Context, config applicationPlanModel, body *sdk.CreateAppJSONRequestBody, diags *diag.Diagnostics) {
	body.CommentPlansEnabled = optInPlanBool(config.CommentPlansEnabled)
	body.CommentPlanForksEnabled = optInPlanBool(config.CommentPlanForksEnabled)
	if slugs, ok := optInPlanEnvironments(ctx, config.CommentPlanEnvironments, diags); ok {
		body.CommentPlanEnvironments = &slugs
	}
}

func applyApplicationPlanUpdate(ctx context.Context, plan, state applicationPlanModel, body *sdk.UpdateAppJSONRequestBody, diags *diag.Diagnostics) {
	body.CommentPlansEnabled = changedPlanBool(plan.CommentPlansEnabled, state.CommentPlansEnabled)
	body.CommentPlanForksEnabled = changedPlanBool(plan.CommentPlanForksEnabled, state.CommentPlanForksEnabled)
	environments := plan.CommentPlanEnvironments
	priorEnvironments := state.CommentPlanEnvironments
	if priorEnvironments.IsNull() {
		priorEnvironments = types.SetValueMust(types.StringType, nil)
	}
	if environments.IsNull() || environments.IsUnknown() || environments.Equal(priorEnvironments) {
		return
	}
	slugs := make([]string, 0, len(environments.Elements()))
	diags.Append(environments.ElementsAs(ctx, &slugs, false)...)
	if diags.HasError() {
		return
	}
	body.CommentPlanEnvironments = &slugs
}

// optInPlanBool reports a setting only when configuration turns it on.
// Omitted and false values stay unset so create does not require organization admin.
func optInPlanBool(value types.Bool) *bool {
	if value.IsNull() || value.IsUnknown() || !value.ValueBool() {
		return nil
	}
	return value.ValueBoolPointer()
}

func optInPlanEnvironments(ctx context.Context, value types.Set, diags *diag.Diagnostics) ([]string, bool) {
	if value.IsNull() || value.IsUnknown() || len(value.Elements()) == 0 {
		return nil, false
	}
	slugs := make([]string, 0, len(value.Elements()))
	diags.Append(value.ElementsAs(ctx, &slugs, false)...)
	if diags.HasError() || len(slugs) == 0 {
		return nil, false
	}
	return slugs, true
}

// preserveOmittedBool keeps a value read from Nomatron when configuration omits the attribute.
// A new resource, or state from an older provider, plans fallback and create does not send it.
func preserveOmittedBool(fallback bool) planmodifier.Bool {
	return preserveOmittedBoolModifier{fallback: fallback}
}

type preserveOmittedBoolModifier struct {
	fallback bool
}

func (m preserveOmittedBoolModifier) Description(context.Context) string {
	return "Preserves a stored value when the configuration omits the attribute."
}

func (m preserveOmittedBoolModifier) MarkdownDescription(context.Context) string {
	return "Preserves a stored value when the configuration omits the attribute."
}

func (m preserveOmittedBoolModifier) PlanModifyBool(_ context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse) {
	if req.ConfigValue.IsUnknown() || !req.ConfigValue.IsNull() {
		return
	}
	if !req.StateValue.IsNull() && !req.StateValue.IsUnknown() {
		resp.PlanValue = req.StateValue
		return
	}
	resp.PlanValue = types.BoolValue(m.fallback)
}

// preserveOmittedStringSet keeps an allowlist read from Nomatron when configuration omits it.
// A new resource, or state from an older provider, plans an empty set and create does not send it.
func preserveOmittedStringSet() planmodifier.Set {
	return preserveOmittedStringSetModifier{}
}

type preserveOmittedStringSetModifier struct{}

func (m preserveOmittedStringSetModifier) Description(context.Context) string {
	return "Preserves a stored set when the configuration omits the attribute."
}

func (m preserveOmittedStringSetModifier) MarkdownDescription(context.Context) string {
	return "Preserves a stored set when the configuration omits the attribute."
}

func (m preserveOmittedStringSetModifier) PlanModifySet(_ context.Context, req planmodifier.SetRequest, resp *planmodifier.SetResponse) {
	if req.ConfigValue.IsUnknown() || !req.ConfigValue.IsNull() {
		return
	}
	if !req.StateValue.IsNull() && !req.StateValue.IsUnknown() {
		resp.PlanValue = req.StateValue
		return
	}
	resp.PlanValue = types.SetValueMust(types.StringType, nil)
}

func changedPlanBool(plan, state types.Bool) *bool {
	if plan.IsNull() || plan.IsUnknown() {
		return nil
	}
	// State from an older provider leaves the attribute null. False is already the server default.
	if state.IsNull() || state.IsUnknown() {
		return optInPlanBool(plan)
	}
	if plan.ValueBool() == state.ValueBool() {
		return nil
	}
	return plan.ValueBoolPointer()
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
				MarkdownDescription: "Enable plans triggered by pull request comments. When omitted, Terraform keeps the value reported by Nomatron. A new resource plans false and does not send the setting. Setting an explicit value requires organization admin permissions.",
				PlanModifiers: []planmodifier.Bool{
					preserveOmittedBool(false),
				},
			},
			"comment_plan_environments": schema.SetAttribute{
				Optional:            true,
				Computed:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Environment slugs allowed for comment-triggered plans. When omitted, Terraform keeps the allowlist reported by Nomatron. A new resource plans an empty set and does not send it. An explicit empty set clears the allowlist and requires organization admin permissions.",
				PlanModifiers: []planmodifier.Set{
					preserveOmittedStringSet(),
				},
			},
			"comment_plan_forks_enabled": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Allow comment-triggered plans for pull requests from forks. When omitted, Terraform keeps the value reported by Nomatron. A new resource plans false and does not send the setting. Setting an explicit value requires organization admin permissions.",
				PlanModifiers: []planmodifier.Bool{
					preserveOmittedBool(false),
				},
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
	applyApplicationPlanCreate(ctx, config.applicationPlanModel, &body, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	params := createApplicationParams(plan)
	rsp, err := r.client.CreateAppWithResponse(ctx, plan.OrgName.ValueString(), params, body)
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

	state := stateFromApplication(plan, rsp.JSON201.Data)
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

	applyApplicationPlanUpdate(ctx, plan.applicationPlanModel, state.applicationPlanModel, &body, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	rsp, err := r.client.UpdateAppWithResponse(ctx, state.OrgName.ValueString(), state.Slug.ValueString(), body)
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

	newState := stateFromApplication(plan, rsp.JSON200.Data)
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

func readApplication(ctx context.Context, client *sdk.ClientWithResponses, orgName, slug string) (sdk.App, error) {
	rsp, err := client.GetApp(ctx, orgName, slug)
	return readAPIData[sdk.App](fmt.Sprintf("application %q in organization %q", slug, orgName), rsp, err)
}

func stateFromApplication(base ApplicationResourceModel, app sdk.App) ApplicationResourceModel {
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
		applicationPlanModel:     applicationPlanFromApp(app),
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
