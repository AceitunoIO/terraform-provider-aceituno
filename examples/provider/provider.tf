terraform {
  required_providers {
    aceituno = {
      source = "aceitunoio/aceituno"
    }
  }
}

provider "aceituno" {
  # Or set the ACEITUNO_API_KEY environment variable.
  api_key = var.aceituno_api_key
}
