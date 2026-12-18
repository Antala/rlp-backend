terraform {
  required_version = ">= 1.8"

  required_providers {
    openstack = {
      source  = "terraform-provider-openstack/openstack"
      version = "~> 3.6"
    }
  }
}

# Credentials come from the clouds.yaml entry that OS_CLOUD names in the environment.
provider "openstack" {
  region = var.region
}
