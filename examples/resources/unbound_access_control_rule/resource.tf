resource "unbound_access_control_rule" "lan" {
  network = "192.168.0.0/16"
  action  = "allow"
}

resource "unbound_access_control_rule" "lan_ipv6" {
  network = "2001:db8::/32"
  action  = "allow"
}
