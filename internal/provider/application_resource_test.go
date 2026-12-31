package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/nomatronio/nomatron/pkg/api/sdk"
	openapi_types "github.com/oapi-codegen/runtime/types"
)

func TestNewApplicationResource(t *testing.T) {
	t.Parallel()

	r := NewApplicationResource()
	if r == nil {
		t.Fatal("expected resource to be non-nil")
	}

	if _, ok := r.(*ApplicationResource); !ok {
		t.Fatalf("expected *ApplicationResource, got %T", r)
	}
}

func TestApplicationResource_Metadata(t *testing.T) {
	t.Parallel()

	r := &ApplicationResource{}
	req := resource.MetadataRequest{ProviderTypeName: "nomatron"}
	resp := &resource.MetadataResponse{}

	r.Metadata(context.Background(), req, resp)

	if resp.TypeName != "nomatron_application" {
		t.Fatalf("expected type name %q, got %q", "nomatron_application", resp.TypeName)
	}
}

func TestApplicationResource_Schema(t *testing.T) {
	t.Parallel()

	r := &ApplicationResource{}
	resp := &resource.SchemaResponse{}

	r.Schema(context.Background(), resource.SchemaRequest{}, resp)

	attrs := resp.Schema.Attributes

	assertResourceStringAttribute(t, attrs, "org_name", true, false, false, false)
	assertResourceStringAttribute(t, attrs, "id", false, false, true, false)
	assertResourceStringAttribute(t, attrs, "slug", false, true, true, false)
	assertResourceStringAttribute(t, attrs, "name", true, false, false, false)
	assertResourceStringAttribute(t, attrs, "description", false, true, false, false)
	assertResourceStringAttribute(t, attrs, "cluster_id", true, false, false, false)
	assertResourceStringAttribute(t, attrs, "repo_url", true, false, false, false)
	assertResourceStringAttribute(t, attrs, "git_provider", false, true, true, false)
	assertResourceStringAttribute(t, attrs, "ref", false, true, true, false)
	assertResourceStringAttribute(t, attrs, "vcs_connection_id", true, false, false, false)
	assertResourceBoolAttribute(t, attrs, "skip_repo_access_validation", false, true, false)
	assertResourceBoolAttribute(t, attrs, "comment_plans_enabled", false, true, true)
	assertResourceBoolAttribute(t, attrs, "comment_plan_forks_enabled", false, true, true)
	assertResourceBoolAttribute(t, attrs, "comment_plans_effective", false, false, true)
	assertResourceBoolAttribute(t, attrs, "comment_plan_environments_effective", false, false, true)
	assertResourceBoolAttribute(t, attrs, "comment_plan_forks_effective", false, false, true)
	assertResourceStringAttribute(t, attrs, "created_at", false, false, true, false)
	assertResourceStringAttribute(t, attrs, "updated_at", false, false, true, false)
	assertResourceStringAttribute(t, attrs, "updated_by", false, false, true, false)
}

func TestApplicationResource_ConfigureNilProviderData(t *testing.T) {
	t.Parallel()

	r := &ApplicationResource{}
	resp := &resource.ConfigureResponse{}

	r.Configure(context.Background(), resource.ConfigureRequest{ProviderData: nil}, resp)

	if r.client != nil {
		t.Fatal("expected client to remain nil")
	}
	if resp.Diagnostics.HasError() {
		t.Fatalf("expected no diagnostics, got: %v", resp.Diagnostics)
	}
}

func TestApplicationResource_ConfigureWrongType(t *testing.T) {
	t.Parallel()

	r := &ApplicationResource{}
	resp := &resource.ConfigureResponse{}

	r.Configure(context.Background(), resource.ConfigureRequest{ProviderData: "not-a-client"}, resp)

	if !resp.Diagnostics.HasError() {
		t.Fatal("expected diagnostics error for wrong provider data type")
	}
	if r.client != nil {
		t.Fatal("expected client to remain nil")
	}
}

