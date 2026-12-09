package provider

import (
	"maps"
	"math"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/objectvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const k8sNodesNameDescription = "Node pool name (`metadata.name`). Must be `<cluster>-<pool>`, where `<cluster>` " +
	"matches the `cluster` attribute and `<pool>` names the pool — `demo-md1` for pool `md1` of cluster `demo`. " +
	"Immutable."

const k8sNodesDescription = "A worker node pool for a Cozystack managed Kubernetes cluster. The pool attaches to " +
	"its parent cluster by name: `cluster` names the `cozystack_kubernetes` object in the same namespace, and the " +
	"pool itself must be named `<cluster>-<pool>`. A pool whose name collides with a node group the parent cluster " +
	"still manages — the default `md0`, for instance — fails to render on an ownership conflict.\n\n" +
	"Each `talos` and `kubelet` field is left out of the spec unless set, and an unset block stays out of " +
	"state except after an import.\n\n" +
	"A pool cannot report `Ready` until its workers join, which needs the parent control plane up first, so " +
	"`wait_for_ready` on a pool created alongside its cluster will usually spend the whole `wait_timeout`.\n\n" +
	"An attribute whose description ends with its `Chart default:` is computed: a pool that never sets it reads the " +
	"value the server applies back into state. Removing such an attribute from the configuration plans no " +
	"change. The spec keeps the removed value until the pool's next update for another reason, which plans the " +
	"attribute as `(known after apply)` and leaves the key out of the spec. Set the chart default explicitly to " +
	"write it at once.\n\n" +
	"An import reads the pool back as the server holds it, so the first plan shows a removal for each value of " +
	"a non-computed attribute the configuration leaves out. Copy into the " +
	"configuration the values the pool should keep: an update replaces the whole spec, so the value of an " +
	"attribute the configuration leaves out is removed by the first apply that updates the pool. The plan " +
	"shows that change, for " +
	"some attributes only as `(known after apply)`, but only the configuration can prevent it."

const k8sNodesTimerFormat = "A duration such as `30m` or `1h30m`."

// k8sNodesSizingAttributes returns the pool sizing and placement attributes.
func k8sNodesSizingAttributes() map[string]rschema.Attribute {
	return map[string]rschema.Attribute{
		"cluster": rschema.StringAttribute{
			Required:      true,
			Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
			PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			MarkdownDescription: "Name of the parent `cozystack_kubernetes` cluster in the same namespace this " +
				"pool attaches to. A pool cannot be rewired to another cluster in place. Immutable.",
		},
		attrStorageClass: rschema.StringAttribute{
			Optional: true, Computed: true,
			Default:       stringdefault.StaticString("replicated"),
			PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplaceIfConfigured()},
			MarkdownDescription: "StorageClass for the worker node system disks. Worker VMs live-migrate, so the " +
				"class must serve ReadWriteMany volumes — prefer a replicated, DRBD-backed class. Changing a " +
				"configured value replaces the pool: an existing volume is never migrated to another class.",
		},
		"min_replicas": rschema.Int64Attribute{
			Optional: true, Computed: true,
			Default:             int64default.StaticInt64(0),
			MarkdownDescription: "Minimum number of nodes in the pool; the cluster-autoscaler floor.",
		},
		"max_replicas": rschema.Int64Attribute{
			Optional: true, Computed: true,
			Default:             int64default.StaticInt64(10),
			MarkdownDescription: "Maximum number of nodes in the pool; the cluster-autoscaler ceiling.",
		},
		"instance_type": rschema.StringAttribute{
			Optional: true, Computed: true,
			Default:             stringdefault.StaticString("u1.medium"),
			MarkdownDescription: "Virtual machine instance type.",
		},
		"disk_size": rschema.StringAttribute{
			Optional: true, Computed: true,
			Default: stringdefault.StaticString("20Gi"),
			MarkdownDescription: "System disk size for each worker VM. Carries the Talos image, kubelet state, and " +
				"the containerd image cache.",
		},
		"roles": rschema.ListAttribute{
			Optional:    true,
			ElementType: types.StringType,
			MarkdownDescription: "Node roles. Each role `r` labels the pool's nodes `node-role.kubernetes.io/<r>`; " +
				"use `[\"ingress-nginx\"]` for a pool hosting the tenant ingress controller.",
		},
		attrResources: k8sNodesResourcesAttribute(),
		"gpus": rschema.ListNestedAttribute{
			Optional:            true,
			MarkdownDescription: "GPUs to attach to each node (the NVIDIA driver needs at least 4 GiB of memory).",
			NestedObject: rschema.NestedAttributeObject{
				Attributes: map[string]rschema.Attribute{
					attrName: rschema.StringAttribute{
						Required:            true,
						MarkdownDescription: "GPU resource name, such as `nvidia.com/AD102GL_L40S`.",
					},
				},
			},
		},
	}
}

