resource "nomatron_approval_policy" "example" {
  org_name = "platform"
  app_slug = "payments"

  default_rule = {
    required_approvals = 1
    require_comment    = true
    comment_pattern    = "^Approved"
    comment_hint       = "Start your explanation with Approved."
    users              = ["alice"]
    groups             = []
  }

  environment_rules = [
    {
      environment_id     = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
      required_approvals = 2
      require_comment    = true
      comment_pattern    = "^Change [0-9]+"
      comment_hint       = "Start with Change and the change number."
      users              = ["alice", "bob"]
      groups             = ["bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"]
    }
  ]
}
