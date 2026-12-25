package client

// FoundationDBResource identifies the FoundationDB application kind.
func FoundationDBResource() Resource {
	return Resource{
		Resource: "foundationdbs",
		Kind:     "FoundationDB",
		Managed: []string{
			"automaticReplacements", "backup", "cluster", "customParameters", "imageType", "monitoring", "resources",
			"resourcesPreset", "schedulingClass", "securityContext", "storage", "version",
		},
		// The chart refuses to render a cluster.version on another release
		// line than version.
		Superseded: map[string]string{"cluster.version": "version"},
	}
}
