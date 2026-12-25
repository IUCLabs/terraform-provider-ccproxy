terraform {
  required_providers {
    ccproxy = {
      source = "IUCLabs/ccproxy"
    }
  }
}

provider "ccproxy" {
  endpoint = "https://ccproxy.example.com"
  # token defaults to the CCPROXY_TOKEN environment variable
}
