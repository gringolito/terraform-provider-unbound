resource "unbound_local_zone" "ads" {
  name = "ads.example.net"
  type = "always_nxdomain"
}

# Unbound answers reverse lookups for private networks itself. "nodefault" turns that answer off, so
# that the stub zone's servers are asked.
resource "unbound_local_zone" "lan_reverse" {
  name = "168.192.in-addr.arpa"
  type = "nodefault"
}

resource "unbound_stub_zone" "lan_reverse" {
  name      = unbound_local_zone.lan_reverse.name
  addresses = ["192.0.2.53"]
}
