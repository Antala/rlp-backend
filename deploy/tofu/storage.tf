resource "scaleway_object_bucket" "data" {
  name = var.bucket_name

  # A deleted or replaced object must be gone, so that a withdrawal leaves nothing behind.
  versioning {
    enabled = false
  }

  lifecycle_rule {
    id      = "backups-30-days"
    prefix  = "backups/"
    enabled = true

    expiration {
      days = 30
    }
  }
}

resource "scaleway_object_bucket_acl" "data" {
  bucket = scaleway_object_bucket.data.id
  acl    = "private"
}

resource "scaleway_iam_application" "backend" {
  name        = "rlp-backend"
  description = "The upload server, which reads and writes the bucket."
}

resource "scaleway_iam_policy" "backend" {
  name           = "rlp-backend-objects"
  application_id = scaleway_iam_application.backend.id

  rule {
    project_ids          = [var.project_id]
    permission_set_names = ["ObjectStorageObjectsRead", "ObjectStorageObjectsWrite", "ObjectStorageObjectsDelete"]
  }
}

resource "scaleway_iam_api_key" "backend" {
  application_id     = scaleway_iam_application.backend.id
  default_project_id = var.project_id
  description        = "rlp-backend's S3 credentials"
}

# Only the backend reads, lists and writes objects. The admin manages the bucket's settings but may not read or list what it holds.
resource "scaleway_object_bucket_policy" "data" {
  bucket = scaleway_object_bucket.data.id
  policy = jsonencode({
    Version = "2023-04-17"
    Statement = [
      {
        Sid       = "Backend"
        Effect    = "Allow"
        Principal = { SCW = "application_id:${scaleway_iam_application.backend.id}" }
        Action    = ["s3:ListBucket", "s3:GetObject", "s3:PutObject", "s3:DeleteObject"]
        Resource  = [var.bucket_name, "${var.bucket_name}/*"]
      },
      {
        Sid       = "AdminManagesTheBucket"
        Effect    = "Allow"
        Principal = { SCW = var.admin_principal }
        Action    = ["s3:*"]
        Resource  = [var.bucket_name, "${var.bucket_name}/*"]
      },
      {
        Sid       = "AdminReadsOrListsNoObject"
        Effect    = "Deny"
        Principal = { SCW = var.admin_principal }
        Action = [
          "s3:GetObject", "s3:GetObjectVersion",
          "s3:ListBucket", "s3:ListBucketVersions", "s3:ListBucketMultipartUploads", "s3:ListMultipartUploadParts",
        ]
        Resource = [var.bucket_name, "${var.bucket_name}/*"]
      },
    ]
  })
}

resource "scaleway_secret" "s3" {
  name        = "rlp-backend-s3"
  description = "RLP_S3_ACCESS_KEY and RLP_S3_SECRET_KEY for the backend's .env"
}

resource "scaleway_secret_version" "s3" {
  secret_id = scaleway_secret.s3.id
  data = jsonencode({
    RLP_S3_ACCESS_KEY = scaleway_iam_api_key.backend.access_key
    RLP_S3_SECRET_KEY = scaleway_iam_api_key.backend.secret_key
  })
}
