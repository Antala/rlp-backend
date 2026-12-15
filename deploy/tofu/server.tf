resource "scaleway_instance_ip" "backend" {}

resource "scaleway_instance_security_group" "backend" {
  name                    = "rlp-backend"
  inbound_default_policy  = "drop"
  outbound_default_policy = "accept"

  inbound_rule {
    action = "accept"
    port   = 80
  }

  inbound_rule {
    action = "accept"
    port   = 443
  }

  dynamic "inbound_rule" {
    for_each = var.ssh_allowed_ranges
    content {
      action   = "accept"
      port     = 22
      ip_range = inbound_rule.value
    }
  }
}

resource "scaleway_block_volume" "data" {
  name       = "rlp-backend-data"
  size_in_gb = var.volume_size_gb
  iops       = 5000
}

locals {
  volume_id = element(split("/", scaleway_block_volume.data.id), 1)

  # Docker keeps its volumes, and so the database, on the block volume, which outlives the instance.
  cloud_config = {
    bootcmd = [
      <<-EOT
      device=/dev/disk/by-id/scsi-0SCW_sbs_volume-${local.volume_id}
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
        content     = <<-EOT
        RLP_DOMAIN=${var.domain}
        RLP_IMAGE=${var.image}
        RLP_ADMIN_URL=http://localhost:8081
        RLP_BLOB=s3
        RLP_S3_ENDPOINT=https://s3.${var.region}.scw.cloud
        RLP_S3_REGION=${var.region}
        RLP_S3_BUCKET=${scaleway_object_bucket.data.name}
        # Fill these two from the secret named rlp-backend-s3; see docs/deploy.md.
        RLP_S3_ACCESS_KEY=
        RLP_S3_SECRET_KEY=
        EOT
      },
    ]
  }
}

resource "scaleway_instance_server" "backend" {
  name                  = "rlp-backend"
  type                  = var.instance_type
  image                 = "ubuntu_noble"
  ip_id                 = scaleway_instance_ip.backend.id
  security_group_id     = scaleway_instance_security_group.backend.id
  additional_volume_ids = [scaleway_block_volume.data.id]

  user_data = {
    cloud-init = "#cloud-config\n${yamlencode(local.cloud_config)}"
  }
}
