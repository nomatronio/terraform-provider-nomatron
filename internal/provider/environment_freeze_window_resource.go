package provider

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/nomatronio/nomatron/pkg/api/sdk"
)

type EnvironmentFreezeWindowResource struct{ resourceClient }

func NewEnvironmentFreezeWindowResource() resource.Resource {
	return &EnvironmentFreezeWindowResource{}
}

type freezeWindowModel struct {
	ID                        types.String `tfsdk:"id"`
	OrgName                   types.String `tfsdk:"org_name"`
	AppSlug                   types.String `tfsdk:"app_slug"`
	EnvironmentSlug           types.String `tfsdk:"environment_slug"`
	EnvironmentID             types.String `tfsdk:"environment_id"`
	Name                      types.String `tfsdk:"name"`
	Description               types.String `tfsdk:"description"`
	StartsAt                  types.String `tfsdk:"starts_at"`
	EndsAt                    types.String `tfsdk:"ends_at"`
	CreatedAt                 types.String `tfsdk:"created_at"`
	UpdatedAt                 types.String `tfsdk:"updated_at"`
	CreatedByType             types.String `tfsdk:"created_by_type"`
	CreatedByName             types.String `tfsdk:"created_by_name"`
	CreatedByUsername         types.String `tfsdk:"created_by_username"`
	CreatedByUserID           types.String `tfsdk:"created_by_user_id"`
	CreatedByServiceAccountID types.String `tfsdk:"created_by_service_account_id"`
}

type freezeResourceModel struct {
	freezeWindowModel
	Reason types.String `tfsdk:"reason"`
}

func (r *EnvironmentFreezeWindowResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_environment_freeze_window"
}

func (r *EnvironmentFreezeWindowResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manage an environment freeze of up to 90 days. Import with org_name/app_slug/environment_slug/UUID. Nomatron lists windows by environment. If a list omits the UUID, verify the schedule before removing it from state.",
		Attributes: map[string]schema.Attribute{
			"id":                            computedID("Freeze window UUID."),
			"org_name":                      immutableString("Organization name."),
			"app_slug":                      immutableString("Application slug."),
			"environment_slug":              immutableString("Environment slug."),
			"name":                          schema.StringAttribute{Required: true, MarkdownDescription: "Window name, up to 100 characters."},
			"description":                   schema.StringAttribute{Optional: true, MarkdownDescription: "Schedule description, up to 500 characters."},
			"starts_at":                     schema.StringAttribute{Required: true, MarkdownDescription: "RFC3339 start time with offset or Z."},
			"ends_at":                       schema.StringAttribute{Required: true, MarkdownDescription: "RFC3339 end time with offset or Z. Must be in the future."},
			"reason":                        schema.StringAttribute{Optional: true, MarkdownDescription: "Reason for reducing or deleting an active freeze. Requires break-glass permission and 10 to 500 characters. Apply this value before destroying the resource."},
			"environment_id":                schema.StringAttribute{Computed: true, MarkdownDescription: "Environment UUID."},
			"created_at":                    schema.StringAttribute{Computed: true, MarkdownDescription: "Creation time."},
			"updated_at":                    schema.StringAttribute{Computed: true, MarkdownDescription: "Last update time."},
			"created_by_type":               schema.StringAttribute{Computed: true, MarkdownDescription: "Creator type."},
			"created_by_name":               schema.StringAttribute{Computed: true, MarkdownDescription: "Creator name."},
			"created_by_username":           schema.StringAttribute{Computed: true, MarkdownDescription: "Creator username."},
			"created_by_user_id":            schema.StringAttribute{Computed: true, MarkdownDescription: "Creator user UUID."},
			"created_by_service_account_id": schema.StringAttribute{Computed: true, MarkdownDescription: "Creator service account UUID."},
		},
	}
}

func (m freezeWindowModel) createBody() (sdk.CreateFreezeWindow, error) {
	start, err := time.Parse(time.RFC3339Nano, m.StartsAt.ValueString())
	if err != nil {
		return sdk.CreateFreezeWindow{}, fmt.Errorf("starts_at: %w", err)
	}
	end, err := time.Parse(time.RFC3339Nano, m.EndsAt.ValueString())
	if err != nil {
		return sdk.CreateFreezeWindow{}, fmt.Errorf("ends_at: %w", err)
	}
	if !end.Truncate(time.Microsecond).After(start.Truncate(time.Microsecond)) || end.Sub(start) > 90*24*time.Hour {
		return sdk.CreateFreezeWindow{}, fmt.Errorf("freeze duration must be positive and at most 90 days")
	}
	return sdk.CreateFreezeWindow{Name: m.Name.ValueString(), Description: m.Description.ValueStringPointer(), StartsAt: start, EndsAt: end}, nil
}

func (m freezeResourceModel) replaceBody() (sdk.ReplaceFreezeWindow, error) {
	b, err := m.createBody()
	return sdk.ReplaceFreezeWindow{Name: b.Name, Description: b.Description, StartsAt: b.StartsAt, EndsAt: b.EndsAt, Reason: m.Reason.ValueStringPointer()}, err
}

// Keep equivalent offsets and precision when the server normalizes to UTC microseconds.
func freezeTimestampState(base types.String, v time.Time) types.String {
	if t, err := time.Parse(time.RFC3339Nano, base.ValueString()); err == nil && t.Truncate(time.Microsecond).Equal(v.Truncate(time.Microsecond)) {
		return base
	}
	return types.StringValue(v.Format(time.RFC3339Nano))
}

