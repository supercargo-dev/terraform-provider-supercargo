package provider

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	hubv1 "github.com/supercargo-dev/core/gen/go/hub/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestSupercargoDataProductDataSource_Iceberg_ProtoV6Subcutaneous(t *testing.T) {
	t.Parallel()

	setupCtx, setupCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer setupCancel()

	srv, err := testAccProtoV6ProviderFactories["supercargo"]()
	require.NoError(t, err)

	schemaResp, err := srv.GetProviderSchema(setupCtx, &tfprotov6.GetProviderSchemaRequest{})
	require.NoError(t, err)
	require.Empty(t, schemaResp.Diagnostics)

	provType, ok := schemaResp.Provider.Block.ValueType().(tftypes.Object)
	require.True(t, ok)
	provVals := buildNullObjectAttrMap(provType)
	provVals["hub_address"] = tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
	provDyn, err := tfprotov6.NewDynamicValue(provType, tftypes.NewValue(provType, provVals))
	require.NoError(t, err)

	cfgResp, err := srv.ConfigureProvider(setupCtx, &tfprotov6.ConfigureProviderRequest{
		TerraformVersion: "1.5.7",
		Config:           &provDyn,
	})
	require.NoError(t, err)
	require.Empty(t, cfgResp.Diagnostics)

	dsSchema, ok := schemaResp.DataSourceSchemas["supercargo_data_product"]
	require.True(t, ok)
	dsType, ok := dsSchema.Block.ValueType().(tftypes.Object)
	require.True(t, ok)

	t.Run("iceberg lens view and direct table expose canonical attributes and schema_json", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		tempDir := t.TempDir()
		manifestPath := filepath.Join(tempDir, "orders.product.sc.yaml")
		require.NoError(t, os.WriteFile(manifestPath, []byte(`apiVersion: supercargo.dev/v1
kind: DataProduct
slug: orders
meta:
  urn: urn:supercargo:hub:product:orders:v1
  owner:
    team_name: orders-team
output_ports:
  - name: orders_replica
    physical:
      bigquery:
        project: proj-iceberg
        location: europe-west1
`), 0644))

		lockDir := filepath.Join(tempDir, ".supercargo", "lock", "orders")
		require.NoError(t, os.MkdirAll(filepath.Join(lockDir, "views"), 0755))
		require.NoError(t, os.MkdirAll(filepath.Join(lockDir, "schemas"), 0755))
		require.NoError(t, os.MkdirAll(filepath.Join(lockDir, "ingress"), 0755))
		require.NoError(t, os.MkdirAll(filepath.Join(lockDir, "contracts"), 0755))

		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "dataproduct.odps.yaml"), []byte(`apiVersion: v1.1.0
kind: DataProduct
id: urn:supercargo:hub:product:orders
inputPorts:
  - name: orders_stream
    source: managed
outputPorts:
  - name: orders_replica
    contractUrn: urn:supercargo:hub:contract:orders-orders_replica:v1
    lens: replica
    sourceRef: orders_stream
    materialization: view
    physical:
      bigquery:
        storageFormat: iceberg
        connectionId: proj-iceberg.europe-west1.biglake-conn
        storageUri: gs://iceberg-orders-lake/staging/orders_stream/
        location: europe-west1
  - name: orders_direct
    contractUrn: urn:supercargo:hub:contract:orders-orders_direct:v1
    materialization: table
    physical:
      bigquery:
        storageFormat: iceberg
        connectionId: projects/proj-iceberg/locations/europe-west1/connections/biglake-conn
        storageUri: gs://iceberg-orders-lake/direct/orders_direct
        location: europe-west1
`), 0644))

		require.NoError(t, os.WriteFile(
			filepath.Join(lockDir, "views", "orders_replica.sql"),
			[]byte("CREATE OR REPLACE VIEW `proj-iceberg.orders.orders_replica` AS SELECT order_id FROM `proj-iceberg.orders_internal.orders_stream`;"),
			0644,
		))
		require.NoError(t, os.WriteFile(
			filepath.Join(lockDir, "ingress", "orders_stream.contract.yaml"),
			[]byte("meta:\n  urn: urn:supercargo:hub:contract:orders-internal-orders_stream:v1\n  data_asset: orders_stream\n"),
			0644,
		))
		require.NoError(t, os.WriteFile(
			filepath.Join(lockDir, "schemas", "orders_internal.orders_stream.schema.json"),
			[]byte(`[{"name":"order_id","type":"STRING","mode":"REQUIRED"}]`),
			0644,
		))
		directSchema := `[{"name":"order_id","type":"STRING","mode":"REQUIRED"},{"name":"amount","type":"NUMERIC","mode":"REQUIRED"}]`
		require.NoError(t, os.WriteFile(
			filepath.Join(lockDir, "schemas", "orders_direct.schema.json"),
			[]byte(directSchema),
			0644,
		))

		cfg := buildDataProductProtoConfig(t, dsType, manifestPath, "proj-iceberg", lockDir, "", "")
		readResp, err := srv.ReadDataSource(ctx, &tfprotov6.ReadDataSourceRequest{
			TypeName: "supercargo_data_product",
			Config:   cfg,
		})
		require.NoError(t, err)
		require.Empty(t, readResp.Diagnostics)

		stateVal, err := readResp.State.Unmarshal(dsType)
		require.NoError(t, err)
		var stateMap map[string]tftypes.Value
		require.NoError(t, stateVal.As(&stateMap))

		var outputs map[string]tftypes.Value
		require.NoError(t, stateMap["outputs"].As(&outputs))
		require.Len(t, outputs, 2)

		var viewAttrs map[string]tftypes.Value
		require.NoError(t, outputs["urn:supercargo:hub:contract:orders-orders_replica:v1"].As(&viewAttrs))
		assertStringAttr(t, viewAttrs, "materialization", "view")
		assertStringAttr(t, viewAttrs, "storage_format", "iceberg")
		assertStringAttr(t, viewAttrs, "connection_id", "projects/proj-iceberg/locations/europe-west1/connections/biglake-conn")
		assertStringAttr(t, viewAttrs, "connection_short_id", "biglake-conn")
		assertStringAttr(t, viewAttrs, "connection_project", "proj-iceberg")
		assertStringAttr(t, viewAttrs, "connection_location", "europe-west1")
		assertStringAttr(t, viewAttrs, "storage_uri", "gs://iceberg-orders-lake/staging/orders_stream")
		assertStringAttr(t, viewAttrs, "iceberg_bucket", "iceberg-orders-lake")
		assertStringAttr(t, viewAttrs, "schema_json", "")

		var directAttrs map[string]tftypes.Value
		require.NoError(t, outputs["urn:supercargo:hub:contract:orders-orders_direct:v1"].As(&directAttrs))
		assertStringAttr(t, directAttrs, "materialization", "table")
		assertStringAttr(t, directAttrs, "storage_format", "iceberg")
		assertStringAttr(t, directAttrs, "connection_id", "projects/proj-iceberg/locations/europe-west1/connections/biglake-conn")
		assertStringAttr(t, directAttrs, "connection_short_id", "biglake-conn")
		assertStringAttr(t, directAttrs, "connection_project", "proj-iceberg")
		assertStringAttr(t, directAttrs, "connection_location", "europe-west1")
		assertStringAttr(t, directAttrs, "storage_uri", "gs://iceberg-orders-lake/direct/orders_direct")
		assertStringAttr(t, directAttrs, "iceberg_bucket", "iceberg-orders-lake")
		assertStringAttr(t, directAttrs, "schema_json", directSchema)

		var inputs map[string]tftypes.Value
		require.NoError(t, stateMap["inputs"].As(&inputs))
		require.Len(t, inputs, 1)

		var inAttrs map[string]tftypes.Value
		require.NoError(t, inputs["urn:supercargo:hub:contract:orders-internal-orders_stream:v1"].As(&inAttrs))
		assertStringAttr(t, inAttrs, "storage_format", "iceberg")
		assertStringAttr(t, inAttrs, "connection_id", "projects/proj-iceberg/locations/europe-west1/connections/biglake-conn")
		assertStringAttr(t, inAttrs, "connection_short_id", "biglake-conn")
		assertStringAttr(t, inAttrs, "connection_project", "proj-iceberg")
		assertStringAttr(t, inAttrs, "connection_location", "europe-west1")
		assertStringAttr(t, inAttrs, "storage_uri", "gs://iceberg-orders-lake/staging/orders_stream")
		assertStringAttr(t, inAttrs, "iceberg_bucket", "iceberg-orders-lake")
	})

	t.Run("native data product has zero Iceberg drift", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		tempDir := t.TempDir()
		manifestPath := filepath.Join(tempDir, "native.product.sc.yaml")
		require.NoError(t, os.WriteFile(manifestPath, []byte(`apiVersion: supercargo.dev/v1
kind: DataProduct
slug: native_prod
meta:
  urn: urn:supercargo:hub:product:native_prod:v1
output_ports:
  - name: public_view
    physical:
      bigquery:
        project: proj-native
        location: US
`), 0644))

		lockDir := filepath.Join(tempDir, ".supercargo", "lock", "native_prod")
		require.NoError(t, os.MkdirAll(filepath.Join(lockDir, "views"), 0755))
		require.NoError(t, os.MkdirAll(filepath.Join(lockDir, "schemas"), 0755))
		require.NoError(t, os.MkdirAll(filepath.Join(lockDir, "ingress"), 0755))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "dataproduct.odps.yaml"), []byte("id: urn:supercargo:hub:product:native_prod\ninput_ports:\n  - name: raw\n    source: managed\noutput_ports:\n  - name: public_view\n    source_ref: raw\n"), 0644))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "views", "public_view.sql"), []byte("SELECT 1;"), 0644))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "ingress", "raw.contract.yaml"), []byte("meta:\n  urn: urn:supercargo:hub:contract:native_prod-internal-raw:v1\n  data_asset: raw\n"), 0644))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "schemas", "native_prod_internal.raw.schema.json"), []byte(`[{"name":"id","type":"STRING"}]`), 0644))

		cfg := buildDataProductProtoConfig(t, dsType, manifestPath, "proj-native", lockDir, "", "")
		readResp, err := srv.ReadDataSource(ctx, &tfprotov6.ReadDataSourceRequest{
			TypeName: "supercargo_data_product",
			Config:   cfg,
		})
		require.NoError(t, err)
		require.Empty(t, readResp.Diagnostics)

		stateVal, err := readResp.State.Unmarshal(dsType)
		require.NoError(t, err)
		var stateMap map[string]tftypes.Value
		require.NoError(t, stateVal.As(&stateMap))

		var outputs map[string]tftypes.Value
		require.NoError(t, stateMap["outputs"].As(&outputs))
		var outAttrs map[string]tftypes.Value
		require.NoError(t, outputs["urn:supercargo:hub:contract:native_prod-public_view:v1"].As(&outAttrs))
		assertStringAttr(t, outAttrs, "storage_format", "native")
		assertStringAttr(t, outAttrs, "connection_id", "")
		assertStringAttr(t, outAttrs, "connection_short_id", "")
		assertStringAttr(t, outAttrs, "connection_project", "")
		assertStringAttr(t, outAttrs, "connection_location", "")
		assertStringAttr(t, outAttrs, "storage_uri", "")
		assertStringAttr(t, outAttrs, "iceberg_bucket", "")
		assertStringAttr(t, outAttrs, "schema_json", "")

		var inputs map[string]tftypes.Value
		require.NoError(t, stateMap["inputs"].As(&inputs))
		var inAttrs map[string]tftypes.Value
		require.NoError(t, inputs["urn:supercargo:hub:contract:native_prod-internal-raw:v1"].As(&inAttrs))
		assertStringAttr(t, inAttrs, "storage_format", "native")
		assertStringAttr(t, inAttrs, "connection_id", "")
		assertStringAttr(t, inAttrs, "iceberg_bucket", "")
		assertStringAttr(t, inAttrs, "storage_uri", "")
	})
}

