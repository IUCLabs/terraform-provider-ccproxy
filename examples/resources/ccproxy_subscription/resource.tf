# The setup-token must already be in Vault at
# <VAULT_KV_MOUNT>/<VAULT_SUBSCRIPTIONS_PATH>/<name>, field oauth_token.
resource "ccproxy_subscription" "team_a" {
  alias            = "team-a"
  name             = "team-a@example.com"
  token_expires_at = "2027-01-31T00:00:00Z"
}

# Taken out of rotation without deleting it.
resource "ccproxy_subscription" "spare" {
  alias   = "spare"
  name    = "spare@example.com"
  enabled = false
}
