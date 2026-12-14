package provider

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-log/tflogtest"
	"github.com/nomatronio/nomatron/pkg/api/sdk"
)

func TestNewGroupMemberResource(t *testing.T) {
	t.Parallel()

	r := NewGroupMemberResource()
	if r == nil {
		t.Fatal("expected resource to be non-nil")
	}

	if _, ok := r.(*GroupMemberResource); !ok {
		t.Fatalf("expected *GroupMemberResource, got %T", r)
	}
}

func TestGroupMemberResource_Metadata(t *testing.T) {
	t.Parallel()

	r := &GroupMemberResource{}
	req := resource.MetadataRequest{ProviderTypeName: "nomatron"}
	resp := &resource.MetadataResponse{}

	r.Metadata(context.Background(), req, resp)

	if resp.TypeName != "nomatron_group_member" {
		t.Fatalf("expected type name %q, got %q", "nomatron_group_member", resp.TypeName)
	}
}

func TestGroupMemberResource_Schema(t *testing.T) {
	t.Parallel()

	r := &GroupMemberResource{}
	resp := &resource.SchemaResponse{}

	r.Schema(context.Background(), resource.SchemaRequest{}, resp)

	attrs := resp.Schema.Attributes

	assertResourceStringAttribute(t, attrs, "id", false, false, true, false)
	assertResourceStringAttribute(t, attrs, "org_name", true, false, false, false)
	assertResourceStringAttribute(t, attrs, "group_name", true, false, false, false)
	assertResourceStringAttribute(t, attrs, "username", true, false, false, false)
}

func TestGroupMemberResource_ConfigureNilProviderData(t *testing.T) {
	t.Parallel()

	r := &GroupMemberResource{}
	resp := &resource.ConfigureResponse{}

	r.Configure(context.Background(), resource.ConfigureRequest{ProviderData: nil}, resp)

	if r.client != nil {
		t.Fatal("expected client to remain nil")
	}
	if resp.Diagnostics.HasError() {
		t.Fatalf("expected no diagnostics, got: %v", resp.Diagnostics)
	}
}

func TestGroupMemberResource_ConfigureWrongType(t *testing.T) {
	t.Parallel()

	r := &GroupMemberResource{}
	resp := &resource.ConfigureResponse{}

	r.Configure(context.Background(), resource.ConfigureRequest{ProviderData: "not-a-client"}, resp)

	if !resp.Diagnostics.HasError() {
		t.Fatal("expected diagnostics error for wrong provider data type")
	}
	if r.client != nil {
		t.Fatal("expected client to remain nil")
	}
}

func TestBuildGroupMemberID(t *testing.T) {
	t.Parallel()

	got := buildGroupMemberID("platform", "admins", "jdoe")
	want := "group_name=admins&org_name=platform&username=jdoe"

	if got != want {
		t.Fatalf("unexpected id: got %q want %q", got, want)
	}
}

func TestParseGroupMemberID(t *testing.T) {
	t.Parallel()

	orgName, groupName, username, err := parseGroupMemberID("group_name=admins&org_name=platform&username=jdoe")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if orgName != "platform" || groupName != "admins" || username != "jdoe" {
		t.Fatalf("unexpected parsed values: %q %q %q", orgName, groupName, username)
	}
}

func TestParseGroupMemberID_Invalid(t *testing.T) {
	t.Parallel()

	if _, _, _, err := parseGroupMemberID("not-valid"); err == nil {
		t.Fatal("expected parse error")
	}
}

