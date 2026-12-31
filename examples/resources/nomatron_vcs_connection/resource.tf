variable "gitlab_token" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "nomatron_vcs_connection" "gitlab" {
  org_name            = "platform"
  name                = "payments"
  git_provider        = "gitlab"
  base_url            = "https://gitlab.example.com"
  auth_type           = "token"
  token               = var.gitlab_token
  credentials_version = 1
}

resource "nomatron_application" "payments" {
  org_name          = "platform"
  name              = "Payments"
  cluster_id        = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
  repo_url          = "https://gitlab.example.com/team/payments.git"
  vcs_connection_id = nomatron_vcs_connection.gitlab.id
}
