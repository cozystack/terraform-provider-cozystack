resource "cozystack_bucket" "assets" {
  name      = "assets"
  namespace = "tenant-root"

  users = {
    app    = { readonly = false }
    backup = { readonly = true }
  }

  # No s3manager web UI, and no Ingress or HTTPRoute for it.
  ui = false

  # S3 credentials are published asynchronously, so without waiting they are
  # only readable from the apply after the one that created the bucket.
  wait_for_ready = true
}

# Objects readable by anyone at <endpoint>/<bucket>/<key>; anonymous callers
# cannot list the bucket or write to it.
resource "cozystack_bucket" "downloads" {
  name      = "downloads"
  namespace = "tenant-root"

  public_read = true
}

# Object Lock with no default retention, which is then set on the bucket or per
# object through the S3 API. The API documents locking_default_retention as read
# at creation only.
resource "cozystack_bucket" "archive" {
  name      = "archive"
  namespace = "tenant-root"

  locking                   = true
  locking_default_retention = false
}
