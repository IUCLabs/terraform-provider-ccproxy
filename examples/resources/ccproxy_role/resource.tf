resource "ccproxy_role" "ci" {
  name = "ci"

  # Reference the subscriptions so Terraform creates them first and removes
  # them from the role before deleting them.
  subscriptions = [
    ccproxy_subscription.team_a.alias,
    ccproxy_subscription.spare.alias,
  ]

  ttl_seconds         = 86400
  max_ttl_seconds     = 2592000
  max_keys_per_client = 5

  bound_service_accounts = ["ci/runner"]
  bound_groups           = ["admins"]
}
