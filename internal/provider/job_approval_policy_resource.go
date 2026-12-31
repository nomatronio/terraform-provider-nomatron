package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/nomatronio/nomatron/pkg/api/sdk"
)

var _ resource.Resource = &JobApprovalPolicyResource{}
var _ resource.ResourceWithImportState = &JobApprovalPolicyResource{}

type JobApprovalPolicyResource struct {
	client *sdk.ClientWithResponses
}

func NewJobApprovalPolicyResource() resource.Resource {
	return &JobApprovalPolicyResource{}
}

type JobApprovalPolicyResourceModel struct {
	ID               types.String                            `tfsdk:"id"`
	OrgName          types.String                            `tfsdk:"org_name"`
	AppSlug          types.String                            `tfsdk:"app_slug"`
	Version          types.Int64                             `tfsdk:"version"`
	DefaultRule      JobApprovalPolicyRuleModel              `tfsdk:"default_rule"`
	EnvironmentRules []JobApprovalPolicyEnvironmentRuleModel `tfsdk:"environment_rules"`
}

type JobApprovalPolicyRuleModel struct {
	RequireComment    types.Bool   `tfsdk:"require_comment"`
	CommentPattern    types.String `tfsdk:"comment_pattern"`
	CommentHint       types.String `tfsdk:"comment_hint"`
	RequiredApprovals types.Int64  `tfsdk:"required_approvals"`
	Users             types.List   `tfsdk:"users"`
	Groups            types.List   `tfsdk:"groups"`
}

type JobApprovalPolicyEnvironmentRuleModel struct {
	RequireComment    types.Bool   `tfsdk:"require_comment"`
	CommentPattern    types.String `tfsdk:"comment_pattern"`
	CommentHint       types.String `tfsdk:"comment_hint"`
	EnvironmentID     types.String `tfsdk:"environment_id"`
	RequiredApprovals types.Int64  `tfsdk:"required_approvals"`
	Users             types.List   `tfsdk:"users"`
	Groups            types.List   `tfsdk:"groups"`
}

type approvalPolicyDTO struct {
	Version          int                            `json:"version,omitempty"`
	DefaultRule      approvalPolicyRuleDTO          `json:"default_rule"`
	EnvironmentRules []approvalPolicyEnvironmentDTO `json:"environment_rules"`
}

type approvalPolicyRuleDTO struct {
	RequireComment    bool                       `json:"require_comment"`
	CommentPattern    *string                    `json:"comment_pattern"`
	CommentHint       *string                    `json:"comment_hint"`
	RequiredApprovals int                        `json:"required_approvals"`
	Approvers         approvalPolicyApproversDTO `json:"approvers"`
}

type approvalPolicyEnvironmentDTO struct {
	RequireComment    bool                       `json:"require_comment"`
	CommentPattern    *string                    `json:"comment_pattern"`
	CommentHint       *string                    `json:"comment_hint"`
	Environment       string                     `json:"environment"`
	RequiredApprovals int                        `json:"required_approvals"`
	Approvers         approvalPolicyApproversDTO `json:"approvers"`
}

type approvalPolicyApproversDTO struct {
	Users  []string `json:"users,omitzero"`
	Groups []string `json:"groups,omitzero"`
}

func (r *JobApprovalPolicyResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_approval_policy"
}

func (r *JobApprovalPolicyResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manage an application approval policy. Updates preserve omitted comment settings on existing rules. To disable a comment requirement, set require_comment to false and remove the pattern and hint.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Stable composite identifier for the approval policy.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"org_name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Organization name that owns the application.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"app_slug": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Application slug that owns the approval policy.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"version": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Approval policy version.",
			},
			"default_rule": jobApprovalPolicyRuleResourceSchema(true),
			"environment_rules": schema.ListNestedAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Environment-specific approval policy overrides.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: jobApprovalPolicyEnvironmentRuleResourceAttributes(),
				},
			},
		},
	}
}

