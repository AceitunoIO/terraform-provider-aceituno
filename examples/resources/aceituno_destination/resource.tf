resource "aceituno_destination" "app" {
  source_id = aceituno_source.stripe.id
  url       = "https://example.com/hooks/stripe"

  rate_limit      = 20
  max_concurrency = 8
  timeout_ms      = 5000
  retries         = 3

  filter = {
    field  = "body:type"
    values = ["invoice.paid", "invoice.payment_failed"]
  }
}

output "signing_secret" {
  value     = aceituno_destination.app.signing_secret
  sensitive = true
}