func TestGroupMemberResource_RefreshAndPlan(t *testing.T) {
	t.Parallel()

	const lookupEmail = "member@example.com"
	const userID = "00000000-0000-4000-8000-000000000001"
	const legacyMembers = `{"data":["` + userID + `"]}`
	const user = `{"data":{"id":"` + userID + `","username":"example-user","metadata":{"email":"` + lookupEmail + `"}}}`
	const lookupError = `{"errors":[{"message":"` + lookupEmail + `"}]}`

	tests := []struct {
		name         string
		listStatus   int
		listBody     string
		lookupStatus int
		lookupBody   string
		wantError    string
		wantAbsent   bool
	}{
		{name: "with usernames", listBody: `{"data":[{"username":"example-user","user_id":"` + userID + `"}]}`},
		{name: "different username", listBody: `{"data":[{"username":"Example-User","user_id":"` + userID + `"}]}`, wantAbsent: true},
		{name: "without usernames", listBody: legacyMembers, lookupStatus: http.StatusOK, lookupBody: user},
		{name: "member object without username", listBody: `{"data":[{"user_id":"` + userID + `"}]}`, lookupStatus: http.StatusOK, lookupBody: user},
		{name: "different user ID", listBody: `{"data":["00000000-0000-4000-8000-000000000002"]}`, lookupStatus: http.StatusOK, lookupBody: user, wantAbsent: true},
		{name: "empty list", listBody: `{"data":[]}`, wantAbsent: true},
		{name: "null empty list", listBody: `{"data":null}`, wantAbsent: true},
		{name: "missing list", listBody: `{}`, wantError: "invalid group member list"},
		{name: "invalid entry", listBody: `{"data":[{"email":"` + lookupEmail + `"}]}`, wantError: "invalid group member list"},
		{name: "list 404", listStatus: http.StatusNotFound, listBody: lookupError, wantError: "404"},
		{name: "user 404", listBody: legacyMembers, lookupStatus: http.StatusNotFound, lookupBody: lookupError, wantError: "configured username was not found"},
		{name: "lookup forbidden", listBody: legacyMembers, lookupStatus: http.StatusForbidden, lookupBody: lookupError, wantError: "403"},
		{name: "lookup missing ID", listBody: legacyMembers, lookupStatus: http.StatusOK, lookupBody: `{"data":{"email":"` + lookupEmail + `"}}`, wantError: "valid user ID"},
		{name: "oversized member list", listBody: `{"data":[]}` + strings.Repeat(" ", 8<<20), wantError: "size limit"},
		{name: "oversized user lookup", listBody: legacyMembers, lookupStatus: http.StatusOK, lookupBody: user + strings.Repeat(" ", 8<<20), wantError: "size limit"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logs bytes.Buffer
			ctx := tflogtest.RootLogger(t.Context(), &logs)
			const requestMarker = "X-Example-Client"
			var lookups int
			client, err := sdk.NewClientWithResponses("https://example.com",
				sdk.WithRequestEditorFn(func(_ context.Context, req *http.Request) error {
					req.Header.Set(requestMarker, "example")
					return nil
				}),
				sdk.WithHTTPClient(groupMemberTestHTTPClient{handler: func(w http.ResponseWriter, req *http.Request) {
					if req.Header.Get(requestMarker) != "example" || req.Method != http.MethodGet {
						t.Fatal("expected GET from the configured client")
					}

					w.Header().Set("Content-Type", "application/json")
					switch req.URL.Path {
					case "/organizations/example/groups/platform/members":
						if req.URL.Query().Get("include") != "users" {
							t.Error("expected include=users")
						}
						if tt.listStatus != 0 {
							w.WriteHeader(tt.listStatus)
						}
						_, _ = io.WriteString(w, tt.listBody)
					case "/users/example-user":
						lookups++
						if tt.lookupStatus == 0 {
							t.Fatal("unexpected user lookup")
						}
						w.WriteHeader(tt.lookupStatus)
						_, _ = io.WriteString(w, tt.lookupBody)
					default:
						t.Fatal("unexpected request path")
					}
				}}))
			if err != nil {
				t.Fatal(err)
			}

			r := &GroupMemberResource{client: client}
			state := groupMemberTestState(t, r)
			stateType := state.Raw.Type()
			currentState, err := tfprotov6.NewDynamicValue(stateType, state.Raw)
			if err != nil {
				t.Fatal(err)
			}

			server := providerserver.NewProtocol6(&groupMemberTestProvider{member: r})()
			const typeName = "nomatron_group_member"
			refreshed, err := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{
				TypeName:     typeName,
				CurrentState: &currentState,
			})
			if err != nil {
				t.Fatal(err)
			}
			if (lookups == 1) != (tt.lookupStatus != 0) || lookups > 1 {
				t.Errorf("unexpected user lookup count: %d", lookups)
			}

			var details []string
			for _, diagnostic := range refreshed.Diagnostics {
				details = append(details, diagnostic.Summary, diagnostic.Detail)
			}
			diagnostics := strings.Join(details, "\n")
			if tt.wantError == "" && len(details) != 0 {
				t.Errorf("unexpected read diagnostics: %s", diagnostics)
			}
			if tt.wantError != "" && !strings.Contains(diagnostics, tt.wantError) {
				t.Errorf("expected diagnostic containing %q, got %q", tt.wantError, diagnostics)
			}

			refreshedValue, err := refreshed.NewState.Unmarshal(stateType)
			if err != nil {
				t.Fatal(err)
			}
			switch {
			case tt.wantAbsent:
				if !refreshedValue.IsNull() {
					t.Error("expected a confirmed missing member to be removed from state")
				}
			case !refreshedValue.Equal(state.Raw):
				t.Error("expected refresh to preserve the existing state")
			case tt.wantError == "" && len(details) == 0:
				config := state
				if diags := config.SetAttribute(ctx, path.Root("id"), types.StringNull()); diags.HasError() {
					t.Fatal(diags)
				}
				configValue, err := tfprotov6.NewDynamicValue(stateType, config.Raw)
				if err != nil {
					t.Fatal(err)
				}
				plan, err := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
					TypeName:         typeName,
					PriorState:       refreshed.NewState,
					ProposedNewState: &currentState,
					Config:           &configValue,
				})
				if err != nil {
					t.Fatal(err)
				}
				if len(plan.Diagnostics) != 0 || len(plan.RequiresReplace) != 0 {
					t.Fatalf("unexpected plan diagnostics or replacement: %v %v", plan.Diagnostics, plan.RequiresReplace)
				}
				planned, err := plan.PlannedState.Unmarshal(stateType)
				if err != nil {
					t.Fatal(err)
				}
				if !planned.Equal(state.Raw) {
					t.Error("expected a no-op plan")
				}
			}

			for _, privateValue := range []string{lookupEmail, userID} {
				if strings.Contains(logs.String(), privateValue) || strings.Contains(diagnostics, privateValue) {
					t.Error("API response data appeared in logs or diagnostics")
				}
			}
		})
	}
}

