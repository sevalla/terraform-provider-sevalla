# Load balancer with round-robin or weighted routing
resource "sevalla_load_balancer" "example" {
  display_name = "my-load-balancer"
}

# Load balancer that routes by client location
resource "sevalla_load_balancer" "geo" {
  display_name = "my-geo-lb"
  type         = "GEO"
}

# Load balancer that takes failing destinations out of rotation
resource "sevalla_load_balancer" "failover" {
  display_name = "my-failover-lb"

  failover = {
    enabled = true
    rules = [
      {
        id        = "down"
        mode      = "ENFORCE"
        metric    = "STATUS_SHARE"
        match     = ["unreachable", "502", "503", "504"]
        above_pct = 50
        window_s  = 60
      },
      {
        id             = "slow"
        mode           = "OBSERVE"
        metric         = "SLOW_SHARE"
        slower_than_ms = 2000
        above_pct      = 20
        window_s       = 300
      },
    ]
  }
}
