package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/nomatronio/nomatron/pkg/api/sdk"
)

type VCSConnectionResource struct{ resourceClient }

var _ resource.ResourceWithValidateConfig = &VCSConnectionResource{}

func (r *VCSConnectionResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var baseURL types.String
	key := path.Root("base_url")
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, key, &baseURL)...)
	if resp.Diagnostics.HasError() || baseURL.IsUnknown() || baseURL.IsNull() {
		return
	}
	parsed, err := url.Parse(strings.TrimSpace(baseURL.ValueString()))
	if err != nil || parsed.User != nil || parsed.Opaque != "" {
		resp.Diagnostics.AddAttributeError(key, "Invalid VCS base_url", "Provide an instance URL without a username or password. Use the write-only credential arguments for authentication.")
	}
}

func NewVCSConnectionResource() resource.Resource { return &VCSConnectionResource{} }

type vcsConnectionModel struct {
	ID          types.String `tfsdk:"id"`
	OrgName     types.String `tfsdk:"org_name"`
	OrgID       types.String `tfsdk:"org_id"`
	Scope       types.String `tfsdk:"scope"`
	Name        types.String `tfsdk:"name"`
	GitProvider types.String `tfsdk:"git_provider"`
	AuthType    types.String `tfsdk:"auth_type"`
	BaseURL     types.String `tfsdk:"base_url"`
	Status      types.String `tfsdk:"status"`
	Paused      types.Bool   `tfsdk:"paused"`
	CreatedAt   types.String `tfsdk:"created_at"`
	UpdatedAt   types.String `tfsdk:"updated_at"`
}

type vcsCredentials struct {
	Token          types.String `tfsdk:"token"`
	SSHPrivateKey  types.String `tfsdk:"ssh_private_key"`
	WebhookSecret  types.String `tfsdk:"webhook_secret"`
	TLSCABundlePEM types.String `tfsdk:"tls_ca_bundle_pem"`
	OAuthClientID  types.String `tfsdk:"oauth_client_id"`
	ClientSecret   types.String `tfsdk:"client_secret"`
}

type vcsResourceModel struct {
	vcsConnectionModel
	vcsCredentials
	CredentialsVersion types.Int64 `tfsdk:"credentials_version"`
}

func (r *VCSConnectionResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_vcs_connection"
}

func (r *VCSConnectionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	org := immutableString("Organization name. Omit for a global connection.")
	org.Required, org.Optional = false, true
	provider := immutableString("Connection provider. Use gitlab or git.")
	provider.Validators = []validator.String{stringvalidator.OneOf("gitlab", "git")}
	auth := immutableString("Authentication method. Use token, ssh_key or GitLab oauth.")
	auth.Validators = []validator.String{stringvalidator.OneOf("token", "ssh_key", "oauth")}
	secret := func(description string) schema.StringAttribute {
		return schema.StringAttribute{Optional: true, Sensitive: true, WriteOnly: true, MarkdownDescription: description}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manage a GitLab or generic Git connection. For GitHub, use a GitHub App integration. Import with the UUID or org_name/UUID. Complete GitLab OAuth authorization in Nomatron.",
		Attributes: map[string]schema.Attribute{
			"id":                  computedID("Connection UUID for nomatron_application.vcs_connection_id."),
			"org_name":            org,
			"git_provider":        provider,
			"auth_type":           auth,
			"name":                schema.StringAttribute{Required: true, MarkdownDescription: "Connection name."},
			"base_url":            schema.StringAttribute{Optional: true, MarkdownDescription: "Instance root URL without credentials. Required for GitLab OAuth."},
			"org_id":              schema.StringAttribute{Computed: true, MarkdownDescription: "Owning organization UUID, if scoped."},
			"scope":               schema.StringAttribute{Computed: true, MarkdownDescription: "Connection scope, global or org."},
			"status":              schema.StringAttribute{Computed: true, MarkdownDescription: "Current connection status."},
			"paused":              schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether licensing has paused this connection."},
			"created_at":          schema.StringAttribute{Computed: true, MarkdownDescription: "Creation time."},
			"updated_at":          schema.StringAttribute{Computed: true, MarkdownDescription: "Last update time."},
			"credentials_version": schema.Int64Attribute{Optional: true, MarkdownDescription: "Increment to submit new write-only credentials. Other edits leave credentials unchanged."},
			"token":               secret("Access token for token authentication."),
			"ssh_private_key":     secret("Private key for SSH authentication."),
			"webhook_secret":      secret("Secret for validating webhooks."),
			"tls_ca_bundle_pem":   secret("PEM certificate bundle for the connection."),
			"oauth_client_id":     secret("GitLab OAuth client ID."),
			"client_secret":       secret("GitLab OAuth client secret."),
		},
	}
}

