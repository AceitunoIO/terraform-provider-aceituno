resource "aceituno_source" "stripe" {
  name = "Stripe"
}

output "stripe_ingest_url" {
  value = aceituno_source.stripe.ingest_url
}