func TestGroupMemberResource_Delete404(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		listStatus int
		listBody   string
		wantError  bool
	}{
		{name: "membership absent", listStatus: http.StatusOK, listBody: `{"data":[]}`},
		{name: "membership present", listStatus: http.StatusOK, listBody: `{"data":[{"username":"example-user"}]}`, wantError: true},
		{name: "parent missing", listStatus: http.StatusNotFound, wantError: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			const membersPath = "/organizations/example/groups/platform/members"
			var listed bool
			client, err := sdk.NewClientWithResponses("https://example.com", sdk.WithHTTPClient(groupMemberTestHTTPClient{
				handler: func(w http.ResponseWriter, req *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					switch {
					case req.Method == http.MethodDelete && req.URL.Path == membersPath+"/example-user":
						w.WriteHeader(http.StatusNotFound)
						_, _ = io.WriteString(w, `{"errors":[{"message":"Member or group not found"}]}`)
					case req.Method == http.MethodGet && req.URL.Path == membersPath:
						listed = true
						w.WriteHeader(tt.listStatus)
						_, _ = io.WriteString(w, tt.listBody)
					default:
						t.Fatal("unexpected request")
					}
				},
			}))
			if err != nil {
				t.Fatal(err)
			}

			r := &GroupMemberResource{client: client}
			state := groupMemberTestState(t, r)
			var response resource.DeleteResponse
			r.Delete(t.Context(), resource.DeleteRequest{State: state}, &response)
			if !listed || response.Diagnostics.HasError() != tt.wantError {
				t.Errorf("expected membership confirmation and error=%t, got listed=%t and %v", tt.wantError, listed, response.Diagnostics)
			}
		})
	}
}

type groupMemberTestProvider struct {
	NomatronProvider
	member *GroupMemberResource
}

func (p *groupMemberTestProvider) Resources(context.Context) []func() resource.Resource {
	return []func() resource.Resource{func() resource.Resource { return p.member }}
}

func groupMemberTestState(t *testing.T, r *GroupMemberResource) tfsdk.State {
	t.Helper()

	var schema resource.SchemaResponse
	r.Schema(t.Context(), resource.SchemaRequest{}, &schema)
	state := tfsdk.State{Schema: schema.Schema}
	if diags := state.Set(t.Context(), GroupMemberResourceModel{
		ID:        types.StringValue(buildGroupMemberID("example", "platform", "example-user")),
		OrgName:   types.StringValue("example"),
		GroupName: types.StringValue("platform"),
		Username:  types.StringValue("example-user"),
	}); diags.HasError() {
		t.Fatal(diags)
	}
	return state
}

// Run the handler in-process so the SDK request can be tested without a listener.
type groupMemberTestHTTPClient struct {
	handler http.HandlerFunc
}

func (c groupMemberTestHTTPClient) Do(req *http.Request) (*http.Response, error) {
	recorder := httptest.NewRecorder()
	c.handler(recorder, req)
	return recorder.Result(), nil
}