// k8sNodesResourcesAttribute returns the per-node CPU and memory block, which
// replaces instance-type sizing when both fields are set.
func k8sNodesResourcesAttribute() rschema.SingleNestedAttribute {
	return rschema.SingleNestedAttribute{
		Optional: true,
		MarkdownDescription: "Explicit CPU and memory per node, replacing `instance_type` sizing. Set both " +
			"fields or neither — setting only one is rejected when the pool renders.",
		Attributes: map[string]rschema.Attribute{
			attrCPU: rschema.StringAttribute{
				Optional:            true,
				Validators:          []validator.String{stringvalidator.AlsoRequires(path.MatchRelative().AtParent().AtName(attrMemory))},
				MarkdownDescription: "CPU available to each node (quantity, e.g. `4`). Requires `memory`.",
			},
			attrMemory: rschema.StringAttribute{
				Optional:            true,
				Validators:          []validator.String{stringvalidator.AlsoRequires(path.MatchRelative().AtParent().AtName(attrCPU))},
				MarkdownDescription: "Memory available to each node (quantity, e.g. `8Gi`). Requires `cpu`.",
			},
		},
	}
}

// k8sNodesQuantity is the Kubernetes quantity pattern the chart's schema
// validates the pod CPU fields against.
var k8sNodesQuantity = regexp.MustCompile(`^(\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))` +
	`(([KMGTPE]i)|[numkMGTPE]|([eE](\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))))?$`)

// k8sNodesPodCPUAttributes returns the CPU request and limit of each worker
// VM's virt-launcher compute container.
func k8sNodesPodCPUAttributes() map[string]rschema.Attribute {
	quantity := []validator.String{stringvalidator.RegexMatches(k8sNodesQuantity, "must be a Kubernetes quantity, such as `2` or `1500m`")}

	return map[string]rschema.Attribute{
		"pod_cpu_limit": rschema.StringAttribute{
			Optional:   true,
			Validators: quantity,
			MarkdownDescription: "CPU limit for each worker VM's virt-launcher `compute` container, written to " +
				"`podCpuLimit`. Unset, the key is left out of the spec.",
		},
		"pod_cpu_request": rschema.StringAttribute{
			Optional:   true,
			Validators: quantity,
			MarkdownDescription: "CPU request for each worker VM's virt-launcher `compute` container, written to " +
				"`podCpuRequest`. Unset, the key is left out of the spec.",
		},
	}
}

