resource "ccproxy_role" "ci" {
  name = "ci"

  # Reference the subscriptions so Terraform creates them first. Removing one
  # here and deleting it in the same apply needs create_before_destroy on the
  # ccproxy_subscription, or the delete fails while the role still lists it.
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
