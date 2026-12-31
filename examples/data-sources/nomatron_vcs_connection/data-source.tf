data "nomatron_vcs_connection" "example" {
  org_name = "platform"
  id       = "bbbbbbbb-bbbb-4bbb-bbbb-bbbbbbbbbbbb"
}

output "git_provider" {
  value = data.nomatron_vcs_connection.example.git_provider
}