// k8sNodesNetworkAttributes returns the network and route_table attributes.
func k8sNodesNetworkAttributes() map[string]rschema.Attribute {
	return map[string]rschema.Attribute{
		"network": rschema.SingleNestedAttribute{
			Optional: true,
			MarkdownDescription: "Cozyplane VPC of the pool's worker VMs, written to `network`. A pool of a cluster " +
				"in a VPC has to set it, naming that VPC.",
			Attributes: map[string]rschema.Attribute{
				attrName: rschema.StringAttribute{
					Required: true,
					Validators: []validator.String{
						stringvalidator.LengthAtMost(63),
						stringvalidator.RegexMatches(regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`),
							"must be lowercase letters, digits, and `-`, starting and ending with a letter or digit"),
					},
					MarkdownDescription: "Name of the VirtualPrivateCloud in the pool's namespace, without the " +
						"`virtualprivatecloud-` prefix, written to `network.name`.",
				},
			},
		},
		"route_table": rschema.StringAttribute{
			Optional: true, Computed: true,
			Validators: []validator.String{
				stringvalidator.LengthAtMost(253),
				stringvalidator.RegexMatches(
					regexp.MustCompile(`^([a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*)?$`),
					"must be empty or a DNS subdomain, such as `workers`"),
				stringvalidator.Any(stringvalidator.AlsoRequires(path.MatchRoot("network").AtName(attrName)),
					stringvalidator.OneOf("")),
			},
			MarkdownDescription: "Name of a cozyplane RouteTable in the VPC's namespace for the pool's worker VMs, " +
				"written to `routeTable`. A named table requires `network`. Chart default: empty.",
		},
	}
}

func k8sNodesOSImageAttribute() rschema.SingleNestedAttribute {
	return rschema.SingleNestedAttribute{
		Optional: true,
		MarkdownDescription: "Worker OS image source, written to `osImage`. Unset, the key is left out of the " +
			"spec. `builtin` is written to `osImage.builtin` and `factory` to `osImage.factory`; the two exclude " +
			"each other, and a source set empty, `builtin = {}` included, is still written.",
		Attributes: map[string]rschema.Attribute{
			"builtin": rschema.SingleNestedAttribute{
				Optional: true,
				Validators: []validator.Object{
					objectvalidator.ConflictsWith(path.MatchRoot("os_image").AtName("factory")),
				},
				MarkdownDescription: "Golden-image source, written to `osImage.builtin`.",
				Attributes: map[string]rschema.Attribute{
					"schematic_id": k8sNodesChartField("Talos schematic, written to `osImage.builtin.schematicID`. " +
						"Unset, the key is left out of the spec; the chart default is the pool's Talos schematic."),
					attrVersion: k8sNodesChartField("Talos release, written to `osImage.builtin.version`. Unset, " +
						"the key is left out of the spec; the chart default is the pool's Talos release."),
				},
			},
			"factory": rschema.SingleNestedAttribute{
				Optional:            true,
				MarkdownDescription: "Image-factory source, written to `osImage.factory`.",
				Attributes: map[string]rschema.Attribute{
					"image_factory_url": k8sNodesChartField("Image Factory base URL, written to " +
						"`osImage.factory.imageFactoryURL`. Unset, the key is left out of the spec; the chart " +
						"default is the pool's Talos image factory. No trailing slash."),
					"schematic_id": k8sNodesChartField("Talos schematic, written to `osImage.factory.schematicID`. " +
						"Unset, the key is left out of the spec; the chart default is the pool's Talos schematic."),
					attrVersion: k8sNodesChartField("Talos release, written to `osImage.factory.version`. Unset, " +
						"the key is left out of the spec; the chart default is the pool's Talos release."),
				},
			},
		},
	}
}

func k8sNodesWorkerOSAttributes() map[string]rschema.Attribute {
	return map[string]rschema.Attribute{
		"os_image": k8sNodesOSImageAttribute(),
		"kernel_modules": rschema.ListNestedAttribute{
			Optional: true,
			MarkdownDescription: "Kernel modules listed for every worker to load, written to `kernelModules` and " +
				"emitted as Talos `machine.kernel.modules`. Unset, the key is left out of the spec, and the chart lists `nvidia` " +
				"(with `NVreg_NvLinkDisable=1`), `nvidia_uvm`, `nvidia_drm`, and `nvidia_modeset` on a pool whose " +
				"`gpus` names an `nvidia.com/` resource and none on any other pool. A list replaces that choice, so `[]` lists none even " +
				"there. A change to the resulting module list rolls the pool's workers.",
			NestedObject: rschema.NestedAttributeObject{
				Attributes: map[string]rschema.Attribute{
					attrName: rschema.StringAttribute{
						Required:            true,
						MarkdownDescription: "Module name as `modprobe` takes it, such as `nvidia_uvm`.",
					},
					"parameters": rschema.ListAttribute{
						Optional:            true,
						ElementType:         types.StringType,
						Validators:          []validator.List{listvalidator.NoNullValues()},
						MarkdownDescription: "Module parameters, each a bare `key=value` string.",
					},
				},
			},
		},
	}
}

// k8sNodesHealthAttributes returns the machine health check and autoscaler
// registration attributes.
func k8sNodesHealthAttributes() map[string]rschema.Attribute {
	return map[string]rschema.Attribute{
		"max_unhealthy": rschema.StringAttribute{
			Optional: true, Computed: true,
			Default: stringdefault.StaticString("50%"),
			MarkdownDescription: "How many of the pool's nodes may be unhealthy before remediation pauses, as a " +
				"percentage (`50%`) or a bare integer (`1`). Drop to `0%` once the pool is stable.",
		},
		"node_startup_timeout": rschema.StringAttribute{
			Optional: true, Computed: true,
			Validators: []validator.String{stringvalidator.RegexMatches(
				regexp.MustCompile(`^(0|(\d+(\.\d+)?(ns|us|µs|ms|s|m|h))+)$`),
				"must be a duration such as `20m` or `1h30m`")},
			MarkdownDescription: "How long a machine may take to reach `Ready` before it counts as unhealthy, " +
				"written to `nodeStartupTimeout`. A duration such as `20m` or `1h30m`. Chart default: `20m`.",
		},
		"max_node_provision_time": rschema.StringAttribute{
			Optional: true, Computed: true,
			MarkdownDescription: "How long the cluster-autoscaler waits for a new worker to register as a node, " +
				"written to `maxNodeProvisionTime`. " + k8sNodesTimerFormat + " Chart default: `30m`.",
		},
		"ready_unknown_timeout": rschema.StringAttribute{
			Optional: true, Computed: true,
			MarkdownDescription: "How long a worker node may report `Ready=Unknown` before its machine counts as " +
				"unhealthy, written to `readyUnknownTimeout`. " + k8sNodesTimerFormat + " Chart default: `5m`.",
		},
		"ready_false_timeout": rschema.StringAttribute{
			Optional: true, Computed: true,
			MarkdownDescription: "How long a worker node may report `Ready=False` before its machine counts as " +
				"unhealthy, written to `readyFalseTimeout`. " + k8sNodesTimerFormat + " Chart default: `10m`.",
		},
	}
}

// k8sNodesLifecycleAttributes returns the version, rollout, kubelet, Talos, and
// serial console attributes.
func k8sNodesLifecycleAttributes() map[string]rschema.Attribute {
	return map[string]rschema.Attribute{
		"max_unavailable": rschema.Int64Attribute{
			Optional:   true,
			Validators: []validator.Int64{int64validator.Between(0, math.MaxInt32)},
			MarkdownDescription: "How many workers a rollout may remove before their replacements are up, written " +
				"to `maxUnavailable`. Unset, the key is left out of the spec.",
		},
		"log_serial_console": rschema.BoolAttribute{
			Optional: true, Computed: true,
			MarkdownDescription: "Whether to stream each worker VM's guest serial console into a " +
				"`guest-console-log` container readable with `kubectl logs`, written to `logSerialConsole`. " +
				"Chart default: `false`.",
		},
		attrVersion: rschema.StringAttribute{
			Optional: true, Computed: true,
			Default:    stringdefault.StaticString("v1.35"),
			Validators: []validator.String{stringvalidator.OneOf("v1.35", "v1.34", "v1.33", "v1.32", "v1.31")},
			MarkdownDescription: "Kubernetes major.minor version the pool joins. It must not be ahead of the " +
				"parent cluster's version, and may lag it during a rolling upgrade: bump " +
				"the parent first, then each pool. It must also satisfy the Talos/Kubernetes support matrix against " +
				"`talos.version`, and against the release `os_image` pins when it pins one.",
		},
		"kubelet": rschema.SingleNestedAttribute{
			Optional: true,
			MarkdownDescription: "Kubelet resource reservations, written to `kubelet`. Every field is left out of " +
				"the spec unless set.",
			Attributes: map[string]rschema.Attribute{
				"eviction_hard_memory":   k8sNodesChartField("Hard memory eviction threshold, absolute (`200Mi`) or a percentage (`7%`)."),
				"eviction_soft_memory":   k8sNodesChartField("Soft memory eviction threshold, absolute (`1Gi`) or a percentage (`10%`)."),
				"kube_reserved_cpu":      k8sNodesChartField("CPU reserved for kubelet and the container runtime."),
				"kube_reserved_memory":   k8sNodesChartField("Memory reserved for kubelet and the container runtime."),
				"system_reserved_cpu":    k8sNodesChartField("CPU reserved for the host OS."),
				"system_reserved_memory": k8sNodesChartField("Memory reserved for the host OS."),
			},
		},
		"talos": k8sNodesTalosAttribute(),
	}
}

func k8sNodesTalosAttribute() rschema.SingleNestedAttribute {
	return rschema.SingleNestedAttribute{
		Optional: true,
		MarkdownDescription: "Talos worker configuration for this pool. Every field is left out of " +
			"the spec unless set.",
		Attributes: map[string]rschema.Attribute{
			attrVersion: k8sNodesChartField("Talos release, written to `talos.version`."),
			"schematic_id": k8sNodesChartField("Talos image-factory schematic ID, written to " +
				"`talos.schematicID`."),
			"image_factory_url": k8sNodesChartField("Base URL of the Talos Image Factory, written to " +
				"`talos.imageFactoryURL`. No trailing slash."),
			"installer_repository": k8sNodesChartField("OCI repository prefix for the Talos installer image, " +
				"written to `talos.installerRepository` and resolved as `<installer_repository>/<schematic>:<release>` " +
				"for the schematic and release the pool resolves, an `os_image` override included. No trailing " +
				"slash."),
			"image_factory_ca": k8sNodesChartField("Complete PEM certificate block(s), written to " +
				"`talos.imageFactoryCA`."),
			"sysctls": rschema.MapAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Validators:  []validator.Map{mapvalidator.NoNullValues()},
				MarkdownDescription: "Sysctl overrides, written to `talos.sysctls` and rendered into Talos " +
					"`machine.sysctls` on this pool's workers, such as `{ \"user.max_user_namespaces\" = \"11255\" }`. Adding, changing, or " +
					"removing an override rolls the pool's workers.",
			},
			"registry_mirrors": rschema.StringAttribute{
				Optional:   true,
				CustomType: jsontypes.NormalizedType{},
				MarkdownDescription: "Talos `machine.registries.mirrors` for the workers, as a JSON object keyed " +
					"by registry host, written to `talos.registryMirrors`, such as " +
					"`jsonencode({ \"ghcr.io\" = { endpoints = [\"https://mirror.example.com\"] } })`.",
			},
		},
	}
}

// k8sNodesChartField returns a field of a chart-owned nested block. It is
// optional and deliberately not computed: the value the server resolves for an
// unset field must not reach state, or the next update would write it back as
// an explicit spec key and pin the pool to it.
func k8sNodesChartField(description string) rschema.StringAttribute {
	return rschema.StringAttribute{Optional: true, MarkdownDescription: description}
}

func kubernetesNodesSchema() rschema.Schema {
	attributes := identityResourceAttributes(k8sNodesNameDescription)

	maps.Copy(attributes, k8sNodesSizingAttributes())
	maps.Copy(attributes, k8sNodesPodCPUAttributes())
	maps.Copy(attributes, k8sNodesNetworkAttributes())
	maps.Copy(attributes, k8sNodesWorkerOSAttributes())
	maps.Copy(attributes, k8sNodesHealthAttributes())
	maps.Copy(attributes, k8sNodesLifecycleAttributes())
	maps.Copy(attributes, statusResourceAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return rschema.Schema{
		MarkdownDescription: k8sNodesDescription,
		Attributes:          attributes,
	}
}

func k8sNodesDataSourceAttributes() map[string]dsschema.Attribute {
	return map[string]dsschema.Attribute{
		"cluster":        dsschema.StringAttribute{Computed: true, MarkdownDescription: "Parent Kubernetes cluster the pool attaches to."},
		attrStorageClass: dsschema.StringAttribute{Computed: true, MarkdownDescription: "StorageClass for the worker node system disks."},
		"min_replicas":   dsschema.Int64Attribute{Computed: true, MarkdownDescription: "Minimum number of nodes."},
		"max_replicas":   dsschema.Int64Attribute{Computed: true, MarkdownDescription: "Maximum number of nodes."},
		"instance_type":  dsschema.StringAttribute{Computed: true, MarkdownDescription: "Instance type."},
		"disk_size":      dsschema.StringAttribute{Computed: true, MarkdownDescription: "System disk size for each worker VM."},
		"roles":          dsschema.ListAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "Node roles."},
		attrResources: dsschema.SingleNestedAttribute{
			Computed:            true,
			MarkdownDescription: "Explicit CPU and memory per node, when set.",
			Attributes: map[string]dsschema.Attribute{
				attrCPU:    dsschema.StringAttribute{Computed: true, MarkdownDescription: "CPU available to each node."},
				attrMemory: dsschema.StringAttribute{Computed: true, MarkdownDescription: "Memory available to each node."},
			},
		},
		"gpus":                 vmNameListDataSourceAttribute("GPUs attached to each node."),
		"max_unhealthy":        dsschema.StringAttribute{Computed: true, MarkdownDescription: "Unhealthy-node budget before remediation pauses."},
		"node_startup_timeout": dsschema.StringAttribute{Computed: true, MarkdownDescription: "The spec's `nodeStartupTimeout`."},
		attrVersion:            dsschema.StringAttribute{Computed: true, MarkdownDescription: "Kubernetes version the pool joins."},
		"kubelet": dsschema.SingleNestedAttribute{
			Computed:            true,
			MarkdownDescription: "Kubelet resource reservations.",
			Attributes: map[string]dsschema.Attribute{
				"eviction_hard_memory":   dsschema.StringAttribute{Computed: true, MarkdownDescription: "Hard memory eviction threshold."},
				"eviction_soft_memory":   dsschema.StringAttribute{Computed: true, MarkdownDescription: "Soft memory eviction threshold."},
				"kube_reserved_cpu":      dsschema.StringAttribute{Computed: true, MarkdownDescription: "CPU reserved for kubelet and the container runtime."},
				"kube_reserved_memory":   dsschema.StringAttribute{Computed: true, MarkdownDescription: "Memory reserved for kubelet and the container runtime."},
				"system_reserved_cpu":    dsschema.StringAttribute{Computed: true, MarkdownDescription: "CPU reserved for the host OS."},
				"system_reserved_memory": dsschema.StringAttribute{Computed: true, MarkdownDescription: "Memory reserved for the host OS."},
			},
		},
		"talos": dsschema.SingleNestedAttribute{
			Computed:            true,
			MarkdownDescription: "Talos worker configuration for this pool.",
			Attributes: map[string]dsschema.Attribute{
				attrVersion:            dsschema.StringAttribute{Computed: true, MarkdownDescription: "Talos release."},
				"schematic_id":         dsschema.StringAttribute{Computed: true, MarkdownDescription: "Talos image-factory schematic ID."},
				"image_factory_url":    dsschema.StringAttribute{Computed: true, MarkdownDescription: "Talos Image Factory base URL."},
				"installer_repository": dsschema.StringAttribute{Computed: true, MarkdownDescription: "Talos installer image repository."},
				"image_factory_ca":     dsschema.StringAttribute{Computed: true, MarkdownDescription: "PEM CA bundle."},
				"sysctls":              dsschema.MapAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "Sysctl overrides on the workers."},
				"registry_mirrors":     dsschema.StringAttribute{Computed: true, CustomType: jsontypes.NormalizedType{}, MarkdownDescription: "Registry mirrors as a JSON object."},
			},
		},
	}
}

func k8sNodesPoolDataSourceAttributes() map[string]dsschema.Attribute {
	return map[string]dsschema.Attribute{
		"max_node_provision_time": dsschema.StringAttribute{Computed: true, MarkdownDescription: "The spec's `maxNodeProvisionTime`."},
		"ready_unknown_timeout":   dsschema.StringAttribute{Computed: true, MarkdownDescription: "The spec's `readyUnknownTimeout`."},
		"ready_false_timeout":     dsschema.StringAttribute{Computed: true, MarkdownDescription: "The spec's `readyFalseTimeout`."},
		"network": dsschema.SingleNestedAttribute{
			Computed:            true,
			MarkdownDescription: "The spec's `network`, null when unset.",
			Attributes: map[string]dsschema.Attribute{
				attrName: dsschema.StringAttribute{Computed: true, MarkdownDescription: "VirtualPrivateCloud name."},
			},
		},
		"os_image": dsschema.SingleNestedAttribute{
			Computed:            true,
			MarkdownDescription: "Worker OS image source; null when unset.",
			Attributes: map[string]dsschema.Attribute{
				"builtin": dsschema.SingleNestedAttribute{
					Computed:            true,
					MarkdownDescription: "The spec's `osImage.builtin`, null when unset.",
					Attributes: map[string]dsschema.Attribute{
						"schematic_id": dsschema.StringAttribute{Computed: true, MarkdownDescription: "Talos schematic."},
						attrVersion:    dsschema.StringAttribute{Computed: true, MarkdownDescription: "Talos release."},
					},
				},
				"factory": dsschema.SingleNestedAttribute{
					Computed:            true,
					MarkdownDescription: "The spec's `osImage.factory`, null when unset.",
					Attributes: map[string]dsschema.Attribute{
						"image_factory_url": dsschema.StringAttribute{Computed: true, MarkdownDescription: "Image Factory base URL."},
						"schematic_id":      dsschema.StringAttribute{Computed: true, MarkdownDescription: "Talos schematic."},
						attrVersion:         dsschema.StringAttribute{Computed: true, MarkdownDescription: "Talos release."},
					},
				},
			},
		},
		"kernel_modules": dsschema.ListNestedAttribute{
			Computed:            true,
			MarkdownDescription: "Kernel modules listed for every worker to load; null when unset.",
			NestedObject: dsschema.NestedAttributeObject{
				Attributes: map[string]dsschema.Attribute{
					attrName:     dsschema.StringAttribute{Computed: true, MarkdownDescription: "Module name."},
					"parameters": dsschema.ListAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "Module parameters."},
				},
			},
		},
		"route_table":        dsschema.StringAttribute{Computed: true, MarkdownDescription: "The spec's `routeTable`."},
		"max_unavailable":    dsschema.Int64Attribute{Computed: true, MarkdownDescription: "The spec's `maxUnavailable`, null when unset."},
		"pod_cpu_limit":      dsschema.StringAttribute{Computed: true, MarkdownDescription: "The spec's `podCpuLimit`, null when unset."},
		"pod_cpu_request":    dsschema.StringAttribute{Computed: true, MarkdownDescription: "The spec's `podCpuRequest`, null when unset."},
		"log_serial_console": dsschema.BoolAttribute{Computed: true, MarkdownDescription: "The spec's `logSerialConsole`."},
	}
}

func kubernetesNodesDataSourceSchema() dsschema.Schema {
	attributes := identityDataSourceAttributes("Node pool name (`<cluster>-<pool>`).")

	maps.Copy(attributes, k8sNodesDataSourceAttributes())
	maps.Copy(attributes, k8sNodesPoolDataSourceAttributes())
	maps.Copy(attributes, statusDataSourceAttributes())

	return dsschema.Schema{
		MarkdownDescription: "Read an existing Cozystack Kubernetes worker node pool by name and namespace.",
		Attributes:          attributes,
	}
}
