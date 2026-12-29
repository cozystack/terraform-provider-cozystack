package client

// VMInstanceResource identifies the VMInstance application kind.
func VMInstanceResource() Resource {
	return Resource{
		Resource: "vminstances",
		Kind:     "VMInstance",
		Managed:  []string{"cloudInit", "cloudInitSeed", "cpuModel", "disks", "external", "externalAllowICMP", "externalMethod", "externalPorts", "firmware", "gpus", "instanceProfile", "instanceType", "netplanDhcp", "networks", "resources", "routeTable", "runStrategy", "schedulingClass", "sshKeys"},
		// The chart attaches subnets when networks is empty.
		Superseded: map[string]string{"subnets": "networks"},
		// Every run strategy but Always lets the machine stay stopped.
		WorkloadsStayDown: func(spec map[string]any) bool {
			strategy, set := spec["runStrategy"].(string)

			return set && strategy != "Always"
		},
	}
}