func TestStateFromApplication(t *testing.T) {
	t.Parallel()

	appID := openapi_types.UUID(uuid.MustParse("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"))
	clusterID := openapi_types.UUID(uuid.MustParse("bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"))
	vcsConnectionID := openapi_types.UUID(uuid.MustParse("cccccccc-cccc-cccc-cccc-cccccccccccc"))
	updatedBy := openapi_types.UUID(uuid.MustParse("dddddddd-dddd-dddd-dddd-dddddddddddd"))
	description := "primary app"
	ref := "main"
	createdAt := time.Date(2026, 3, 26, 12, 0, 0, 0, time.UTC)
	updatedAt := time.Date(2026, 3, 26, 13, 0, 0, 0, time.UTC)

	state := stateFromApplication(ApplicationResourceModel{
		OrgName:                  types.StringValue("platform"),
		SkipRepoAccessValidation: types.BoolValue(true),
	}, sdk.App{
		Id:              appID,
		Slug:            "payments",
		Name:            "Payments",
		Description:     &description,
		ClusterId:       clusterID,
		RepoUrl:         "https://github.com/nomatron/payments",
		GitProvider:     sdk.Github,
		Ref:             &ref,
		VcsConnectionId: &vcsConnectionID,
		CreatedAt:       createdAt,
		UpdatedAt:       updatedAt,
		UpdatedBy:       &updatedBy,
	})

	if state.OrgName.ValueString() != "platform" {
		t.Fatalf("unexpected org_name: %q", state.OrgName.ValueString())
	}
	if state.ID.ValueString() != appID.String() {
		t.Fatalf("unexpected id: %q", state.ID.ValueString())
	}
	if state.Slug.ValueString() != "payments" {
		t.Fatalf("unexpected slug: %q", state.Slug.ValueString())
	}
	if state.Name.ValueString() != "Payments" {
		t.Fatalf("unexpected name: %q", state.Name.ValueString())
	}
	if state.Description.ValueString() != description {
		t.Fatalf("unexpected description: %q", state.Description.ValueString())
	}
	if state.ClusterID.ValueString() != clusterID.String() {
		t.Fatalf("unexpected cluster_id: %q", state.ClusterID.ValueString())
	}
	if state.RepoURL.ValueString() != "https://github.com/nomatron/payments" {
		t.Fatalf("unexpected repo_url: %q", state.RepoURL.ValueString())
	}
	if state.GitProvider.ValueString() != "github" {
		t.Fatalf("unexpected git_provider: %q", state.GitProvider.ValueString())
	}
	if state.Ref.ValueString() != ref {
		t.Fatalf("unexpected ref: %q", state.Ref.ValueString())
	}
	if state.VCSConnectionID.ValueString() != vcsConnectionID.String() {
		t.Fatalf("unexpected vcs_connection_id: %q", state.VCSConnectionID.ValueString())
	}
	if !state.SkipRepoAccessValidation.ValueBool() {
		t.Fatal("expected skip_repo_access_validation to preserve configured value")
	}
	if state.CreatedAt.ValueString() != createdAt.Format(time.RFC3339) {
		t.Fatalf("unexpected created_at: %q", state.CreatedAt.ValueString())
	}
	if state.UpdatedAt.ValueString() != updatedAt.Format(time.RFC3339) {
		t.Fatalf("unexpected updated_at: %q", state.UpdatedAt.ValueString())
	}
	if state.UpdatedBy.ValueString() != updatedBy.String() {
		t.Fatalf("unexpected updated_by: %q", state.UpdatedBy.ValueString())
	}
}

func TestStateFromApplication_WithNullOptionalFields(t *testing.T) {
	t.Parallel()

	appID := openapi_types.UUID(uuid.MustParse("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"))
	clusterID := openapi_types.UUID(uuid.MustParse("bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"))

	state := stateFromApplication(ApplicationResourceModel{
		OrgName:         types.StringValue("platform"),
		Description:     types.StringNull(),
		Ref:             types.StringValue("main"),
		VCSConnectionID: types.StringNull(),
	}, sdk.App{
		Id:          appID,
		Slug:        "payments",
		Name:        "Payments",
		ClusterId:   clusterID,
		RepoUrl:     "https://github.com/nomatron/payments",
		GitProvider: sdk.Github,
	})

	if !state.Description.IsNull() {
		t.Fatal("expected description to be null")
	}
	if !state.VCSConnectionID.IsNull() {
		t.Fatal("expected vcs_connection_id to be null")
	}
	if state.Ref.ValueString() != "main" {
		t.Fatalf("expected ref to preserve base state, got %q", state.Ref.ValueString())
	}
	if !state.CreatedAt.IsNull() {
		t.Fatal("expected created_at to be null")
	}
	if !state.UpdatedAt.IsNull() {
		t.Fatal("expected updated_at to be null")
	}
	if !state.UpdatedBy.IsNull() {
		t.Fatal("expected updated_by to be null")
	}
}

