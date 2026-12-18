# TODO: confirm the name of Catalyst Cloud's Ubuntu 24.04 image with `openstack image list --public` on the first apply; only the ubuntu- prefix is documented.
data "openstack_images_image_v2" "ubuntu" {
  name_regex  = "^ubuntu-24\\.04-x86_64"
  most_recent = true
}

resource "openstack_compute_keypair_v2" "operator" {
  name       = "rlp-backend-operator"
  public_key = var.ssh_public_key
}

resource "openstack_blockstorage_volume_v3" "boot" {
  name        = "rlp-backend-boot"
  size        = 10
  image_id    = data.openstack_images_image_v2.ubuntu.id
  volume_type = "b1.sr-r3-nvme-1000"

  # Choose the image once, so a newer build of it never rebuilds a running server. Move to a new image with `tofu apply -replace=openstack_blockstorage_volume_v3.boot`.
  lifecycle {
    ignore_changes = [image_id]
  }
}

resource "openstack_blockstorage_volume_v3" "data" {
  name        = "rlp-backend-data"
  size        = var.volume_size_gb
  volume_type = "b1.sr-r3-nvme-1000"
}

locals {
  # Docker keeps its volumes, and so the database, on the block volume, which outlives the instance.
  # TODO: confirm the data volume's name under /dev/disk/by-id with `ls -l /dev/disk/by-id` on the first apply; virtio names a disk by the first 20 characters of its volume id.
  cloud_config = {
    bootcmd = [
      <<-EOT
      device=/dev/disk/by-id/virtio-${substr(openstack_blockstorage_volume_v3.data.id, 0, 20)}
      for attempt in $(seq 30); do [ -e "$device" ] && break; sleep 2; done
      blkid "$device" || mkfs.ext4 -L rlp-data "$device"
      mkdir -p /var/lib/docker
      mountpoint -q /var/lib/docker || mount "$device" /var/lib/docker
      EOT
    ]
    mounts   = [["LABEL=rlp-data", "/var/lib/docker", "ext4", "defaults,nofail", "0", "2"]]
    packages = ["docker.io", "docker-compose-v2"]
    write_files = [
      {
        # Docker must never start on the boot disk, so it refuses to start until the data volume is mounted.
        path        = "/etc/systemd/system/docker.service.d/data-volume.conf"
        permissions = "0644"
        content     = <<-EOT
        [Unit]
        RequiresMountsFor=/var/lib/docker

        [Service]
        ExecStartPre=/usr/bin/mountpoint -q /var/lib/docker
        EOT
      },
      {
        path        = "/opt/rlp/compose.yaml"
        permissions = "0644"
        content     = file("${path.module}/../../compose.yaml")
      },
      {
        path        = "/opt/rlp/deploy/Caddyfile"
        permissions = "0644"
        content     = file("${path.module}/../Caddyfile")
      },
      {
        path        = "/opt/rlp/.env"
        permissions = "0600"
        # TODO: set RLP_S3_REGION to the signing region Catalyst Cloud's S3 layer expects, once the S3 tests against it have measured it; empty asks the service.
        content = <<-EOT
        RLP_DOMAIN=${var.domain}
        RLP_IMAGE=${var.image}
        RLP_ADMIN_URL=http://localhost:8081
        RLP_BLOB=s3
        RLP_S3_ENDPOINT=https://object-storage.${var.region}.catalystcloud.io
        RLP_S3_REGION=
        RLP_S3_BUCKET=${openstack_objectstorage_container_v1.data.name}
        # Fill these two from an EC2 credential; see docs/deploy.md.
        RLP_S3_ACCESS_KEY=
        RLP_S3_SECRET_KEY=
        EOT
      },
    ]
  }
}

resource "openstack_compute_instance_v2" "backend" {
  name            = "rlp-backend"
  flavor_name     = var.flavor
  key_pair        = openstack_compute_keypair_v2.operator.name
  security_groups = [openstack_networking_secgroup_v2.backend.name]
  user_data       = "#cloud-config\n${yamlencode(local.cloud_config)}"

  block_device {
    uuid                  = openstack_blockstorage_volume_v3.boot.id
    source_type           = "volume"
    destination_type      = "volume"
    boot_index            = 0
    delete_on_termination = false
  }

  # Attach the data volume before the instance boots, so cloud-init finds it in place.
  block_device {
    uuid                  = openstack_blockstorage_volume_v3.data.id
    source_type           = "volume"
    destination_type      = "volume"
    boot_index            = -1
    delete_on_termination = false
  }

  network {
    uuid = openstack_networking_network_v2.backend.id
  }

  # The subnet must exist before the instance asks it for an address.
  depends_on = [openstack_networking_subnet_v2.backend]

  # A new user_data would replace the instance and its cloud-init would empty the keys in .env, so the server is updated in place instead.
  lifecycle {
    ignore_changes = [user_data]
  }
}
