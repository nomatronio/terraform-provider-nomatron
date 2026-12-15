package provider

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"syscall"
	"testing"
	"testing/iotest"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/nomatronio/nomatron/pkg/api/sdk"
)

const refreshUser = "alice"
const refreshGroup = "admins"
const refreshOrg = "example"
const refreshServerMessage = "server rejected the request"

func TestResourceRefreshGroupUserAndMembership(t *testing.T) {
	resources := []struct {
		name   string
		make   func(*sdk.ClientWithResponses) resource.Resource
		model  any
		path   string
		query  string
		idents []string
	}{
		{
			name: "group",
			make: func(c *sdk.ClientWithResponses) resource.Resource { return &GroupResource{client: c} },
			model: GroupResourceModel{
				ID: types.StringValue("group-id"), OrgName: types.StringValue(refreshOrg), Name: types.StringValue(refreshGroup),
				Metadata: types.MapNull(types.StringType),
			},
			path: "/organizations/example/groups/admins", idents: []string{refreshGroup, refreshOrg},
		},
		{
			name: "user",
			make: func(c *sdk.ClientWithResponses) resource.Resource { return &UserResource{client: c} },
			model: UserResourceModel{
				ID: types.StringValue("user-id"), Username: types.StringValue(refreshUser), Metadata: types.MapNull(types.StringType),
			},
			path: "/users/alice", idents: []string{refreshUser},
		},
		{
			name: "group member",
			make: func(c *sdk.ClientWithResponses) resource.Resource { return &GroupMemberResource{client: c} },
			model: GroupMemberResourceModel{
				ID:      types.StringValue(buildGroupMemberID(refreshOrg, refreshGroup, refreshUser)),
				OrgName: types.StringValue(refreshOrg), GroupName: types.StringValue(refreshGroup), Username: types.StringValue(refreshUser),
			},
			path: "/organizations/example/groups/admins/members", query: "include=users", idents: []string{refreshUser, refreshGroup, refreshOrg},
		},
	}

	cases := []struct {
		name       string
		status     int
		body       string
		want       string
		remove     bool
		memberOnly bool
	}{
		{name: "404", status: http.StatusNotFound, remove: true},
		{name: "401", status: http.StatusUnauthorized, body: refreshErrorBody(), want: refreshServerMessage},
		{name: "403", status: http.StatusForbidden, body: refreshErrorBody(), want: refreshServerMessage},
		{name: "500", status: http.StatusInternalServerError, body: refreshErrorBody(), want: refreshServerMessage},
		{name: "503", status: http.StatusServiceUnavailable, body: refreshErrorBody(), want: refreshServerMessage},
		{name: "timeout", want: "deadline exceeded"},
		{name: "network error", want: "connection refused"},
		{name: "malformed success", status: http.StatusOK, body: `{"data":`, want: "decode"},
		{name: "interrupted 404", status: http.StatusNotFound, want: "unexpected EOF"},
		{name: "redirected 404", status: http.StatusNotFound, want: "redirect"},
		{name: "malformed 404", status: http.StatusNotFound, body: `{"errors":`, want: "decode"},
		{name: "present member", status: http.StatusOK, body: `{"data":[{"username":"alice"}]}`, memberOnly: true},
		{name: "absent member", status: http.StatusOK, body: `{"data":[]}`, want: "not found", memberOnly: true},
		{name: "missing member list", status: http.StatusOK, body: `{"data":null}`, want: "server does not support include=users", memberOnly: true},
		{name: "missing usernames", status: http.StatusOK, body: `{"data":[{"user_id":"member-id"}]}`, want: "server does not support include=users", memberOnly: true},
		{name: "partial usernames", status: http.StatusOK, body: `{"data":[{"username":"alice"},{"user_id":"member-id"}]}`, want: "server does not support include=users", memberOnly: true},
	}

	for _, res := range resources {
		t.Run(res.name, func(t *testing.T) {
			for _, tc := range cases {
				if tc.memberOnly && res.query == "" {
					continue
				}
				t.Run(tc.name, func(t *testing.T) {
					ctx := t.Context()
					if tc.name == "timeout" {
						timeoutContext, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
						t.Cleanup(cancel)
						ctx = timeoutContext
					}

					calls := 0
					client := refreshTestClient(t, func(req *http.Request) (*http.Response, error) {
						calls++
						isRedirectTarget := tc.name == "redirected 404" && calls == 2 && req.URL.Path == "/elsewhere"
						if !isRedirectTarget && (req.Method != http.MethodGet || req.URL.Path != res.path || req.URL.RawQuery != res.query) {
							t.Errorf("unexpected request: %s %s", req.Method, req.URL.RequestURI())
						}
						switch tc.name {
						case "timeout":
							<-req.Context().Done()
							return nil, req.Context().Err()
						case "network error":
							return nil, &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}
						}
						switch tc.name {
						case "interrupted 404":
							rsp := refreshHTTPResponse(req, tc.status, tc.body)
							rsp.Body = io.NopCloser(iotest.ErrReader(io.ErrUnexpectedEOF))
							return rsp, nil
						case "redirected 404":
							if req.URL.Path != "/elsewhere" {
								rsp := refreshHTTPResponse(req, http.StatusFound, "")
								rsp.Header.Set("Location", "/elsewhere")
								return rsp, nil
							}
						}
						return refreshHTTPResponse(req, tc.status, tc.body), nil
					})

					r := res.make(client)
					state := refreshTestState(t, r, res.model)
					resp := resource.ReadResponse{State: state}
					r.Read(ctx, resource.ReadRequest{State: state}, &resp)

					wantCalls := 1
					if tc.name == "redirected 404" {
						wantCalls = 2
					}
					if calls != wantCalls {
						t.Errorf("expected %d API requests, got %d", wantCalls, calls)
					}
					if resp.State.Raw.IsNull() != tc.remove || (!tc.remove && !resp.State.Raw.Equal(state.Raw)) {
						t.Errorf("unexpected state after refresh (want removed=%t): %s", tc.remove, resp.State.Raw)
					}
					if tc.want == "" {
						if resp.Diagnostics.HasError() {
							t.Fatalf("unexpected refresh diagnostics: %v", resp.Diagnostics)
						}
						return
					}
					if !resp.Diagnostics.HasError() {
						t.Fatalf("expected a refresh error containing %q", tc.want)
					}
					want := append([]string{tc.want}, res.idents...)
					if tc.status != 0 {
						want = append(want, fmt.Sprint(tc.status))
					}
					for _, part := range want {
						if !strings.Contains(resp.Diagnostics.Errors()[0].Detail(), part) {
							t.Errorf("diagnostic lacks %q: %v", part, resp.Diagnostics)
						}
					}
				})
			}

			t.Run("delete 404", func(t *testing.T) {
				client := refreshTestClient(t, func(req *http.Request) (*http.Response, error) {
					if req.Method != http.MethodDelete {
						t.Errorf("expected DELETE, got %s", req.Method)
					}
					return refreshHTTPResponse(req, http.StatusNotFound, ""), nil
				})
				r := res.make(client)
				state := refreshTestState(t, r, res.model)
				resp := resource.DeleteResponse{State: state}
				r.Delete(t.Context(), resource.DeleteRequest{State: state}, &resp)
				if resp.Diagnostics.HasError() {
					t.Fatalf("unexpected delete diagnostics: %v", resp.Diagnostics)
				}
			})
		})
	}
}

