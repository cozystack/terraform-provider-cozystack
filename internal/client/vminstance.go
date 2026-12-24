package client

// VMInstanceResource identifies the VMInstance application kind.
func VMInstanceResource() Resource {
	return Resource{
		Resource: "vminstances",
		Kind:     "VMInstance",
		Managed:  []string{"cloudInit", "cloudInitSeed", "cpuModel", "disks", "external", "externalAllowICMP", "externalMethod", "externalPorts", "firmware", "gpus", "instanceProfile", "instanceType", "netplanDhcp", "networks", "resources", "routeTable", "runStrategy", "schedulingClass", "sshKeys"},
		// The chart attaches subnets when networks is empty.
		Superseded: map[string]string{"subnets": "networks"},
	}
}