func TestStateFromApplication_PreservesConfiguredValuesWhenAPIOmitsFields(t *testing.T) {
	t.Parallel()

	appID := openapi_types.UUID(uuid.MustParse("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"))
	clusterID := "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"

	state := stateFromApplication(ApplicationResourceModel{
		OrgName:     types.StringValue("platform"),
		ClusterID:   types.StringValue(clusterID),
		RepoURL:     types.StringValue("https://github.com/nomatron/payments"),
		GitProvider: types.StringValue("GitHub"),
	}, sdk.App{
		Id:   appID,
		Slug: "payments",
		Name: "Payments",
	})

	if state.ClusterID.ValueString() != clusterID {
		t.Fatalf("expected cluster_id to be preserved, got %q", state.ClusterID.ValueString())
	}
	if state.RepoURL.ValueString() != "https://github.com/nomatron/payments" {
		t.Fatalf("expected repo_url to be preserved, got %q", state.RepoURL.ValueString())
	}
	if state.GitProvider.ValueString() != "github" {
		t.Fatalf("expected git_provider to be preserved, got %q", state.GitProvider.ValueString())
	}
}

func TestLowerCaseStringPlanModifier(t *testing.T) {
	t.Parallel()

	resp := &planmodifier.StringResponse{}

	lowerCaseString().PlanModifyString(context.Background(), planmodifier.StringRequest{
		PlanValue: types.StringValue("GitHub"),
	}, resp)

	if resp.PlanValue.ValueString() != "github" {
		t.Fatalf("expected normalized plan value, got %q", resp.PlanValue.ValueString())
	}
}

func TestCreateApplicationParams_SkipRepoAccessValidation(t *testing.T) {
	t.Parallel()

	params := createApplicationParams(ApplicationResourceModel{
		SkipRepoAccessValidation: types.BoolValue(true),
	})
	if params == nil || params.Validate == nil {
		t.Fatal("expected create params with validate=false")
	}
	if *params.Validate {
		t.Fatal("expected validate=false when skip_repo_access_validation is true")
	}
}

func TestCreateApplicationParams_DefaultValidation(t *testing.T) {
	t.Parallel()

	for name, value := range map[string]types.Bool{
		"unset":   types.BoolNull(),
		"unknown": types.BoolUnknown(),
		"false":   types.BoolValue(false),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			params := createApplicationParams(ApplicationResourceModel{
				SkipRepoAccessValidation: value,
			})
			if params != nil {
				t.Fatalf("expected nil params for %s, got %#v", name, params)
			}
		})
	}
}

func TestNormalizeProviderString(t *testing.T) {
	t.Parallel()

	if got := normalizeProviderString(" GitHub "); got != "github" {
		t.Fatalf("expected github, got %q", got)
	}
}

func TestParseApplicationImportID(t *testing.T) {
	t.Parallel()

	orgName, slug, err := parseApplicationImportID("platform/payments")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if orgName != "platform" || slug != "payments" {
		t.Fatalf("unexpected import id parts: %q %q", orgName, slug)
	}
}

func TestParseApplicationImportID_Invalid(t *testing.T) {
	t.Parallel()

	if _, _, err := parseApplicationImportID("platform"); err == nil {
		t.Fatal("expected invalid import id to fail")
	}
}