func (m vcsResourceModel) createBody(c vcsCredentials) sdk.CreateVCSConnectionRequest {
	return sdk.CreateVCSConnectionRequest{
		Name:           m.Name.ValueString(),
		Provider:       sdk.CreateVCSConnectionRequestProvider(m.GitProvider.ValueString()),
		AuthType:       sdk.CreateVCSConnectionRequestAuthType(m.AuthType.ValueString()),
		BaseUrl:        m.BaseURL.ValueStringPointer(),
		Token:          c.Token.ValueStringPointer(),
		SshPrivateKey:  c.SSHPrivateKey.ValueStringPointer(),
		WebhookSecret:  c.WebhookSecret.ValueStringPointer(),
		TlsCaBundlePem: c.TLSCABundlePEM.ValueStringPointer(),
		OauthClientId:  c.OAuthClientID.ValueStringPointer(),
		ClientSecret:   c.ClientSecret.ValueStringPointer(),
	}
}

func (m vcsResourceModel) updateBody(old vcsResourceModel, c vcsCredentials) sdk.UpdateVCSConnectionRequest {
	var b sdk.UpdateVCSConnectionRequest
	if !m.Name.Equal(old.Name) {
		b.Name = m.Name.ValueStringPointer()
	}
	if !m.BaseURL.Equal(old.BaseURL) {
		v := m.BaseURL.ValueString()
		b.BaseUrl = &v
	}
	if !m.CredentialsVersion.Equal(old.CredentialsVersion) {
		b.Token = c.Token.ValueStringPointer()
		b.SshPrivateKey = c.SSHPrivateKey.ValueStringPointer()
		b.WebhookSecret = c.WebhookSecret.ValueStringPointer()
		b.TlsCaBundlePem = c.TLSCABundlePEM.ValueStringPointer()
		b.OauthClientId = c.OAuthClientID.ValueStringPointer()
		b.ClientSecret = c.ClientSecret.ValueStringPointer()
	}
	return b
}

func (m *vcsConnectionModel) setConnection(v sdk.VCSConnection) error {
	if v.Id == uuid.Nil || v.Name == "" || v.Provider == "" || (m.ID.ValueString() != "" && m.ID.ValueString() != v.Id.String()) {
		return fmt.Errorf("incomplete or mismatched VCS connection response")
	}
	m.ID = types.StringValue(v.Id.String())
	m.Name = types.StringValue(v.Name)
	m.Scope = types.StringValue(string(v.Scope))
	m.OrgID = types.StringNull()
	if v.OrgId != nil {
		m.OrgID = types.StringValue(v.OrgId.String())
	}
	m.GitProvider = types.StringValue(string(v.Provider))
	m.AuthType = types.StringPointerValue(v.AuthType)
	// GitLab returns the instance root for both supported URL forms.
	if v.Provider != sdk.Gitlab || v.BaseUrl == nil || strings.TrimSuffix(strings.TrimSuffix(m.BaseURL.ValueString(), "/"), "/api/v4") != *v.BaseUrl {
		m.BaseURL = types.StringPointerValue(v.BaseUrl)
	}
	m.Status = types.StringNull()
	if v.Status != nil {
		m.Status = types.StringValue(string(*v.Status))
	}
	m.Paused = types.BoolPointerValue(v.Paused)
	m.CreatedAt = types.StringValue(v.CreatedAt.Format(time.RFC3339Nano))
	m.UpdatedAt = types.StringValue(v.UpdatedAt.Format(time.RFC3339Nano))
	return nil
}

