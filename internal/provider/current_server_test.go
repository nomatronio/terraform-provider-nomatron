package provider

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	helperresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/nomatronio/nomatron/pkg/api/sdk"
)

const connectionTestID = "cccccccc-cccc-4ccc-accc-cccccccccccc"

func TestVCSConnectionContract(t *testing.T) {
	ctx := t.Context()
	var rs resource.SchemaResponse
	var ds datasource.SchemaResponse
	NewVCSConnectionResource().Schema(ctx, resource.SchemaRequest{}, &rs)
	NewVCSConnectionDataSource().Schema(ctx, datasource.SchemaRequest{}, &ds)
	for _, key := range []string{"token", "ssh_private_key", "client_secret", "oauth_client_id", "webhook_secret", "tls_ca_bundle_pem"} {
		a := rs.Schema.Attributes[key].(schema.StringAttribute)
		if !a.WriteOnly || !a.Sensitive || !a.Optional || ds.Schema.Attributes[key] != nil {
			t.Fatalf("unsafe attribute %s", key)
		}
	}
	for _, k := range []string{"name", "git_provider", "auth_type"} {
		assertResourceStringAttribute(t, rs.Schema.Attributes, k, true, false, false, false)
		assertDataSourceStringAttribute(t, ds.Schema.Attributes, k, false, false, true)
	}
	assertDataSourceStringAttribute(t, ds.Schema.Attributes, "id", true, false, false)
	old := vcsResourceModel{vcsConnectionModel: vcsConnectionModel{Name: types.StringValue("main"), GitProvider: types.StringValue("git"), AuthType: types.StringValue("ssh_key"), BaseURL: types.StringValue("https://example.com")}}
	creds := vcsCredentials{SSHPrivateKey: types.StringValue("private"), WebhookSecret: types.StringValue("hook")}
	body := old.createBody(creds)
	if body.Provider != "git" || body.AuthType != "ssh_key" || *body.SshPrivateKey != "private" || body.Token != nil || *body.WebhookSecret != "hook" {
		t.Fatal("incorrect generic Git request")
	}
	plan := old
	plan.Name = types.StringValue("renamed")
	plan.BaseURL = types.StringNull()
	update := plan.updateBody(old, creds)
	if *update.Name != "renamed" || *update.BaseUrl != "" || update.SshPrivateKey != nil || update.WebhookSecret != nil {
		t.Fatal("rename should leave credentials alone")
	}
	plan.CredentialsVersion = types.Int64Value(2)
	update = plan.updateBody(old, creds)
	if *update.SshPrivateKey != "private" || *update.WebhookSecret != "hook" {
		t.Fatal("rotation did not send credentials")
	}
	w := httptest.NewRecorder()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(400)
	_, _ = w.WriteString(`{"errors":[{"message":"private"}]}`)
	if err := plan.writeResult(w.Result(), nil, 201); err == nil || strings.Contains(err.Error(), "private") {
		t.Fatal("unsafe diagnostic")
	}
	auth := "github_app"
	if err := plan.setConnection(sdk.VCSConnection{Id: uuid.MustParse(connectionTestID), Name: "existing", Provider: sdk.Github, AuthType: &auth, Scope: "global"}); err != nil || plan.GitProvider.ValueString() != "github" || plan.ID.ValueString() != connectionTestID || !plan.OrgID.IsNull() {
		t.Fatal("incorrect metadata", err)
	}
}