func TestCommentPlanSettingsLifecycle(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name         string
		importID     string
		createPath   string
		readPath     string
		config       map[string]any
		lookup       map[string]any
		enabled      map[string]any
		disabled     map[string]any
		apiEffective map[string]any
		effective    map[string]any
	}{
		{
			name:       "application",
			importID:   "example/example-app",
			createPath: "/organizations/example/apps",
			readPath:   "/organizations/example/apps/example-app",
			config: map[string]any{
				"org_name": "example", "slug": "example-app", "name": "Example App",
				"cluster_id":        "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa",
				"repo_url":          "https://example.com/example/app",
				"vcs_connection_id": "cccccccc-cccc-cccc-cccc-cccccccccccc",
			},
			lookup: map[string]any{"org_name": "example", "slug": "example-app"},
			enabled: map[string]any{
				"comment_plans_enabled": true, "comment_plan_environments": []any{"preview"}, "comment_plan_forks_enabled": true,
			},
			disabled: map[string]any{
				"comment_plans_enabled": false, "comment_plan_environments": []any{}, "comment_plan_forks_enabled": false,
			},
			apiEffective: map[string]any{"comment_plan_effective": map[string]any{
				"enabled": true, "environments": true, "forks_enabled": false,
			}},
			effective: map[string]any{
				"comment_plans_effective": true, "comment_plan_environments_effective": true, "comment_plan_forks_effective": false,
			},
		},
		{
			name:       "environment",
			importID:   "example/example-app/preview",
			createPath: "/organizations/example/apps/example-app/environments",
			readPath:   "/organizations/example/apps/example-app/environments/preview",
			config: map[string]any{
				"org_name": "example", "app_slug": "example-app", "slug": "preview",
				"name": "Preview", "cluster_id": "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa",
				"namespace": "example-preview", "priority": 100,
			},
			lookup:       map[string]any{"org_name": "example", "app_slug": "example-app", "slug": "preview"},
			enabled:      map[string]any{"fork_plans_allowed": true},
			disabled:     map[string]any{"fork_plans_allowed": false},
			apiEffective: map[string]any{"fork_plans_effective": false},
			effective:    map[string]any{"fork_plans_effective": false},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			typeName := "nomatron_" + tc.name
			var wantMethod string
			var wantSettings, responseFields map[string]any
			requests := 0
			client, err := sdk.NewClientWithResponses("https://example.com", sdk.WithHTTPClient(&http.Client{
				Transport: resourceTestTransport(func(req *http.Request) (*http.Response, error) {
					requests++
					wantPath := tc.readPath
					if wantMethod == http.MethodPost {
						wantPath = tc.createPath
					}
					if req.Method != wantMethod || req.URL.Path != wantPath {
						return nil, fmt.Errorf("unexpected request %s %s", req.Method, req.URL.Path)
					}
					recorder := httptest.NewRecorder()
					recorder.Header().Set("Content-Type", "application/json")
					if req.Method != http.MethodGet {
						defer func() { _ = req.Body.Close() }()
						body := make(map[string]any)
						if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
							return nil, err
						}
						if tc.name == "application" && req.Method == "POST" && body["vcs_connection_id"] != tc.config["vcs_connection_id"] {
							t.Errorf("missing connection: %v", body)
						}
						if tc.name == "application" && req.Method == "PATCH" {
							for _, k := range []string{"vcs_connection_id", "repo_url"} {
								if body[k] != wantSettings[k] {
									t.Errorf("%s mismatch %v", k, body)
								}
							}
							if _, sent := body["git_provider"]; sent {
								t.Error("PATCH must omit git_provider")
							}
						}
						for key := range tc.disabled {
							got, sent := body[key]
							want, expected := wantSettings[key]
							if sent != expected || !reflect.DeepEqual(got, want) {
								t.Errorf("%s %s = %#v (present %t), want %#v (present %t)", req.Method, key, got, sent, want, expected)
							}
						}
					}
					if req.Method == http.MethodPost {
						recorder.WriteHeader(http.StatusCreated)
					}
					if err := json.NewEncoder(recorder).Encode(map[string]any{"data": responseFields}); err != nil {
						return nil, err
					}
					result := recorder.Result()
					result.Request = req
					return result, nil
				}),
			}))
			if err != nil {
				t.Fatal(err)
			}
			server := providerserver.NewProtocol6(&planSettingsTestProvider{client: client})()
			configured, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{
				Config: planSettingsTestJSON(t, map[string]any{"address": "https://example.com"}),
			})
			if err != nil {
				t.Fatal(err)
			}
			checkPlanSettingsDiagnostics(t, configured.Diagnostics)

			schemas, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
			if err != nil {
				t.Fatal(err)
			}
			resourceType := schemas.ResourceSchemas[typeName].ValueType()
			dataSourceType := schemas.DataSourceSchemas[typeName].ValueType()

			write := func(prior *tfprotov6.DynamicValue, config, planned, request, apiResponse map[string]any) *tfprotov6.DynamicValue {
				t.Helper()
				requests = 0
				wantMethod, wantSettings = http.MethodPatch, request
				if prior == nil {
					prior = planSettingsTestJSON(t, nil)
					wantMethod = http.MethodPost
				}
				responseFields = maps.Clone(config)
				responseFields["id"] = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
				maps.Copy(responseFields, apiResponse)
				for key := range tc.lookup {
					if key != "slug" {
						delete(responseFields, key)
					}
				}
				configValue := planSettingsTestJSON(t, config)
				proposed := planSettingsTestValues(t, configValue, resourceType)
				priorValue, err := prior.Unmarshal(resourceType)
				if err != nil {
					t.Fatal(err)
				}
				if !priorValue.IsNull() {
					var priorFields map[string]tftypes.Value
					if err := priorValue.As(&priorFields); err != nil {
						t.Fatal(err)
					}
					for _, attr := range schemas.ResourceSchemas[typeName].Block.Attributes {
						if attr.Computed && proposed[attr.Name].IsNull() {
							proposed[attr.Name] = priorFields[attr.Name]
						}
					}
				}
				proposedValue, err := tfprotov6.NewDynamicValue(resourceType, tftypes.NewValue(resourceType, proposed))
				if err != nil {
					t.Fatal(err)
				}
				plan, err := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
					TypeName: typeName, PriorState: prior, Config: configValue, ProposedNewState: &proposedValue,
				})
				if err != nil {
					t.Fatal(err)
				}
				checkPlanSettingsDiagnostics(t, plan.Diagnostics)
				checkPlanSettingsValues(t, plan.PlannedState, resourceType, planned)
				if requests != 0 {
					t.Fatal("planning made an API request")
				}
				applied, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{
					TypeName: typeName, PriorState: prior, Config: configValue,
					PlannedState: plan.PlannedState, PlannedPrivate: plan.PlannedPrivate,
				})
				if err != nil {
					t.Fatal(err)
				}
				checkPlanSettingsDiagnostics(t, applied.Diagnostics)
				if requests != 1 {
					t.Fatalf("got %d write requests, want 1", requests)
				}
				checkPlanSettingsValues(t, applied.NewState, resourceType, planned)
				return applied.NewState
			}

			// False and an empty allowlist are the server defaults. Create omits them
			// so a token without organization admin can still create the resource.
			explicitOff := maps.Clone(tc.config)
			maps.Copy(explicitOff, tc.disabled)
			write(nil, explicitOff, tc.disabled, nil, nil)

			// An older configuration works with an API response that omits the new fields.
			off := write(nil, tc.config, tc.disabled, nil, nil)

			// State written before these attributes existed stores them as null.
			// A config that still omits them must not send the fields or turn them on.
			legacy := nullPlanSettingsState(t, off, resourceType, tc.disabled, tc.effective)
			write(legacy, tc.config, tc.disabled, nil, nil)
			config := maps.Clone(tc.config)
			config["name"] = "Renamed"
			off = write(off, config, tc.disabled, nil, nil)

			maps.Copy(config, tc.enabled)
			apiOn := maps.Clone(tc.enabled)
			maps.Copy(apiOn, tc.apiEffective)
			created := write(nil, config, tc.enabled, tc.enabled, apiOn)
			checkPlanSettingsValues(t, created, resourceType, tc.effective)
			on := write(off, config, tc.enabled, tc.enabled, apiOn)
			config["name"] = "Renamed Again"
			on = write(on, config, tc.enabled, nil, apiOn)
			checkPlanSettingsValues(t, on, resourceType, tc.effective)

			wantMethod = http.MethodGet
			imported, err := server.ImportResourceState(ctx, &tfprotov6.ImportResourceStateRequest{TypeName: typeName, ID: tc.importID})
			if err != nil {
				t.Fatal(err)
			}
			checkPlanSettingsDiagnostics(t, imported.Diagnostics)
			if len(imported.ImportedResources) != 1 {
				t.Fatal("expected one imported resource")
			}
			refreshed, err := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{
				TypeName: typeName, CurrentState: imported.ImportedResources[0].State,
			})
			if err != nil {
				t.Fatal(err)
			}
			checkPlanSettingsDiagnostics(t, refreshed.Diagnostics)
			checkPlanSettingsValues(t, refreshed.NewState, resourceType, tc.enabled)
			checkPlanSettingsValues(t, refreshed.NewState, resourceType, tc.effective)

			data, err := server.ReadDataSource(ctx, &tfprotov6.ReadDataSourceRequest{TypeName: typeName, Config: planSettingsTestJSON(t, tc.lookup)})
			if err != nil {
				t.Fatal(err)
			}
			checkPlanSettingsDiagnostics(t, data.Diagnostics)
			checkPlanSettingsValues(t, data.State, dataSourceType, tc.enabled)
			checkPlanSettingsValues(t, data.State, dataSourceType, tc.effective)

			// Removing configured opt-ins sends false values and clears the allowlist.
			off = write(on, tc.config, tc.disabled, tc.disabled, tc.disabled)
			if tc.name == "application" {
				change := map[string]any{"vcs_connection_id": "dddddddd-dddd-4ddd-addd-dddddddddddd", "repo_url": "https://gitlab.example.com/group/app.git"}
				moved := maps.Clone(tc.config)
				maps.Copy(moved, change)
				moved["git_provider"] = "gitlab"
				write(off, moved, change, change, nil)
			}
		})
	}
}