func (m *vcsConnectionModel) read(ctx context.Context, client *sdk.ClientWithResponses) error {
	id, err := uuid.Parse(m.ID.ValueString())
	if err != nil {
		return err
	}
	var rsp *http.Response
	if m.OrgName.IsNull() {
		rsp, err = client.GetGlobalVCSConnection(ctx, id)
	} else {
		rsp, err = client.GetOrgVCSConnection(ctx, m.OrgName.ValueString(), id)
	}
	v, err := readAPIData[sdk.VCSConnection]("VCS connection "+id.String(), rsp, err)
	if err != nil {
		return err
	}
	return m.setConnection(v)
}

// Mutation errors can echo submitted credentials. Keep response text out of diagnostics.
func (m *vcsResourceModel) writeResult(rsp *http.Response, err error, status int) error {
	v, err := readAPIDataStatus[sdk.VCSConnection]("VCS connection", rsp, err, status)
	if err != nil {
		if rsp == nil {
			return fmt.Errorf("VCS connection request failed")
		}
		return fmt.Errorf("VCS connection request failed (HTTP %d). Check the provider, credentials and permissions", rsp.StatusCode)
	}
	m.vcsCredentials = vcsCredentials{}
	return m.setConnection(v)
}

func (r *VCSConnectionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan, config vcsResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if !clientReady(r.client, &resp.Diagnostics) {
		return
	}
	body := plan.createBody(config.vcsCredentials)
	var rsp *http.Response
	var err error
	if plan.OrgName.IsNull() {
		rsp, err = r.client.CreateGlobalVCSConnection(ctx, body)
	} else {
		rsp, err = r.client.CreateOrgVCSConnection(ctx, plan.OrgName.ValueString(), body)
	}
	if err = plan.writeResult(rsp, err, http.StatusCreated); err != nil {
		resp.Diagnostics.AddError("Could not create VCS connection", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *VCSConnectionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state vcsResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if !clientReady(r.client, &resp.Diagnostics) {
		return
	}
	if err := state.read(ctx, r.client); err != nil {
		if isAPINotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Could not read VCS connection", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *VCSConnectionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, config, old vcsResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &old)...)
	if !clientReady(r.client, &resp.Diagnostics) {
		return
	}
	id, err := uuid.Parse(old.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid connection UUID", err.Error())
		return
	}
	body := plan.updateBody(old, config.vcsCredentials)
	var rsp *http.Response
	if plan.OrgName.IsNull() {
		rsp, err = r.client.UpdateGlobalVCSConnection(ctx, id, body)
	} else {
		rsp, err = r.client.UpdateOrgVCSConnection(ctx, plan.OrgName.ValueString(), id, body)
	}
	if err = plan.writeResult(rsp, err, http.StatusOK); err != nil {
		resp.Diagnostics.AddError("Could not update VCS connection", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *VCSConnectionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state vcsResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if !clientReady(r.client, &resp.Diagnostics) {
		return
	}
	id, err := uuid.Parse(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid connection UUID", err.Error())
		return
	}
	var rsp *http.Response
	if state.OrgName.IsNull() {
		rsp, err = r.client.DeleteGlobalVCSConnection(ctx, id)
	} else {
		rsp, err = r.client.DeleteOrgVCSConnection(ctx, state.OrgName.ValueString(), id)
	}
	v, err := readAPIData[sdk.VCSConnection]("VCS connection "+id.String(), rsp, err)
	if isAPINotFound(err) {
		return
	}
	if err == nil && v.Id != id {
		err = fmt.Errorf("unexpected deleted connection ID")
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not delete VCS connection", err.Error())
	}
}

func (r *VCSConnectionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	org, id, scoped := strings.Cut(req.ID, "/")
	if !scoped {
		id = req.ID
	}
	if _, err := uuid.Parse(id); err != nil || org == "" {
		resp.Diagnostics.AddError("Invalid import ID", "Use UUID or org_name/UUID.")
		return
	}
	if scoped {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("org_name"), org)...)
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}
