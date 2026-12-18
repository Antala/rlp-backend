data "openstack_networking_network_v2" "public" {
  name = "public-net"
}

locals {
  # Catalyst Cloud's recursive resolvers in each region.
  dns_nameservers = {
    nz-por-1 = ["202.78.247.197", "202.78.247.198", "202.78.247.199"]
    nz-hlz-1 = ["202.78.244.85", "202.78.244.86", "202.78.244.87"]
  }
}

resource "openstack_networking_network_v2" "backend" {
  name = "rlp-backend"
}

resource "openstack_networking_subnet_v2" "backend" {
  name            = "rlp-backend"
  network_id      = openstack_networking_network_v2.backend.id
  cidr            = "10.0.0.0/24"
  dns_nameservers = local.dns_nameservers[var.region]
}

resource "openstack_networking_router_v2" "backend" {
  name                = "rlp-backend"
  external_network_id = data.openstack_networking_network_v2.public.id
}

resource "openstack_networking_router_interface_v2" "backend" {
  router_id = openstack_networking_router_v2.backend.id
  subnet_id = openstack_networking_subnet_v2.backend.id
}

resource "openstack_networking_secgroup_v2" "backend" {
  name = "rlp-backend"
}

resource "openstack_networking_secgroup_rule_v2" "web" {
  for_each = {
    http  = { protocol = "tcp", port = 80 }
    https = { protocol = "tcp", port = 443 }
    http3 = { protocol = "udp", port = 443 }
  }

  security_group_id = openstack_networking_secgroup_v2.backend.id
  direction         = "ingress"
  ethertype         = "IPv4"
  protocol          = each.value.protocol
  port_range_min    = each.value.port
  port_range_max    = each.value.port
  remote_ip_prefix  = "0.0.0.0/0"
}

resource "openstack_networking_secgroup_rule_v2" "ssh" {
  for_each = toset(var.ssh_allowed_ranges)

  security_group_id = openstack_networking_secgroup_v2.backend.id
  direction         = "ingress"
  ethertype         = "IPv4"
  protocol          = "tcp"
  port_range_min    = 22
  port_range_max    = 22
  remote_ip_prefix  = each.value
}

resource "openstack_networking_floatingip_v2" "backend" {
  pool = "public-net"
}

resource "openstack_networking_floatingip_associate_v2" "backend" {
  floating_ip = openstack_networking_floatingip_v2.backend.address
  port_id     = openstack_compute_instance_v2.backend.network[0].port

  # The floating IP reaches the instance only through the router.
  depends_on = [openstack_networking_router_interface_v2.backend]
}