func TestFreezeWindowContract(t *testing.T) {
	ctx := t.Context()
	var rs resource.SchemaResponse
	var ds datasource.SchemaResponse
	NewEnvironmentFreezeWindowResource().Schema(ctx, resource.SchemaRequest{}, &rs)
	NewEnvironmentFreezeWindowDataSource().Schema(ctx, datasource.SchemaRequest{}, &ds)
	for _, key := range []string{"org_name", "app_slug", "environment_slug", "starts_at", "ends_at", "name"} {
		assertResourceStringAttribute(t, rs.Schema.Attributes, key, true, false, false, false)
		scope := key == "org_name" || key == "app_slug" || key == "environment_slug"
		assertDataSourceStringAttribute(t, ds.Schema.Attributes, key, scope, false, !scope)
	}
	assertDataSourceStringAttribute(t, ds.Schema.Attributes, "id", true, false, false)
	plan := freezeResourceModel{Reason: types.StringValue("Maintenance finished"), freezeWindowModel: freezeWindowModel{Name: types.StringValue("maintenance"), StartsAt: types.StringValue("2030-01-01T12:00:00.1234567+02:00"), EndsAt: types.StringValue("2030-01-02T12:00:00Z")}}
	b, err := plan.createBody()
	if err != nil || b.Name != "maintenance" || b.Description != nil {
		t.Fatal(err)
	}
	put, err := plan.replaceBody()
	if err != nil || *put.Reason != plan.Reason.ValueString() || !put.StartsAt.Equal(b.StartsAt) {
		t.Fatal(err)
	}
	start := plan.StartsAt
	err = plan.setWindow(sdk.EnvironmentFreezeWindow{Id: uuid.MustParse(connectionTestID), EnvironmentId: uuid.New(), Name: b.Name, StartsAt: b.StartsAt.UTC().Truncate(time.Microsecond), EndsAt: b.EndsAt, CreatedByType: "user"})
	if err != nil || !plan.StartsAt.Equal(start) || plan.CreatedByType.ValueString() != "user" || !plan.Description.IsNull() {
		t.Fatal("incorrect window", err)
	}
	plan.EndsAt = start
	if _, err = plan.createBody(); err == nil {
		t.Fatal("accepted an empty interval")
	}
	plan.EndsAt = types.StringValue("tomorrow")
	if _, err = plan.createBody(); err == nil {
		t.Fatal("accepted invalid time")
	}
}

func TestApprovalCommentUpdate(t *testing.T) {
	ctx := t.Context()
	for _, k := range []string{"require_comment", "comment_pattern", "comment_hint"} {
		for _, a := range []schema.Attribute{jobApprovalPolicyRuleResourceAttributes()[k], jobApprovalPolicyEnvironmentRuleResourceAttributes()[k]} {
			if !a.IsOptional() || !a.IsComputed() {
				t.Fatal(k)
			}
		}
		if !jobApprovalPolicyRuleDataSourceAttributes()[k].IsComputed() || !jobApprovalPolicyEnvironmentRuleDataSourceAttributes()[k].IsComputed() {
			t.Fatal(k)
		}
	}
	var policy approvalPolicyDTO
	if err := json.Unmarshal([]byte(`{"version":4,"default_rule":{"required_approvals":1,"require_comment":true,"comment_pattern":"^ok","comment_hint":"Explain","approvers":{"users":["alice","bob"],"groups":[]}},"environment_rules":[{"environment":"prod","required_approvals":1,"require_comment":true,"comment_pattern":"^approved","comment_hint":"Give reason","approvers":{"users":["bob"],"groups":[]}}]}`), &policy); err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{"prod": connectionTestID}
	prior, diags := stateFromApprovalPolicy(ctx, JobApprovalPolicyResourceModel{}, policy, ids)
	if diags.HasError() {
		t.Fatal(diags)
	}
	plan := prior
	plan.EnvironmentRules = append([]JobApprovalPolicyEnvironmentRuleModel(nil), prior.EnvironmentRules...)
	plan.DefaultRule.RequiredApprovals = types.Int64Value(2)
	plan.DefaultRule.RequireComment = types.BoolNull()
	plan.DefaultRule.CommentHint = types.StringNull()
	plan.EnvironmentRules[0].CommentPattern = types.StringNull()
	config := plan
	config.EnvironmentRules = append([]JobApprovalPolicyEnvironmentRuleModel(nil), plan.EnvironmentRules...)
	plan.DefaultRule.RequireComment = types.BoolUnknown()
	plan.DefaultRule.CommentHint = types.StringUnknown()
	plan.EnvironmentRules[0].CommentPattern = types.StringUnknown()
	preserveApprovalSettings(&plan, config, prior)
	body, _, diags := buildUpsertApprovalPolicyBodyWithEnvironmentNames(ctx, plan, map[string]string{connectionTestID: "prod"}, ids)
	if diags.HasError() {
		t.Fatal(diags)
	}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	var result approvalPolicyDTO
	if err = json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	def, env := result.DefaultRule, result.EnvironmentRules[0]
	if def.RequiredApprovals != 2 || !def.RequireComment || *def.CommentPattern != "^ok" || *def.CommentHint != "Explain" || !env.RequireComment || *env.CommentPattern != "^approved" || *env.CommentHint != "Give reason" {
		t.Fatal(string(raw))
	}
}