func (m *freezeWindowModel) setWindow(v sdk.EnvironmentFreezeWindow) error {
	if v.Id == uuid.Nil || v.EnvironmentId == uuid.Nil || v.Name == "" || v.StartsAt.IsZero() || !v.EndsAt.After(v.StartsAt) || (m.ID.ValueString() != "" && m.ID.ValueString() != v.Id.String()) {
		return fmt.Errorf("incomplete or mismatched freeze window response")
	}
	m.ID = types.StringValue(v.Id.String())
	m.EnvironmentID = types.StringValue(v.EnvironmentId.String())
	m.Name = types.StringValue(v.Name)
	if v.Description == "" && (m.Description.IsNull() || m.Description.ValueString() != "") {
		m.Description = types.StringNull()
	} else {
		m.Description = types.StringValue(v.Description)
	}
	m.StartsAt = freezeTimestampState(m.StartsAt, v.StartsAt)
	m.EndsAt = freezeTimestampState(m.EndsAt, v.EndsAt)
	m.CreatedAt = types.StringValue(v.CreatedAt.Format(time.RFC3339Nano))
	m.UpdatedAt = types.StringValue(v.UpdatedAt.Format(time.RFC3339Nano))
	m.CreatedByType = types.StringValue(v.CreatedByType)
	m.CreatedByName = types.StringPointerValue(v.CreatedByName)
	m.CreatedByUsername = types.StringPointerValue(v.CreatedByUsername)
	m.CreatedByUserID = types.StringNull()
	if v.CreatedByUserId != nil {
		m.CreatedByUserID = types.StringValue(v.CreatedByUserId.String())
	}
	m.CreatedByServiceAccountID = types.StringNull()
	if v.CreatedByServiceAccountId != nil {
		m.CreatedByServiceAccountID = types.StringValue(v.CreatedByServiceAccountId.String())
	}
	return nil
}

func (m *freezeWindowModel) read(ctx context.Context, client *sdk.ClientWithResponses) error {
	id, err := uuid.Parse(m.ID.ValueString())
	if err != nil {
		return err
	}
	rsp, err := client.ListEnvironmentFreezeWindows(ctx, m.OrgName.ValueString(), m.AppSlug.ValueString(), m.EnvironmentSlug.ValueString())
	rows, err := readAPIData[[]sdk.EnvironmentFreezeWindow]("freeze window "+id.String(), rsp, err)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if row.Id == id {
			return m.setWindow(row)
		}
	}
	return fmt.Errorf("HTTP 200 environment schedule did not include freeze window %s. Verify the schedule before removing it from state", id)
}

func (r *EnvironmentFreezeWindowResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan freezeResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if !clientReady(r.client, &resp.Diagnostics) {
		return
	}
	body, err := plan.createBody()
	if err != nil {
		resp.Diagnostics.AddError("Invalid freeze window", err.Error())
		return
	}
	rsp, err := r.client.CreateEnvironmentFreezeWindow(ctx, plan.OrgName.ValueString(), plan.AppSlug.ValueString(), plan.EnvironmentSlug.ValueString(), body)
	v, err := readAPIDataStatus[sdk.EnvironmentFreezeWindow]("freeze window", rsp, err, http.StatusCreated)
	if err == nil {
		err = plan.setWindow(v)
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not create freeze window", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *EnvironmentFreezeWindowResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state freezeResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if !clientReady(r.client, &resp.Diagnostics) {
		return
	}
	if err := state.read(ctx, r.client); err != nil {
		if isAPINotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Could not read freeze window", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *EnvironmentFreezeWindowResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan freezeResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if !clientReady(r.client, &resp.Diagnostics) {
		return
	}
	id, err := uuid.Parse(plan.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid window UUID", err.Error())
		return
	}
	body, err := plan.replaceBody()
	if err != nil {
		resp.Diagnostics.AddError("Invalid freeze window", err.Error())
		return
	}
	rsp, err := r.client.ReplaceEnvironmentFreezeWindow(ctx, plan.OrgName.ValueString(), plan.AppSlug.ValueString(), plan.EnvironmentSlug.ValueString(), id, body)
	v, err := readAPIData[sdk.EnvironmentFreezeWindow]("freeze window "+id.String(), rsp, err)
	if err == nil {
		err = plan.setWindow(v)
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not update freeze window", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *EnvironmentFreezeWindowResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state freezeResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if !clientReady(r.client, &resp.Diagnostics) {
		return
	}
	id, err := uuid.Parse(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid window UUID", err.Error())
		return
	}
	rsp, err := r.client.DeleteEnvironmentFreezeWindow(ctx, state.OrgName.ValueString(), state.AppSlug.ValueString(), state.EnvironmentSlug.ValueString(), id, sdk.DeleteFreezeWindow{Reason: state.Reason.ValueStringPointer()})
	target := "freeze window " + id.String()
	if err == nil && rsp.StatusCode == http.StatusNoContent {
		err = deleteAPIResource(target, rsp, err, http.StatusNoContent)
	} else {
		var v sdk.EnvironmentFreezeWindow
		v, err = readAPIData[sdk.EnvironmentFreezeWindow](target, rsp, err)
		if err == nil && v.Id != id {
			err = fmt.Errorf("unexpected deleted window ID")
		}
	}
	if err != nil && !isAPINotFound(err) {
		resp.Diagnostics.AddError("Could not delete freeze window", err.Error())
	}
}

func (r *EnvironmentFreezeWindowResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, "/")
	if len(parts) != 4 || parts[0] == "" || parts[1] == "" || parts[2] == "" || uuid.Validate(parts[3]) != nil {
		resp.Diagnostics.AddError("Invalid import ID", "Use org_name/app_slug/environment_slug/UUID.")
		return
	}
	for i, name := range []string{"org_name", "app_slug", "environment_slug", "id"} {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(name), parts[i])...)
	}
}
