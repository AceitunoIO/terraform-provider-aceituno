resource "aceituno_signature_check" "stripe" {
  source_id     = aceituno_source.stripe.id
  provider_name = "stripe"
  secret        = var.stripe_webhook_secret
}
