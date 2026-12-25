package client

// VPCResource identifies the VirtualPrivateCloud application kind.
func VPCResource() Resource {
	return Resource{
		Resource: "virtualprivateclouds",
		Kind:     "VirtualPrivateCloud",
		Managed:  []string{"peers", "routes", "subnets"},
	}
}

// VPCCozyplaneResource identifies the same kind with the spec that the
// cozyplane networking variant serves.
func VPCCozyplaneResource() Resource {
	return Resource{
		Resource: "virtualprivateclouds",
		Kind:     "VirtualPrivateCloud",
		Managed:  []string{"cidrs", "gateway", "mtu", "peers"},
	}
}
