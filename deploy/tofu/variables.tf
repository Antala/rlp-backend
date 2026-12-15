variable "region" {
  description = "Scaleway region for every resource, such as fr-par. TODO: the community decides where its recordings are kept, so this has no default."
  type        = string

  validation {
    condition     = contains(["fr-par", "nl-ams", "pl-waw"], var.region)
    error_message = "The region must be fr-par, nl-ams or pl-waw."
  }
}

variable "project_id" {
  description = "Scaleway project that holds everything this creates."
  type        = string
}

variable "domain" {
  description = "Host name phones reach the server at, such as rlp.example.org. Point its DNS A record at the ip_address output."
  type        = string
}

variable "bucket_name" {
  description = "Name of the bucket for audio, withdrawal markers and backups; unique across all of Scaleway."
  type        = string
}

variable "admin_principal" {
  description = "Who manages the bucket's settings, such as user_id:<your user id>. They cannot read the recordings in it."
  type        = string
}

variable "ssh_allowed_ranges" {
  description = "Address ranges that may reach SSH, such as [\"203.0.113.7/32\"]. SSH is how the operator reaches the dashboard; [] closes it."
  type        = list(string)
}

variable "image" {
  description = "The backend image, best pinned by digest. TODO: pin the first release's digest once it is published."
  type        = string
  default     = "ghcr.io/antala/rlp-backend:latest"
}

variable "instance_type" {
  description = "Scaleway instance type."
  type        = string
  default     = "DEV1-S"
}

variable "volume_size_gb" {
  description = "Size of the block volume holding the database and Docker's data."
  type        = number
  default     = 20
}