func (r *JobApprovalPolicyResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *JobApprovalPolicyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan JobApprovalPolicyResourceModel

	resp.Diagnostics.Append(readApprovalPlan(ctx, req.Plan, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if r.client == nil {
		resp.Diagnostics.AddError("Client Not Configured", "The provider client was not configured for the approval policy resource.")
		return
	}

	body, envIDsByName, diags := buildUpsertApprovalPolicyBody(ctx, r.client, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	policy, err := upsertApprovalPolicy(ctx, r.client, plan.OrgName.ValueString(), plan.AppSlug.ValueString(), body)
	if err != nil {
		resp.Diagnostics.AddError("Failed To Upsert Approval Policy", err.Error())
		return
	}

	state, diags := stateFromApprovalPolicy(ctx, plan, policy, envIDsByName)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *JobApprovalPolicyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state JobApprovalPolicyResourceModel

	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("org_name"), &state.OrgName)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("app_slug"), &state.AppSlug)...)
	var rule types.Object
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("default_rule"), &rule)...)
	if !rule.IsNull() {
		resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	}
	if resp.Diagnostics.HasError() {
		return
	}

	if r.client == nil {
		resp.Diagnostics.AddError("Client Not Configured", "The provider client was not configured for the approval policy resource.")
		return
	}

	policy, err := readApprovalPolicy(ctx, r.client, state.OrgName.ValueString(), state.AppSlug.ValueString())
	if err != nil {
		if isAPINotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed To Read Approval Policy", err.Error())
		return
	}

	envIDsByName := map[string]string{}
	if len(policy.EnvironmentRules) > 0 {
		envIDsByName, err = approvalPolicyEnvironmentIDsByName(ctx, r.client, state)
		if err != nil {
			resp.Diagnostics.AddError("Failed To Read Approval Policy Environments", err.Error())
			return
		}
	}

	newState, diags := stateFromApprovalPolicy(ctx, state, policy, envIDsByName)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
}