func TestDestroyApplyRequest(t *testing.T) {
	client, err := sdk.NewClientWithResponses("https://example.com", sdk.WithHTTPClient(&http.Client{Transport: resourceTestTransport(func(req *http.Request) (*http.Response, error) {
		raw, err := io.ReadAll(req.Body)
		if err != nil || string(raw) != "{}" || req.Method != "POST" {
			t.Errorf("unexpected destroy apply request %q, %v", raw, err)
		}
		rec := httptest.NewRecorder()
		rec.Header().Set("Content-Type", "application/json")
		rec.WriteHeader(202)
		_, _ = rec.WriteString(`{"data":{}}`)
		return rec.Result(), nil
	})}))
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.New()
	var resp action.InvokeResponse
	applyDestroyPlan(t.Context(), client, "example", sdk.DestroyPlanResult{OperationId: &id}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}
}

func TestApprovalPolicyUpdatePreservesApproversAndComments(t *testing.T) {
	var policy approvalPolicyDTO
	var mu sync.Mutex
	server := newTestHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/environments") {
			_, _ = io.WriteString(w, `{"data":{"items":[{"id":"`+connectionTestID+`","name":"production"}]}}`)
			return
		}
		if r.URL.Path != "/api/v1/organizations/example/apps/app/approval-policy" {
			t.Error(r.URL.Path)
		}
		if r.Method == "PUT" {
			var body approvalPolicyDTO
			dec := json.NewDecoder(r.Body)
			dec.DisallowUnknownFields()
			if err := dec.Decode(&body); err != nil {
				t.Error(err)
			}
			if body.DefaultRule.RequiredApprovals != 0 {
				if policy.Version == 1 && (body.DefaultRule.RequiredApprovals != 2 || len(body.EnvironmentRules) != 1 || body.EnvironmentRules[0].RequiredApprovals != 2) {
					t.Error("approval counts were not updated")
				}
				checkApprovers := func(label string, got approvalPolicyApproversDTO, users []string, group string) {
					// The third PUT explicitly clears users while still omitting groups.
					if policy.Version == 2 {
						users = []string{}
					}
					if got.Users == nil || !slices.Equal(got.Users, users) || !slices.Equal(got.Groups, []string{group}) {
						t.Errorf("PUT %d %s approvers = %#v, want users %v and group %s", policy.Version+1, label, got, users, group)
					}
				}
				checkApprovers("default", body.DefaultRule.Approvers, []string{"alice", "bob"}, "aaaaaaaa-aaaa-4aaa-aaaa-aaaaaaaaaaaa")
				if !body.DefaultRule.RequireComment || body.DefaultRule.CommentPattern == nil || *body.DefaultRule.CommentPattern != "^ok" || body.DefaultRule.CommentHint == nil || *body.DefaultRule.CommentHint != "Explain" {
					t.Error("default comments missing")
				}
				if len(body.EnvironmentRules) != 1 {
					t.Error("environment rule missing")
				} else {
					env := body.EnvironmentRules[0]
					checkApprovers("production", env.Approvers, []string{"bob", "carol"}, "bbbbbbbb-bbbb-4bbb-bbbb-bbbbbbbbbbbb")
					if env.Environment != "production" || !env.RequireComment || env.CommentPattern == nil || *env.CommentPattern != "^ready" || env.CommentHint == nil || *env.CommentHint != "Give reason" {
						t.Error("production comments missing")
					}
				}
			}
			body.Version = policy.Version + 1
			policy = body
			if body.Version == 2 {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": policy})
	}))
	defer server.Close()
	step := func(count int, def, env string) helperresource.TestStep {
		return helperresource.TestStep{Config: fmt.Sprintf(`
provider "nomatron" {
 address = %q
 token = "test"
}
resource "nomatron_approval_policy" "example" {
 org_name = "example"
 app_slug = "app"
 default_rule = {
 required_approvals = %d
 %s
 }
 environment_rules = [{
 environment_id = %q
 required_approvals = %d
 %s
 }]
}
data "nomatron_approval_policy" "example" {
 org_name = "example"
 app_slug = "app"
 depends_on = [nomatron_approval_policy.example]
}
`, server.URL, count, def, connectionTestID, count, env),
			Check: helperresource.ComposeTestCheckFunc(helperresource.TestCheckResourceAttr("data.nomatron_approval_policy.example", "default_rule.comment_hint", "Explain"), helperresource.TestCheckResourceAttr("nomatron_approval_policy.example", "environment_rules.0.comment_pattern", "^ready"))}
	}
	helperresource.UnitTest(t, currentServerTestCase(
		step(1, `users=["alice","bob"], groups=["aaaaaaaa-aaaa-4aaa-aaaa-aaaaaaaaaaaa"], require_comment=true, comment_pattern="^ok", comment_hint="Explain"`,
			`users=["bob","carol"], groups=["bbbbbbbb-bbbb-4bbb-bbbb-bbbbbbbbbbbb"], require_comment=true, comment_pattern="^ready", comment_hint="Give reason"`),
		step(2, "", ""),
		step(1, "users = []", "users = []"),
	))
}

