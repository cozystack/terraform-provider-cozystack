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
	"The `talos` and `kubelet` blocks are left to the chart unless set, and stay out of state when unset, so a " +
	"pool keeps following the Talos release and schematic that ship with the installed Cozystack version.\n\n" +
	"A pool cannot report `Ready` until its workers join, which needs the parent control plane up first, so " +
	"`wait_for_ready` on a pool created alongside its cluster will usually spend the whole `wait_timeout`.\n\n" +
	"An attribute whose description ends with its `Chart default:` is computed: a pool that never sets it reads the " +
	"value the server applies back into state. Removing such an attribute from the configuration plans no change. The pool " +
	"keeps the removed value until its next update for another reason, which plans the attribute as `(known " +
	"after apply)` and reverts it to the chart default, rolling the workers where the attribute does. Set the " +
	"chart default explicitly to revert at once.\n\n" +
	"Import captures the overrides an existing pool carries. Copy the imported `talos`, `kubelet`, `roles`, " +
	"and `gpus` values, and any other override, into the configuration before the first apply: an update " +
	"replaces the whole spec, so an override present on the object but absent from configuration is removed " +
	"by the first apply that updates the pool. The plan shows that change, for some attributes only as " +
	"`(known after apply)`, but only the configuration can prevent it."

const k8sNodesTimerFormat = "A positive duration in whole seconds, minutes, or hours, such as `30m` or " +
	"`1h30m`; the chart refuses a value outside that form when it renders the pool."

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
// VM's virt-launcher pod.
func k8sNodesPodCPUAttributes() map[string]rschema.Attribute {
	quantity := []validator.String{stringvalidator.RegexMatches(k8sNodesQuantity, "must be a Kubernetes quantity, such as `2` or `1500m`")}

	return map[string]rschema.Attribute{
		"pod_cpu_limit": rschema.StringAttribute{
			Optional:   true,
			Validators: quantity,
			MarkdownDescription: "CPU limit for each worker VM's virt-launcher `compute` container: the ceiling " +
				"the guest vCPUs and the QEMU emulator and IO threads share, distinct from `resources.cpu`, which " +
				"sizes the guest. Usable only on a pool sized by `resources` (both `cpu` and `memory`); the chart " +
				"refuses it with `instance_type` sizing. KubeVirt copies a declared limit into the CPU request " +
				"when the VM declares none, so setting this alone raises what every worker asks the scheduler " +
				"for; pair it with `pod_cpu_request` to move the ceiling without the request. `0` removes the " +
				"ceiling and is accepted only beside `pod_cpu_request = \"0\"`. Changing it rolls the pool's " +
				"workers. Unset, KubeVirt derives the limit from the guest vCPU count in a namespace whose " +
				"ResourceQuota limits CPU.",
		},
		"pod_cpu_request": rschema.StringAttribute{
			Optional:   true,
			Validators: quantity,
			MarkdownDescription: "CPU request for each worker VM's virt-launcher `compute` container: what the " +
				"scheduler reserves for a worker on its host, distinct from `resources.cpu`, which sizes the " +
				"guest. Pair it with `pod_cpu_limit` to hold the request still while the ceiling moves. The " +
				"chart refuses it with `instance_type` sizing, above `pod_cpu_limit`, and as `0` beside a " +
				"non-zero `pod_cpu_limit`, which KubeVirt would replace with the limit. Changing it rolls the " +
				"pool's workers. Unset, KubeVirt computes the request from the guest vCPU count.",
		},
	}
}

