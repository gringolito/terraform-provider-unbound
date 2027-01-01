terraform {
  required_providers {
    unbound = {
      source = "gringolito/unbound"
    }
  }
}

# An ephemeral variable stays out of the state and saved plans. It needs Terraform 1.10 or later.
variable "unbound_token" {
  type      = string
  ephemeral = true
  default   = null # falls back to the UNBOUND_TOKEN environment variable
}

provider "unbound" {
  address        = "https://resolver.example.com:8443"
  token          = var.unbound_token
  ca_certificate = file("${path.module}/ca.pem")

  # Only for a service that requires a client certificate. The key comes from the
  # UNBOUND_CLIENT_KEY environment variable, which keeps it out of saved plans.
  # client_certificate = file("${path.module}/client.pem")
}
