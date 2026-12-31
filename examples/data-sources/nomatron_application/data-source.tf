data "nomatron_application" "example" {
  org_name = "platform"
  slug     = "payments"
}

output "connection_id" {
  value = data.nomatron_application.example.vcs_connection_id
}
