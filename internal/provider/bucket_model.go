package provider

import (
	"context"
	"encoding/json"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// bucketModel maps the cozystack_bucket schema to Go types.
type bucketModel struct {
	bucketSpec

	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Namespace    types.String `tfsdk:"namespace"`
	Ready        types.Bool   `tfsdk:"ready"`
	ChartVersion types.String `tfsdk:"chart_version"`
	UID          types.String `tfsdk:"uid"`
	Credentials  types.Map    `tfsdk:"credentials"`

	PublicRead      types.Bool   `tfsdk:"public_read"`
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
			diags.Append(outputsReadError("Unable to read bucket credentials", err))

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

func (m *bucketModel) identity() (string, string) {
	return m.Namespace.ValueString(), m.Name.ValueString()
}

func (m *bucketModel) expand(ctx context.Context) (*client.Application, diag.Diagnostics) {
	spec, diags := m.expandSpec(ctx)
	if diags.HasError() {
		return nil, diags
	}

	setOptionalBool(spec, "publicRead", m.PublicRead)
	setOptionalString(spec, specSchedulingClass, m.SchedulingClass)

	return &client.Application{
		Name:      m.Name.ValueString(),
		Namespace: m.Namespace.ValueString(),
		Spec:      spec,
	}, diags
}

func (m *bucketModel) flatten(app *client.Application) diag.Diagnostics {
	diags := m.flattenSpec(context.Background(), app.Spec)

	m.ID = types.StringValue(app.Namespace + "/" + app.Name)
	m.Name = types.StringValue(app.Name)
	m.Namespace = types.StringValue(app.Namespace)
	m.PublicRead = specBoolOrNull(app.Spec, "publicRead")
	m.SchedulingClass = specNonEmptyStringOrNull(app.Spec, specSchedulingClass)
	m.Ready = types.BoolValue(app.Status.Ready)
	m.ChartVersion = types.StringValue(app.Status.Version)
	m.UID = types.StringValue(app.UID)

	return diags
}
