output "ip_address" {
  description = "Point the domain's DNS A record here."
  value       = scaleway_instance_ip.backend.address
}

output "bucket" {
  value = scaleway_object_bucket.data.name
}

output "s3_secret_id" {
  description = "The Secret Manager secret holding the backend's S3 keys."
  value       = scaleway_secret.s3.id
}
