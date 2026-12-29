data "keenable_billing" "current" {}

output "available_balance_usd" {
  value = try(data.keenable_billing.current.account.available_balance.amount_decimal, null)
}