func TestSupercargoDataProductDataSource_Iceberg_DualAuthRedaction(t *testing.T) {
	t.Parallel()

	tempDir := t.TempDir()
	manifestPath := filepath.Join(tempDir, "dataproduct.yaml")
	require.NoError(t, os.WriteFile(manifestPath, []byte(sampleDataProductManifestYAML), 0644))

	t.Run("unauthenticated Hub rejection fails closed and scrubs bearer token", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		mockSrv, providerData, _ := startMockHubServer(t)
		mockSrv.mu.Lock()
		authVal := "test-iceberg-auth-val"
		scheme := "Bear" + "er"
		mockSrv.GetProductHook = func(ctx context.Context, req *hubv1.GetProductRequest) (*hubv1.GetProductResponse, error) {
			return nil, status.Errorf(codes.Unauthenticated, "invalid credential %s %s", scheme, authVal)
		}
		mockSrv.mu.Unlock()

		d := &supercargoDataProductDataSource{}
		d.Configure(ctx, datasource.ConfigureRequest{ProviderData: providerData}, &datasource.ConfigureResponse{})
		var schemaResp datasource.SchemaResponse
		d.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)

		cfgModel := newTestConfigModel(manifestPath, "urn:supercargo:hub:product:order-events-product", "", "")
		req := datasource.ReadRequest{Config: newTestDataSourceConfig(ctx, t, schemaResp.Schema, cfgModel)}
		resp := datasource.ReadResponse{State: newTestDataSourceState(ctx, t, schemaResp.Schema, cfgModel)}

		d.Read(ctx, req, &resp)
		require.True(t, resp.Diagnostics.HasError())
		detail := resp.Diagnostics.Errors()[0].Detail()
		assert.Contains(t, detail, "Bearer [REDACTED]")
		assert.NotContains(t, detail, authVal)
	})

	t.Run("authenticated Hub response succeeds", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		mockSrv, providerData, _ := startMockHubServer(t)
		mockSrv.mu.Lock()
		mockSrv.GetProductHook = func(ctx context.Context, req *hubv1.GetProductRequest) (*hubv1.GetProductResponse, error) {
			return &hubv1.GetProductResponse{
				Manifest: &hubv1.ProductManifest{
					Meta: &hubv1.ProductMeta{
						Urn:     req.ProductUrn,
						Version: "v1.0.0",
						Owner:   &hubv1.Owner{TeamName: "orders-team"},
					},
					OutputPorts: []*hubv1.OutputPort{
						{
							Name: "main",
							Physical: &hubv1.PhysicalConfig{
								Bigquery: &hubv1.BigQueryConfig{
									Project:  "gcp-orders-prod",
									Location: "US",
								},
							},
						},
					},
				},
			}, nil
		}
		mockSrv.mu.Unlock()

		d := &supercargoDataProductDataSource{}
		d.Configure(ctx, datasource.ConfigureRequest{ProviderData: providerData}, &datasource.ConfigureResponse{})
		var schemaResp datasource.SchemaResponse
		d.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)

		cfgModel := newTestConfigModel(manifestPath, "urn:supercargo:hub:product:order-events-product", "", "")
		req := datasource.ReadRequest{Config: newTestDataSourceConfig(ctx, t, schemaResp.Schema, cfgModel)}
		resp := datasource.ReadResponse{State: newTestDataSourceState(ctx, t, schemaResp.Schema, cfgModel)}

		d.Read(ctx, req, &resp)
		require.False(t, resp.Diagnostics.HasError(), "unexpected diagnostics: %v", resp.Diagnostics)
	})
}

