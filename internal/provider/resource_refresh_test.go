package provider

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"syscall"
	"testing"
	"testing/iotest"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/nomatronio/nomatron/pkg/api/sdk"
)

const apiNotFoundBody = `{"data":null,"meta":{"code":"NOT_FOUND","status":"error"},"errors":[{"code":"NOT_FOUND","message":"target was not found"}]}`

type resourceResponseCase struct {
	name, contentType, body, detail string
	status                          int
	gone, redirect, readOnly        bool
	transportError, bodyError       error
	nextStatus                      int
	nextBody                        string
}

func TestResourceRefreshAndDelete(t *testing.T) {
	const mappingID = "00000000-0000-4000-8000-000000000001"
	const credential = "credential.example.com"
	targets := []struct {
		name, readPath, deletePath string
		model                      any
		newResource                func() resource.Resource
		identifiers                []string
	}{
		{"VCS connection", "/organizations/example/vcs-connections/" + mappingID, "/organizations/example/vcs-connections/" + mappingID,
			vcsResourceModel{vcsConnectionModel: vcsConnectionModel{ID: types.StringValue(mappingID), OrgName: types.StringValue("example")}}, NewVCSConnectionResource, []string{mappingID}},
		{"freeze window", "/organizations/example/apps/app/environments/dev/freeze-windows", "/organizations/example/apps/app/environments/dev/freeze-windows/" + mappingID,
			freezeResourceModel{freezeWindowModel: freezeWindowModel{ID: types.StringValue(mappingID), OrgName: types.StringValue("example"), AppSlug: types.StringValue("app"), EnvironmentSlug: types.StringValue("dev")}}, NewEnvironmentFreezeWindowResource, []string{mappingID}},
		{"group", "/organizations/example/groups/platform", "/organizations/example/groups/platform",
			GroupResourceModel{OrgName: types.StringValue("example"), Name: types.StringValue("platform"), Metadata: types.MapNull(types.StringType)},
			NewGroupResource, []string{"example", "platform"}},
		{"group member", "/organizations/example/groups/platform/members", "/organizations/example/groups/platform/members/alice",
			GroupMemberResourceModel{
				ID: types.StringValue(buildGroupMemberID("example", "platform", "alice")), OrgName: types.StringValue("example"),
				GroupName: types.StringValue("platform"), Username: types.StringValue("alice"),
			},
			NewGroupMemberResource, []string{"example", "platform", "alice"}},
		{"organization member", "/organizations/example/members", "/organizations/example/members/alice",
			OrganizationMemberResourceModel{
				ID: types.StringValue(buildOrganizationMemberID("example", "alice")), OrgName: types.StringValue("example"),
				Username: types.StringValue("alice"),
			},
			NewOrganizationMemberResource, []string{"example", "alice"}},
		{"OIDC group mapping", "/auth/providers/example/group-mappings", "/auth/providers/group-mappings/" + mappingID,
			OIDCGroupMappingResourceModel{
				ID: types.StringValue(mappingID), ProviderSlug: types.StringValue("example"),
				ProviderID:    types.StringValue("00000000-0000-4000-8000-000000000002"),
				ExternalGroup: types.StringValue("engineering"), Role: types.StringValue("viewer"),
				Domain: types.StringValue("global"), Enabled: types.BoolValue(true),
			},
			NewOIDCGroupMappingResource, []string{mappingID}},
		{"user", "/users/alice", "/users/alice", UserResourceModel{Username: types.StringValue("alice"), Metadata: types.MapNull(types.StringType)},
			NewUserResource, []string{"alice"}},
	}
	cases := []resourceResponseCase{
		{name: "API 404", contentType: "application/json; charset=utf-8", body: apiNotFoundBody, status: 404, gone: true},
		{name: "API 404 with meta code", contentType: "application/json", body: `{"meta":{"code":"NOT_FOUND"}}`, status: 404, gone: true},
		{name: "API 404 with first error code", contentType: "application/json", body: `{"errors":[{"code":"NOT_FOUND"}]}`, status: 404, gone: true},
		{name: "empty 404", contentType: "application/json", status: 404, detail: "application/json"},
		{name: "plain text 404", contentType: "text/plain", body: "404 page not found", status: 404, detail: "404 page not found"},
		{name: "HTML 404", contentType: "text/html", body: "<html>Missing route</html>", status: 404, detail: "Missing route"},
		{name: "JSON 404 without code", contentType: "application/json", body: `{"errors":[{"message":"missing route"}]}`, status: 404, detail: "missing route"},
		{name: "JSON 404 with unrelated code", contentType: "application/json", body: `{"meta":{"code":"UNAUTHORIZED"},"errors":[{"message":"access denied"},{"code":"NOT_FOUND"}]}`, status: 404, detail: "access denied"},
		{name: "wrong content type with API body", contentType: "text/plain", body: apiNotFoundBody, status: 404, detail: "text/plain"},
		{name: "incomplete API 404", contentType: "application/json", body: apiNotFoundBody, status: 404, detail: "unexpected EOF", bodyError: io.ErrUnexpectedEOF},
		{name: "malformed 404", contentType: "application/json", body: apiNotFoundBody + "{}", status: 404, detail: "target was not found"},
		{name: "redirected 404", contentType: "application/json", body: apiNotFoundBody, status: 404, redirect: true, detail: "redirect"},
		{name: "bounded redacted 404", contentType: "text/plain", body: "route echoed " + credential + strings.Repeat("x", 1024) + "BODY_END", status: 404, detail: "route echoed [redacted]"},
		{name: "malformed success", contentType: "application/json", body: `{"data":`, status: 200, detail: "response"},
		{name: "500", contentType: "application/json", body: `{"errors":[{"message":"internal server error"}]}`, status: 500, detail: "internal server error"},
		{name: "401", contentType: "application/json", body: `{"errors":[{"message":"authentication required"}]}`, status: 401, detail: "authentication required"},
		{name: "403", contentType: "application/json", body: `{"errors":[{"message":"access denied for ` + credential + `","code":"NOT_FOUND"}]}`, status: 403, detail: "access denied"},
		{name: "503", contentType: "text/plain", body: "service unavailable", status: 503, detail: "service unavailable"},
		{name: "timeout", detail: "deadline exceeded", transportError: context.DeadlineExceeded},
		{name: "network error", detail: "connection refused", transportError: syscall.ECONNREFUSED},
	}

	for _, target := range targets {
		targetCases := append([]resourceResponseCase(nil), cases...)
		switch target.name {
		case "freeze window":
			targetCases = append(targetCases, resourceResponseCase{name: "missing from schedule", contentType: "application/json", body: `{"data":[]}`, status: 200, readOnly: true, detail: "did not include"})
		case "group member":
			targetCases = append(targetCases,
				resourceResponseCase{name: "existing member", contentType: "application/json", body: `{"data":[{"username":"alice"}]}`, status: 200, readOnly: true},
				resourceResponseCase{name: "member absent from list", contentType: "application/json", body: `{"data":[{"username":"bob"}]}`, status: 200, gone: true, readOnly: true},
				resourceResponseCase{name: "member lacks username", contentType: "application/json", body: `{"data":[{"username":"alice"},{"user_id":"00000000-0000-4000-8000-000000000001"}]}`, status: 200, detail: "server does not support include=users", readOnly: true},
				resourceResponseCase{name: "list of IDs", contentType: "application/json", body: `{"data":["00000000-0000-4000-8000-000000000001"]}`, status: 200, detail: "server does not support include=users", readOnly: true},
				resourceResponseCase{name: "redirected list", contentType: "application/json", body: `{"data":[]}`, status: 200, redirect: true, detail: "redirect", readOnly: true},
				resourceResponseCase{name: "incomplete list", contentType: "application/json", body: `{"data":[]}`, status: 200, detail: "unexpected EOF", bodyError: io.ErrUnexpectedEOF, readOnly: true},
			)
		case "organization member":
			targetCases = append(targetCases,
				resourceResponseCase{name: "member present in list", contentType: "application/json", body: `{"data":{"items":[{"username":"alice"}],"pagination":{"limit":0,"offset":0,"total":1}}}`, status: 200, readOnly: true},
				resourceResponseCase{name: "member absent from list", contentType: "application/json", body: `{"data":{"items":[]}}`, status: 200, gone: true, readOnly: true},
				resourceResponseCase{name: "redirected list", contentType: "application/json", body: `{"data":{"items":[]}}`, status: 200, redirect: true, detail: "redirect", readOnly: true},
				resourceResponseCase{name: "incomplete list", contentType: "application/json", body: `{"data":{"items":[]}}`, status: 200, detail: "unexpected EOF", bodyError: io.ErrUnexpectedEOF, readOnly: true},
				resourceResponseCase{name: "paginated list failure", contentType: "application/json", body: `{"data":{"items":[{"username":"bob"}],"pagination":{"limit":1,"offset":0,"total":2}}}`, status: 200, nextStatus: 500, nextBody: `{"errors":[{"message":"internal server error"}]}`, detail: "internal server error", readOnly: true},
				resourceResponseCase{name: "member absent after all pages", contentType: "application/json", body: `{"data":{"items":[{"username":"bob"}],"pagination":{"limit":1,"offset":0,"total":2}}}`, status: 200, nextStatus: 200, nextBody: `{"data":{"items":[{"username":"carol"}],"pagination":{"limit":1,"offset":1,"total":2}}}`, gone: true, readOnly: true},
				resourceResponseCase{name: "member present on later page", contentType: "application/json", body: `{"data":{"items":[{"username":"bob"}],"pagination":{"limit":1,"offset":0,"total":2}}}`, status: 200, nextStatus: 200, nextBody: `{"data":{"items":[{"username":"alice"}],"pagination":{"limit":1,"offset":1,"total":2}}}`, readOnly: true},
			)
		case "OIDC group mapping":
			targetCases = append(targetCases,
				resourceResponseCase{name: "mapping present in list", contentType: "application/json", body: `{"data":[{"id":"` + mappingID + `","provider_id":"00000000-0000-4000-8000-000000000002","external_group":"engineering","role":"viewer","domain":"global","enabled":true}]}`, status: 200, readOnly: true},
				resourceResponseCase{name: "mapping absent from list", contentType: "application/json", body: `{"data":[]}`, status: 200, gone: true, readOnly: true},
				resourceResponseCase{name: "redirected list", contentType: "application/json", body: `{"data":[]}`, status: 200, redirect: true, detail: "redirect", readOnly: true},
				resourceResponseCase{name: "incomplete list", contentType: "application/json", body: `{"data":[]}`, status: 200, detail: "unexpected EOF", bodyError: io.ErrUnexpectedEOF, readOnly: true},
			)
		}
		for _, tc := range targetCases {
			for _, method := range []string{http.MethodGet, http.MethodDelete} {
				if tc.readOnly && method != http.MethodGet {
					continue
				}
				t.Run(target.name+"/"+method+"/"+tc.name, func(t *testing.T) {
					requestPath := target.readPath
					if method == http.MethodDelete {
						requestPath = target.deletePath
					}

					httpClient := &http.Client{
						Transport: resourceTestTransport(func(req *http.Request) (*http.Response, error) {
							recorder := httptest.NewRecorder()
							if tc.redirect && req.URL.Path == "/redirected" {
								recorder.Header().Set("Content-Type", tc.contentType)
								recorder.WriteHeader(tc.status)
								_, _ = io.WriteString(recorder, tc.body)
							} else {
								if req.Method != method || req.URL.Path != requestPath {
									t.Errorf("unexpected request %s %s", req.Method, req.URL.Path)
								}
								if target.name == "group member" && method == http.MethodGet && req.URL.RawQuery != "include=users" {
									t.Errorf("expected include=users, got %q", req.URL.RawQuery)
								}
								if tc.transportError == context.DeadlineExceeded {
									<-req.Context().Done()
									return nil, req.Context().Err()
								}
								if tc.transportError != nil {
									return nil, tc.transportError
								}
								status, body := tc.status, tc.body
								if tc.nextStatus != 0 {
									if offset := req.URL.Query().Get("offset"); offset != "" && offset != "0" {
										status, body = tc.nextStatus, tc.nextBody
									}
								}
								if tc.redirect {
									recorder.Header().Set("Location", "/redirected")
									recorder.WriteHeader(http.StatusTemporaryRedirect)
								} else {
									recorder.Header().Set("Content-Type", tc.contentType)
									recorder.WriteHeader(status)
									_, _ = io.WriteString(recorder, body)
								}
							}
							rsp := recorder.Result()
							rsp.Request = req
							if tc.bodyError != nil {
								rsp.Body = io.NopCloser(io.MultiReader(rsp.Body, iotest.ErrReader(tc.bodyError)))
							}
							return rsp, nil
						}),
					}
					if tc.transportError == context.DeadlineExceeded {
						httpClient.Timeout = 10 * time.Millisecond
					}
					client, err := sdk.NewClientWithResponses("https://example.com", sdk.WithHTTPClient(httpClient), sdk.WithBearerToken(credential))
					if err != nil {
						t.Fatal(err)
					}

					r := target.newResource()
					var config resource.ConfigureResponse
					r.(resource.ResourceWithConfigure).Configure(t.Context(), resource.ConfigureRequest{ProviderData: client}, &config)
					if config.Diagnostics.HasError() {
						t.Fatal(config.Diagnostics)
					}
					var schema resource.SchemaResponse
					r.Schema(t.Context(), resource.SchemaRequest{}, &schema)
					state := tfsdk.State{Schema: schema.Schema}
					if diags := state.Set(t.Context(), target.model); diags.HasError() {
						t.Fatal(diags)
					}

					var hasError bool
					var details string
					if method == http.MethodGet {
						resp := resource.ReadResponse{State: state}
						r.Read(t.Context(), resource.ReadRequest{State: state}, &resp)
						hasError = resp.Diagnostics.HasError()
						for _, d := range resp.Diagnostics {
							details += d.Detail()
						}
						if tc.gone && !resp.State.Raw.IsNull() {
							t.Error("expected refresh to remove state")
						}
						if !tc.gone && !resp.State.Raw.Equal(state.Raw) {
							t.Error("refresh modified state")
						}
					} else {
						resp := resource.DeleteResponse{State: state}
						r.Delete(t.Context(), resource.DeleteRequest{State: state}, &resp)
						hasError = resp.Diagnostics.HasError()
						for _, d := range resp.Diagnostics {
							details += d.Detail()
						}
						if !tc.gone && !resp.State.Raw.Equal(state.Raw) {
							t.Error("failed delete modified state")
						}
					}
					wantError := tc.detail != ""
					if hasError != wantError {
						t.Errorf("expected error=%t, got %q", wantError, details)
					}
					if !wantError {
						return
					}
					want := append([]string{tc.detail}, target.identifiers...)
					if tc.status != 0 {
						want = append(want, fmt.Sprint(tc.status))
					}
					if tc.status == http.StatusNotFound {
						want = append(want, tc.contentType)
					}
					for _, part := range want {
						if !strings.Contains(details, part) {
							t.Errorf("expected %q in diagnostic %q", part, details)
						}
					}
					if strings.Contains(details, "BODY_END") {
						t.Error("diagnostic exceeded the body excerpt limit")
					}
					if strings.Contains(details, credential) {
						t.Error("diagnostic exposed the authorization credential")
					}
				})
			}
		}
	}
}

type resourceTestTransport func(*http.Request) (*http.Response, error)

func (f resourceTestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}
