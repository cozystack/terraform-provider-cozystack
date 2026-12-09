package client

// PostgresResource describes the apps.cozystack.io Postgres resource. Restore
// state is not modelled: bootstrap and the S3 fields a restore reads are kept
// across updates.
func PostgresResource() Resource {
	return Resource{
		Resource: "postgreses",
		Kind:     "Postgres",
		Preserve: []string{
			"bootstrap",
			"backup.destinationPath",
			"backup.endpointURL",
			"backup.s3AccessKey",
			"backup.s3SecretKey",
			"backup.s3CredentialsSecret",
			"backup.endpointCA",
		},
	}
}
