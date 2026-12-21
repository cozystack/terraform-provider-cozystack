package client

import (
	"github.com/cockroachdb/errors"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// PostgresResource describes the apps.cozystack.io Postgres resource. Restore
// state is not modelled: bootstrap and the S3 fields a restore reads are kept
// across updates.
func PostgresResource() Resource {
	return Resource{
		Resource: "postgreses",
		Kind:     "Postgres",
		Preserve: []string{
			"backup.destinationPath",
			"backup.endpointURL",
			"backup.s3AccessKey",
			"backup.s3SecretKey",
			"backup.s3CredentialsSecret",
			"backup.endpointCA",
		},
		Refuse:  refuseSystemBucketDuringRestore,
		Managed: []string{"allowCollationChange", "audit", "backup", "databases", "external", "flavor", "replicas", "resources", "resourcesPreset", "schedulingClass", "size", "storageClass", "tls", "users", "version"},
	}
}

var errSystemBucketDuringRestore = errors.New("bootstrap.enabled is true on the application, as it is " +
	"while a restore runs, and the chart cannot render it together with backup.useSystemBucket = true: " +
	"set use_system_bucket = false until the restore finishes and bootstrap.enabled is false again; " +
	"if no restore is running, set bootstrap.enabled to false on the application by hand")

// The chart fails every render that has both flags set, which would leave the
// HelmRelease, and the restore it carries, stuck until the spec changes.
func refuseSystemBucketDuringRestore(spec map[string]any) error {
	restoring, _, _ := unstructured.NestedBool(spec, "bootstrap", "enabled")
	systemBucket, _, _ := unstructured.NestedBool(spec, "backup", "useSystemBucket")

	if restoring && systemBucket {
		return errSystemBucketDuringRestore
	}

	return nil
}