type planSettingsTestProvider struct {
	NomatronProvider
	client *sdk.ClientWithResponses
}

func (p *planSettingsTestProvider) Configure(_ context.Context, _ provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	resp.ResourceData = p.client
	resp.DataSourceData = p.client
}

func nullPlanSettingsState(t *testing.T, state *tfprotov6.DynamicValue, typ tftypes.Type, groups ...map[string]any) *tfprotov6.DynamicValue {
	t.Helper()
	fields := planSettingsTestValues(t, state, typ)
	for _, group := range groups {
		for key := range group {
			fields[key] = tftypes.NewValue(fields[key].Type(), nil)
		}
	}
	value, err := tfprotov6.NewDynamicValue(typ, tftypes.NewValue(typ, fields))
	if err != nil {
		t.Fatal(err)
	}
	return &value
}

func planSettingsTestJSON(t *testing.T, fields map[string]any) *tfprotov6.DynamicValue {
	t.Helper()
	raw, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	return &tfprotov6.DynamicValue{JSON: raw}
}

func planSettingsTestValues(t *testing.T, value *tfprotov6.DynamicValue, typ tftypes.Type) map[string]tftypes.Value {
	t.Helper()
	decoded, err := value.Unmarshal(typ)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]tftypes.Value
	if err := decoded.As(&fields); err != nil {
		t.Fatal(err)
	}
	return fields
}