func (r *JobApprovalPolicyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan JobApprovalPolicyResourceModel

	resp.Diagnostics.Append(readApprovalPlan(ctx, req.Plan, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if r.client == nil {
		resp.Diagnostics.AddError("Client Not Configured", "The provider client was not configured for the approval policy resource.")
		return
	}

	var prior, config JobApprovalPolicyResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	preserveApprovalSettings(&plan, config, prior)

	body, envIDsByName, diags := buildUpsertApprovalPolicyBody(ctx, r.client, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	policy, err := upsertApprovalPolicy(ctx, r.client, plan.OrgName.ValueString(), plan.AppSlug.ValueString(), body)
	if err != nil {
		resp.Diagnostics.AddError("Failed To Update Approval Policy", err.Error())
		return
	}

	state, diags := stateFromApprovalPolicy(ctx, plan, policy, envIDsByName)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *JobApprovalPolicyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state JobApprovalPolicyResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if r.client == nil {
		resp.Diagnostics.AddError("Client Not Configured", "The provider client was not configured for the approval policy resource.")
		return
	}

	body := approvalPolicyDTO{
		DefaultRule: approvalPolicyRuleDTO{
			RequiredApprovals: 0,
			Approvers: approvalPolicyApproversDTO{
				Users:  []string{},
				Groups: []string{},
			},
		},
		EnvironmentRules: []approvalPolicyEnvironmentDTO{},
	}

	if _, err := upsertApprovalPolicy(ctx, r.client, state.OrgName.ValueString(), state.AppSlug.ValueString(), body); err != nil {
		if isAPINotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Failed To Clear Approval Policy", err.Error())
		return
	}
}

func (r *JobApprovalPolicyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	orgName, appSlug, err := parseApprovalPolicyImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid Import ID", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("org_name"), orgName)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("app_slug"), appSlug)...)
}

func parseApprovalPolicyImportID(raw string) (orgName, appSlug string, err error) {
	parts := strings.Split(raw, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("expected import identifier in the format `org_name/app_slug`")
	}
	return parts[0], parts[1], nil
}

func readApprovalPolicy(ctx context.Context, client *sdk.ClientWithResponses, orgName, appSlug string) (approvalPolicyDTO, error) {
	rsp, err := client.GetApprovalPolicy(ctx, orgName, appSlug)
	return readAPIData[approvalPolicyDTO](fmt.Sprintf("approval policy for application %q in organization %q", appSlug, orgName), rsp, err)
}

func upsertApprovalPolicy(ctx context.Context, client *sdk.ClientWithResponses, orgName, appSlug string, body approvalPolicyDTO) (approvalPolicyDTO, error) {
	bodyBytes, err := json.Marshal(body)
	if err != nil {
		return approvalPolicyDTO{}, err
	}
	rsp, err := client.UpsertApprovalPolicyWithBody(ctx, orgName, appSlug, "application/json", bytes.NewReader(bodyBytes))
	// A successful replacement can return 204 when the server could not
	// reload the policy. Fetch it before recording a new version in state.
	if err == nil && rsp.StatusCode == http.StatusNoContent {
		if _, err := readAPIResponse("approval policy", rsp, nil, http.StatusNoContent); err != nil {
			return approvalPolicyDTO{}, err
		}
		return readApprovalPolicy(ctx, client, orgName, appSlug)
	}
	return readAPIData[approvalPolicyDTO](fmt.Sprintf("approval policy for application %q in organization %q", appSlug, orgName), rsp, err)
}

func buildUpsertApprovalPolicyBody(ctx context.Context, client *sdk.ClientWithResponses, plan JobApprovalPolicyResourceModel) (approvalPolicyDTO, map[string]string, diag.Diagnostics) {
	var diags diag.Diagnostics

	envNamesByID := map[string]string{}
	envIDsByName := map[string]string{}
	if len(plan.EnvironmentRules) > 0 {
		var err error
		envNamesByID, envIDsByName, err = approvalPolicyEnvironmentNameMaps(ctx, client, plan)
		if err != nil {
			diags.AddError("Failed To Resolve Approval Policy Environments", err.Error())
			return approvalPolicyDTO{}, nil, diags
		}
	}

	return buildUpsertApprovalPolicyBodyWithEnvironmentNames(ctx, plan, envNamesByID, envIDsByName)
}

func buildUpsertApprovalPolicyBodyWithEnvironmentNames(ctx context.Context, plan JobApprovalPolicyResourceModel, envNamesByID, envIDsByName map[string]string) (approvalPolicyDTO, map[string]string, diag.Diagnostics) {
	var diags diag.Diagnostics

	defaultRule, ruleDiags := buildUpsertApprovalRule(ctx, plan.DefaultRule)
	diags.Append(ruleDiags...)
	if diags.HasError() {
		return approvalPolicyDTO{}, nil, diags
	}

	envRules := make([]approvalPolicyEnvironmentDTO, 0, len(plan.EnvironmentRules))
	for _, rule := range plan.EnvironmentRules {
		envID, err := parseApplicationID(rule.EnvironmentID.ValueString())
		if err != nil {
			diags.AddError("Invalid Environment ID", err.Error())
			return approvalPolicyDTO{}, nil, diags
		}
		envName, ok := envNamesByID[envID.String()]
		if !ok {
			diags.AddError("Invalid Environment ID", fmt.Sprintf("environment %q was not found in app %q", envID.String(), plan.AppSlug.ValueString()))
			return approvalPolicyDTO{}, nil, diags
		}
		upsertRule, ruleDiags := buildUpsertApprovalRule(ctx, rule.asRule())
		diags.Append(ruleDiags...)
		if diags.HasError() {
			return approvalPolicyDTO{}, nil, diags
		}
		envRules = append(envRules, approvalPolicyEnvironmentDTO{
			Environment:       envName,
			RequireComment:    upsertRule.RequireComment,
			CommentPattern:    upsertRule.CommentPattern,
			CommentHint:       upsertRule.CommentHint,
			RequiredApprovals: upsertRule.RequiredApprovals,
			Approvers:         upsertRule.Approvers,
		})
	}

	return approvalPolicyDTO{
		DefaultRule:      defaultRule,
		EnvironmentRules: envRules,
	}, envIDsByName, diags
}

func buildUpsertApprovalRule(ctx context.Context, rule JobApprovalPolicyRuleModel) (approvalPolicyRuleDTO, diag.Diagnostics) {
	var diags diag.Diagnostics

	users, userDiags := terraformListToStringSlice(ctx, rule.Users)
	diags.Append(userDiags...)
	groups, groupDiags := terraformListToStringSlice(ctx, rule.Groups)
	diags.Append(groupDiags...)
	if diags.HasError() {
		return approvalPolicyRuleDTO{}, diags
	}

	return approvalPolicyRuleDTO{
		RequireComment:    rule.RequireComment.ValueBool(),
		CommentPattern:    stringPointerFromConfig(rule.CommentPattern),
		CommentHint:       stringPointerFromConfig(rule.CommentHint),
		RequiredApprovals: int(rule.RequiredApprovals.ValueInt64()),
		Approvers: approvalPolicyApproversDTO{
			Users:  users,
			Groups: groups,
		},
	}, diags
}

func stateFromApprovalPolicy(ctx context.Context, base JobApprovalPolicyResourceModel, policy approvalPolicyDTO, envIDsByName map[string]string) (JobApprovalPolicyResourceModel, diag.Diagnostics) {
	defaultRule, diags := stateFromApprovalRule(ctx, base.DefaultRule, policy.DefaultRule)
	if diags.HasError() {
		return JobApprovalPolicyResourceModel{}, diags
	}

	envRules := make([]JobApprovalPolicyEnvironmentRuleModel, 0, len(policy.EnvironmentRules))
	for _, rule := range policy.EnvironmentRules {
		envID := envIDsByName[strings.ToLower(strings.TrimSpace(rule.Environment))]
		if envID == "" {
			envID = approvalPolicyEnvironmentIDFromBase(base, rule.Environment)
		}
		baseRule := approvalPolicyEnvironmentRuleFromBase(base, envID)
		ruleState, ruleDiags := stateFromApprovalRule(ctx, baseRule, approvalPolicyRuleDTO{
			RequireComment:    rule.RequireComment,
			CommentPattern:    rule.CommentPattern,
			CommentHint:       rule.CommentHint,
			RequiredApprovals: rule.RequiredApprovals,
			Approvers:         rule.Approvers,
		})
		diags.Append(ruleDiags...)
		if diags.HasError() {
			return JobApprovalPolicyResourceModel{}, diags
		}
		envRules = append(envRules, JobApprovalPolicyEnvironmentRuleModel{
			EnvironmentID:     types.StringValue(envID),
			RequireComment:    ruleState.RequireComment,
			CommentPattern:    ruleState.CommentPattern,
			CommentHint:       ruleState.CommentHint,
			RequiredApprovals: ruleState.RequiredApprovals,
			Users:             ruleState.Users,
			Groups:            ruleState.Groups,
		})
	}

	return JobApprovalPolicyResourceModel{
		ID:               types.StringValue(approvalPolicyID(base.OrgName.ValueString(), base.AppSlug.ValueString())),
		OrgName:          base.OrgName,
		AppSlug:          base.AppSlug,
		Version:          types.Int64Value(int64(policy.Version)),
		DefaultRule:      defaultRule,
		EnvironmentRules: envRules,
	}, diags
}

func stateFromApprovalRule(ctx context.Context, base JobApprovalPolicyRuleModel, rule approvalPolicyRuleDTO) (JobApprovalPolicyRuleModel, diag.Diagnostics) {
	users, diags := types.ListValueFrom(ctx, types.StringType, rule.Approvers.Users)
	if diags.HasError() {
		return JobApprovalPolicyRuleModel{}, diags
	}
	if !base.Users.IsNull() && !base.Users.IsUnknown() {
		users = base.Users
	}

	groupValues, groupDiags := types.ListValueFrom(ctx, types.StringType, rule.Approvers.Groups)
	diags.Append(groupDiags...)
	if diags.HasError() {
		return JobApprovalPolicyRuleModel{}, diags
	}
	if !base.Groups.IsNull() && !base.Groups.IsUnknown() {
		groupValues = base.Groups
	}

	return JobApprovalPolicyRuleModel{
		RequireComment:    types.BoolValue(rule.RequireComment),
		CommentPattern:    types.StringPointerValue(rule.CommentPattern),
		CommentHint:       types.StringPointerValue(rule.CommentHint),
		RequiredApprovals: types.Int64Value(int64(rule.RequiredApprovals)),
		Users:             users,
		Groups:            groupValues,
	}, diags
}

func approvalPolicyEnvironmentIDsByName(ctx context.Context, client *sdk.ClientWithResponses, plan JobApprovalPolicyResourceModel) (map[string]string, error) {
	_, idsByName, err := approvalPolicyEnvironmentNameMaps(ctx, client, plan)
	return idsByName, err
}

func approvalPolicyEnvironmentNameMaps(ctx context.Context, client *sdk.ClientWithResponses, plan JobApprovalPolicyResourceModel) (map[string]string, map[string]string, error) {
	namesByID := map[string]string{}
	idsByName := map[string]string{}

	rsp, err := client.ListEnvironmentsWithResponse(ctx, plan.OrgName.ValueString(), plan.AppSlug.ValueString())
	if err != nil {
		return nil, nil, err
	}
	if rsp.JSON404 != nil {
		return nil, nil, fmt.Errorf("app %q in org %q not found", plan.AppSlug.ValueString(), plan.OrgName.ValueString())
	}
	if rsp.JSON200 == nil {
		return nil, nil, fmt.Errorf("expected 200 response when listing environments for approval policy, got %s", rsp.Status())
	}

	for _, env := range rsp.JSON200.Data.Items {
		namesByID[env.Id.String()] = env.Name
		idsByName[strings.ToLower(strings.TrimSpace(env.Name))] = env.Id.String()
	}
	return namesByID, idsByName, nil
}

func approvalPolicyEnvironmentIDFromBase(base JobApprovalPolicyResourceModel, environmentName string) string {
	if len(base.EnvironmentRules) == 1 {
		return base.EnvironmentRules[0].EnvironmentID.ValueString()
	}
	return ""
}

func approvalPolicyEnvironmentRuleFromBase(base JobApprovalPolicyResourceModel, environmentID string) JobApprovalPolicyRuleModel {
	for _, rule := range base.EnvironmentRules {
		if rule.EnvironmentID.ValueString() == environmentID {
			return rule.asRule()
		}
	}
	if len(base.EnvironmentRules) == 1 {
		return base.EnvironmentRules[0].asRule()
	}
	return JobApprovalPolicyRuleModel{}
}

func approvalPolicyID(orgName, appSlug string) string {
	return strings.Join([]string{orgName, appSlug}, "/")
}

func jobApprovalPolicyRuleResourceSchema(required bool) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Required:            required,
		MarkdownDescription: "Approval policy rule.",
		Attributes:          jobApprovalPolicyRuleResourceAttributes(),
	}
}

func jobApprovalPolicyRuleResourceAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"require_comment": schema.BoolAttribute{Optional: true, Computed: true, MarkdownDescription: "Require a comment from each approver."},
		"comment_pattern": schema.StringAttribute{Optional: true, Computed: true, MarkdownDescription: "RE2 expression of 1 to 256 characters. Requires require_comment to be true."},
		"comment_hint":    schema.StringAttribute{Optional: true, Computed: true, MarkdownDescription: "Guidance shown to approvers, up to 200 characters without control characters."},
		"required_approvals": schema.Int64Attribute{
			Required:            true,
			MarkdownDescription: "Number of approvals required by this rule.",
		},
		"users": schema.ListAttribute{
			Optional:            true,
			Computed:            true,
			ElementType:         types.StringType,
			MarkdownDescription: "Usernames that can approve.",
		},
		"groups": schema.ListAttribute{
			Optional:            true,
			Computed:            true,
			ElementType:         types.StringType,
			MarkdownDescription: "Group IDs that can approve.",
		},
	}
}

