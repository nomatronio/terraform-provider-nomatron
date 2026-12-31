data "nomatron_approval_policy" "example" {
  org_name = "platform"
  app_slug = "payments"
}

output "approval_hint" {
  value = data.nomatron_approval_policy.example.default_rule.comment_hint
}
