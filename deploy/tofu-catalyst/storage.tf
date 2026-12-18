# TODO: measure whether Catalyst Cloud's S3 layer accepts a lifecycle rule, and if it does, expire backups/ after 30 days.
# TODO: limit the EC2 keys to this container; they reach every container in the project.
resource "openstack_objectstorage_container_v1" "data" {
  name = var.container_name

  # Keep the three copies in the instance's region alone. Catalyst Cloud fixes a container's policy when it is created.
  storage_policy = "${var.region}--o1--sr-r3"

  # A deleted or replaced object must be gone, so that a withdrawal leaves nothing behind.
  versioning = false

  force_destroy = false
}
