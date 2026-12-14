package provider

import (
	"context"
	"errors"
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

func TestGroupMemberNotFoundError(t *testing.T) {
	t.Parallel()

	err := &groupMemberNotFoundError{orgName: "platform", groupName: "admins", username: "jdoe"}
	if !isGroupMemberNotFound(err) {
		t.Fatal("expected groupMemberNotFoundError to be recognized")
	}
	if isGroupMemberNotFound(errors.New("other")) {
		t.Fatal("expected non-group-member error to be ignored")
	}
}

func TestGroupMemberExists(t *testing.T) {
	t.Parallel()

	const members = `{"data":[{"user_id":"00000000-0000-4000-8000-000000000001","username":"alice"}]}`
	const legacyMembers = `{"data":["00000000-0000-4000-8000-000000000001"]}`

	tests := []struct {
		name         string
		username     string
		status       int
		body         string
		wantExists   bool
		wantNotFound bool
		wantError    string
	}{
		{name: "present", username: "alice", status: http.StatusOK, body: members, wantExists: true},
		{name: "absent", username: "bob", status: http.StatusOK, body: members, wantNotFound: true},
		{name: "case sensitivity", username: "Alice", status: http.StatusOK, body: members, wantNotFound: true},
		{name: "unknown group", username: "alice", status: http.StatusNotFound, body: `{"error":"group not found"}`, wantNotFound: true},
		{name: "empty list", username: "alice", status: http.StatusOK, body: `{"data":[]}`, wantNotFound: true},
		{
			name:      "unexpected status",
			username:  "alice",
			status:    http.StatusInternalServerError,
			body:      `{"error":"internal server error"}`,
			wantError: `expected 200 response when listing members for group "platform" in organization "example", got 500 Internal Server Error`,
		},
		{
			name:      "unsupported include option",
			username:  "alice",
			status:    http.StatusOK,
			body:      legacyMembers,
			wantError: "include=users",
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

			exists, err := groupMemberExists(t.Context(), client, "example", "platform", tt.username)
			if exists != tt.wantExists {
				t.Errorf("expected exists=%t, got %t (error: %v)", tt.wantExists, exists, err)
			}
			if isGroupMemberNotFound(err) != tt.wantNotFound {
				t.Errorf("expected not-found error=%t, got %v", tt.wantNotFound, err)
			}
			switch {
			case tt.wantError != "":
				if err == nil || !strings.Contains(err.Error(), tt.wantError) {
					t.Errorf("expected error containing %q, got %v", tt.wantError, err)
				}
			case !tt.wantNotFound && err != nil:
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
	return recorder.Result(), nil
}
