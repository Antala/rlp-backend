variable "region" {
  description = "Catalyst Cloud region for every resource, such as nz-por-1. TODO: the community decides where its recordings are kept, so this has no default."
  type        = string

  validation {
    condition     = contains(["nz-por-1", "nz-hlz-1"], var.region)
    error_message = "The region must be nz-por-1 or nz-hlz-1."
  }
}

variable "domain" {
  description = "Host name phones reach the server at, such as rlp.example.org. Point its DNS A record at the ip_address output."
  type        = string
}

variable "container_name" {
  description = "Name of the object storage container for audio, withdrawal markers and backups; the S3 bucket name."
  type        = string

  validation {
    condition     = !strcontains(var.container_name, "_")
    error_message = "The container name must not contain an underscore, which Catalyst Cloud's S3 layer cannot serve."
  }
}

variable "ssh_public_key" {
  description = "The operator's SSH public key, such as the contents of ~/.ssh/id_ed25519.pub, for logging in as ubuntu."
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

variable "flavor" {
  description = "Catalyst Cloud instance type."
  type        = string
  default     = "c2-burst.c1r2"
}

variable "volume_size_gb" {
  description = "Size of the block volume holding the database and Docker's data."
  type        = number
  default     = 10
}