func TestApprovalCreateDistinguishesOmittedAndEmptyLists(t *testing.T) {
	for _, tt := range []struct {
		name string
		list types.List
		want string
	}{
		{"omitted", types.ListNull(types.StringType), `{}`},
		{"computed", types.ListUnknown(types.StringType), `{}`},
		{"cleared", types.ListValueMust(types.StringType, nil), `{"users":[],"groups":[]}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rule, diags := buildUpsertApprovalRule(t.Context(), JobApprovalPolicyRuleModel{Users: tt.list, Groups: tt.list})
			if diags.HasError() {
				t.Fatal(diags)
			}
			b, err := json.Marshal(rule.Approvers)
			if err != nil || string(b) != tt.want {
				t.Fatalf("approvers = %s, want %s (%v)", b, tt.want, err)
			}
		})
	}
}

func TestVCSBaseURLValidation(t *testing.T) {
	server := providerserver.NewProtocol6(New("test")())()
	for _, tc := range []struct {
		url     string
		invalid bool
	}{
		{"https://git.example.com", false},
		{"https://alice:private-value@git.example.com", true},
		{"https://alice@git.example.com", true},
		{"alice:private-value@git.example.com", true},
	} {
		result, err := server.ValidateResourceConfig(t.Context(), &tfprotov6.ValidateResourceConfigRequest{TypeName: "nomatron_vcs_connection", Config: planSettingsTestJSON(t, map[string]any{
			"name": "test", "auth_type": "token", "git_provider": "gitlab", "base_url": tc.url,
		})})
		if err != nil {
			t.Fatal(err)
		}
		rejected := false
		for _, diag := range result.Diagnostics {
			if diag.Severity != tfprotov6.DiagnosticSeverityError {
				continue
			}
			msg := diag.Summary + diag.Detail
			if strings.Contains(msg, "alice") || strings.Contains(msg, "private-value") {
				t.Fatal("credential leaked in diagnostic")
			}
			if !strings.Contains(msg, "base_url") {
				t.Fatal(msg)
			}
			rejected = true
		}
		if rejected != tc.invalid {
			t.Errorf("expected rejection %v, got %v", tc.invalid, rejected)
		}
	}
}

func TestApprovalApproversFollowEnvironmentID(t *testing.T) {
	users, diags := types.ListValueFrom(t.Context(), types.StringType, []string{"alice"})
	if diags.HasError() {
		t.Fatal(diags)
	}
	groups, diags := types.ListValueFrom(t.Context(), types.StringType, []string{connectionTestID})
	if diags.HasError() {
		t.Fatal(diags)
	}
	id := types.StringValue(connectionTestID)
	other := types.StringValue("aaaaaaaa-aaaa-4aaa-aaaa-aaaaaaaaaaaa")
	prior := JobApprovalPolicyResourceModel{
		DefaultRule: JobApprovalPolicyRuleModel{Users: users, Groups: groups},
		EnvironmentRules: []JobApprovalPolicyEnvironmentRuleModel{
			{EnvironmentID: other},
			{EnvironmentID: id, Users: users, Groups: groups},
		},
	}
	plan := JobApprovalPolicyResourceModel{
		DefaultRule: JobApprovalPolicyRuleModel{Users: types.ListNull(types.StringType), Groups: types.ListUnknown(types.StringType)},
		EnvironmentRules: []JobApprovalPolicyEnvironmentRuleModel{
			{EnvironmentID: id, Users: types.ListUnknown(types.StringType), Groups: types.ListNull(types.StringType)},
			{EnvironmentID: other},
		},
	}
	preserveApprovalSettings(&plan, JobApprovalPolicyResourceModel{}, prior)
	env := plan.EnvironmentRules[0]
	if !plan.DefaultRule.Users.Equal(users) || !plan.DefaultRule.Groups.Equal(groups) || !env.Users.Equal(users) || !env.Groups.Equal(groups) {
		t.Fatal("missing approvers after reordering environment rules")
	}
	if !plan.EnvironmentRules[1].Users.IsNull() || !plan.EnvironmentRules[1].Groups.IsNull() {
		t.Fatal("approvers moved to another environment")
	}
}
