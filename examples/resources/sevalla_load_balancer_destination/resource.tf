resource "sevalla_load_balancer" "example" {
  display_name = "my-load-balancer"
}

# Application destination
resource "sevalla_load_balancer_destination" "app" {
  load_balancer_id = sevalla_load_balancer.example.id
  service_id       = sevalla_application.example.id
  service_type     = "APP"
}

# External URL destination
resource "sevalla_load_balancer_destination" "external" {
  load_balancer_id = sevalla_load_balancer.example.id
  service_type     = "EXTERNAL"
  url              = "https://legacy.example.com"
  weight           = 20
}

# Backup destination: gets traffic only when no primary destination can take it
resource "sevalla_load_balancer_destination" "backup" {
  load_balancer_id = sevalla_load_balancer.example.id
  service_type     = "EXTERNAL"
  url              = "https://backup.example.com"
  is_backup        = true
}
