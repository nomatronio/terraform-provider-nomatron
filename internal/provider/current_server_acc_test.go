package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	helperresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
)

func currentServerTestCase(steps ...helperresource.TestStep) helperresource.TestCase {
	return helperresource.TestCase{
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_11_0)},
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){"nomatron": providerserver.NewProtocol6WithError(New("test")())},
		Steps:                    steps,
	}
}

func TestAccVCSConnection(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("set TF_ACC to run Terraform acceptance tests")
	}
	var mu sync.Mutex
	var name string
	const collection = "/api/v1/organizations/example/vcs-connections"
	server := newTestHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "POST" {
			if r.URL.Path != collection {
				t.Error(r.URL.Path)
			}
		} else if r.URL.Path != collection+"/"+connectionTestID {
			t.Error(r.URL.Path)
		}
		switch r.Method {
		case "POST", "PATCH":
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if r.Method == "POST" {
				if len(body) != 4 || body["provider"] != "gitlab" || body["auth_type"] != "token" || body["token"] != "first" {
					t.Error("incorrect create body")
				}
				w.WriteHeader(201)
			} else if body["name"] != "" {
				if len(body) != 1 {
					t.Error("rename included credentials")
				}
			} else if len(body) != 1 || body["token"] != "second" {
				t.Error("invalid rotation")
			}
			if body["name"] != "" {
				name = body["name"]
			}
		case "GET", "DELETE":
		default:
			t.Errorf("unexpected %s", r.Method)
		}
		_, _ = fmt.Fprintf(w, `{"data":{"id":%q,"name":%q,"scope":"org","provider":"gitlab","auth_type":"token","status":"active","paused":false}}`, connectionTestID, name)
	}))
	defer server.Close()
	step := func(name, token string, version int) helperresource.TestStep {
		return helperresource.TestStep{Config: fmt.Sprintf(`
provider "nomatron" {
 address=%q
 token="test"
}
resource "nomatron_vcs_connection" "test" {
 org_name="example"
 name=%q
 git_provider="gitlab"
 auth_type="token"
 token=%q
 credentials_version=%d
}
data "nomatron_vcs_connection" "lookup" {
 org_name="example"
 id=nomatron_vcs_connection.test.id
 depends_on=[nomatron_vcs_connection.test]
}
`, server.URL, name, token, version),
			Check: helperresource.ComposeTestCheckFunc(helperresource.TestCheckNoResourceAttr("nomatron_vcs_connection.test", "token"), helperresource.TestCheckResourceAttr("data.nomatron_vcs_connection.lookup", "name", name))}
	}
	helperresource.Test(t, currentServerTestCase(step("source", "first", 1), step("renamed", "first", 1), step("renamed", "second", 2)))
}

func TestAccEnvironmentFreezeWindow(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("set TF_ACC to run Terraform acceptance tests")
	}
	var mu sync.Mutex
	var row map[string]string
	const collection = "/api/v1/organizations/example/apps/app/environments/prod/freeze-windows"
	server := newTestHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		path := collection
		if r.Method == "PUT" || r.Method == "DELETE" {
			path += "/" + connectionTestID
		}
		if r.URL.Path != path {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if r.Method == "GET" {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{row}})
			return
		}
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		switch r.Method {
		case "POST":
			if len(body) != 3 || body["reason"] != "" {
				t.Error("unexpected create body")
			}
			w.WriteHeader(201)
		case "PUT", "DELETE":
			if body["reason"] != "Maintenance complete" {
				t.Error("missing reason")
			}
			if r.Method == "DELETE" {
				if len(body) != 1 {
					t.Error("unexpected delete body")
				}
				w.WriteHeader(204)
				return
			}
		default:
			t.Error(r.Method)
		}
		delete(body, "reason")
		row = body
		row["id"] = connectionTestID
		row["environment_id"] = "aaaaaaaa-aaaa-4aaa-aaaa-aaaaaaaaaaaa"
		row["created_by_type"] = "user"
		_ = json.NewEncoder(w).Encode(map[string]any{"data": row})
	}))
	defer server.Close()
	step := func(name string) helperresource.TestStep {
		return helperresource.TestStep{Config: fmt.Sprintf(`
provider "nomatron" {
 address=%q
 token="test"
}
resource "nomatron_environment_freeze_window" "test" {
 org_name="example"
 app_slug="app"
 environment_slug="prod"
 name=%q
 starts_at="2030-01-01T12:00:00Z"
 ends_at="2030-01-02T12:00:00Z"
 reason="Maintenance complete"
}
data "nomatron_environment_freeze_window" "lookup" {
 org_name="example"
 app_slug="app"
 environment_slug="prod"
 id=nomatron_environment_freeze_window.test.id
 depends_on=[nomatron_environment_freeze_window.test]
}
`, server.URL, name), Check: helperresource.TestCheckResourceAttr("data.nomatron_environment_freeze_window.lookup", "name", name)}
	}
	helperresource.Test(t, currentServerTestCase(step("maintenance"), step("extended")))
}