func jobApprovalPolicyEnvironmentRuleResourceAttributes() map[string]schema.Attribute {
	attrs := jobApprovalPolicyRuleResourceAttributes()
	attrs["environment_id"] = schema.StringAttribute{
		Required:            true,
		MarkdownDescription: "Environment ID this rule applies to.",
	}
	return attrs
}

// An omitted, computed environment_rules list can be unknown during apply.
// Decode it as nil so an update can retain the prior rules. A known empty
// list remains distinct and clears the overrides.
func readApprovalPlan(ctx context.Context, plan tfsdk.Plan, model *JobApprovalPolicyResourceModel) diag.Diagnostics {
	var rules types.List
	key := path.Root("environment_rules")
	diags := plan.GetAttribute(ctx, key, &rules)
	if rules.IsUnknown() {
		diags.Append(plan.SetAttribute(ctx, key, types.ListNull(rules.ElementType(ctx)))...)
	}
	if !diags.HasError() {
		diags.Append(plan.Get(ctx, model)...)
	}
	return diags
}

// The server replaces all rules. A known empty approver list explicitly clears
// that list. Only comment settings need configuration presence checks.
func preserveApprovalSettings(plan *JobApprovalPolicyResourceModel, config, prior JobApprovalPolicyResourceModel) {
	keepList := func(planned, old types.List) types.List {
		if planned.IsNull() || planned.IsUnknown() {
			return old
		}
		return planned
	}
	mergeComments := func(required *types.Bool, pattern, hint *types.String, configured, old JobApprovalPolicyRuleModel) {
		if configured.RequireComment.IsNull() {
			*required = old.RequireComment
		}
		if configured.CommentPattern.IsNull() {
			*pattern = types.StringNull()
			if required.ValueBool() {
				*pattern = old.CommentPattern
			}
		}
		if configured.CommentHint.IsNull() {
			*hint = types.StringNull()
			if configured.RequireComment.IsNull() || required.ValueBool() {
				*hint = old.CommentHint
			}
		}
	}
	rule, old := &plan.DefaultRule, prior.DefaultRule
	rule.Users = keepList(rule.Users, old.Users)
	rule.Groups = keepList(rule.Groups, old.Groups)
	mergeComments(&rule.RequireComment, &rule.CommentPattern, &rule.CommentHint, config.DefaultRule, old)
	if plan.EnvironmentRules == nil {
		plan.EnvironmentRules = prior.EnvironmentRules
		return
	}
	for i := range plan.EnvironmentRules {
		env := &plan.EnvironmentRules[i]
		for _, prev := range prior.EnvironmentRules {
			if !env.EnvironmentID.Equal(prev.EnvironmentID) {
				continue
			}
			env.Users = keepList(env.Users, prev.Users)
			env.Groups = keepList(env.Groups, prev.Groups)
			var configured JobApprovalPolicyEnvironmentRuleModel
			if i < len(config.EnvironmentRules) {
				configured = config.EnvironmentRules[i]
			}
			mergeComments(&env.RequireComment, &env.CommentPattern, &env.CommentHint, configured.asRule(), prev.asRule())
			break
		}
	}
}

func (r JobApprovalPolicyEnvironmentRuleModel) asRule() JobApprovalPolicyRuleModel {
	return JobApprovalPolicyRuleModel{
		RequireComment:    r.RequireComment,
		CommentPattern:    r.CommentPattern,
		CommentHint:       r.CommentHint,
		RequiredApprovals: r.RequiredApprovals,
		Users:             r.Users,
		Groups:            r.Groups,
	}
}
