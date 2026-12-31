package provider

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/nomatronio/nomatron/pkg/api/sdk"
)

func TestNewGroupMemberDataSource(t *testing.T) {
	t.Parallel()

	ds := NewGroupMemberDataSource()
	if ds == nil {
		t.Fatal("expected data source to be non-nil")
	}

	if _, ok := ds.(*GroupMemberDataSource); !ok {
		t.Fatalf("expected *GroupMemberDataSource, got %T", ds)
	}
}

func TestGroupMemberDataSource_Metadata(t *testing.T) {
	t.Parallel()

	ds := &GroupMemberDataSource{}
	req := datasource.MetadataRequest{ProviderTypeName: "nomatron"}
	var resp datasource.MetadataResponse

	ds.Metadata(context.Background(), req, &resp)

	if resp.TypeName != "nomatron_group_member" {
		t.Fatalf("expected type name %q, got %q", "nomatron_group_member", resp.TypeName)
	}
}

func TestGroupMemberDataSource_Schema(t *testing.T) {
	t.Parallel()

	ds := &GroupMemberDataSource{}
	var resp datasource.SchemaResponse

	ds.Schema(context.Background(), datasource.SchemaRequest{}, &resp)

	attrs := resp.Schema.Attributes

	assertDataSourceStringAttribute(t, attrs, "org_name", true, false, false)
	assertDataSourceStringAttribute(t, attrs, "group_name", true, false, false)
	assertDataSourceStringAttribute(t, attrs, "username", true, false, false)
}

func TestGroupMemberDataSource_ConfigureNilProviderData(t *testing.T) {
	t.Parallel()

	ds := &GroupMemberDataSource{}
	var resp datasource.ConfigureResponse

	ds.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: nil}, &resp)

	if ds.client != nil {
		t.Fatal("expected client to remain nil")
	}
	if resp.Diagnostics.HasError() {
		t.Fatalf("expected no diagnostics, got: %v", resp.Diagnostics)
	}
}

func TestGroupMemberDataSource_ConfigureWrongType(t *testing.T) {
	t.Parallel()

	ds := &GroupMemberDataSource{}
	var resp datasource.ConfigureResponse

	ds.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: "not-a-client"}, &resp)

	if !resp.Diagnostics.HasError() {
		t.Fatal("expected diagnostics error for wrong provider data type")
	}
	if ds.client != nil {
		t.Fatal("expected client to remain nil")
	}
}

func TestGroupMemberDataSource_ConfigureSetsClient(t *testing.T) {
	t.Parallel()

	client, err := sdk.NewClientWithResponses("http://localhost:4649/api/v1")
	if err != nil {
		t.Fatalf("failed to create sdk client: %v", err)
	}

	ds := &GroupMemberDataSource{}
	var resp datasource.ConfigureResponse

	ds.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: client}, &resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("expected no diagnostics, got: %v", resp.Diagnostics)
	}
	if ds.client != client {
		t.Fatal("expected configured client to be stored on data source")
	}
}

func TestGroupMemberDataSourceRead(t *testing.T) {
	for _, tc := range []struct {
		name, body, detail string
	}{
		{name: "present", body: `{"data":[{"username":"alice"}]}`},
		{name: "missing", body: `{"data":[]}`, detail: "member not found"},
		{name: "include unsupported", body: `{"data":[{}]}`, detail: "server does not support include=users"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client, err := sdk.NewClientWithResponses("https://example.com", sdk.WithHTTPClient(groupMemberTestHTTPClient{
				handler: func(w http.ResponseWriter, req *http.Request) {
					calls++
					if req.Method != http.MethodGet || req.URL.Path != "/organizations/example/groups/platform/members" || req.URL.RawQuery != "include=users" {
						t.Errorf("unexpected request %s %s", req.Method, req.URL.RequestURI())
					}
					w.Header().Set("Content-Type", "application/json")
					_, _ = io.WriteString(w, tc.body)
				},
			}))
			if err != nil {
				t.Fatal(err)
			}

			ds := &GroupMemberDataSource{client: client}
			var schema datasource.SchemaResponse
			ds.Schema(t.Context(), datasource.SchemaRequest{}, &schema)
			config := tfsdk.State{Schema: schema.Schema}
			model := GroupMemberDataSourceModel{
				OrgName: types.StringValue("example"), GroupName: types.StringValue("platform"), Username: types.StringValue("alice"),
			}
			if diags := config.Set(t.Context(), model); diags.HasError() {
				t.Fatal(diags)
			}
			req := datasource.ReadRequest{Config: tfsdk.Config{Schema: schema.Schema, Raw: config.Raw}}
			resp := datasource.ReadResponse{State: tfsdk.State{Schema: schema.Schema}}
			ds.Read(t.Context(), req, &resp)
			if calls != 1 {
				t.Errorf("expected one request, got %d", calls)
			}
			if tc.detail == "" {
				if resp.Diagnostics.HasError() || !resp.State.Raw.Equal(config.Raw) {
					t.Fatalf("expected configured membership in state, got %v", resp.Diagnostics)
				}
				return
			}
			if !resp.Diagnostics.HasError() || len(resp.Diagnostics) != 1 {
				t.Fatalf("expected one error, got %v", resp.Diagnostics)
			}
			detail := resp.Diagnostics[0].Detail()
			for _, part := range []string{tc.detail, "HTTP 200", `"example"`, `"platform"`, `"alice"`} {
				if !strings.Contains(detail, part) {
					t.Errorf("expected %q in diagnostic %q", part, detail)
				}
			}
		})
	}
}
