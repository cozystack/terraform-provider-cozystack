package client

// VMDiskResource identifies the VMDisk application kind.
func VMDiskResource() Resource {
	return Resource{
		Resource:         "vmdisks",
		Kind:             "VMDisk",
		Managed:          []string{"bindImmediately", "optical", "schedulingClass", "source", "storage", "storageClass"},
		RequireWorkloads: true,
		// An upload starts once the disk exists, so a wait for it could only time out.
		WorkloadsStayDown: func(spec map[string]any) bool {
			source, _ := spec["source"].(map[string]any)
			_, upload := source["upload"]

			return upload
		},
	}
}
