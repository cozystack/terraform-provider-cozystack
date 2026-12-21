package client

// VPCResource identifies the VirtualPrivateCloud application kind.
func VPCResource() Resource {
	return Resource{
		Resource: "virtualprivateclouds",
		Kind:     "VirtualPrivateCloud",
		Managed:  []string{"peers", "routes", "subnets"},
	}
}