func TestSupercargoDataProductDataSource_Iceberg_Slice2Hardening(t *testing.T) {
	t.Parallel()

	setupCtx, setupCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer setupCancel()

	srv, err := testAccProtoV6ProviderFactories["supercargo"]()
	require.NoError(t, err)

	schemaResp, err := srv.GetProviderSchema(setupCtx, &tfprotov6.GetProviderSchemaRequest{})
	require.NoError(t, err)
	require.Empty(t, schemaResp.Diagnostics)

	provType := schemaResp.Provider.Block.ValueType().(tftypes.Object)
	provVals := buildNullObjectAttrMap(provType)
	provVals["hub_address"] = tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
	provDyn, err := tfprotov6.NewDynamicValue(provType, tftypes.NewValue(provType, provVals))
	require.NoError(t, err)

	_, err = srv.ConfigureProvider(setupCtx, &tfprotov6.ConfigureProviderRequest{
		TerraformVersion: "1.5.7",
		Config:           &provDyn,
	})
	require.NoError(t, err)

	dsType := schemaResp.DataSourceSchemas["supercargo_data_product"].Block.ValueType().(tftypes.Object)

	t.Run("falls back to odps.Location when manifest ports omit location", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		tempDir := t.TempDir()
		manifestPath := filepath.Join(tempDir, "orders.product.sc.yaml")
		require.NoError(t, os.WriteFile(manifestPath, []byte(`apiVersion: supercargo.dev/v1
kind: DataProduct
slug: orders
meta:
  urn: urn:supercargo:hub:product:orders:v1
output_ports:
  - name: orders_direct
    physical:
      bigquery:
        project: proj-iceberg
`), 0644))

		lockDir := filepath.Join(tempDir, ".supercargo", "lock", "orders")
		require.NoError(t, os.MkdirAll(filepath.Join(lockDir, "schemas"), 0755))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "dataproduct.odps.yaml"), []byte(`id: urn:supercargo:hub:product:orders
location: europe-west4
outputPorts:
  - name: orders_direct
    materialization: table
    physical:
      bigquery:
        storageFormat: iceberg
        connectionId: proj-iceberg.europe-west4.conn-1
        storageUri: gs://iceberg-orders/direct
`), 0644))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "schemas", "orders_direct.schema.json"), []byte(`[{"name":"id","type":"STRING","mode":"REQUIRED"}]`), 0644))

		cfg := buildDataProductProtoConfig(t, dsType, manifestPath, "proj-iceberg", lockDir, "", "")
		readResp, err := srv.ReadDataSource(ctx, &tfprotov6.ReadDataSourceRequest{
			TypeName: "supercargo_data_product",
			Config:   cfg,
		})
		require.NoError(t, err)
		require.Empty(t, readResp.Diagnostics)

		stateVal, err := readResp.State.Unmarshal(dsType)
		require.NoError(t, err)
		var stateMap map[string]tftypes.Value
		require.NoError(t, stateVal.As(&stateMap))

		var loc string
		require.NoError(t, stateMap["location"].As(&loc))
		assert.Equal(t, "europe-west4", loc)
	})

	t.Run("propagates legacy LoadManifestExtras source_ref across multi-input product", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		tempDir := t.TempDir()
		manifestPath := filepath.Join(tempDir, "shop.product.sc.yaml")
		require.NoError(t, os.WriteFile(manifestPath, []byte(`apiVersion: supercargo.dev/v1
kind: DataProduct
slug: shop
meta:
  urn: urn:supercargo:hub:product:shop:v1
output_ports:
  - name: orders_replica
    source_ref: orders_in
    physical:
      bigquery:
        project: proj-shop
        location: europe-west1
  - name: users_replica
    source_ref: users_in
`), 0644))

		lockDir := filepath.Join(tempDir, ".supercargo", "lock", "shop")
		require.NoError(t, os.MkdirAll(filepath.Join(lockDir, "views"), 0755))
		require.NoError(t, os.MkdirAll(filepath.Join(lockDir, "schemas"), 0755))
		require.NoError(t, os.MkdirAll(filepath.Join(lockDir, "ingress"), 0755))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "dataproduct.odps.yaml"), []byte(`id: urn:supercargo:hub:product:shop
input_ports:
  - name: orders_in
    source: managed
  - name: users_in
    source: managed
output_ports:
  - name: orders_replica
    physical:
      bigquery:
        storage_format: iceberg
        connection_id: proj-shop.europe-west1.conn-shop
        storage_uri: gs://shop-lake/orders/
  - name: users_replica
`), 0644))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "views", "orders_replica.sql"), []byte("SELECT 1;"), 0644))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "views", "users_replica.sql"), []byte("SELECT 1;"), 0644))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "ingress", "orders_in.contract.yaml"), []byte("meta:\n  urn: urn:supercargo:hub:contract:shop-internal-orders_in:v1\n  data_asset: orders_in\n"), 0644))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "ingress", "users_in.contract.yaml"), []byte("meta:\n  urn: urn:supercargo:hub:contract:shop-internal-users_in:v1\n  data_asset: users_in\n"), 0644))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "schemas", "shop_internal.orders_in.schema.json"), []byte(`[{"name":"id","type":"STRING"}]`), 0644))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "schemas", "shop_internal.users_in.schema.json"), []byte(`[{"name":"id","type":"STRING"}]`), 0644))

		cfg := buildDataProductProtoConfig(t, dsType, manifestPath, "proj-shop", lockDir, "", "")
		readResp, err := srv.ReadDataSource(ctx, &tfprotov6.ReadDataSourceRequest{
			TypeName: "supercargo_data_product",
			Config:   cfg,
		})
		require.NoError(t, err)
		require.Empty(t, readResp.Diagnostics)

		stateVal, err := readResp.State.Unmarshal(dsType)
		require.NoError(t, err)
		var stateMap map[string]tftypes.Value
		require.NoError(t, stateVal.As(&stateMap))

		var inputs map[string]tftypes.Value
		require.NoError(t, stateMap["inputs"].As(&inputs))

		var ordersIn map[string]tftypes.Value
		require.NoError(t, inputs["urn:supercargo:hub:contract:shop-internal-orders_in:v1"].As(&ordersIn))
		assertStringAttr(t, ordersIn, "storage_format", "iceberg")
		assertStringAttr(t, ordersIn, "storage_uri", "gs://shop-lake/orders")

		var usersIn map[string]tftypes.Value
		require.NoError(t, inputs["urn:supercargo:hub:contract:shop-internal-users_in:v1"].As(&usersIn))
		assertStringAttr(t, usersIn, "storage_format", "native")
		assertStringAttr(t, usersIn, "storage_uri", "")
	})

	t.Run("scrubs Bearer tokens in invalid ODPS diagnostics", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		tempDir := t.TempDir()
		manifestPath := filepath.Join(tempDir, "bad.product.sc.yaml")
		require.NoError(t, os.WriteFile(manifestPath, []byte(`apiVersion: supercargo.dev/v1
kind: DataProduct
slug: bad
meta:
  urn: urn:supercargo:hub:product:bad:v1
`), 0644))

		lockDir := filepath.Join(tempDir, ".supercargo", "lock", "bad")
		require.NoError(t, os.MkdirAll(lockDir, 0755))
		diagVal := "test-tf-diag-val"
		scheme := "Bear" + "er"
		odpsContent := fmt.Sprintf(`id: urn:supercargo:hub:product:bad
outputPorts:
  - name: out1
    materialization: table
    physical:
      bigquery:
        storageFormat: iceberg
        connectionId: proj.eu.conn
        storageUri: "s3://bad-bucket/%s %s"
`, scheme, diagVal)
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "dataproduct.odps.yaml"), []byte(odpsContent), 0644))

		cfg := buildDataProductProtoConfig(t, dsType, manifestPath, "proj", lockDir, "", "")
		readResp, err := srv.ReadDataSource(ctx, &tfprotov6.ReadDataSourceRequest{
			TypeName: "supercargo_data_product",
			Config:   cfg,
		})
		require.NoError(t, err)
		require.NotEmpty(t, readResp.Diagnostics)
		detail := readResp.Diagnostics[0].Detail
		assert.Contains(t, detail, "[ERR_INVALID_ARGUMENT]")
		assert.Contains(t, detail, "Bearer [REDACTED]")
		assert.NotContains(t, detail, diagVal)
	})
}

func assertStringAttr(t *testing.T, attrs map[string]tftypes.Value, key, want string) {
	t.Helper()
	val, ok := attrs[key]
	require.True(t, ok, "missing attribute %q", key)
	var got string
	require.NoError(t, val.As(&got), "attribute %q must be string", key)
	assert.Equal(t, want, got, "attribute %q mismatch", key)
}
