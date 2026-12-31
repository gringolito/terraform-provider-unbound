resource "unbound_stub_zone" "corp" {
  name      = "corp.example.com"
  addresses = ["192.0.2.53", "2001:db8::53"]
}
