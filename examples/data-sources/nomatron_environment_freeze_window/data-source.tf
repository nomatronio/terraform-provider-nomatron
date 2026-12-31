data "nomatron_environment_freeze_window" "maintenance" {
  org_name         = "platform"
  app_slug         = "payments"
  environment_slug = "prod"
  id               = "cccccccc-cccc-4ccc-accc-cccccccccccc"
}

output "maintenance_ends" {
  value = data.nomatron_environment_freeze_window.maintenance.ends_at
}