func refreshErrorBody() string {
	return `{"errors":[{"message":"` + refreshServerMessage + `"}]}`
}

type refreshRoundTripper func(*http.Request) (*http.Response, error)

func (f refreshRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func refreshTestClient(t *testing.T, transport refreshRoundTripper) *sdk.ClientWithResponses {
	t.Helper()
	client, err := sdk.NewClientWithResponses("https://example.com", sdk.WithHTTPClient(&http.Client{Transport: transport}))
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func refreshHTTPResponse(req *http.Request, status int, body string) *http.Response {
	recorder := httptest.NewRecorder()
	if body != "" {
		recorder.Header().Set("Content-Type", "application/json")
	}
	recorder.WriteHeader(status)
	_, _ = io.WriteString(recorder, body)
	resp := recorder.Result()
	resp.Request = req
	return resp
}

func refreshTestState(t *testing.T, r resource.Resource, model any) tfsdk.State {
	t.Helper()
	var schema resource.SchemaResponse
	r.Schema(t.Context(), resource.SchemaRequest{}, &schema)
	state := tfsdk.State{Schema: schema.Schema}
	if diags := state.Set(t.Context(), model); diags.HasError() {
		t.Fatalf("setting test state: %v", diags)
	}
	return state
}

func TestRemainingResourcesOnNotFoundAndForbidden(t *testing.T) {
	const id = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	fixtures := map[string]map[string]string{
		"approval_policy":                     {"org_name": "example", "app_slug": "app"},
		"application":                         {"org_name": "example", "slug": "app"},
		"connectivity_agent":                  {"id": id},
		"environment":                         {"org_name": "example", "app_slug": "app", "slug": "dev"},
		"github_app_integration":              {"name": "example"},
		"job":                                 {"org_name": "example", "app_slug": "app", "slug": "job"},
		"nomad_cluster":                       {"name": "example"},
		"oidc_group_mapping":                  {"id": id, "provider_slug": "example"},
		"oidc_provider":                       {"slug": "example"},
		"organization":                        {"name": "example"},
		"organization_github_app_integration": {"org_name": "example", "name": "example"},
		"organization_member":                 {"id": buildOrganizationMemberID("example", "alice")},
		"organization_nomad_cluster":          {"org_name": "example", "name": "example"},
		"role":                                {"name": "viewer"},
		"role_assignment":                     {"id": buildRoleAssignmentID("alice", "viewer", "example")},
		"service_account":                     {"id": id},
		"variable":                            {"id": id, "scope": variableScopeGlobal},
	}

	for _, newResource := range (&NomatronProvider{}).Resources(t.Context()) {
		r := newResource()
		var metadata resource.MetadataResponse
		r.Metadata(t.Context(), resource.MetadataRequest{}, &metadata)
		name := strings.TrimPrefix(metadata.TypeName, "_")
		switch name {
		case "group", "group_member", "user":
			continue // Covered by TestResourceRefreshGroupUserAndMembership.
		}
		attrs, ok := fixtures[name]
		if !ok {
			t.Errorf("missing refresh fixture for %q", name)
			continue
		}

		t.Run(name, func(t *testing.T) {
			var schema resource.SchemaResponse
			r.Schema(t.Context(), resource.SchemaRequest{}, &schema)
			state := tfsdk.State{Schema: schema.Schema}
			state.RemoveResource(t.Context())
			for key, value := range attrs {
				if diags := state.SetAttribute(t.Context(), path.Root(key), types.StringValue(value)); diags.HasError() {
					t.Fatalf("setting %q in test state: %v", key, diags)
				}
			}
			if name == "approval_policy" {
				diags := state.SetAttribute(t.Context(), path.Root("default_rule").AtName("required_approvals"), types.Int64Value(0))
				if diags.HasError() {
					t.Fatalf("setting default rule in test state: %v", diags)
				}
			}

			for _, status := range []int{http.StatusNotFound, http.StatusForbidden} {
				t.Run(http.StatusText(status), func(t *testing.T) {
					client := refreshTestClient(t, func(req *http.Request) (*http.Response, error) {
						return refreshHTTPResponse(req, status, refreshErrorBody()), nil
					})
					var configure resource.ConfigureResponse
					r.(resource.ResourceWithConfigure).Configure(t.Context(), resource.ConfigureRequest{ProviderData: client}, &configure)
					if configure.Diagnostics.HasError() {
						t.Fatal(configure.Diagnostics)
					}

					if name != "role_assignment" {
						resp := resource.ReadResponse{State: state}
						r.Read(t.Context(), resource.ReadRequest{State: state}, &resp)
						if status == http.StatusNotFound {
							if !resp.State.Raw.IsNull() || resp.Diagnostics.HasError() {
								t.Errorf("expected a 404 to clear state successfully: %v", resp.Diagnostics)
							}
						} else if !resp.State.Raw.Equal(state.Raw) || !resp.Diagnostics.HasError() ||
							!strings.Contains(resp.Diagnostics.Errors()[0].Detail(), refreshServerMessage) {
							t.Errorf("expected a 403 to keep state and report the server error: %v", resp.Diagnostics)
						}
					}

					resp := resource.DeleteResponse{State: state}
					r.Delete(t.Context(), resource.DeleteRequest{State: state}, &resp)
					if resp.Diagnostics.HasError() != (status == http.StatusForbidden) {
						t.Errorf("unexpected delete result for HTTP %d: %v", status, resp.Diagnostics)
					}
				})
			}
		})
	}
}

func TestAPIErrorRedactsReflectedAuthorization(t *testing.T) {
	reflectedValue := t.Name()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://example.com", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+reflectedValue)

	rsp := refreshHTTPResponse(req, http.StatusForbidden, fmt.Sprintf(`{"errors":[{"message":"rejected %s"}]}`, reflectedValue))
	_, err = readAPIResponse(rsp, nil, "user", http.StatusOK)
	if err == nil || !strings.Contains(err.Error(), "rejected [redacted]") || strings.Contains(err.Error(), reflectedValue) {
		t.Fatal("expected a forbidden response with the reflected value redacted")
	}
}