// k8sNodesNetworkAttributes returns the cozyplane VPC and route table the
// pool's workers join.
func k8sNodesNetworkAttributes() map[string]rschema.Attribute {
	return map[string]rschema.Attribute{
		"network": rschema.SingleNestedAttribute{
			Optional: true,
			MarkdownDescription: "Joins the pool's worker VMs to a cozyplane VPC. Must name the VPC the parent " +
				"cluster's control plane runs in, which the chart checks against the running control plane, and " +
				"needs the cozyplane networking variant. Setting or changing it rolls every worker of the pool.",
			Attributes: map[string]rschema.Attribute{
				attrName: rschema.StringAttribute{
					Required: true,
					Validators: []validator.String{
						stringvalidator.LengthAtMost(63),
						stringvalidator.RegexMatches(regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`),
							"must be lowercase letters, digits, and `-`, starting and ending with a letter or digit"),
					},
					MarkdownDescription: "Name of the VirtualPrivateCloud in the pool's namespace, without the " +
						"`virtualprivatecloud-` prefix.",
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
			MarkdownDescription: "Name of a cozyplane RouteTable in the VPC's namespace that routes the pool's " +
				"worker VMs. A named table requires `network`. Setting or changing it rolls every worker of the " +
				"pool. Empty leaves them on the VPC's default table. Chart default: empty.",
		},
	}
}

func k8sNodesOSImageAttribute() rschema.SingleNestedAttribute {
	return rschema.SingleNestedAttribute{
		Optional: true,
		MarkdownDescription: "Worker OS image source. Unset, workers import the Talos raw image over HTTP from " +
			"the image factory the `talos` block resolves to. Set `builtin` to clone a golden image from the " +
			"worker image catalog instead, or `factory` to keep the HTTP import with this pool's own factory " +
			"URL, schematic, or version. The two exclude each other, and either one is a request even when " +
			"empty: `builtin = {}` clones the golden for the pool's Talos schematic and release. A change that " +
			"resolves to a different image re-images the pool's workers.",
		Attributes: map[string]rschema.Attribute{
			"builtin": rschema.SingleNestedAttribute{
				Optional: true,
				Validators: []validator.Object{
					objectvalidator.ConflictsWith(path.MatchRoot("os_image").AtName("factory")),
				},
				MarkdownDescription: "Clone a golden image from the worker image catalog. The chart refuses " +
					"the pool unless the catalog carries a golden for the resolved schematic and release, " +
					"`storage_class` matches the golden's class, and `disk_size` is at least the golden's size.",
				Attributes: map[string]rschema.Attribute{
					"schematic_id": k8sNodesChartField("Talos schematic of the golden to clone. Unset, the " +
						"pool's Talos schematic applies."),
					attrVersion: k8sNodesChartField("Talos release of the golden to clone. Unset, the pool's " +
						"Talos release applies."),
				},
			},
			"factory": rschema.SingleNestedAttribute{
				Optional: true,
				MarkdownDescription: "Import over HTTP with this pool's own image source. The installer image " +
					"still comes from `talos.installer_repository`.",
				Attributes: map[string]rschema.Attribute{
					"image_factory_url": k8sNodesChartField("Base URL of the Image Factory serving the boot " +
						"image. Unset, the pool's Talos image factory applies. No trailing slash."),
					"schematic_id": k8sNodesChartField("Talos schematic. Unset, the pool's Talos schematic " +
						"applies."),
					attrVersion: k8sNodesChartField("Talos release. Unset, the pool's Talos release applies."),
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
			MarkdownDescription: "Kernel modules loaded on every worker, emitted as Talos `machine.kernel.modules`: " +
				"a Talos system extension installs a module but does not load it. Unset, the chart decides: a " +
				"pool with an `nvidia.com/*` GPU loads `nvidia` (with `NVreg_NvLinkDisable=1`), `nvidia_uvm`, " +
				"`nvidia_drm`, and `nvidia_modeset`, and any other pool loads none. A list replaces that choice, so " +
				"`[]` loads nothing even on a GPU pool. The chart refuses a module name outside `[a-z0-9_-]`, and a " +
				"parameter that is empty, holds anything but printable ASCII without whitespace, or carries a " +
				"quote, `$`, a backtick, or a backslash. A change to the modules the pool loads rolls its workers.",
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
			MarkdownDescription: "How long a machine may take to reach `Ready` before it is remediated (Go " +
				"duration). Raise it for slow first boots. Chart default: `20m`.",
		},
		"max_node_provision_time": rschema.StringAttribute{
			Optional: true, Computed: true,
			MarkdownDescription: "How long the cluster-autoscaler waits for a new worker to register as a node. " +
				"Past it the machine stops counting toward the pool's upcoming capacity and becomes eligible " +
				"for removal, so size it above the slowest join a healthy worker takes. " + k8sNodesTimerFormat +
				" Chart default: `30m`.",
		},
		"ready_unknown_timeout": rschema.StringAttribute{
			Optional: true, Computed: true,
			MarkdownDescription: "How long a worker node may report `Ready=Unknown` before its machine is " +
				"remediated, which deletes the worker VM. " + k8sNodesTimerFormat +
				" Chart default: `5m`.",
		},
		"ready_false_timeout": rschema.StringAttribute{
			Optional: true, Computed: true,
			MarkdownDescription: "How long a worker node may report `Ready=False` before its machine is " +
				"remediated. A node without a working CNI yet reports `Ready=False`, so this is also the " +
				"budget a first boot has for the CNI to reach it. " + k8sNodesTimerFormat +
				" Chart default: `10m`.",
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
			MarkdownDescription: "How many workers a rollout (an instance type, image, or version change) may " +
				"remove before their replacements are up. Unset, the chart uses `0`, so each replacement joins " +
				"before an old worker drains, or `1` on a pool with `gpus`, whose replacement may need the GPU " +
				"the old worker holds. With `0` a rollout needs room for one extra VM: a pool short of quota or " +
				"capacity for it stalls with the new machine pending until room is made or this is set to `1`.",
		},
		"log_serial_console": rschema.BoolAttribute{
			Optional: true, Computed: true,
			MarkdownDescription: "Stream each worker VM's guest serial console into a `guest-console-log` " +
				"container beside virt-launcher, readable with `kubectl logs`: the only view of a worker that " +
				"stalls during boot before Talos answers. Changing it rolls the pool's workers, the stalled one " +
				"included, so it shows the next boot rather than the current one. It overrides the platform's " +
				"`disableSerialConsoleLog`, so check that the pool's virt-launcher pods still reach `Running` " +
				"after enabling it. Chart default: `false`.",
		},
		attrVersion: rschema.StringAttribute{
			Optional: true, Computed: true,
			Default:    stringdefault.StaticString("v1.35"),
			Validators: []validator.String{stringvalidator.OneOf("v1.35", "v1.34", "v1.33", "v1.32", "v1.31")},
			MarkdownDescription: "Kubernetes major.minor version the pool joins. It must not be ahead of the " +
				"parent cluster's version, which the render refuses, and may lag it during a rolling upgrade: bump " +
				"the parent first, then each pool. It must also satisfy the Talos/Kubernetes support matrix against " +
				"`talos.version`, and against the release `os_image` pins when it pins one.",
		},
		"kubelet": rschema.SingleNestedAttribute{
			Optional: true,
			MarkdownDescription: "Kubelet resource reservations. The reserved CPU and memory fields are computed " +
				"from the worker's size when left unset: `resources` when set, otherwise `instance_type`.",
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
		MarkdownDescription: "Talos worker image configuration for this pool. Every field follows the " +
			"chart when unset.",
		Attributes: map[string]rschema.Attribute{
			attrVersion: k8sNodesChartField("Talos release used for the worker OS image and installer, " +
				"unless `os_image` pins another."),
			"schematic_id": k8sNodesChartField("Talos image-factory schematic ID, unless `os_image` pins " +
				"another. Set it for a custom schematic carrying system extensions or extra kernel arguments."),
			"image_factory_url": k8sNodesChartField("Base URL of the Talos Image Factory serving the worker " +
				"OS disk image, unless `os_image` clones a golden or names its own factory URL. Point it at a mirror or self-hosted " +
				"factory for air-gapped installs. No trailing slash."),
			"installer_repository": k8sNodesChartField("OCI repository prefix for the Talos installer image, " +
				"resolved as `<installer_repository>/<schematic>:<release>` for the schematic and release the " +
				"pool resolves, an `os_image` override included. No trailing slash."),
			"image_factory_ca": k8sNodesChartField("Complete PEM certificate block(s) CDI trusts when it " +
				"imports the worker OS disk image over HTTPS, on the default import and `os_image.factory`; " +
				"set it for a factory served under an internal CA. On those paths the chart refuses anything " +
				"but certificate blocks, and setting or clearing it rolls the pool's workers, while replacing " +
				"one CA with another updates the trusted bundle without a roll. A pool on `os_image.builtin` " +
				"does not use it."),
			"sysctls": rschema.MapAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Validators:  []validator.Map{mapvalidator.NoNullValues()},
				MarkdownDescription: "Sysctl overrides rendered into Talos `machine.sysctls` on this pool's " +
					"workers, such as `{ \"user.max_user_namespaces\" = \"11255\" }`. Adding, changing, or " +
					"removing an override rolls the pool's workers.",
			},
			"registry_mirrors": rschema.StringAttribute{
				Optional:   true,
				CustomType: jsontypes.NormalizedType{},
				MarkdownDescription: "Talos `machine.registries.mirrors` for the workers, as a JSON object " +
					"mapping a registry host to `{ endpoints = [...] }`, such as " +
					"`jsonencode({ \"ghcr.io\" = { endpoints = [\"https://mirror.example.com\"] } })`. Talos " +
					"still falls back to the upstream registry unless a host sets `skipFallback`. A change " +
					"rolls the pool's workers.",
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
		"node_startup_timeout": dsschema.StringAttribute{Computed: true, MarkdownDescription: "Machine startup budget before remediation."},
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
			MarkdownDescription: "Talos worker image configuration.",
			Attributes: map[string]dsschema.Attribute{
				attrVersion:            dsschema.StringAttribute{Computed: true, MarkdownDescription: "Talos release."},
				"schematic_id":         dsschema.StringAttribute{Computed: true, MarkdownDescription: "Talos image-factory schematic ID."},
				"image_factory_url":    dsschema.StringAttribute{Computed: true, MarkdownDescription: "Talos Image Factory base URL."},
				"installer_repository": dsschema.StringAttribute{Computed: true, MarkdownDescription: "Talos installer image repository."},
				"image_factory_ca":     dsschema.StringAttribute{Computed: true, MarkdownDescription: "PEM CA bundle trusted for the image import."},
				"sysctls":              dsschema.MapAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "Sysctl overrides on the workers."},
				"registry_mirrors":     dsschema.StringAttribute{Computed: true, CustomType: jsontypes.NormalizedType{}, MarkdownDescription: "Registry mirrors as a JSON object."},
			},
		},
	}
}

func k8sNodesPoolDataSourceAttributes() map[string]dsschema.Attribute {
	return map[string]dsschema.Attribute{
		"max_node_provision_time": dsschema.StringAttribute{Computed: true, MarkdownDescription: "How long the cluster-autoscaler waits for a new worker to register."},
		"ready_unknown_timeout":   dsschema.StringAttribute{Computed: true, MarkdownDescription: "How long a node may report `Ready=Unknown` before remediation."},
		"ready_false_timeout":     dsschema.StringAttribute{Computed: true, MarkdownDescription: "How long a node may report `Ready=False` before remediation."},
		"network": dsschema.SingleNestedAttribute{
			Computed:            true,
			MarkdownDescription: "Cozyplane VPC the pool's workers join, when set.",
			Attributes: map[string]dsschema.Attribute{
				attrName: dsschema.StringAttribute{Computed: true, MarkdownDescription: "VirtualPrivateCloud name."},
			},
		},
		"os_image": dsschema.SingleNestedAttribute{
			Computed:            true,
			MarkdownDescription: "Worker OS image source, when set; null imports from the `talos` image factory.",
			Attributes: map[string]dsschema.Attribute{
				"builtin": dsschema.SingleNestedAttribute{
					Computed:            true,
					MarkdownDescription: "Golden image cloned from the worker image catalog, when chosen.",
					Attributes: map[string]dsschema.Attribute{
						"schematic_id": dsschema.StringAttribute{Computed: true, MarkdownDescription: "Talos schematic of the golden."},
						attrVersion:    dsschema.StringAttribute{Computed: true, MarkdownDescription: "Talos release of the golden."},
					},
				},
				"factory": dsschema.SingleNestedAttribute{
					Computed:            true,
					MarkdownDescription: "Pool-specific HTTP image source, when chosen.",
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
			MarkdownDescription: "Kernel modules loaded on every worker, when set; null leaves the choice to the chart.",
			NestedObject: dsschema.NestedAttributeObject{
				Attributes: map[string]dsschema.Attribute{
					attrName:     dsschema.StringAttribute{Computed: true, MarkdownDescription: "Module name."},
					"parameters": dsschema.ListAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "Module parameters."},
				},
			},
		},
		"route_table":        dsschema.StringAttribute{Computed: true, MarkdownDescription: "Cozyplane RouteTable routing the pool's workers; empty for the VPC's default table."},
		"max_unavailable":    dsschema.Int64Attribute{Computed: true, MarkdownDescription: "Workers a rollout may remove before their replacements are up, when set."},
		"pod_cpu_limit":      dsschema.StringAttribute{Computed: true, MarkdownDescription: "CPU limit of each worker's virt-launcher `compute` container, when set."},
		"pod_cpu_request":    dsschema.StringAttribute{Computed: true, MarkdownDescription: "CPU request of each worker's virt-launcher `compute` container, when set."},
		"log_serial_console": dsschema.BoolAttribute{Computed: true, MarkdownDescription: "Whether worker serial consoles are streamed to a `guest-console-log` container."},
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
