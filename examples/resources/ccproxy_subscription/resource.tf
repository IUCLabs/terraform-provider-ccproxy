# The setup-token must already be in Vault at
# <VAULT_KV_MOUNT>/<VAULT_SUBSCRIPTIONS_PATH>/<name>, field oauth_token.
#
# create_before_destroy lets one apply both delete a subscription and remove it
# from the roles that list it: Terraform updates the roles first. It also lets
# one apply change alias, as long as name changes with it: the new subscription
# is created before the old one is deleted, and name must be unique.
resource "ccproxy_subscription" "team_a" {
  alias            = "team-a"
  name             = "team-a@example.com"
  token_expires_at = "2027-01-31T00:00:00Z"

  lifecycle {
    create_before_destroy = true
  }
}

# Taken out of rotation without deleting it.
resource "ccproxy_subscription" "spare" {
  alias   = "spare"
  name    = "spare@example.com"
  enabled = false

  lifecycle {
    create_before_destroy = true
  }
}
