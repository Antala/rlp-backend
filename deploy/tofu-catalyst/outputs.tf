output "ip_address" {
  description = "Point the domain's DNS A record here."
  value       = openstack_networking_floatingip_v2.backend.address
}

output "container" {
  value = openstack_objectstorage_container_v1.data.name
}
