package provider

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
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

func TestReadGroupMember(t *testing.T) {
	t.Parallel()

	const members = `{"data":[{"user_id":"00000000-0000-4000-8000-000000000001","username":"alice"}]}`
	const legacyMembers = `{"data":["00000000-0000-4000-8000-000000000001"]}`

	tests := []struct {
		name            string
		username        string
		status          int
		body            string
		wantAPINotFound bool
		wantError       string
	}{
		{name: "present", username: "alice", status: http.StatusOK, body: members},
		{name: "absent", username: "bob", status: http.StatusOK, body: members, wantError: "member not found"},
		{name: "case sensitivity", username: "Alice", status: http.StatusOK, body: members, wantError: "member not found"},
		{name: "unknown group", username: "alice", status: http.StatusNotFound, body: apiNotFoundBody, wantAPINotFound: true, wantError: "target was not found"},
		{name: "empty list", username: "alice", status: http.StatusOK, body: `{"data":[]}`, wantError: "member not found"},
		{
			name:      "unexpected status",
			username:  "alice",
			status:    http.StatusInternalServerError,
			body:      `{"error":"internal server error"}`,
			wantError: "internal server error",
		},
		{
			name:      "unsupported include option",
			username:  "alice",
			status:    http.StatusOK,
			body:      legacyMembers,
			wantError: "server does not support include=users",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, err := sdk.NewClientWithResponses("https://example.com", sdk.WithHTTPClient(groupMemberTestHTTPClient{
				handler: func(w http.ResponseWriter, req *http.Request) {
					if req.Method != http.MethodGet || req.URL.Path != "/organizations/example/groups/platform/members" {
						t.Errorf("unexpected request: %s %s", req.Method, req.URL.Path)
					}
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(tt.status)

					body := tt.body
					if include := req.URL.Query().Get("include"); include != "users" {
						t.Errorf("expected include=users, got include=%q", include)
						if body == members {
							body = legacyMembers
						}
					}
					if _, err := io.WriteString(w, body); err != nil {
						t.Errorf("failed to write response: %v", err)
					}
				},
			}))
			if err != nil {
				t.Fatalf("failed to create client: %v", err)
			}

			err = readGroupMember(t.Context(), client, "example", "platform", tt.username)
			if isAPINotFound(err) != tt.wantAPINotFound {
				t.Errorf("expected confirmed API not-found error=%t, got %v", tt.wantAPINotFound, err)
			}
			if isCompleteListMiss(err) != strings.Contains(tt.wantError, "member not found") {
				t.Errorf("expected complete list miss=%t, got %v", strings.Contains(tt.wantError, "member not found"), err)
			}
			switch {
			case tt.wantError != "":
				if err == nil || !strings.Contains(err.Error(), tt.wantError) {
					t.Errorf("expected error containing %q, got %v", tt.wantError, err)
				}
			case err != nil:
				t.Errorf("expected no error, got %v", err)
			}
		})
	}
}

// Run the handler in-process so the SDK request can be tested without a listener.
type groupMemberTestHTTPClient struct {
	handler http.HandlerFunc
}

func (c groupMemberTestHTTPClient) Do(req *http.Request) (*http.Response, error) {
	recorder := httptest.NewRecorder()
	c.handler(recorder, req)
	rsp := recorder.Result()
	rsp.Request = req
	return rsp, nil
}
