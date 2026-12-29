data "keenable_user" "current" {}

output "keenable_org_id" {
  value = data.keenable_user.current.org_id
}
