resource "nomatron_environment_freeze_window" "maintenance" {
  org_name         = "platform"
  app_slug         = "payments"
  environment_slug = "prod"
  name             = "Database maintenance"
  description      = "Pause production deployments during the database upgrade."
  starts_at        = "2030-01-15T20:00:00Z"
  ends_at          = "2030-01-15T22:00:00Z"
}
