package provider

import (
	"context"
	"encoding/json"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// bucketModel maps the cozystack_bucket schema to Go types. The spec attributes
// mirror the json tags of the pinned bucket.ConfigSpec one-to-one.
type bucketModel struct {
	ID        types.String `tfsdk:"id"`
	Name      types.String `tfsdk:"name"`
	Namespace types.String `tfsdk:"namespace"`
	Locking   types.Bool   `tfsdk:"locking"`

	LockingDefaultRetention types.Bool `tfsdk:"locking_default_retention"`

	StoragePool  types.String `tfsdk:"storage_pool"`
	UI           types.Bool   `tfsdk:"ui"`
	PublicRead   types.Bool   `tfsdk:"public_read"`
	Users        types.Map    `tfsdk:"users"`
	Ready        types.Bool   `tfsdk:"ready"`
	ChartVersion types.String `tfsdk:"chart_version"`
	UID          types.String `tfsdk:"uid"`
	Credentials  types.Map    `tfsdk:"credentials"`

	SchedulingClass types.String `tfsdk:"scheduling_class"`
}

type bucketResourceModel struct {
	bucketModel

	WaitForReady types.Bool   `tfsdk:"wait_for_ready"`
	WaitTimeout  types.String `tfsdk:"wait_timeout"`
}

func (m *bucketResourceModel) waitConfig() (types.Bool, types.String) {
	return m.WaitForReady, m.WaitTimeout
}

func bucketCredentialsObjectType() map[string]attr.Type {
	return map[string]attr.Type{
		"bucket_name": types.StringType,
		"endpoint":    types.StringType,
		"region":      types.StringType,
		"access_key":  types.StringType,
		"secret_key":  types.StringType,
	}
}

// bucketInfo is the COSI BucketInfo blob stored under the `BucketInfo` key of a
// bucket user's credentials Secret.
type bucketInfo struct {
	Spec struct {
		BucketName string `json:"bucketName"`
		SecretS3   struct {
			Endpoint        string `json:"endpoint"`
			Region          string `json:"region"`
			AccessKeyID     string `json:"accessKeyID"` //nolint:tagliatelle // COSI BucketInfo uses accessKeyID verbatim
			AccessSecretKey string `json:"accessSecretKey"`
		} `json:"secretS3"`
	} `json:"spec"`
}

// readOutputs reads each user's S3 credentials, which the chart materialises as
// the Secret `bucket-<name>-<user>` (key `BucketInfo`, a COSI blob). Secrets
// appear asynchronously, so users without one are simply omitted from credentials.
func (m *bucketModel) readOutputs(ctx context.Context, api *client.Client) diag.Diagnostics {
	var diags diag.Diagnostics

	credentialsType := types.ObjectType{AttrTypes: bucketCredentialsObjectType()}
	m.Credentials = types.MapNull(credentialsType)

	if m.Users.IsNull() || m.Users.IsUnknown() {
		return diags
	}

	namespace, name := m.identity()
	entries := map[string]attr.Value{}

	for user := range m.Users.Elements() {
		data, found, err := api.GetSecretData(ctx, namespace, "bucket-"+name+"-"+user)
		if err != nil {
			diags.AddError("Unable to read bucket credentials", err.Error())

			return diags
		}

		blob, hasBlob := data["BucketInfo"]
		if !found || !hasBlob {
			continue
		}

		var info bucketInfo
		if jsonErr := json.Unmarshal(blob, &info); jsonErr != nil {
			diags.AddError("Unable to parse bucket credentials", jsonErr.Error())

			return diags
		}

		entries[user] = types.ObjectValueMust(bucketCredentialsObjectType(), map[string]attr.Value{
			"bucket_name": types.StringValue(info.Spec.BucketName),
			"endpoint":    types.StringValue(info.Spec.SecretS3.Endpoint),
			"region":      types.StringValue(info.Spec.SecretS3.Region),
			"access_key":  types.StringValue(info.Spec.SecretS3.AccessKeyID),
			"secret_key":  types.StringValue(info.Spec.SecretS3.AccessSecretKey),
		})
	}

	if len(entries) > 0 {
		m.Credentials = types.MapValueMust(credentialsType, entries)
	}

	return diags
}

// outputsPending reports whether any declared user is still without the Secret
// that carries its credentials.
func (m *bucketModel) outputsPending() bool {
	if m.Users.IsNull() || m.Users.IsUnknown() {
		return false
	}

	return len(m.Credentials.Elements()) < len(m.Users.Elements())
}

type bucketUserModel struct {
	Readonly types.Bool `tfsdk:"readonly"`
}

func bucketUserObjectType() map[string]attr.Type {
	return map[string]attr.Type{"readonly": types.BoolType}
}

// identity returns the bucket's namespace and name.
func (m *bucketModel) identity() (string, string) {
	return m.Namespace.ValueString(), m.Name.ValueString()
}

// expand converts the Terraform model into a client.Application ready to send.
func (m *bucketModel) expand(ctx context.Context) (*client.Application, diag.Diagnostics) {
	var diags diag.Diagnostics

	users, uDiags := expandBucketUsers(ctx, m.Users)
	diags.Append(uDiags...)

	if diags.HasError() {
		return nil, diags
	}

	spec := map[string]any{
		"locking":     m.Locking.ValueBool(),
		"storagePool": m.StoragePool.ValueString(),
		"users":       users,
	}

	setOptionalString(spec, specSchedulingClass, m.SchedulingClass)
	setBucketToggle(spec, "ui", m.UI)
	setBucketToggle(spec, "publicRead", m.PublicRead)
	setBucketToggle(spec, "lockingDefaultRetention", m.LockingDefaultRetention)

	return &client.Application{
		Name:      m.Name.ValueString(),
		Namespace: m.Namespace.ValueString(),
		Spec:      spec,
	}, diags
}

// flatten populates the Terraform model from the server view of a bucket.
func (m *bucketModel) flatten(app *client.Application) diag.Diagnostics {
	var diags diag.Diagnostics

	m.ID = types.StringValue(app.Namespace + "/" + app.Name)
	m.Name = types.StringValue(app.Name)
	m.Namespace = types.StringValue(app.Namespace)
	m.SchedulingClass = specNonEmptyStringOrNull(app.Spec, specSchedulingClass)
	m.Locking = types.BoolValue(specBool(app.Spec, "locking"))
	m.StoragePool = types.StringValue(specString(app.Spec, "storagePool"))
	m.UI = bucketToggleOrNull(app.Spec, "ui")
	m.PublicRead = bucketToggleOrNull(app.Spec, "publicRead")
	m.LockingDefaultRetention = bucketToggleOrNull(app.Spec, "lockingDefaultRetention")

	users, uDiags := flattenBucketUsers(app.Spec["users"])
	diags.Append(uDiags...)

	m.Users = users

	m.Ready = types.BoolValue(app.Status.Ready)
	m.ChartVersion = types.StringValue(app.Status.Version)
	m.UID = types.StringValue(app.UID)

	return diags
}

// expandBucketUsers renders the users map into a spec submap.
func expandBucketUsers(ctx context.Context, value types.Map) (map[string]any, diag.Diagnostics) {
	var diags diag.Diagnostics

	out := map[string]any{}

	if value.IsNull() || value.IsUnknown() {
		return out, diags
	}

	elements := map[string]bucketUserModel{}
	diags.Append(value.ElementsAs(ctx, &elements, false)...)

	if diags.HasError() {
		return out, diags
	}

	for name, user := range elements {
		out[name] = map[string]any{"readonly": user.Readonly.ValueBool()}
	}

	return out, diags
}

// flattenBucketUsers builds the users map from a spec submap.
func flattenBucketUsers(raw any) (types.Map, diag.Diagnostics) {
	return flattenObjectMap(raw, bucketUserObjectType(), func(user map[string]any) map[string]attr.Value {
		readonly, _ := user["readonly"].(bool)

		return map[string]attr.Value{"readonly": types.BoolValue(readonly)}
	})
}

func setBucketToggle(spec map[string]any, key string, value types.Bool) {
	if value.IsNull() || value.IsUnknown() {
		return
	}

	spec[key] = value.ValueBool()
}

// bucketToggleOrNull reads a boolean back as null when the key is absent, so a
// toggle that defaults to true never reads as false.
func bucketToggleOrNull(spec map[string]any, key string) types.Bool {
	value, ok := spec[key].(bool)
	if !ok {
		return types.BoolNull()
	}

	return types.BoolValue(value)
}