// Live tests use an explicitly selected, disposable organization and environment.
// Terraform reads the provider token directly from TF_VAR_nomatron_token.
func liveProvider(t *testing.T) string {
	t.Helper()
	for _, key := range []string{"TF_ACC", "TF_VAR_nomatron_token", "TF_VAR_nomatron_address", "TF_VAR_nomatron_org"} {
		if os.Getenv(key) == "" {
			t.Skipf("set %s for the live Nomatron tests", key)
		}
	}
	return `
variable "nomatron_address" { type = string }
variable "nomatron_org" { type = string }
variable "nomatron_token" {
 type = string
 ephemeral = true
 sensitive = true
}
provider "nomatron" {
 address = var.nomatron_address
 token = var.nomatron_token
}
`
}

func TestAccLiveVCSConnection(t *testing.T) {
	provider := liveProvider(t)
	if os.Getenv("TF_VAR_git_token") == "" {
		t.Skip("set TF_VAR_git_token for the test connection")
	}
	step := func(name string) helperresource.TestStep {
		return helperresource.TestStep{Config: provider + fmt.Sprintf(`
variable "git_token" {
 type = string
 sensitive = true
 ephemeral = true
}
resource "nomatron_vcs_connection" "live" {
 org_name = var.nomatron_org
 name = %q
 git_provider = "gitlab"
 auth_type = "token"
 base_url = "https://gitlab.com"
 token = var.git_token
}
data "nomatron_vcs_connection" "live" {
 org_name = var.nomatron_org
 id = nomatron_vcs_connection.live.id
 depends_on = [nomatron_vcs_connection.live]
}
`, name), Check: helperresource.ComposeTestCheckFunc(helperresource.TestCheckNoResourceAttr("nomatron_vcs_connection.live", "token"), helperresource.TestCheckResourceAttr("data.nomatron_vcs_connection.live", "name", name))}
	}
	name := fmt.Sprintf("terraform-test-%d", time.Now().UnixNano())
	helperresource.Test(t, currentServerTestCase(step(name), step(name+"-updated")))
}

func TestAccLiveEnvironmentFreezeWindow(t *testing.T) {
	provider := liveProvider(t)
	if os.Getenv("TF_VAR_nomatron_app") == "" || os.Getenv("TF_VAR_nomatron_environment") == "" {
		t.Skip("select an isolated test application and environment")
	}
	start := time.Now().UTC().Add(48 * time.Hour)
	step := func(name string) helperresource.TestStep {
		return helperresource.TestStep{Config: provider + fmt.Sprintf(`
variable "nomatron_app" { type = string }
variable "nomatron_environment" { type = string }
resource "nomatron_environment_freeze_window" "live" {
 org_name = var.nomatron_org
 app_slug = var.nomatron_app
 environment_slug = var.nomatron_environment
 name = %q
 starts_at = %q
 ends_at = %q
}
data "nomatron_environment_freeze_window" "live" {
 org_name = var.nomatron_org
 app_slug = var.nomatron_app
 environment_slug = var.nomatron_environment
 id = nomatron_environment_freeze_window.live.id
 depends_on = [nomatron_environment_freeze_window.live]
}
`, name, start.Format(time.RFC3339), start.Add(time.Hour).Format(time.RFC3339)), Check: helperresource.TestCheckResourceAttr("data.nomatron_environment_freeze_window.live", "name", name)}
	}
	helperresource.Test(t, currentServerTestCase(step("Terraform test"), step("Updated test")))
}
