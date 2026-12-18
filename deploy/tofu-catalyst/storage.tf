resource "openstack_objectstorage_container_v1" "data" {
  name = var.container_name

  # Keep the three copies in the instance's region alone. Catalyst Cloud fixes a container's policy when it is created.
  storage_policy = "${var.region}--o1--sr-r3"

  # A deleted or replaced object must be gone, so that a withdrawal leaves nothing behind.
  versioning = false

  force_destroy = false
}