func checkPlanSettingsValues(t *testing.T, value *tfprotov6.DynamicValue, typ tftypes.Type, fields map[string]any) {
	t.Helper()
	got := planSettingsTestValues(t, value, typ)
	want := planSettingsTestValues(t, planSettingsTestJSON(t, fields), typ)
	for name := range fields {
		if !got[name].Equal(want[name]) {
			t.Errorf("%s is %s, want %s", name, got[name], want[name])
		}
	}
}

func checkPlanSettingsDiagnostics(t *testing.T, diags []*tfprotov6.Diagnostic) {
	t.Helper()
	for _, diag := range diags {
		if diag.Severity == tfprotov6.DiagnosticSeverityError {
			t.Fatalf("%s: %s", diag.Summary, diag.Detail)
		}
	}
}

func TestUpgradeApplicationState(t *testing.T) {
	ctx := t.Context()
	server := providerserver.NewProtocol6(New("test")())()
	schema, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	app := schema.ResourceSchemas["nomatron_application"]
	if app.Version != 1 {
		t.Fatal(app.Version)
	}
	result, err := server.UpgradeResourceState(ctx, &tfprotov6.UpgradeResourceStateRequest{TypeName: "nomatron_application", Version: 0, RawState: &tfprotov6.RawState{JSON: []byte(`{"id":"abc","slug":"app","vcs_github_id":"legacy"}`)}})
	if err != nil {
		t.Fatal(err)
	}
	checkPlanSettingsDiagnostics(t, result.Diagnostics)
	fields := planSettingsTestValues(t, result.UpgradedState, app.ValueType())
	if _, ok := fields["vcs_github_id"]; ok || !fields["vcs_connection_id"].IsNull() || !fields["id"].Equal(tftypes.NewValue(tftypes.String, "abc")) {
		t.Fatal(fields)
	}
}
