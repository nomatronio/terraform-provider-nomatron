data "nomatron_vcs_connection" "github" {
  org_name = "platform"
  id       = "bbbbbbbb-bbbb-4bbb-bbbb-bbbbbbbbbbbb"
}

resource "nomatron_application" "example" {
  org_name          = "platform"
  name              = "Payments"
  slug              = "payments"
  cluster_id        = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
  repo_url          = "https://github.com/nomatron/payments"
  vcs_connection_id = data.nomatron_vcs_connection.github.id
  git_provider      = "github"
  trigger_mode      = "branch_commit"
  ref               = "main"

  comment_plans_enabled      = true
  comment_plan_environments  = ["preview"]
  comment_plan_forks_enabled = false
}

resource "nomatron_application" "tagged_release" {
  org_name          = "platform"
  name              = "Payments Tagged Release"
  slug              = "payments-tagged-release"
  cluster_id        = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
  repo_url          = "https://github.com/nomatron/payments"
  vcs_connection_id = data.nomatron_vcs_connection.github.id
  git_provider      = "github"
  trigger_mode      = "tag"
  tag_pattern_type  = "prefix"
  tag_pattern       = "v-"
}

resource "nomatron_application" "bootstrap_without_repo_validation" {
  org_name                    = "platform"
  name                        = "Bootstrap App"
  slug                        = "bootstrap-app"
  cluster_id                  = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
  repo_url                    = "https://github.com/nomatron/bootstrap-app"
  vcs_connection_id           = data.nomatron_vcs_connection.github.id
  git_provider                = "github"
  trigger_mode                = "branch_commit"
  ref                         = "main"
  skip_repo_access_validation = true
}
